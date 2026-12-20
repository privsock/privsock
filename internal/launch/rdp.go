package launch

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode"

	"privsock/internal/i18n"
	"privsock/internal/osutil"
	"privsock/internal/store"
)

// freerdpNames lists the FreeRDP clients by preference (SDL client first: it
// does not need X11/XQuartz and is the reference client in FreeRDP 3).
func freerdpNames() []string {
	if runtime.GOOS == "windows" {
		return []string{"sdl-freerdp3.exe", "sdl-freerdp.exe", "wfreerdp3.exe", "wfreerdp.exe"}
	}
	return []string{"sdl-freerdp3", "sdl-freerdp", "xfreerdp3", "xfreerdp"}
}

// bundledDirs returns the folders of a FreeRDP client shipped with the
// application: next to the executable, and inside the macOS bundle.
func bundledDirs() []string {
	exe, err := executable()
	if err != nil {
		return nil
	}
	d := filepath.Dir(exe)
	dirs := []string{d, filepath.Join(d, "freerdp"), filepath.Join(d, "freerdp", "bin")}
	if runtime.GOOS == "darwin" {
		res := filepath.Join(d, "..", "Resources")
		dirs = append(dirs, filepath.Join(res, "freerdp"), filepath.Join(res, "freerdp", "bin"))
	}
	return dirs
}

// Replaced in the tests (the machine running them may have a FreeRDP client).
var (
	executable = os.Executable
	// standardDirs are the usual package manager prefixes, inspected besides
	// PATH (GUI apps on macOS do not inherit the shell PATH).
	standardDirs = func() []string {
		switch runtime.GOOS {
		case "darwin":
			return []string{"/opt/homebrew/bin", "/usr/local/bin", "/opt/local/bin"}
		case "linux":
			return []string{"/usr/bin", "/usr/local/bin", "/snap/bin", "/var/lib/flatpak/exports/bin"}
		case "windows":
			var dirs []string
			for _, env := range []string{"ProgramFiles", "ProgramFiles(x86)"} {
				if p := os.Getenv(env); p != "" {
					dirs = append(dirs, filepath.Join(p, "FreeRDP"), filepath.Join(p, "FreeRDP", "bin"))
				}
			}
			return dirs
		}
		return nil
	}
)

func isFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

// FindFreeRDP locates the FreeRDP client to use: the configured one, else a
// client shipped next to the executable, else the first of freerdpNames found
// in the standard locations or the PATH.
func FindFreeRDP(custom string) (string, error) {
	if custom != "" {
		if _, err := os.Stat(custom); err == nil {
			return custom, nil
		}
		if p, err := exec.LookPath(custom); err == nil {
			return p, nil
		}
		return "", i18n.Errorf("launch.freerdp_client_not_found", custom)
	}
	// The bundled client wins over an installed one, whatever its name: it is
	// the one shipped (and tested) with the application.
	for _, name := range freerdpNames() {
		for _, dir := range bundledDirs() {
			if p := filepath.Join(dir, name); isFile(p) {
				return p, nil
			}
		}
	}
	for _, name := range freerdpNames() {
		for _, dir := range standardDirs() {
			if p := filepath.Join(dir, name); isFile(p) {
				return p, nil
			}
		}
		if p, err := exec.LookPath(name); err == nil {
			return p, nil
		}
	}
	hint := i18n.T("launch.install_freerdp_3")
	switch runtime.GOOS {
	case "darwin":
		hint = i18n.T("launch.install_with_brew_install")
	case "linux":
		hint = i18n.T("launch.install_freerdp3_sdl_package")
	case "windows":
		hint = i18n.T("launch.place_sdl_freerdp3_exe")
	}
	return "", i18n.Errorf("launch.no_freerdp_client_found", hint)
}

// FreeRDPVersion returns the version banner of the client.
func FreeRDPVersion(path string) string {
	cmd := exec.Command(path, "/version")
	osutil.HideWindow(cmd)
	out, _ := cmd.CombinedOutput()
	line := strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0])
	return line
}

