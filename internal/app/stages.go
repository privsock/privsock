package app

import (
	"errors"
	"slices"
	"sync"

	"privsock/internal/i18n"
	"privsock/internal/pam"
	"privsock/internal/rdpembed"
	"privsock/internal/sqldb"
	"privsock/internal/sshterm"
)

// Connection stages, reported to the interface while a connection opens
// ("connect:stage" event, one ConnectStage): the stepper of the tabs and of
// the connection detail. In order:
//
//   - credentials: the MFA caching secret (password, SSH key, database token,
//     Oracle wallet) or the PSM connection is asked to the PAM platform;
//   - gateway: connecting to the PAM gateway or proxy (TCP and TLS);
//   - session: the gateway is reached, the target session opens (RDP
//     negotiation, SSH authentication and shell, database login);
//   - done: the session is usable.
//
// A path may skip a stage it cannot observe (the interface then jumps to the
// next one); a failure is reported at the stage reached, with its message.
const (
	stageCredentials = "credentials"
	stageGateway     = "gateway"
	stageSession     = "session"
	stageDone        = "done"
)

// ConnectStage is the payload of the "connect:stage" event. TabID is the tab
// the stage belongs to (empty before the tab exists, e.g. while Connect
// fetches the RDP password); ConnectionID the connection being opened.
type ConnectStage struct {
	TabID        string `json:"tabId,omitempty"`
	ConnectionID string `json:"connectionId,omitempty"`
	Stage        string `json:"stage"`
	Error        string `json:"error,omitempty"`
}

// stageReporter reports the stages of one connection attempt, in order:
// a stage already passed, or any stage after the end (done or a failure), is
// not reported again.
type stageReporter struct {
	a      *App
	connID string

	mu    sync.Mutex
	tabID string
	cur   int // index in stageOrder of the last stage reported, -1 = none
	ended bool
}

var stageOrder = []string{stageCredentials, stageGateway, stageSession, stageDone}

func stageIndex(s string) int {
	for i, x := range stageOrder {
		if x == s {
			return i
		}
	}
	return -1
}

func (a *App) stages(tabID, connID string) *stageReporter {
	return &stageReporter{a: a, tabID: tabID, connID: connID, cur: -1}
}

// setTab attaches the reporter to the tab created meanwhile (the embedded RDP
// session ID).
func (r *stageReporter) setTab(tabID string) {
	r.mu.Lock()
	r.tabID = tabID
	r.mu.Unlock()
}

// stage reports that the attempt reached stage s.
func (r *stageReporter) stage(s string) {
	i := stageIndex(s)
	r.mu.Lock()
	if r.ended || i <= r.cur {
		r.mu.Unlock()
		return
	}
	r.cur = i
	r.ended = s == stageDone
	ev := ConnectStage{TabID: r.tabID, ConnectionID: r.connID, Stage: s}
	r.mu.Unlock()
	r.a.emit("connect:stage", ev)
}

// fail reports err at the stage reached (the first one when none was) and
// returns it; a nil err reports nothing, nor does the end of an attempt
// whose tab was closed meanwhile (errTabClosed: nobody shows it any more).
func (r *stageReporter) fail(err error) error {
	if err == nil {
		return nil
	}
	r.mu.Lock()
	if r.ended {
		r.mu.Unlock()
		return err
	}
	r.ended = true
	if errors.As(err, new(tabClosedError)) {
		r.mu.Unlock()
		return err
	}
	cur := stageCredentials
	if r.cur >= 0 {
		cur = stageOrder[r.cur]
	}
	ev := ConnectStage{TabID: r.tabID, ConnectionID: r.connID, Stage: cur, Error: err.Error()}
	r.mu.Unlock()
	r.a.emit("connect:stage", ev)
	return err
}

// sshStage maps the progress of an SSH or SFTP session (sshterm) to the stages.
func (r *stageReporter) sshStage(s string) {
	switch s {
	case sshterm.StageSession:
		r.stage(stageSession)
	case sshterm.StageReady:
		r.stage(stageDone)
	}
}

// dbStage maps the progress of a database connection (sqldb) to the stages.
func (r *stageReporter) dbStage(s string) {
	if s == sqldb.StageSession {
		r.stage(stageSession)
	}
}

