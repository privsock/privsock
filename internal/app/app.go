package app

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"privsock/internal/clipboard"
	"privsock/internal/i18n"
	"privsock/internal/launch"
	"privsock/internal/mysql"
	"privsock/internal/oracle"
	"privsock/internal/osutil"
	"privsock/internal/pam"
	"privsock/internal/pg"
	"privsock/internal/psmwindow"
	"privsock/internal/rdpembed"
	"privsock/internal/sqldb"
	"privsock/internal/sshterm"
	"privsock/internal/store"
)

var vaultedAccountIDPattern = regexp.MustCompile(`^[0-9]+_[0-9]+$`)

// Protocols of the connections (Connection.Protocol, store.Entry.Protocol).
const (
	protoRDP      = "rdp"
	protoSSH      = "ssh"
	protoPostgres = "postgres"
	protoMySQL    = "mysql"
	protoOracle   = "oracle"
	// protoPSM: a vaulted account that only opens through PSM (no gateway
	// protocol of its own: website, application…).
	protoPSM = pam.ProtocolPSM
)

// isDBProtocol tells whether a protocol opens in a database tab.
func isDBProtocol(p string) bool { return p == protoPostgres || p == protoMySQL || p == protoOracle }

// App is the API exposed to the frontend.
type App struct {
	store   *store.Store
	dataDir string
	procs   *launch.Processes
	ssh     *sshterm.Manager
	rdp     *rdpembed.Manager
	fx      fileTabs // SFTP tabs and their transfers
	pg      *pg.Manager
	my      *mysql.Manager
	ora     *oracle.Manager
	dbs     dbTabs // engine of each database tab

	benchURL string

	// onEmit, when set, also receives the events sent to the UI (tests).
	onEmit func(name string, data ...interface{})

	viewersMu sync.Mutex
	viewers   map[string]*viewer // detached windows by session

	rdpConns sync.Map // embedded RDP session ID → connection ID, while it connects (stages)
	rdpVia   sync.Map // embedded RDP session ID → rdpProxied, while it goes through the relay

	psmPending sync.Map // PSM tab ID → psmTicket kept for "Open in browser" (gateway that refuses frames)
	psmOpen    sync.Map // PSM tab ID → struct{}: its session window is open

	opens openings // tabs whose session is being opened (closed meanwhile: see stages.go)

	sshGateways sync.Map // embedded SSH tab ID → gateway host of its session (SSHStart)

	ui      shell           // nil until the interface is up, and in tests
	stopCtx context.Context // canceled at shutdown
	stop    context.CancelFunc

	mu      sync.Mutex
	tenants []*tenant // signed-in PAM tenants, in sign-in order
	flow    *pam.Flow
}

// tenant is a PAM platform tenant the user is signed in to.
type tenant struct {
	key    string // subdomain of the tenant (unique), or the username without one
	client *pam.Client
	claims *pam.Claims // tenant details of the session, read at sign-in (nil if unreadable)
	assets []pam.Asset // portal machines; nil until fetched
	// What the approval of vaulted accounts is for (asset ID → pam.ApprovalScope*),
	// read from the vault after each fetch (loadApprovals); fetch counts the fetches.
	approvals map[string]string
	fetch     int
	// Vaulted account details read from the vault (asset ID → when, what):
	// ConnectionDetails, loadApprovals' samples.
	details map[string]accountDetail
	loading bool // a fetch of the portal is running (ListConnections)

	// Token renewal (checkToken, without a.mu held during the network call;
	// these fields under a.mu).
	renewedAt time.Time // last automatic renewal
	expired   bool      // the renewal failed: the PAM session is over
}

// newTenant describes a signed-in client. Claims may refresh the token
// through the network: never call it with a.mu held.
func newTenant(client *pam.Client) *tenant {
	t := &tenant{key: client.Username(), client: client}
	if c, err := client.Claims(); err == nil {
		t.claims = c
		if c.Subdomain != "" {
			t.key = c.Subdomain
		}
	}
	return t
}