// RDPTarget is everything needed to build a FreeRDP command line.
type RDPTarget struct {
	Title    string
	Gateway  string // PAM RDP gateway host
	Username string // PAM connection string ("secureaccess /i ... /m")
	Password string // MFA caching token
	RDPFile  string // when set, the other fields are ignored
	// Proxy: the HTTP proxy FreeRDP connects through ("http://127.0.0.1:port",
	// the application's relay, which applies the network proxy settings); "" = direct.
	Proxy string
	// Embedded engine: size of the application tab in physical pixels (no
	// window options) and Windows scaling in percent (200 on HiDPI screens).
	EmbedWidth, EmbedHeight int
	EmbedScale              int
}

// deviceScale returns the RDP device scale factor (100, 140 or 180) closest
// below a desktop scale in percent.
func deviceScale(scale int) int {
	switch {
	case scale >= 180:
		return 180
	case scale >= 140:
		return 140
	}
	return 100
}

// PAM RD Gateway credentials. They are documented constants, not secrets:
// the real authentication is carried by the connection string and the token.
const (
	pamGatewayUser        = "secureaccess@cyberark"
	pamGatewayPassword    = "cyberark"
	pamGatewayAccessToken = "secureaccess"
)

// redirectedDrives returns the local folders shared with RDP sessions: the
// exchange folder (drag and drop) then the configured drives. Folders that do
// not exist, and names or paths FreeRDP cannot parse (commas), are skipped.
func redirectedDrives(s store.Settings) []store.Drive {
	var all []store.Drive
	if s.RDPDropFolder {
		all = append(all, store.Drive{Name: store.DropDriveName, Path: s.DropDir()})
	}
	all = append(all, s.RDPDrives...)
	var out []store.Drive
	seen := map[string]bool{}
	for _, d := range all {
		// Shown as \\tsclient\<name>: FreeRDP replaces these characters anyway.
		name := strings.Map(func(r rune) rune {
			if strings.ContainsRune(` :<>"/\|,`, r) {
				return '_'
			}
			return r
		}, strings.TrimSpace(d.Name))
		if name == "" || seen[strings.ToLower(name)] || d.Path == "" || strings.Contains(d.Path, ",") {
			continue
		}
		if info, err := os.Stat(d.Path); err != nil || !info.IsDir() {
			continue
		}
		seen[strings.ToLower(name)] = true
		out = append(out, store.Drive{Name: name, Path: d.Path})
	}
	return out
}

// GatewayOption is the FreeRDP /gateway option for the PAM RD Gateway.
func GatewayOption(gateway string) string {
	return fmt.Sprintf("/gateway:g:%s,u:%s,p:%s,access-token:%s,type:http",
		gateway, pamGatewayUser, pamGatewayPassword, pamGatewayAccessToken)
}

// RDPConnectionParams describe the target encoded in the PAM connection string.
type RDPConnectionParams struct {
	Identity   string // user@login-suffix (unique_name claim)
	Subdomain  string
	Address    string
	TargetUser string // vaulted access only
	Domain     string
	Network    string
	Port       int    // vaulted access only, 0 = default
	AccountID  string // Privilege Cloud account ID (vaulted)
	Elevate    bool   // just-in-time elevation (vaulted)
	MFACaching bool   // the password is an MFA caching token
}

