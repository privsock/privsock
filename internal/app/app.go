package app

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"privsock/internal/clipboard"
	"privsock/internal/i18n"
	"privsock/internal/launch"
	"privsock/internal/mysql"
	"privsock/internal/netproxy"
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

// tokenWatchInterval is how often the platform token's expiry is checked
// (a variable for the tests).
var tokenWatchInterval = 15 * time.Second

// watchToken tells the UI when the platform token's expiry changes: the SDK
// refreshes the token by itself (refresh token) during calls, without the UI
// knowing it.
func (a *App) watchToken(ctx context.Context) {
	tick := time.NewTicker(tokenWatchInterval)
	defer tick.Stop()
	var last string
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			last = a.checkToken(last)
		}
	}
}

// tokenRenewAhead: the platform token (about 15 minutes) is renewed when it
// expires within this delay, longer than the watch interval so that a tick
// always falls inside the SDK's refresh window (its last minute). A
// variable for the tests.
var tokenRenewAhead = tokenWatchInterval + time.Minute

// checkToken renews the tokens about to expire, then emits "auth:tenants"
// (the signed-in tenants with their token state) if it changed since last,
// and returns the current signature.
func (a *App) checkToken(last string) string {
	a.renewTokens(time.Now())
	infos := a.tenantInfos()
	var sig strings.Builder
	for _, t := range infos {
		fmt.Fprintf(&sig, "%s=%s,%s,%t;", t.Key, t.ExpiresAt, t.RenewedAt, t.SessionExpired)
	}
	if cur := sig.String(); cur != last {
		a.emit("auth:tenants", infos)
		return cur
	}
	return last
}

// renewTokens renews the platform token of each tenant that expires before
// now+tokenRenewAhead (or has already expired, e.g. after sleep), so that it
// never runs out while the PAM session lasts; a failed renewal marks the
// session expired. The network calls run without a.mu held.
func (a *App) renewTokens(now time.Time) {
	a.mu.Lock()
	list := append([]*tenant(nil), a.tenants...)
	a.mu.Unlock()
	for _, t := range list {
		before := t.client.ExpiresAt()
		if !before.IsZero() && before.After(now.Add(tokenRenewAhead)) {
			continue
		}
		err := t.client.Renew()
		after := t.client.ExpiresAt()
		a.mu.Lock()
		switch {
		case err != nil:
			t.expired = true
		case after.After(before):
			t.expired, t.renewedAt = false, now
		case !after.IsZero() && after.After(now):
			t.expired = false // still valid: the SDK refreshes only in its last minute
		}
		a.mu.Unlock()
	}
}

// tenantInfos describes the signed-in tenants. It makes no network call
// (the claims are those read at sign-in; the expiry is the current token's):
// it runs every tokenWatchInterval and on each GetState.
func (a *App) tenantInfos() []TenantInfo {
	a.mu.Lock()
	list := append([]*tenant(nil), a.tenants...)
	a.mu.Unlock()
	infos := []TenantInfo{}
	for _, t := range list {
		info := TenantInfo{Key: t.key, Username: t.client.Username()}
		if t.claims != nil {
			info.Subdomain, info.PlatformDomain = t.claims.Subdomain, t.claims.PlatformDomain
		}
		if exp := t.client.ExpiresAt(); !exp.IsZero() {
			info.ExpiresAt = exp.Format(time.RFC3339)
		}
		a.mu.Lock()
		if !t.renewedAt.IsZero() {
			info.RenewedAt = t.renewedAt.Format(time.RFC3339)
		}
		info.SessionExpired = t.expired
		a.mu.Unlock()
		infos = append(infos, info)
	}
	return infos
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

// tenantClient returns the client of a signed-in tenant; with key "", the
// only tenant signed in (an error if there are several).
func (a *App) tenantClient(key string) (*pam.Client, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.tenants) == 0 {
		return nil, i18n.Error("app.you_not_signed_in")
	}
	if key == "" {
		if len(a.tenants) > 1 {
			return nil, i18n.Error("app.choose_tenant")
		}
		return a.tenants[0].client, nil
	}
	for _, t := range a.tenants {
		if t.key == key {
			return t.client, nil
		}
	}
	return nil, i18n.Errorf("app.tenant_not_signed_in", key)
}

// clientFor returns the client to open a connection with: its tenant's.
func (a *App) clientFor(c Connection) (*pam.Client, error) { return a.tenantClient(c.Tenant) }

// session returns what opening a connection needs: its tenant's client and
// the claims of the session (a fresh token: an expired session is reported
// here).
func (a *App) session(c Connection) (*pam.Client, *pam.Claims, error) {
	client, err := a.clientFor(c)
	if err != nil {
		return nil, nil, err
	}
	claims, err := client.Claims()
	if err != nil {
		return nil, nil, err
	}
	return client, claims, nil
}

// resolveTarget finds a connection and its session (see session).
func (a *App) resolveTarget(id string) (Connection, *pam.Client, *pam.Claims, error) {
	c, err := a.findConnection(id)
	if err != nil {
		return Connection{}, nil, nil, err
	}
	client, claims, err := a.session(c)
	if err != nil {
		return Connection{}, nil, nil, err
	}
	return c, client, claims, nil
}

// sshEndpoint returns the PAM SSH gateway and the connection user of a target.
func sshEndpoint(claims *pam.Claims, c Connection) (gateway, user string) {
	return sshGatewayHost(claims),
		launch.SSHConnectionUser(claims.UniqueName, claims.Subdomain, c.TargetUser, c.Address, c.Port, c.NetworkName)
}

// dbUser is the user of a target on the PAM database proxies (PostgreSQL, MySQL).
func dbUser(claims *pam.Claims, c Connection) string {
	return launch.DBConnectionUser(claims.UniqueName, claims.Subdomain, c.TargetUser, c.Address, c.NetworkName)
}

