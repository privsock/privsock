package main

import (
	"sync"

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
// returns it; a nil err reports nothing.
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
