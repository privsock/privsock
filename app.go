package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"privsock/internal/i18n"
	"privsock/internal/launch"
	"privsock/internal/pam"
	"privsock/internal/pg"
	"privsock/internal/rdpembed"
	"privsock/internal/sshterm"
	"privsock/internal/store"
)

var vaultedAccountIDPattern = regexp.MustCompile(`^[0-9]+_[0-9]+$`)

// App is the API exposed to the frontend.
type App struct {
	ctx     context.Context
	store   *store.Store
	dataDir string
	procs   *launch.Processes
	ssh     *sshterm.Manager
	rdp     *rdpembed.Manager
	fx      fileTabs // SFTP tabs and their transfers
	pg      *pg.Manager

	benchURL string

	// onEmit, when set, also receives the events sent to the UI (tests).
	onEmit func(name string, data ...interface{})

	viewersMu sync.Mutex
	viewers   map[string]*exec.Cmd // detached RDP windows by session

	mu     sync.Mutex
	client *pam.Client
	flow   *pam.Flow
	assets []pam.Asset
}

// Connection is the merged view of a PAM asset or a local entry.
type Connection struct {
	ID           string `json:"id"`
	Source       string `json:"source"` // "pam" or "local"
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
}

// AppState summarises the session for the UI.
type AppState struct {
	LoggedIn       bool   `json:"loggedIn"`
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
	Action    string `json:"action"` // "rdp", "rdp-embedded", "ssh-external", "ssh-embedded"
	URL       string `json:"url"`    // rdp-embedded: viewer stream
	SessionID string `json:"sessionId"`
	Name      string `json:"name"`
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
	a.rdp = rdpembed.NewManager(func(e rdpembed.StateEvent) { a.emit("rdp:state", e) })
	a.applyDiagnostics(st.Settings())
	a.viewers = map[string]*exec.Cmd{}
	a.pg = pg.NewManager()
	a.fx.tabs = map[string]*sftpTab{}
	a.fx.jobs = map[string]*transferJob{}
	return a
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	a.rdp.SetClipboard(wailsClipboard{ctx})
	go a.watchToken(ctx)
	if bench := os.Getenv("PRIVSOCK_RDP_BENCH"); bench != "" {
		// PRIVSOCK_RDP_BENCH=1, or the desktop size: PRIVSOCK_RDP_BENCH=2880x1720 (HiDPI tab).
		w, h := 1344, 800
		fmt.Sscanf(bench, "%dx%d", &w, &h)
		// ",tiles": updates as 64×64 bitmaps (legacy path, no graphics pipeline).
		tiles := strings.HasSuffix(bench, ",tiles")
		if _, err := a.rdp.StartSynthetic("bench", w, h, tiles, func(r string) { fmt.Println("BENCH serveur:", r) }); err == nil {
			a.benchURL, _ = a.rdp.URL("bench")
		}
	}
}

// tokenWatchInterval is how often the platform token's expiry is checked.
const tokenWatchInterval = 15 * time.Second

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

// checkToken emits "auth:token" (expiry in RFC 3339, "" when signed out) if
// it differs from last, and returns the current value.
func (a *App) checkToken(last string) string {
	a.mu.Lock()
	client := a.client
	a.mu.Unlock()
	cur := ""
	if client != nil {
		if exp := client.ExpiresAt(); !exp.IsZero() {
			cur = exp.Format(time.RFC3339)
		}
	}
	if cur != last {
		a.emit("auth:token", cur)
	}
	return cur
}

// wailsClipboard is the system clipboard, shared with the embedded RDP sessions.
type wailsClipboard struct{ ctx context.Context }

func (c wailsClipboard) Text() (string, error)     { return wruntime.ClipboardGetText(c.ctx) }
func (c wailsClipboard) SetText(text string) error { return wruntime.ClipboardSetText(c.ctx, text) }

// BenchReport prints display statistics sent by the viewer (benchmark mode).
func (a *App) BenchReport(report string) { fmt.Println("BENCH affichage:", report) }

func (a *App) shutdown(context.Context) {
	a.mu.Lock()
	if a.flow != nil {
		a.flow.Cancel()
	}
	a.mu.Unlock()
	a.ssh.CloseAll()
	a.closeAllRDP()
	a.closeAllSFTP()
	a.pg.CloseAll()
	launch.CleanupTempFiles()
}

func (a *App) emit(name string, data ...interface{}) {
	if a.onEmit != nil {
		a.onEmit(name, data...)
	}
	if a.ctx != nil {
		wruntime.EventsEmit(a.ctx, name, data...)
	}
}