// Connection is the merged view of a PAM asset or a local entry.
type Connection struct {
	ID           string `json:"id"`
	Source       string `json:"source"`  // "pam" or "local"
	Tenant       string `json:"tenant"`  // PAM tenant (subdomain): the portal's, or the one chosen for a local entry
	AssetID      string `json:"assetId"` // portal asset ID (the vaulted account ID for vaulted accounts)
	Service      string `json:"service"` // Oracle: service name of a local entry
	Name         string `json:"name"`
	Protocol     string `json:"protocol"`
	Address      string `json:"address"`
	Port         int    `json:"port"`
	TargetUser   string `json:"targetUser"`
	Domain       string `json:"domain"`
	NetworkName  string `json:"networkName"`
	AccessMethod string `json:"accessMethod"`
	PlatformID   string `json:"platformId"`
	PlatformType string `json:"platformType"`
	OsType       string `json:"osType"`
	Folder       string `json:"folder"`
	Description  string `json:"description"`
	Favorite     bool   `json:"favorite"`
	LastUsed     string `json:"lastUsed"`
	// Access workflow of a portal asset.
	RequireReason  bool   `json:"requireReason"`  // a justification is required (PSM)
	ApprovalStatus string `json:"approvalStatus"` // dual control status ("Not_Required"…)
	// Ticketing systems a ticket ID can be given for (access requests, PSM).
	TicketingSystems []string `json:"ticketingSystems"`
	// ApprovalScope: what the approval of a vaulted account is for, read from
	// the vault after the list ("" = not known yet or not asked): "none" (no
	// request needed), "password" (showing the password only: connections
	// need none), "connect".
	ApprovalScope string `json:"approvalScope"`
	// PSMComponents are the connection components of a vaulted account that
	// open a session through the HTML5 gateway, the default first (decorate):
	// the user picks one when there are several. Empty: unknown (the
	// platform's are looked up when connecting).
	PSMComponents []string `json:"psmComponents"`
	// psmFromVault: PSMComponents is the vault's list for the user (its
	// default first), not the portal's.
	psmFromVault bool

	// Where NetworkName comes from: "portal" (the asset's, or the local entry's
	// own field), "override" (chosen on this computer), "default" (tenant
	// default), "" (no network). See withNetwork.
	NetworkSource string `json:"networkSource"`
}

// TenantInfo describes a signed-in PAM tenant.
type TenantInfo struct {
	Key            string `json:"key"`
	Username       string `json:"username"`
	Subdomain      string `json:"subdomain"`
	PlatformDomain string `json:"platformDomain"`
	ExpiresAt      string `json:"expiresAt"` // current token's expiry, RFC 3339 (renewed automatically)
	RenewedAt      string `json:"renewedAt"` // last automatic renewal, RFC 3339 ("" before the first)
	// SessionExpired: the token could not be renewed, the PAM session is
	// over (sign in again). The only state the interface warns about.
	SessionExpired bool `json:"sessionExpired"`
}

// AppState summarises the session for the UI.
type AppState struct {
	LoggedIn bool         `json:"loggedIn"`
	Tenants  []TenantInfo `json:"tenants"` // signed-in tenants, in sign-in order
	// First tenant (the only one, most of the time).
	Username       string `json:"username"`
	Subdomain      string `json:"subdomain"`
	PlatformDomain string `json:"platformDomain"`
	ExpiresAt      string `json:"expiresAt"`
	Version        string `json:"version"`
	OS             string `json:"os"`
	FreeRDP        string `json:"freerdp"`
	RDPEmbedded    bool   `json:"rdpEmbedded"`
	BenchURL       string `json:"benchUrl,omitempty"`       // PRIVSOCK_RDP_BENCH: synthetic display benchmark
	Language       string `json:"language"`                 // language of the UI (resolved)
	DBDev          bool   `json:"dbDev,omitempty"`          // PRIVSOCK_DB_DEV: database tab on a local server (development)
	DBDevAutopilot bool   `json:"dbDevAutopilot,omitempty"` // PRIVSOCK_DB_DEV_AUTOPILOT: drive it (frontend/src/db/devAutopilot.ts)
	FreeRDPError   string `json:"freerdpError"`
}

// ConnectResult tells the UI what happened / what to do next.
type ConnectResult struct {
	Action    string `json:"action"` // "rdp", "rdp-embedded", "ssh-external", "ssh-embedded", "db", "psm-tab"
	URL       string `json:"url"`    // rdp-embedded: viewer stream; psm-tab: the HTML5 gateway
	SessionID string `json:"sessionId"`
	Name      string `json:"name"`
	// psm-tab: the session shows in its own window (otherwise the tab offers
	// to open it in the browser: PSMOpenInBrowser).
	Window bool `json:"window"`
}