// Validate checks that each value can go into the connection string: the
// gateway splits it on blanks, so a value with a blank would be cut ("John
// Smith") or add a field of its own ("srv /a other" overrides the address),
// and a value starting with "/" would be read as a field. Control characters
// are refused too: a NUL would cut the string where libfreerdp reads it (C
// string), dropping the fields after it. Call it before RDPConnectionString,
// which does not check.
func (p RDPConnectionParams) Validate() error {
	for _, v := range []string{p.Identity, p.Subdomain, p.Address, p.TargetUser, p.Domain, p.Network, p.AccountID} {
		if strings.IndexFunc(v, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0 || strings.HasPrefix(v, "/") {
			return i18n.Errorf("launch.rdp_value_not_allowed", v)
		}
	}
	return nil
}

// RDPConnectionString builds the PAM RDP username, as documented for RDP clients:
//
//	secureaccess /i <user@suffix> /s <subdomain> /a <address> [/u <user>] [/d <domain>]
//	             [/p <port>] [/n <network>] [/v <account id>] [/e] [/m]
func RDPConnectionString(p RDPConnectionParams) string {
	parts := []string{"secureaccess", "/i", p.Identity, "/s", p.Subdomain, "/a", p.Address}
	if p.TargetUser != "" {
		parts = append(parts, "/u", p.TargetUser)
	}
	// For ZSP the domain is only needed when the address is not already an FQDN of it.
	if p.Domain != "" && (p.TargetUser != "" || !strings.HasSuffix(strings.ToLower(p.Address), "."+strings.ToLower(p.Domain))) {
		parts = append(parts, "/d", p.Domain)
	}
	if p.TargetUser != "" && p.Port > 0 && p.Port != 3389 {
		parts = append(parts, "/p", fmt.Sprint(p.Port))
	}
	if p.Network != "" {
		parts = append(parts, "/n", p.Network)
	}
	if p.TargetUser != "" && p.AccountID != "" {
		parts = append(parts, "/v", p.AccountID)
	}
	if p.TargetUser != "" && p.Elevate {
		parts = append(parts, "/e")
	}
	if p.MFACaching {
		parts = append(parts, "/m")
	}
	return strings.Join(parts, " ")
}

// BuildFreeRDPArgs converts the settings and target into FreeRDP arguments.
func BuildFreeRDPArgs(s store.Settings, t RDPTarget) ([]string, error) {
	var args []string
	if t.RDPFile != "" {
		args = append(args, t.RDPFile)
	} else {
		// The "computer" is the gateway itself; the target is encoded in the username.
		args = append(args,
			"/v:"+t.Gateway, "/u:"+t.Username, "/p:"+t.Password,
			GatewayOption(t.Gateway)+",usage-method:direct",
		)
		// The PAM proxy is reached with TLS security only (no CredSSP round
		// trips).
		if !s.RDPNla {
			args = append(args, "/sec:tls")
		}
	}
	if t.Proxy != "" {
		args = append(args, "/proxy:"+t.Proxy)
	}
	embedded := t.EmbedWidth > 0 && t.EmbedHeight > 0
	switch {
	case embedded:
		args = append(args, fmt.Sprintf("/size:%dx%d", t.EmbedWidth&^1, t.EmbedHeight))
		if t.EmbedScale > 100 {
			// Physical pixels, Windows scales its UI (HiDPI screens).
			args = append(args, fmt.Sprintf("/scale-desktop:%d", min(t.EmbedScale, 500)),
				fmt.Sprintf("/scale-device:%d", deviceScale(t.EmbedScale)))
		}
	case s.RDPFullscreen:
		args = append(args, "/f")
	case s.RDPWidth > 0 && s.RDPHeight > 0:
		args = append(args, fmt.Sprintf("/size:%dx%d", s.RDPWidth, s.RDPHeight))
	}
	if t.Title != "" && !embedded {
		args = append(args, "/t:"+t.Title)
	}
	if kbd := keyboardArg(announcedKeyboardLayout(s), embedded); kbd != "" {
		args = append(args, kbd)
	}
	for _, d := range redirectedDrives(s) {
		args = append(args, "/drive:"+d.Name+","+d.Path)
	}
	if s.RDPDynamicResolution {
		args = append(args, "+dynamic-resolution")
	}
	// FreeRDP opens the clipboard channel by default: off when disabled.
	if s.RDPClipboard {
		args = append(args, "+clipboard")
	} else {
		args = append(args, "-clipboard")
	}
	switch {
	case s.RDPIgnoreCert:
		args = append(args, "/cert:ignore")
	case runtime.GOOS == "windows":
		// The bundled OpenSSL may not find the Windows roots: trust on first use.
		args = append(args, "/cert:tofu")
	default:
		// As recommended by the vendor: never connect to an unauthenticated server.
		args = append(args, "/cert:deny")
	}
	// Session profile: network auto-detection with its visual effects, graphics pipeline with RemoteFX progressive and
	// no H.264, TLS 1.2. The codecs are selected explicitly (/network:auto
	// would turn H.264 back on), so the effects are listed explicitly too.
	if s.RDPCodec == "h264" {
		args = append(args, "/gfx:AVC444,AVC420,RFX,progressive")
	} else {
		args = append(args, "/gfx:RFX,progressive")
	}
	// Caches for the legacy bitmap path (no graphics pipeline, e.g. without
	// server-side graphics acceleration), as mstsc and RDM: the server reuses
	// bitmaps (MemBlt orders) and off-screen surfaces instead of resending them.
	args = append(args, "/cache:bitmap:on,offscreen:on", "+fonts")
	if !s.RDPLightProfile {
		args = append(args, "+window-drag", "+menu-anims", "+aero")
	}
	args = append(args, "/tls:enforce:1.2", "+auto-reconnect")
	extra, err := osutil.SplitArgs(s.FreeRDPExtraArgs)
	if err != nil {
		return nil, err
	}
	return append(args, extra...), nil
}

// Session is an external client process started by the application.
type Session struct {
	ID           string    `json:"id"`
	ConnectionID string    `json:"connectionId"`
	Name         string    `json:"name"`
	Protocol     string    `json:"protocol"`
	Target       string    `json:"target"`
	StartedAt    time.Time `json:"startedAt"`
	PID          int       `json:"pid"`
	cmd          *exec.Cmd
}

// ExitInfo is reported when an external client terminates.
type ExitInfo struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	ExitCode int    `json:"exitCode"`
	Output   string `json:"output"`
}