type sshEvents struct{ a *App }

func (e sshEvents) Data(id string, data []byte) {
	e.a.emit("ssh:data", id, base64.StdEncoding.EncodeToString(data))
}

func (e sshEvents) Closed(id, reason string) {
	e.a.emit("ssh:closed", id, reason)
	e.a.emit("sessions:changed")
}

func newID(prefix string) string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return prefix + hex.EncodeToString(b)
}

func (a *App) currentClient() (*pam.Client, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.client == nil {
		return nil, i18n.Error("app.you_not_signed_in")
	}
	return a.client, nil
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
	a.mu.Lock()
	client := a.client
	a.mu.Unlock()
	if client != nil {
		st.LoggedIn = true
		st.Username = client.Username()
		if c, err := client.Claims(); err == nil {
			st.Subdomain = c.Subdomain
			st.PlatformDomain = c.PlatformDomain
		}
		if exp := client.ExpiresAt(); !exp.IsZero() {
			st.ExpiresAt = exp.Format(time.RFC3339)
		}
	}
	return st
}

// GetSettings returns the settings.
func (a *App) GetSettings() store.Settings { return a.store.Settings() }

// GetDefaultSettings returns the factory settings.
func (a *App) GetDefaultSettings() store.Settings { return store.DefaultSettings() }

// SaveSettings persists the settings.
func (a *App) SaveSettings(s store.Settings) error {
	if err := a.store.SaveSettings(s); err != nil {
		return err
	}
	i18n.Set(i18n.Resolve(s.Language))
	a.applyDiagnostics(s)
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
	return wruntime.OpenFileDialog(a.ctx, wruntime.OpenDialogOptions{Title: title})
}

// SaveTextFile asks where to save a text file (exports) and writes it.
// Returns the path, "" when canceled.
func (a *App) SaveTextFile(defaultName, content string) (string, error) {
	home, _ := os.UserHomeDir()
	path, err := wruntime.SaveFileDialog(a.ctx, wruntime.SaveDialogOptions{
		Title:            i18n.T("app.export"),
		DefaultDirectory: filepath.Join(home, "Downloads"),
		DefaultFilename:  defaultName,
	})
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
	return wruntime.OpenDirectoryDialog(a.ctx, wruntime.OpenDialogOptions{Title: title, CanCreateDirectories: true})
}

// ---------------------------------------------------------------- authentication

func (a *App) newFlow() *pam.Flow {
	return pam.NewFlow(
		func(step pam.Step) { a.emit("auth:step", step) },
		func(url string) { wruntime.BrowserOpenURL(a.ctx, url) },
		func(res *pam.Result) error {
			client, err := pam.NewClient(res)
			if err != nil {
				return err
			}
			a.mu.Lock()
			a.client = client
			a.assets = nil
			a.mu.Unlock()
			return nil
		},
	)
}

// AuthStart begins the PAM identity authentication.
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
	if a.flow != nil {
		a.flow.Cancel()
	}
	a.flow = flow
	a.mu.Unlock()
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
	defer a.mu.Unlock()
	if a.flow != nil {
		a.flow.Cancel()
		a.flow = nil
	}
}

// Logout forgets the PAM session and closes the embedded SSH sessions.
func (a *App) Logout() {
	a.AuthCancel()
	a.ssh.CloseAll()
	a.closeAllRDP()
	a.closeAllSFTP()
	a.pg.CloseAll()
	a.mu.Lock()
	a.client = nil
	a.assets = nil
	a.mu.Unlock()
}

// ---------------------------------------------------------------- connections

// ListConnections returns the PAM assets and the local entries.
func (a *App) ListConnections(refresh bool) ([]Connection, error) {
	var fetchErr error
	a.mu.Lock()
	client, cached := a.client, a.assets
	a.mu.Unlock()
	if client != nil && (refresh || cached == nil) {
		list, err := client.ListAssets()
		if err != nil {
			fetchErr = i18n.Errorf("app.unable_to_retrieve_pam", err)
			if cached == nil {
				// Remember the failure so the UI's follow-up call (without refresh)
				// returns the local entries instead of retrying the fetch.
				a.mu.Lock()
				a.assets = []pam.Asset{}
				a.mu.Unlock()
			}
		} else {
			cached = list
			a.mu.Lock()
			a.assets = list
			a.mu.Unlock()
		}
	}

	var out []Connection
	for _, as := range cached {
		out = append(out, a.decorate(Connection{
			ID: as.ID, Source: "pam", Name: as.Name, Protocol: as.Protocol, Address: as.Address,
			TargetUser: as.TargetUser, Domain: as.Domain, NetworkName: as.NetworkName,
			AccessMethod: as.AccessMethod, PlatformID: as.PlatformID, PlatformType: as.PlatformType,
			OsType: as.OsType, Favorite: as.Favorite,
		}))
	}
	for _, e := range a.store.Entries() {
		out = append(out, a.decorate(entryToConnection(e)))
	}
	if out == nil {
		out = []Connection{}
	}
	return out, fetchErr
}