// ConnectionInfo exposes the PAM connection strings for manual use.
type ConnectionInfo struct {
	Protocol string `json:"protocol"`
	Gateway  string `json:"gateway"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Username string `json:"username"`
	Command  string `json:"command"`
}

// NewApp creates the application.
func NewApp(st *store.Store, dataDir string) *App {
	a := &App{store: st, dataDir: dataDir}
	i18n.Set(i18n.Resolve(st.Settings().Language))
	a.procs = launch.NewProcesses(
		func() { a.emit("sessions:changed") },
		func(info launch.ExitInfo) { a.emit("rdp:exit", info) },
	)
	a.ssh = sshterm.NewManager(dataDir, sshEvents{a})
	a.rdp = rdpembed.NewManager(func(e rdpembed.StateEvent) {
		e = a.withProxyFailure(e)
		a.emit("rdp:state", e)
		a.rdpStage(e)
	})
	a.applyDiagnostics(st.Settings())
	applyProxy(st.Settings())
	a.viewers = map[string]*viewer{}
	a.stopCtx, a.stop = context.WithCancel(context.Background())
	a.pg = pg.NewManager()
	a.my = mysql.NewManager()
	a.ora = oracle.NewManager()
	a.dbs.tabs = map[string]dbEngine{}
	a.dbs.infos = map[string]sqldb.ServerInfo{}
	a.dbs.states = map[string]string{}
	a.fx.tabs = map[string]*sftpTab{}
	a.fx.jobs = map[string]*transferJob{}
	return a
}

// start runs once the user interface is up (desktop.go).
func (a *App) start(ui shell) {
	a.ui = ui
	a.rdp.SetClipboard(systemClipboard{ui})
	psmwindow.OnClosed(a.psmWindowClosed)
	go a.watchToken(a.stopCtx)
	if bench := os.Getenv("PRIVSOCK_RDP_BENCH"); bench != "" {
		// PRIVSOCK_RDP_BENCH=1, or the desktop size: PRIVSOCK_RDP_BENCH=2880x1720 (HiDPI tab).
		w, h := 1344, 800
		fmt.Sscanf(bench, "%dx%d", &w, &h)
		// ",tiles": updates as 64×64 bitmaps (legacy path, no graphics pipeline).
		tiles := strings.HasSuffix(bench, ",tiles")
		if _, err := a.rdp.StartSynthetic("bench", w, h, tiles, func(r string) { fmt.Println("BENCH server:", r) }); err == nil {
			a.benchURL, _ = a.rdp.URL("bench")
		}
	}
}

// systemClipboard is the system clipboard, shared with the embedded RDP sessions.
type systemClipboard struct{ ui shell }

// The native clipboard is used where available (macOS: rich text copied
// without a plain text flavour is converted), the toolkit's otherwise.
func (c systemClipboard) Text() (string, error) {
	if text, err := clipboard.Text(); !errors.Is(err, clipboard.ErrUnsupported) {
		return text, err
	}
	return c.ui.ClipboardText()
}

func (c systemClipboard) SetText(text string) error {
	if err := clipboard.SetText(text); !errors.Is(err, clipboard.ErrUnsupported) {
		return err
	}
	return c.ui.SetClipboardText(text)
}

// ChangeCount lets the sessions notice copies without reading the clipboard.
func (c systemClipboard) ChangeCount() (uint64, bool) { return clipboard.ChangeCount() }

// BenchReport prints display statistics sent by the viewer (benchmark mode).
func (a *App) BenchReport(report string) { fmt.Println("BENCH display:", report) }

// shutdown closes every session when the application quits.
func (a *App) shutdown() {
	a.stop()
	a.AuthCancel()
	a.closeAllSessions()
	osutil.CleanupTempFiles()
}

// closeAllSessions closes every session (sign-out, quit): embedded SSH,
// RDP, SFTP and database tabs, external FreeRDP clients, PSM session windows
// and the gateway requests kept for the browser; the sessions still opening
// close theirs once open.
func (a *App) closeAllSessions() {
	a.markClosed("")
	a.procs.KillAll()
	a.ssh.CloseAll()
	a.closeAllRDP()
	a.closeAllSFTP()
	a.closeAllDB()
	a.closeAllPSM()
}

func (a *App) emit(name string, data ...interface{}) {
	if a.onEmit != nil {
		a.onEmit(name, data...)
	}
	if a.ui != nil {
		a.ui.Emit(name, data)
	}
}

// errNoUI is returned by the actions that need the user interface (dialogs)
// when there is none (tests).
var errNoUI = errors.New("no user interface")

type sshEvents struct{ a *App }

func (e sshEvents) Data(id string, data []byte, end int64) {
	e.a.emit("ssh:data", id, base64.StdEncoding.EncodeToString(data), end)
}

func (e sshEvents) Closed(id, reason string) {
	// OpenSSH reports a failed connection (exit status 255: the gateway's
	// port refused or dropped, the authentication refused…) as the end of
	// the session once it started: the next session probes the ports again.
	if gateway, ok := e.a.sshGateways.LoadAndDelete(id); ok && reason == i18n.T("ssh.ssh_connection_failed_code") {
		forgetSSHGatewayPort(gateway.(string))
	}
	e.a.emit("ssh:closed", id, reason)
	e.a.emit("sessions:changed")
}

func newID(prefix string) string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return prefix + hex.EncodeToString(b)
}

// SetTray updates the system tray menu: the open tabs and the favorites.
func (a *App) SetTray(state TrayState) {
	if a.ui != nil {
		a.ui.SetTray(state)
	}
}