// Processes tracks the external RDP clients.
type Processes struct {
	mu       sync.Mutex
	sessions map[string]*Session
	onChange func()
	onExit   func(ExitInfo)
}

// NewProcesses creates a tracker; callbacks are invoked from goroutines.
func NewProcesses(onChange func(), onExit func(ExitInfo)) *Processes {
	return &Processes{sessions: map[string]*Session{}, onChange: onChange, onExit: onExit}
}

// tailBuffer keeps the last bytes written to it (client logs, for error reporting).
type tailBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf.Write(p)
	if t.buf.Len() > 16384 {
		b := t.buf.Bytes()
		t.buf = *bytes.NewBuffer(append([]byte(nil), b[len(b)-8192:]...))
	}
	return len(p), nil
}

func (t *tailBuffer) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.buf.String()
}

// Start runs the client and tracks it until it exits.
func (p *Processes) Start(id, connectionID, name, protocol, target, path string, args []string, cleanup func()) error {
	cmd := exec.Command(path, args...)
	osutil.HideWindow(cmd)
	logs := &tailBuffer{}
	cmd.Stdout = logs
	cmd.Stderr = logs
	if err := cmd.Start(); err != nil {
		if cleanup != nil {
			cleanup()
		}
		return i18n.Errorf("launch.unable_to_launch", filepath.Base(path), err)
	}
	s := &Session{ID: id, ConnectionID: connectionID, Name: name, Protocol: protocol, Target: target, StartedAt: time.Now(), PID: cmd.Process.Pid, cmd: cmd}
	p.mu.Lock()
	p.sessions[id] = s
	p.mu.Unlock()
	p.onChange()

	go func() {
		err := cmd.Wait()
		if cleanup != nil {
			cleanup()
		}
		p.mu.Lock()
		delete(p.sessions, id)
		p.mu.Unlock()
		code := 0
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			code = exitErr.ExitCode()
		}
		p.onExit(ExitInfo{ID: id, Name: name, ExitCode: code, Output: lastLines(logs.String(), 12)})
		p.onChange()
	}()
	return nil
}

// List returns the running sessions.
func (p *Processes) List() []Session {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]Session, 0, len(p.sessions))
	for _, s := range p.sessions {
		out = append(out, *s)
	}
	return out
}

// Kill terminates a session.
func (p *Processes) Kill(id string) error {
	p.mu.Lock()
	s, ok := p.sessions[id]
	p.mu.Unlock()
	if !ok {
		return i18n.Error("launch.session_not_found")
	}
	return s.cmd.Process.Kill()
}

// KillAll terminates every session (application shutdown).
func (p *Processes) KillAll() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, s := range p.sessions {
		_ = s.cmd.Process.Kill()
	}
}

func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	var kept []string
	for _, l := range lines {
		// Never surface a command line that could contain the password.
		if strings.Contains(l, "/p:") {
			continue
		}
		kept = append(kept, l)
	}
	if len(kept) > n {
		kept = kept[len(kept)-n:]
	}
	return strings.Join(kept, "\n")
}