func entryToConnection(e store.Entry) Connection {
	return Connection{
		ID: e.ID, Source: "local", Name: e.Name, Protocol: e.Protocol, Address: e.Address, Port: e.Port,
		TargetUser: e.TargetUser, Domain: e.Domain, NetworkName: e.NetworkName, Folder: e.Folder,
		Description: e.Description, AccessMethod: "local",
	}
}

func (a *App) decorate(c Connection) Connection {
	if a.store.IsFavorite(c.ID) {
		c.Favorite = true
	}
	if t, ok := a.store.LastUsed(c.ID); ok {
		c.LastUsed = t.Format(time.RFC3339)
	}
	return c
}

func (a *App) findConnection(id string) (Connection, error) {
	if e, ok := a.store.Entry(id); ok {
		return entryToConnection(e), nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, as := range a.assets {
		if as.ID == id {
			return Connection{
				ID: as.ID, Source: "pam", Name: as.Name, Protocol: as.Protocol, Address: as.Address,
				TargetUser: as.TargetUser, Domain: as.Domain, NetworkName: as.NetworkName,
				AccessMethod: as.AccessMethod, PlatformID: as.PlatformID,
			}, nil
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
	if e.Protocol != "rdp" && e.Protocol != "ssh" && e.Protocol != "postgres" {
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
func (a *App) ToggleFavorite(id string) (bool, error) { return a.store.ToggleFavorite(id) }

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
func (a *App) Connect(id string, width, height, scale int) (ConnectResult, error) {
	c, err := a.findConnection(id)
	if err != nil {
		return ConnectResult{}, err
	}
	client, err := a.currentClient()
	if err != nil {
		return ConnectResult{}, err
	}
	_ = a.store.Touch(id)
	s := a.store.Settings()

	switch c.Protocol {
	case "rdp":
		embedded := rdpembed.Available() && s.RDPClient != "external" && width > 0 && height > 0
		if !embedded {
			width, height = 0, 0
		}
		sessionID, err := a.connectRDP(client, s, c, width, height, scale)
		if err != nil {
			return ConnectResult{}, err
		}
		if embedded {
			url, err := a.rdp.URL(sessionID)
			if err != nil {
				return ConnectResult{}, err
			}
			return ConnectResult{Action: "rdp-embedded", SessionID: sessionID, URL: url, Name: c.Name}, nil
		}
		return ConnectResult{Action: "rdp", SessionID: sessionID, Name: c.Name}, nil
	case "ssh":
		if s.SSHMode == "external" {
			claims, err := client.Claims()
			if err != nil {
				return ConnectResult{}, err
			}
			key, err := client.MFACachingSSHKey()
			if err != nil {
				return ConnectResult{}, i18n.Errorf("common.mfa_caching_ssh_key", err)
			}
			user := launch.SSHConnectionUser(claims.UniqueName, claims.Subdomain, c.TargetUser, c.Address, c.Port, c.NetworkName)
			if err := launch.LaunchExternalSSH(s.SSHPath, s.SSHTerminal, c.Name, key, user, launch.SSHGateway(claims.Subdomain, claims.PlatformDomain)); err != nil {
				return ConnectResult{}, err
			}
			return ConnectResult{Action: "ssh-external", Name: c.Name}, nil
		}
		return ConnectResult{Action: "ssh-embedded", SessionID: newID("ssh-"), Name: c.Name}, nil
	case "postgres":
		// The database tab connects itself (DBOpen).
		return ConnectResult{Action: "db", SessionID: newID("db-"), Name: c.Name}, nil
	}
	return ConnectResult{}, i18n.Errorf("common.unsupported_protocol", c.Protocol)
}

// rdpGatewayAndUser returns the PAM RDP gateway and the connection string (username).
func (a *App) rdpGatewayAndUser(claims *pam.Claims, s store.Settings, c Connection) (string, string) {
	gateway := launch.Expand(s.RDPGatewayHost, map[string]string{
		"subdomain": claims.Subdomain, "platformDomain": claims.PlatformDomain,
	})
	accountID := ""
	if c.AccessMethod == "vaulted" && vaultedAccountIDPattern.MatchString(c.ID) {
		accountID = c.ID
	}
	user := launch.RDPConnectionString(launch.RDPConnectionParams{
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
	})
	return gateway, user
}

func (a *App) connectRDP(client *pam.Client, s store.Settings, c Connection, embedWidth, embedHeight, scale int) (string, error) {
	sessionID := newID("rdp-")
	embedded := embedWidth > 0 && embedHeight > 0
	if s.Resolution() == "logical" || scale < 100 {
		scale = 100
	}
	target := launch.RDPTarget{Title: c.Name + " (PAM)", EmbedWidth: embedWidth, EmbedHeight: embedHeight, EmbedScale: scale}
	var cleanup func()
	if s.RDPDropFolder {
		// Redirected as \\tsclient\Transferts (only existing folders are shared).
		_ = os.MkdirAll(s.DropDir(), 0o755)
	}

	if s.RDPMode == "rdpfile" {
		vaultedID := ""
		if c.AccessMethod == "vaulted" && vaultedAccountIDPattern.MatchString(c.ID) {
			vaultedID = c.ID
		}
		path, err := client.RDPFile(pam.RDPFileRequest{
			Address: targetWithPort(c.Address, c.Port, 3389), Domain: c.Domain, TargetUser: c.TargetUser,
			VaultedAccountID: vaultedID, Elevated: s.RDPElevated,
		})
		if err != nil {
			return "", i18n.Errorf("app.unable_to_generate_pam", err)
		}
		dir := filepath.Dir(path)
		launch.RemoveLater(dir, 10*time.Minute)
		cleanup = func() { os.RemoveAll(dir) }
		target.RDPFile = path
		if _, err := launch.FindFreeRDP(s.FreeRDPPath); err != nil && !embedded {
			// No FreeRDP: hand the file to the system client (mstsc, Windows App...).
			return sessionID, launch.OpenWithSystem(path)
		}
	} else {
		claims, err := client.Claims()
		if err != nil {
			return "", err
		}
		password, err := client.MFACachingPassword()
		if err != nil {
			return "", i18n.Errorf("app.mfa_caching_password_unavailable", err)
		}
		target.Gateway, target.Username = a.rdpGatewayAndUser(claims, s, c)
		target.Password = password
	}

	args, err := launch.BuildFreeRDPArgs(s, target)
	if err != nil {
		if cleanup != nil {
			cleanup()
		}
		return "", err
	}
	if embedded {
		_, err := a.rdp.Start(sessionID, c.Name, args, scale > 100)
		// The .rdp file (if any) is read while parsing the arguments.
		if cleanup != nil {
			cleanup()
		}
		return sessionID, err
	}
	freerdp, err := launch.FindFreeRDP(s.FreeRDPPath)
	if err != nil {
		if cleanup != nil {
			cleanup()
		}
		return "", err
	}
	return sessionID, a.procs.Start(sessionID, c.ID, c.Name, "rdp", c.Address, freerdp, args, cleanup)
}

// GetConnectionInfo returns the PAM connection strings of a connection, to
// use them with another client.
func (a *App) GetConnectionInfo(id string) (ConnectionInfo, error) {
	c, err := a.findConnection(id)
	if err != nil {
		return ConnectionInfo{}, err
	}
	client, err := a.currentClient()
	if err != nil {
		return ConnectionInfo{}, err
	}
	claims, err := client.Claims()
	if err != nil {
		return ConnectionInfo{}, err
	}
	if c.Protocol == "postgres" {
		host, user := launch.DBProxy(claims.Subdomain, claims.PlatformDomain), launch.DBConnectionUser(claims.UniqueName, claims.Subdomain, c.TargetUser, c.Address, c.NetworkName)
		return ConnectionInfo{
			Protocol: "postgres", Host: host, Port: launch.DBProxyPort, Username: user,
			Command: fmt.Sprintf("psql %s", launch.ShellQuote(fmt.Sprintf("host=%s port=%d user=%s dbname=%s sslmode=require", host, launch.DBProxyPort, user, a.store.Settings().DBDefaultDatabase))),
		}, nil
	}
	if c.Protocol == "ssh" {
		user := launch.SSHConnectionUser(claims.UniqueName, claims.Subdomain, c.TargetUser, c.Address, c.Port, c.NetworkName)
		gw := launch.SSHGateway(claims.Subdomain, claims.PlatformDomain)
		return ConnectionInfo{
			Protocol: "ssh", Host: gw, Port: launch.SSHGatewayPort, Username: user,
			Command: fmt.Sprintf("ssh %s@%s", launch.ShellQuote(user), gw),
		}, nil
	}
	s := a.store.Settings()
	gateway, user := a.rdpGatewayAndUser(claims, s, c)
	cmd := fmt.Sprintf("sdl-freerdp3 /v:%s /u:%s /p:%s %s",
		gateway, launch.ShellQuote(user), i18n.T("app.mfa_caching_token"), launch.GatewayOption(gateway))
	return ConnectionInfo{Protocol: "rdp", Host: gateway, Gateway: gateway, Username: user, Command: cmd}, nil
}

// GetMFAPassword returns a fresh PAM MFA caching password (RDP).
func (a *App) GetMFAPassword() (string, error) {
	client, err := a.currentClient()
	if err != nil {
		return "", err
	}
	return client.MFACachingPassword()
}

// SaveMFASSHKey writes the PAM MFA caching SSH key where the user chooses.
func (a *App) SaveMFASSHKey() (string, error) {
	client, err := a.currentClient()
	if err != nil {
		return "", err
	}
	path, err := wruntime.SaveFileDialog(a.ctx, wruntime.SaveDialogOptions{
		Title: i18n.T("app.save_mfa_caching_ssh"), DefaultFilename: "pam_mfa_caching_key",
	})
	if err != nil || path == "" {
		return "", err
	}
	key, err := client.MFACachingSSHKey()
	if err != nil {
		return "", err
	}
	return path, os.WriteFile(path, []byte(key), 0o600)
}

// ---------------------------------------------------------------- embedded SSH

// SSHStart opens an embedded SSH session for the given tab.
func (a *App) SSHStart(tabID, connectionID string, cols, rows int) error {
	c, err := a.findConnection(connectionID)
	if err != nil {
		return err
	}
	client, err := a.currentClient()
	if err != nil {
		return err
	}
	claims, err := client.Claims()
	if err != nil {
		return err
	}
	key, err := client.MFACachingSSHKey()
	if err != nil {
		return i18n.Errorf("common.mfa_caching_ssh_key", err)
	}
	s := a.store.Settings()
	err = a.ssh.Open(tabID, sshterm.Params{
		Engine:     s.SSHEngine,
		SSHPath:    s.SSHPath,
		Host:       launch.SSHGateway(claims.Subdomain, claims.PlatformDomain),
		Port:       launch.SSHGatewayPort,
		User:       launch.SSHConnectionUser(claims.UniqueName, claims.Subdomain, c.TargetUser, c.Address, c.Port, c.NetworkName),
		PrivateKey: []byte(key),
		Cols:       cols,
		Rows:       rows,
	})
	if err == nil {
		a.emit("sessions:changed")
	}
	return err
}

// SSHWrite forwards keyboard input.
func (a *App) SSHWrite(tabID, data string) error { return a.ssh.Write(tabID, []byte(data)) }

// SSHResize propagates the terminal size.
func (a *App) SSHResize(tabID string, cols, rows int) error { return a.ssh.Resize(tabID, cols, rows) }

// SSHClose closes an embedded session.
func (a *App) SSHClose(tabID string) { a.ssh.Close(tabID) }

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

// RDPDetach shows an embedded session in its own window. The session keeps
// running in this process: the window is a second viewer of the same stream.
func (a *App) RDPDetach(sessionID, title string, width, height int) error {
	url, err := a.rdp.URL(sessionID)
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	info, _ := json.Marshal(ViewerInfo{SessionID: sessionID, URL: url, Title: title, Width: width, Height: height})
	cmd := exec.Command(exe)
	// Passed through the environment rather than argv: the URL carries the session token.
	cmd.Env = append(os.Environ(), viewerEnv+"="+base64.StdEncoding.EncodeToString(info))
	if err := cmd.Start(); err != nil {
		return i18n.Errorf("app.unable_to_open_detached", err)
	}
	a.viewersMu.Lock()
	a.viewers[sessionID] = cmd
	a.viewersMu.Unlock()
	go func() {
		_ = cmd.Wait()
		a.viewersMu.Lock()
		if a.viewers[sessionID] == cmd {
			delete(a.viewers, sessionID)
		}
		a.viewersMu.Unlock()
		a.emit("rdp:attached", sessionID)
	}()
	return nil
}

// RDPAttach closes the detached window of a session; the tab shows it again.
func (a *App) RDPAttach(sessionID string) {
	a.viewersMu.Lock()
	cmd := a.viewers[sessionID]
	a.viewersMu.Unlock()
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}

func (a *App) closeAllRDP() {
	a.viewersMu.Lock()
	for _, cmd := range a.viewers {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
	}
	a.viewersMu.Unlock()
	a.rdp.StopAll()
}