// pamConnectionID is the ID of a portal machine: the asset IDs of two
// tenants are unrelated.
func pamConnectionID(tenant, assetID string) string { return "pam:" + tenant + ":" + assetID }

func assetConnection(t string, as pam.Asset) Connection {
	return Connection{
		ID: pamConnectionID(t, as.ID), AssetID: as.ID, Source: "pam", Tenant: t, Name: as.Name, Protocol: as.Protocol, Address: as.Address,
		TargetUser: as.TargetUser, Domain: as.Domain, NetworkName: as.NetworkName,
		AccessMethod: as.AccessMethod, PlatformID: as.PlatformID, PlatformType: as.PlatformType,
		OsType: as.OsType, Favorite: as.Favorite, RequireReason: as.RequireReason, ApprovalStatus: as.ApprovalStatus,
		TicketingSystems: as.TicketingSystems, PSMComponents: pam.SessionComponents(as.ConnectionComponents),
	}
}

// ---------------------------------------------------------------- state / settings

// GetState returns the session summary.
func (a *App) GetState() AppState {
	st := AppState{Version: Version, OS: runtime.GOOS, RDPEmbedded: rdpembed.Available(), BenchURL: a.benchURL, Language: i18n.Lang(), DBDev: os.Getenv("PRIVSOCK_DB_DEV") != "", DBDevAutopilot: os.Getenv("PRIVSOCK_DB_DEV_AUTOPILOT") != ""}
	if p, err := launch.FindFreeRDP(a.store.Settings().FreeRDPPath); err == nil {
		st.FreeRDP = p
	} else {
		st.FreeRDPError = err.Error()
	}
	st.Tenants = a.tenantInfos()
	if len(st.Tenants) > 0 {
		first := st.Tenants[0]
		st.LoggedIn = true
		st.Username, st.Subdomain, st.PlatformDomain, st.ExpiresAt = first.Username, first.Subdomain, first.PlatformDomain, first.ExpiresAt
	}
	return st
}

// GetSettings returns the settings.
func (a *App) GetSettings() store.Settings { return a.store.Settings() }

// GetDefaultSettings returns the factory settings.
func (a *App) GetDefaultSettings() store.Settings { return store.DefaultSettings() }

// SaveSettings persists the settings.
func (a *App) SaveSettings(s store.Settings) error {
	if err := checkDefaultNetworks(&s); err != nil {
		return err
	}
	if err := checkProxySettings(&s); err != nil {
		return err
	}
	if err := a.store.SaveSettings(s); err != nil {
		return err
	}
	i18n.Set(i18n.Resolve(s.Language))
	a.applyDiagnostics(s)
	applyProxy(s)
	a.emit("settings:changed") // the other windows (detached terminals…) reload them
	return nil
}

// SetConfirmCloseSession turns the confirmation before closing a connected
// session on or off ("Don't ask again" of that confirmation, any window);
// the windows reload their settings.
func (a *App) SetConfirmCloseSession(on bool) error {
	if err := a.store.UpdateSettings(func(s *store.Settings) { s.ConfirmCloseSession = on }); err != nil {
		return err
	}
	a.emit("settings:changed")
	return nil
}

// DetectFreeRDP returns the FreeRDP client that will be used, with its version.
func (a *App) DetectFreeRDP(custom string) (string, error) {
	p, err := launch.FindFreeRDP(custom)
	if err != nil {
		return "", err
	}
	if v := launch.FreeRDPVersion(p); v != "" {
		return p + " — " + v, nil
	}
	return p, nil
}

// BrowseFile opens a native file picker.
func (a *App) BrowseFile(title string) (string, error) {
	if a.ui == nil {
		return "", errNoUI
	}
	return a.ui.OpenFile(title)
}

// SaveTextFile asks where to save a text file (exports) and writes it.
// Returns the path, "" when canceled.
func (a *App) SaveTextFile(defaultName, content string) (string, error) {
	home, _ := os.UserHomeDir()
	if a.ui == nil {
		return "", errNoUI
	}
	path, err := a.ui.SaveFile(saveOptions{Title: i18n.T("app.export"), Directory: filepath.Join(home, "Downloads"), Filename: defaultName})
	if err != nil || path == "" {
		return "", err
	}
	return path, os.WriteFile(path, []byte(content), 0o644)
}

// KeyboardInfo lists the layouts that can be announced to RDP servers.
type KeyboardInfo struct {
	Layouts  []launch.KeyboardLayout `json:"layouts"`
	Detected uint32                  `json:"detected"` // local layout, 0 if unknown
}

// GetKeyboardInfo returns the layouts offered in the settings and the local one.
func (a *App) GetKeyboardInfo() KeyboardInfo {
	return KeyboardInfo{Layouts: launch.KeyboardLayouts(), Detected: launch.DetectKeyboardLayout()}
}

// BrowseFolder lets the user pick a folder ("" when canceled).
func (a *App) BrowseFolder(title string) (string, error) {
	if a.ui == nil {
		return "", errNoUI
	}
	return a.ui.OpenDirectory(title)
}

// ---------------------------------------------------------------- authentication

// newFlow creates an authentication flow. Its sign-in is recorded only if
// the flow is still the current one (not canceled, no other sign-in
// started), and the flow is then dropped with the password it held.
func (a *App) newFlow() *pam.Flow {
	var flow *pam.Flow
	flow = pam.NewFlow(
		func(step pam.Step) { a.emit("auth:step", step) },
		func(url string) {
			if a.ui != nil {
				a.ui.OpenURL(url)
			}
		},
		func(res *pam.Result) error {
			client, err := pam.NewClient(res)
			if err != nil {
				return err
			}
			t := newTenant(client) // before locking: may use the network
			a.mu.Lock()
			defer a.mu.Unlock()
			if a.flow != flow {
				return i18n.Error("pam.authentication_canceled")
			}
			a.flow = nil
			a.addTenantLocked(t)
			return nil
		},
	)
	return flow
}