// rdpStage reports the stages of an embedded RDP session from its state
// events: the engine's connection progress (gateway, then the session
// negotiation), connected = done, closed while connecting = failed at the
// stage reached.
func (a *App) rdpStage(e rdpembed.StateEvent) {
	connID, _ := a.rdpConns.Load(e.ID)
	id, _ := connID.(string)
	ev := ConnectStage{TabID: e.ID, ConnectionID: id}
	switch {
	case e.State == rdpembed.StateConnected:
		ev.Stage = stageDone
	case e.State == rdpembed.StateConnecting && e.Stage != "":
		ev.Stage = e.Stage
	case e.State == rdpembed.StateClosed && e.Stage != "" && e.Message != "":
		ev.Stage, ev.Error = e.Stage, e.Message
	}
	if e.State == rdpembed.StateClosed {
		a.rdpConns.Delete(e.ID)
	}
	if ev.Stage != "" {
		a.emit("connect:stage", ev)
	}
}

// secretSource gives the MFA caching secrets of a tenant (RDP password, SSH
// key): a *pam.Client, a fake in the tests.
type secretSource interface {
	MFACachingPassword() (string, error)
	MFACachingSSHKey() (string, error)
}

// pamSecrets returns the secret source of a tenant's client.
var pamSecrets = func(c *pam.Client) secretSource { return c }

// Tabs being opened. A tab can be closed while its session opens (DBOpen,
// SSHStart, DBPsqlStart, SFTPOpen, ConnectPSMTicket fetch credentials and
// probe the gateway before the session exists): its close (DBClose,
// SSHClose, SFTPClose, PSMClose, or closing every session) finds nothing to
// close, so it marks the openings of the tab instead; an opening that
// finishes on a closed tab closes the session it got rather than keeping it,
// and returns errTabClosed.
type openings struct {
	mu   sync.Mutex
	tabs map[string][]*opening // tab ID → its openings in progress
}

// opening is one attempt to open the session of a tab.
type opening struct {
	tabID  string
	closed bool // guarded by openings.mu
}

// beginOpen records that the session of a tab is being opened; endOpen
// must follow.
func (a *App) beginOpen(tabID string) *opening {
	o := &opening{tabID: tabID}
	a.opens.mu.Lock()
	defer a.opens.mu.Unlock()
	if a.opens.tabs == nil {
		a.opens.tabs = map[string][]*opening{}
	}
	a.opens.tabs[tabID] = append(a.opens.tabs[tabID], o)
	return o
}

// endOpen forgets an opening.
func (a *App) endOpen(o *opening) {
	a.opens.mu.Lock()
	defer a.opens.mu.Unlock()
	list := slices.DeleteFunc(a.opens.tabs[o.tabID], func(x *opening) bool { return x == o })
	if len(list) == 0 {
		delete(a.opens.tabs, o.tabID)
	} else {
		a.opens.tabs[o.tabID] = list
	}
}

// markClosed marks the openings in progress of a tab closed; "" marks every
// opening (every session closes).
func (a *App) markClosed(tabID string) {
	a.opens.mu.Lock()
	defer a.opens.mu.Unlock()
	for id, list := range a.opens.tabs {
		if tabID == "" || id == tabID {
			for _, o := range list {
				o.closed = true
			}
		}
	}
}

// openClosed reports whether the tab of an opening was closed since it began.
func (a *App) openClosed(o *opening) bool {
	a.opens.mu.Lock()
	defer a.opens.mu.Unlock()
	return o.closed
}

// keepOpened runs keep (which registers the session opened) unless the tab
// was closed meanwhile, and reports whether it ran. keep runs under the
// registry's lock: a close cannot come between the check and the
// registration (it then finds the session registered and closes it).
func (a *App) keepOpened(o *opening, keep func()) bool {
	a.opens.mu.Lock()
	defer a.opens.mu.Unlock()
	if o.closed {
		return false
	}
	keep()
	return true
}

// tabClosedError is the error of an opening whose tab was closed meanwhile.
type tabClosedError struct{ msg string }

func (e tabClosedError) Error() string { return e.msg }

func errTabClosed() error { return tabClosedError{i18n.T("app.tab_closed_while_connecting")} }