// addTenant registers a signed-in tenant; signing in again to the same
// tenant replaces its session.
func (a *App) addTenant(client *pam.Client) {
	t := newTenant(client)
	a.mu.Lock()
	defer a.mu.Unlock()
	a.addTenantLocked(t)
}

func (a *App) addTenantLocked(t *tenant) {
	for i, old := range a.tenants {
		if old.key == t.key {
			a.tenants[i] = t
			return
		}
	}
	a.tenants = append(a.tenants, t)
}

// AuthStart begins the PAM identity authentication (of an additional tenant
// when already signed in).
func (a *App) AuthStart(username, password, tenantSubdomain, identityURL string) (pam.Step, error) {
	username = strings.TrimSpace(username)
	if username == "" {
		return pam.Step{}, i18n.Error("app.username_required")
	}
	_ = a.store.UpdateSettings(func(s *store.Settings) {
		s.LastUsername = username
		s.TenantSubdomain = strings.TrimSpace(tenantSubdomain)
		s.IdentityURL = strings.TrimSpace(identityURL)
	})
	flow := a.newFlow()
	a.mu.Lock()
	old := a.flow
	a.flow = flow
	a.mu.Unlock()
	// Canceled without a.mu: a flow delivering its sign-in needs it.
	if old != nil {
		old.Cancel()
	}
	return flow.Start(username, password, strings.TrimSpace(tenantSubdomain), strings.TrimSpace(identityURL))
}

func (a *App) currentFlow() (*pam.Flow, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.flow == nil {
		return nil, i18n.Error("app.no_authentication_in_progress")
	}
	return a.flow, nil
}

// AuthSelect picks an MFA mechanism.
func (a *App) AuthSelect(mechanismID string) (pam.Step, error) {
	flow, err := a.currentFlow()
	if err != nil {
		return pam.Step{}, err
	}
	return flow.Select(mechanismID)
}

// AuthAnswer answers the current challenge (password, OTP code, PIN).
func (a *App) AuthAnswer(answer string) (pam.Step, error) {
	flow, err := a.currentFlow()
	if err != nil {
		return pam.Step{}, err
	}
	return flow.Answer(answer)
}

// AuthCancel aborts the authentication in progress.
func (a *App) AuthCancel() {
	a.mu.Lock()
	flow := a.flow
	a.flow = nil
	a.mu.Unlock()
	// Canceled without a.mu: a flow delivering its sign-in needs it.
	if flow != nil {
		flow.Cancel()
	}
}

// Logout forgets every PAM session and closes every session.
func (a *App) Logout() {
	a.AuthCancel()
	a.closeAllSessions()
	a.mu.Lock()
	a.tenants = nil
	a.mu.Unlock()
}

// LogoutTenant forgets the session of one tenant (the UI closes its tabs).
// The last one signs out completely.
func (a *App) LogoutTenant(key string) {
	a.mu.Lock()
	rest := slices.DeleteFunc(slices.Clone(a.tenants), func(t *tenant) bool { return t.key == key })
	last := len(rest) == 0
	if !last {
		a.tenants = rest
	}
	a.mu.Unlock()
	if last {
		a.Logout()
	}
}

// ---------------------------------------------------------------- connections

// InventoryProgress (event "inventory:progress") follows the fetch of a
// tenant's portal, page after page (the pages are chained: the total is not
// known before the end).
type InventoryProgress struct {
	Tenant string `json:"tenant"`
	Read   int    `json:"read"` // portal assets read so far
	Done   bool   `json:"done"`
}

// inventoryPublishEvery: during a first fetch, how often the assets read so
// far are published ("connections:updated": the interface shows them while
// the rest comes; the first page at once).
var inventoryPublishEvery = 3 * time.Second

// listAssets reads a tenant's portal (replaced in the tests).
var listAssets = func(c *pam.Client, progress func(read int, snapshot func() []pam.Asset)) ([]pam.Asset, error) {
	return c.ListAssetsProgress(progress)
}

// ListConnections returns the machines of every signed-in tenant's portal
// and the local entries. The portals are read page after page (at most 50
// assets each, chained), with "inventory:progress" events; a first fetch
// publishes its assets as they come. A tenant already being fetched is not
// fetched twice (its current assets are returned).
func (a *App) ListConnections(refresh bool) ([]Connection, error) {
	a.mu.Lock()
	list := append([]*tenant(nil), a.tenants...)
	a.mu.Unlock()

	// The portals are queried in parallel.
	errs := make([]error, len(list))
	var wg sync.WaitGroup
	for i, t := range list {
		a.mu.Lock()
		cached, loading := t.assets, t.loading
		fetch := !loading && (refresh || cached == nil)
		if fetch {
			t.loading = true
		}
		a.mu.Unlock()
		if !fetch {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			first, published := cached == nil, false
			var last time.Time
			assets, err := listAssets(t.client, func(read int, snapshot func() []pam.Asset) {
				a.emit("inventory:progress", InventoryProgress{Tenant: t.key, Read: read})
				if first && time.Since(last) >= inventoryPublishEvery {
					last = time.Now()
					partial := snapshot()
					a.mu.Lock()
					t.assets = partial
					a.mu.Unlock()
					published = true
					a.emit("connections:updated")
				}
			})
			defer func() {
				a.emit("inventory:progress", InventoryProgress{Tenant: t.key, Read: len(assets), Done: true})
				if published {
					// The last word: the interface may have asked for a partial list since.
					a.emit("connections:updated")
				}
			}()
			a.mu.Lock()
			defer a.mu.Unlock()
			t.loading = false
			if err != nil {
				errs[i] = err
				if t.assets == nil {
					// Remember the failure so the UI's follow-up call (without
					// refresh) returns the rest instead of retrying the fetch.
					t.assets = []pam.Asset{}
				}
				return
			}
			t.assets = assets
			t.fetch++
			go a.loadApprovals(t, t.fetch, assets)
		}()
	}
	wg.Wait()

	// A tenant signed out (or signed in again) during its fetch is left out.
	a.mu.Lock()
	for i, t := range list {
		if !slices.Contains(a.tenants, t) {
			list[i] = nil
		}
	}
	a.mu.Unlock()

	var fetchErr error
	var out []Connection
	for i, t := range list {
		if t == nil {
			continue
		}
		if errs[i] != nil && fetchErr == nil {
			if len(list) > 1 {
				fetchErr = i18n.Errorf("app.unable_to_retrieve_pam_tenant", t.key, errs[i])
			} else {
				fetchErr = i18n.Errorf("app.unable_to_retrieve_pam", errs[i])
			}
		}
		a.mu.Lock()
		assets := t.assets
		a.mu.Unlock()
		a.mu.Lock()
		approvals, details := t.approvals, t.details
		a.mu.Unlock()
		for _, as := range assets {
			c := assetConnection(t.key, as)
			c.ApprovalScope = approvals[as.ID]
			if d, ok := details[as.ID]; ok {
				d.apply(&c)
			}
			if !c.psmFromVault && len(c.PSMComponents) > 1 {
				c.PSMComponents = pam.OrderPSMComponents(c.Protocol, a.psmConfigured(c.Protocol), c.PSMComponents)
			}
			out = append(out, a.decorate(c, as.ID))
		}
	}
	for _, e := range a.store.Entries() {
		c := entryToConnection(e)
		out = append(out, a.decorate(c, c.ID))
	}
	if out == nil {
		out = []Connection{}
	}
	return out, fetchErr
}

func entryToConnection(e store.Entry) Connection {
	return Connection{
		ID: e.ID, Source: "local", Tenant: e.Tenant, Service: e.Service, Name: e.Name, Protocol: e.Protocol, Address: e.Address, Port: e.Port,
		TargetUser: e.TargetUser, Domain: e.Domain, NetworkName: e.NetworkName, Folder: e.Folder,
		Description: e.Description, AccessMethod: "local",
	}
}

// decorate adds the favorite flag and the last use; legacyID is the ID
// favorites and recents were saved under before tenants (the asset ID alone).
func (a *App) decorate(c Connection, legacyID string) Connection {
	if a.store.IsFavorite(c.ID) || a.store.IsFavorite(legacyID) {
		c.Favorite = true
	}
	if t, ok := a.store.LastUsed(c.ID); ok {
		c.LastUsed = t.Format(time.RFC3339)
	} else if t, ok := a.store.LastUsed(legacyID); ok {
		c.LastUsed = t.Format(time.RFC3339)
	}
	return a.withNetwork(c)
}

// findConnection returns a connection with its effective network (withNetwork).
func (a *App) findConnection(id string) (Connection, error) {
	c, err := a.findTarget(id)
	if err != nil {
		return c, err
	}
	return a.withNetwork(c), nil
}

// findTarget returns a connection as the portal or the local entry gives it.
func (a *App) findTarget(id string) (Connection, error) {
	if e, ok := a.store.Entry(id); ok {
		return entryToConnection(e), nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, t := range a.tenants {
		for _, as := range t.assets {
			if pamConnectionID(t.key, as.ID) == id {
				c := assetConnection(t.key, as)
				c.ApprovalScope = t.approvals[as.ID]
				if d, ok := t.details[as.ID]; ok {
					d.apply(&c)
				}
				return c, nil
			}
		}
	}
	return Connection{}, i18n.Error("app.connection_not_found")
}

// SaveEntry creates or updates a local entry.
func (a *App) SaveEntry(e store.Entry) (store.Entry, error) {
	e.Name = strings.TrimSpace(e.Name)
	e.Address = strings.TrimSpace(e.Address)
	if e.Address == "" {
		return e, i18n.Error("app.address_required")
	}
	if e.Protocol != protoRDP && e.Protocol != protoSSH && !isDBProtocol(e.Protocol) {
		return e, i18n.Error("app.invalid_protocol")
	}
	if e.Name == "" {
		e.Name = e.Address
	}
	if e.ID == "" {
		e.ID = newID("local-")
	}
	return e, a.store.SaveEntry(e)
}

// DeleteEntry removes a local entry.
func (a *App) DeleteEntry(id string) error { return a.store.DeleteEntry(id) }

// ToggleFavorite flips the favorite flag of a connection.
func (a *App) ToggleFavorite(id string) (bool, error) {
	// A favorite saved before tenants (asset ID alone): removing it.
	if c, err := a.findConnection(id); err == nil && c.Source == "pam" {
		if legacy := strings.TrimPrefix(id, "pam:"+c.Tenant+":"); a.store.IsFavorite(legacy) {
			if _, err := a.store.ToggleFavorite(legacy); err != nil {
				return true, err
			}
			if !a.store.IsFavorite(id) {
				return false, nil
			}
		}
	}
	return a.store.ToggleFavorite(id)
}

// ---------------------------------------------------------------- connecting

func targetWithPort(address string, port, defaultPort int) string {
	if port > 0 && port != defaultPort {
		return address + ":" + strconv.Itoa(port)
	}
	return address
}

// Connect opens the connection: an RDP session in the application (or a
// FreeRDP window), an external terminal, or tells the UI to open an embedded
// SSH tab (then SSHStart is called). width/height is the size available for
// an embedded RDP tab in physical pixels, scale the display scaling in percent.
//
// The stages of the RDP and external SSH paths are reported ("connect:stage",
// for the connection: the tab of an embedded RDP session does not exist yet).
func (a *App) Connect(id string, width, height, scale int) (res ConnectResult, err error) {
	return a.ConnectTo(id, "", width, height, scale)
}

// ConnectTo is Connect with the machine a domain account logs on to
// (ConnectionDetails.ChooseMachine): the RDP session's target instead of the
// account's address (its domain). "" = the address.
func (a *App) ConnectTo(id, machine string, width, height, scale int) (res ConnectResult, err error) {
	c, client, claims, err := a.resolveTarget(id)
	if err != nil {
		return ConnectResult{}, err
	}
	if machine != "" {
		if c.Protocol != protoRDP {
			return ConnectResult{}, i18n.Error("app.machine_rdp_only")
		}
		if machine, err = a.checkMachine(c, machine); err != nil {
			return ConnectResult{}, err
		}
		c.Address, c.Port = machine, 0
		c.Name = machine + " (" + c.Name + ")"
	}
	// A recent connection is one that opened (as the interface shows it).
	defer func() {
		if err == nil {
			_ = a.store.Touch(id)
		}
	}()
	s := a.store.Settings()

	switch c.Protocol {
	case protoRDP:
		st := a.stages("", c.ID)
		defer func() { st.fail(err) }()
		width, height, scale = rdpEmbedding(s, width, height, scale)
		sessionID, err := a.connectRDP(client, claims, s, c, width, height, scale, st)
		if err != nil {
			return ConnectResult{}, err
		}
		return a.rdpResult(c, sessionID, width > 0)
	case protoSSH:
		if s.SSHMode == "external" {
			st := a.stages("", c.ID)
			defer func() { st.fail(err) }()
			st.stage(stageCredentials)
			key, err := pamSecrets(client).MFACachingSSHKey()
			if err != nil {
				return ConnectResult{}, i18n.Errorf("common.mfa_caching_ssh_key", err)
			}
			// The terminal connects to the gateway on its own.
			st.stage(stageGateway)
			gateway, user := sshEndpoint(claims, c)
			port, err := sshGatewayPort(gateway)
			if err != nil {
				return ConnectResult{}, err
			}
			if err := a.ssh.LaunchExternal(s.SSHPath, s.SSHTerminal, c.Name, key, user, gateway, port); err != nil {
				return ConnectResult{}, err
			}
			st.stage(stageDone)
			return ConnectResult{Action: "ssh-external", Name: c.Name}, nil
		}
		return ConnectResult{Action: "ssh-embedded", SessionID: newID("ssh-"), Name: c.Name}, nil
	case protoPostgres, protoMySQL, protoOracle:
		// The database tab connects itself (DBOpen).
		return ConnectResult{Action: "db", SessionID: newID("db-"), Name: c.Name}, nil
	}
	return ConnectResult{}, i18n.Errorf("common.unsupported_protocol", c.Protocol)
}

// rdpEmbedding returns the size of an embedded RDP tab (0×0: the external
// client) and the scale of the session.
func rdpEmbedding(s store.Settings, width, height, scale int) (int, int, int) {
	if !rdpembed.EngineAvailable() || s.RDPClient == "external" || width <= 0 || height <= 0 {
		width, height = 0, 0
	}
	if s.Resolution() == "logical" || scale < 100 {
		scale = 100
	}
	return width, height, scale
}

// rdpResult tells the UI where an RDP session opened: in a tab (embedded),
// or in an external client.
func (a *App) rdpResult(c Connection, sessionID string, embedded bool) (ConnectResult, error) {
	if !embedded {
		return ConnectResult{Action: "rdp", SessionID: sessionID, Name: c.Name}, nil
	}
	url, err := a.rdp.URL(sessionID)
	if err != nil {
		return ConnectResult{}, err
	}
	return ConnectResult{Action: "rdp-embedded", SessionID: sessionID, URL: url, Name: c.Name}, nil
}

// rdpGatewayHost is the PAM RDP gateway host of a tenant (settings template).
func (a *App) rdpGatewayHost(claims *pam.Claims, s store.Settings) string {
	return launch.Expand(s.RDPGatewayHost, map[string]string{
		"subdomain": claims.Subdomain, "platformDomain": claims.PlatformDomain,
	})
}

// rdpProxy is the proxy FreeRDP goes through to reach the gateway: the local
// relay when the network proxy applies to it ("" = direct).
func rdpProxy(gateway string) string {
	host := gateway
	if h, _, err := net.SplitHostPort(gateway); err == nil {
		host = h
	}
	if netproxy.RouteFor(host, 443).Direct() {
		return ""
	}
	r, err := netproxy.LocalRelay()
	if err != nil {
		return ""
	}
	return r.URL()
}

// rdpGatewayAndUser returns the PAM RDP gateway and the connection string (username).
// Values the gateway would split (blanks, a leading "/") are refused.
func (a *App) rdpGatewayAndUser(claims *pam.Claims, s store.Settings, c Connection) (string, string, error) {
	gateway := a.rdpGatewayHost(claims, s)
	accountID := vaultedAccountID(c)
	p := launch.RDPConnectionParams{
		Identity:   claims.UniqueName,
		Subdomain:  claims.Subdomain,
		Address:    c.Address,
		TargetUser: c.TargetUser,
		Domain:     c.Domain,
		Network:    c.NetworkName,
		Port:       c.Port,
		AccountID:  accountID,
		Elevate:    s.RDPElevated,
		MFACaching: true,
	}
	if err := p.Validate(); err != nil {
		return "", "", err
	}
	return gateway, launch.RDPConnectionString(p), nil
}

// connectRDP opens an RDP session through the PAM gateway, with the MFA
// caching password or the .rdp file generated by the platform (setting).
// embedWidth/embedHeight come from rdpEmbedding.
func (a *App) connectRDP(client *pam.Client, claims *pam.Claims, s store.Settings, c Connection, embedWidth, embedHeight, scale int, st *stageReporter) (_ string, err error) {
	sessionID := newID("rdp-")
	st.stage(stageCredentials)
	target := launch.RDPTarget{Title: c.Name + " (PAM)", EmbedWidth: embedWidth, EmbedHeight: embedHeight, EmbedScale: scale,
		Proxy: rdpProxy(a.rdpGatewayHost(claims, s))}
	if s.RDPDropFolder {
		// Redirected as \\tsclient\Transferts (only existing folders are shared).
		_ = os.MkdirAll(s.DropDir(), 0o755)
	}

	if target.Proxy != "" && embedWidth > 0 && embedHeight > 0 {
		a.rdpVia.Store(sessionID, rdpProxied{host: a.rdpGatewayHost(claims, s), at: time.Now()})
		defer func() {
			if err != nil {
				a.rdpVia.Delete(sessionID) // no session: no state event will
			}
		}()
	}
	if s.RDPMode == "rdpfile" {
		path, err := rdpFiles(client).RDPFile(pam.RDPFileRequest{
			Address: targetWithPort(c.Address, c.Port, 3389), Domain: c.Domain, TargetUser: c.TargetUser,
			VaultedAccountID: vaultedAccountID(c), Elevated: s.RDPElevated,
		})
		if err != nil {
			return "", i18n.Errorf("app.unable_to_generate_pam", err)
		}
		dir := filepath.Dir(path)
		osutil.RemoveLater(dir, 10*time.Minute)
		target.RDPFile = path
		return a.startRDP(sessionID, c, s, target, func() { os.RemoveAll(dir) }, st)
	}

	gateway, user, err := a.rdpGatewayAndUser(claims, s, c)
	if err != nil {
		return "", err
	}
	password, err := pamSecrets(client).MFACachingPassword()
	if err != nil {
		return "", i18n.Errorf("app.mfa_caching_password_unavailable", err)
	}
	target.Gateway, target.Username = gateway, user
	target.Password = password
	return a.startRDP(sessionID, c, s, target, nil, st)
}

// startRDP starts an RDP session: in the application (embedded engine) when
// target has an embedded size, otherwise in the external FreeRDP client, or,
// for an .rdp file without FreeRDP, in the system's RDP client (no session
// ID then). cleanup (may be nil) removes the files of the session once they
// are read: startRDP always runs it, or hands it over to whoever reads them.
// st reports the stages: gateway when the client starts; the embedded engine
// then reports its own progress (rdpStage), an external client is done once
// started.
func (a *App) startRDP(sessionID string, c Connection, s store.Settings, target launch.RDPTarget, cleanup func(), st *stageReporter) (string, error) {
	owned := cleanup != nil
	defer func() {
		if owned {
			cleanup()
		}
	}()
	embedded := target.EmbedWidth > 0 && target.EmbedHeight > 0
	if embedded {
		// The stages now belong to the session (its tab), the engine's included.
		st.setTab(sessionID)
		a.rdpConns.Store(sessionID, c.ID)
	}
	st.stage(stageGateway)
	var freerdp string
	if !embedded {
		p, err := findFreeRDP(s.FreeRDPPath)
		if err != nil && target.RDPFile != "" {
			// No FreeRDP: hand the file to the system client (mstsc,
			// Windows App...); it is removed later (osutil.RemoveLater).
			owned = false
			if err := openWithSystem(target.RDPFile); err != nil {
				return "", err
			}
			st.stage(stageDone)
			return "", nil
		}
		if err != nil {
			return "", err
		}
		freerdp = p
	}
	args, err := launch.BuildFreeRDPArgs(s, target)
	if err == nil && embedded {
		// The .rdp file (if any) is read while parsing the arguments.
		_, err = a.rdp.Start(sessionID, args, target.EmbedScale > 100)
	}
	if err != nil {
		a.rdpConns.Delete(sessionID)
		a.rdpVia.Delete(sessionID)
		return "", err
	}
	if embedded {
		return sessionID, nil
	}
	owned = false // removed by the tracker when the client exits
	if err := a.procs.Start(sessionID, c.ID, c.Name, protoRDP, c.Address, freerdp, args, cleanup); err != nil {
		return "", err
	}
	st.stage(stageDone)
	return sessionID, nil
}

// vaultedAccountID is the vaulted account ID of a connection ("" when it is
// not a vaulted account of the portal).
func vaultedAccountID(c Connection) string {
	if c.AccessMethod == "vaulted" && vaultedAccountIDPattern.MatchString(c.AssetID) {
		return c.AssetID
	}
	return ""
}

// GetConnectionInfo returns the PAM connection strings of a connection, to
// use them with another client.
func (a *App) GetConnectionInfo(id string) (ConnectionInfo, error) {
	c, _, claims, err := a.resolveTarget(id)
	if err != nil {
		return ConnectionInfo{}, err
	}
	s := a.store.Settings()
	switch c.Protocol {
	case protoRDP:
		return a.rdpInfo(claims, s, c)
	case protoSSH:
		return sshInfo(claims, c), nil
	case protoPostgres:
		return postgresInfo(claims, s, c), nil
	case protoMySQL:
		return mysqlInfo(claims, s, c), nil
	case protoOracle:
		return a.oracleInfo(claims, c), nil
	}
	return ConnectionInfo{}, i18n.Errorf("common.unsupported_protocol", c.Protocol)
}

// rdpInfo is the FreeRDP command line of an RDP target (the MFA caching
// token left to fill in).
func (a *App) rdpInfo(claims *pam.Claims, s store.Settings, c Connection) (ConnectionInfo, error) {
	gateway, user, err := a.rdpGatewayAndUser(claims, s, c)
	if err != nil {
		return ConnectionInfo{}, err
	}
	cmd := fmt.Sprintf("sdl-freerdp3 /v:%s /u:%s /p:%s %s",
		gateway, osutil.ShellQuote(user), i18n.T("app.mfa_caching_token"), launch.GatewayOption(gateway))
	return ConnectionInfo{Protocol: protoRDP, Host: gateway, Gateway: gateway, Username: user, Command: cmd}, nil
}

// sshInfo is the ssh command line of an SSH target (MFA caching key).
func sshInfo(claims *pam.Claims, c Connection) ConnectionInfo {
	gateway, user := sshEndpoint(claims, c)
	// The port the sessions use lately (443 when 22 did not answer).
	port := sshterm.KnownGatewayPort(gateway, sshGatewayPorts...)
	cmd := fmt.Sprintf("ssh %s@%s", osutil.ShellQuote(user), gateway)
	if port != launch.SSHGatewayPort {
		cmd = fmt.Sprintf("ssh -p %d %s@%s", port, osutil.ShellQuote(user), gateway)
	}
	return ConnectionInfo{Protocol: protoSSH, Host: gateway, Port: port, Username: user, Command: cmd}
}

// postgresInfo is the psql command line of a PostgreSQL target, with the TLS
// setting of the database tabs (as DBPsqlStart).
func postgresInfo(claims *pam.Claims, s store.Settings, c Connection) ConnectionInfo {
	host, user := launch.DBProxy(claims.Subdomain, claims.PlatformDomain), dbUser(claims, c)
	db := s.DBDefaultDatabase
	if db == "" {
		db = "postgres"
	}
	sslmode, env := psqlTLS(s.DBSSLMode)
	cmd := "psql " + osutil.ShellQuote(fmt.Sprintf("host=%s port=%d user=%s dbname=%s sslmode=%s", host, launch.DBProxyPort, user, db, sslmode))
	if len(env) > 0 {
		cmd = strings.Join(env, " ") + " " + cmd
	}
	return ConnectionInfo{Protocol: protoPostgres, Host: host, Port: launch.DBProxyPort, Username: user, Command: cmd}
}

// mysqlInfo is the mysql command line of a MySQL target (the token typed at
// the password prompt), with the TLS setting of the database tabs.
func mysqlInfo(claims *pam.Claims, s store.Settings, c Connection) ConnectionInfo {
	host, user := launch.MySQLProxy(claims.Subdomain, claims.PlatformDomain), dbUser(claims, c)
	args := launch.MySQLCommand("mysql", host, user, launch.MySQLOptions{SSLMode: s.DBSSLMode})
	quoted := make([]string, len(args))
	for i, arg := range args {
		quoted[i] = osutil.ShellQuote(arg)
	}
	return ConnectionInfo{
		Protocol: protoMySQL, Host: host, Port: launch.MySQLProxyPort, Username: user,
		Command: strings.Join(quoted, " ") + " -p",
	}
}

// oracleInfo is the sqlplus command line of an Oracle target: the MFA
// caching wallet authenticates the user ("/"); the target is in the service
// name.
func (a *App) oracleInfo(claims *pam.Claims, c Connection) ConnectionInfo {
	host := launch.OracleProxy(claims.Subdomain, claims.PlatformDomain)
	service := a.dbService(c)
	if service == "" {
		service = "<service>"
	}
	descriptor := launch.OracleDescriptor(host, launch.OracleProxyPort, launch.OracleService(launch.OracleTarget(c.TargetUser, c.Address), service), "")
	return ConnectionInfo{
		Protocol: protoOracle, Host: host, Port: launch.OracleProxyPort, Username: "/",
		Command: "sqlplus " + osutil.ShellQuote("/@"+descriptor),
	}
}

// MFA caching secrets of a connection, shown in its "PAM connection string"
// dialog to use with another client. Fetched only on an explicit request,
// never logged nor kept.

// mfaTarget resolves a connection of one of the given protocols and its
// tenant's client.
func (a *App) mfaTarget(connectionID string, protocols ...string) (*pam.Client, error) {
	c, err := a.findConnection(connectionID)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(protocols, c.Protocol) {
		return nil, i18n.Errorf("common.unsupported_protocol", c.Protocol)
	}
	client, err := a.clientFor(c)
	if err != nil {
		return nil, err
	}
	return client, nil
}

// ConnectionMFAPassword returns a fresh MFA caching password (DPA-RDP) for
// an RDP connection, through its tenant.
func (a *App) ConnectionMFAPassword(connectionID string) (string, error) {
	client, err := a.mfaTarget(connectionID, protoRDP)
	if err != nil {
		return "", err
	}
	return pamSecrets(client).MFACachingPassword()
}

// ConnectionMFADBToken returns a fresh database MFA caching token (DPA-DB)
// for a PostgreSQL or MySQL connection, through its tenant (Oracle uses the
// wallet, handled by the application).
func (a *App) ConnectionMFADBToken(connectionID string) (string, error) {
	client, err := a.mfaTarget(connectionID, protoPostgres, protoMySQL)
	if err != nil {
		return "", err
	}
	token, err := dbCredentials(client).MFACachingDBPassword()
	if err != nil {
		return "", i18n.Errorf("db.database_mfa_caching_token", err)
	}
	return token, nil
}

// SaveConnectionMFASSHKey writes the MFA caching SSH key of an SSH
// connection's tenant where the user chooses (0600); "" when canceled.
func (a *App) SaveConnectionMFASSHKey(connectionID string) (string, error) {
	client, err := a.mfaTarget(connectionID, protoSSH)
	if err != nil {
		return "", err
	}
	if a.ui == nil {
		return "", errNoUI
	}
	path, err := a.ui.SaveFile(saveOptions{Title: i18n.T("app.save_mfa_caching_ssh"), Filename: "pam_mfa_caching_key"})
	if err != nil || path == "" {
		return "", err
	}
	key, err := pamSecrets(client).MFACachingSSHKey()
	if err != nil {
		return "", i18n.Errorf("common.mfa_caching_ssh_key", err)
	}
	return path, writePrivateFile(path, []byte(key))
}

// writePrivateFile writes a secret to path, readable by the user only: an
// existing file keeps its mode with os.WriteFile (a 0644 one would expose
// the secret), so its mode is set before the secret goes in.
func writePrivateFile(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if err := f.Chmod(0o600); err != nil {
		f.Close()
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// ---------------------------------------------------------------- embedded SSH

// SSHStart opens an embedded SSH session for the given tab.
// Stages: credentials (the MFA caching key), gateway (dial), session (the
// gateway authenticated the key: native engine only), done (the shell runs;
// with OpenSSH, at its first output).
func (a *App) SSHStart(tabID, connectionID string, cols, rows int) (err error) {
	st := a.stages(tabID, connectionID)
	defer func() { st.fail(err) }()
	op := a.beginOpen(tabID)
	defer a.endOpen(op)
	c, client, claims, err := a.resolveTarget(connectionID)
	if err != nil {
		return err
	}
	st.stage(stageCredentials)
	key, err := pamSecrets(client).MFACachingSSHKey()
	if err != nil {
		return i18n.Errorf("common.mfa_caching_ssh_key", err)
	}
	s := a.store.Settings()
	gateway, user := sshEndpoint(claims, c)
	st.stage(stageGateway)
	port, err := sshGatewayPort(gateway)
	if err != nil {
		return err
	}
	if a.openClosed(op) {
		return errTabClosed()
	}
	// Known before the session can end (OpenSSH reports its failures as the
	// end of the session, possibly before Open returns): see sshEvents.Closed.
	a.sshGateways.Store(tabID, gateway)
	err = a.ssh.Open(tabID, sshterm.Params{
		Engine:     s.SSHEngine,
		SSHPath:    s.SSHPath,
		Host:       gateway,
		Port:       port,
		User:       user,
		PrivateKey: []byte(key),
		Cols:       cols,
		Rows:       rows,
		OnStage:    st.sshStage,
	})
	if err != nil {
		a.sshGateways.CompareAndDelete(tabID, gateway)
		forgetSSHGatewayPort(gateway) // the next attempt tries the ports again
		return err
	}
	if a.openClosed(op) {
		// Closed while the session opened (its close found nothing yet).
		a.sshGateways.CompareAndDelete(tabID, gateway)
		a.ssh.Close(tabID)
		return errTabClosed()
	}
	a.emit("sessions:changed")
	return nil
}

// sshGatewayPort is the port of the PAM SSH gateway: 22, or 443 when 22
// does not answer (blocked by the network or the proxy), remembered a while.
// Replaced in the tests.
var sshGatewayPort = func(gateway string) (int, error) {
	return sshterm.GatewayPort(gateway, sshGatewayPorts...)
}

// forgetSSHGatewayPort makes the next session probe the gateway's ports
// again (replaced in the tests).
var forgetSSHGatewayPort = func(gateway string) {
	sshterm.ForgetGatewayPort(gateway, sshGatewayPorts...)
}

// SSHWrite forwards keyboard input.
func (a *App) SSHWrite(tabID, data string) error { return a.ssh.Write(tabID, []byte(data)) }

// SSHResize propagates the terminal size.
func (a *App) SSHResize(tabID string, cols, rows int) error { return a.ssh.Resize(tabID, cols, rows) }

// SSHClose closes an embedded session (and its detached window).
func (a *App) SSHClose(tabID string) {
	a.markClosed(tabID)
	a.sshGateways.Delete(tabID) // closed by the user: not a failure of the gateway
	a.attach(tabID)
	a.ssh.Close(tabID)
}

// ---------------------------------------------------------------- external sessions

// ListSessions returns the running external RDP clients.
func (a *App) ListSessions() []launch.Session { return a.procs.List() }

// KillSession terminates an external RDP client.
func (a *App) KillSession(id string) error { return a.procs.Kill(id) }

// ---------------------------------------------------------------- embedded RDP

// RDPViewerURL returns the stream URL of an embedded RDP session.
func (a *App) RDPViewerURL(sessionID string) (string, error) { return a.rdp.URL(sessionID) }

// RDPClose disconnects an embedded RDP session (and its detached window).
func (a *App) RDPClose(sessionID string) {
	a.RDPAttach(sessionID)
	a.rdp.Stop(sessionID)
}

// RDPDetach shows an embedded session in its own window (the one already
// open, if any). The session keeps running: the window is a second viewer of
// the same stream.
func (a *App) RDPDetach(sessionID, title string, width, height int) error {
	url, err := a.rdp.URL(sessionID)
	if err != nil {
		return err
	}
	return a.detach(ViewerInfo{Kind: detachRDP, SessionID: sessionID, URL: url, Title: title, Width: width, Height: height}, "rdp:attached")
}

// ViewerInfo returns the session shown by a detached window (its URL carries
// the session ID: /?viewer=<id>, /?detached=<kind>&session=<id>).
func (a *App) ViewerInfo(sessionID string) (ViewerInfo, error) {
	a.viewersMu.Lock()
	defer a.viewersMu.Unlock()
	v, ok := a.viewers[sessionID]
	if !ok {
		return ViewerInfo{}, i18n.Errorf("rdp.rdp_session_not_found", sessionID)
	}
	return v.info, nil
}

// RDPAttach closes the detached window of a session; the tab shows it again.
func (a *App) RDPAttach(sessionID string) { a.attach(sessionID) }

func (a *App) closeAllRDP() {
	a.viewersMu.Lock()
	ids := make([]string, 0, len(a.viewers))
	for id := range a.viewers {
		ids = append(ids, id)
	}
	a.viewersMu.Unlock()
	for _, id := range ids {
		a.RDPAttach(id)
	}
	a.rdp.StopAll()
}

// SetTray updates the system tray menu: the open tabs and the favorites.
func (a *App) SetTray(state TrayState) {
	if a.ui != nil {
		a.ui.SetTray(state)
	}
}
