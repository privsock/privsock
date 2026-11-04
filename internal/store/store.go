// Package store persists the application settings and the user's local
// entries (manual connections, favorites, recents) as JSON in the OS config dir.
package store

import (
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

const appDirName = "privsock"

// Settings holds every user-tunable option of the application.
type Settings struct {
	// Authentication
	LastUsername    string `json:"lastUsername"`
	TenantSubdomain string `json:"tenantSubdomain"`
	IdentityURL     string `json:"identityUrl"`

	// RDP
	RDPMode          string `json:"rdpMode"`   // "password" (MFA caching password) or "rdpfile" (PAM generated .rdp)
	RDPClient        string `json:"rdpClient"` // "embedded" (in the application, libfreerdp) or "external" (FreeRDP window)
	FreeRDPPath      string `json:"freerdpPath"`
	FreeRDPExtraArgs string `json:"freerdpExtraArgs"`
	// PAM RDP gateway host ("{subdomain}" / "{platformDomain}" placeholders).
	RDPGatewayHost       string  `json:"rdpGatewayHost"`
	RDPFullscreen        bool    `json:"rdpFullscreen"`
	RDPWidth             int     `json:"rdpWidth"`
	RDPHeight            int     `json:"rdpHeight"`
	RDPDynamicResolution bool    `json:"rdpDynamicResolution"`
	RDPClipboard         bool    `json:"rdpClipboard"`
	RDPIgnoreCert        bool    `json:"rdpIgnoreCert"`
	RDPElevated          bool    `json:"rdpElevated"`
	RDPCodec             string  `json:"rdpCodec"`          // "rfx" (RemoteFX progressive) or "h264" (AVC420/AVC444)
	RDPNla               bool    `json:"rdpNla"`            // CredSSP before TLS; off for the PAM proxy
	RDPLightProfile      bool    `json:"rdpLightProfile"`   // no full window drag / menu animations / composition (slow links)
	RDPDropFolder        bool    `json:"rdpDropFolder"`     // exchange folder redirected as a drive, filled by drag and drop
	RDPDropDir           string  `json:"rdpDropDir"`        // exchange folder, "" = DefaultDropDir()
	RDPDrives            []Drive `json:"rdpDrives"`         // local folders redirected as drives
	RDPKeyboard          string  `json:"rdpKeyboard"`       // embedded: "scancode" (physical keys) or "unicode" (characters, any remote layout)
	RDPKeyboardLayout    string  `json:"rdpKeyboardLayout"` // layout announced to the server: "" = local one, "none", or a KLID "0x0000040C"
	RDPResolution        string  `json:"rdpResolution"`     // embedded: "auto" (HiDPI, logical points without graphics pipeline), "hidpi" or "logical"
	RDPNoHiDPI           bool    `json:"rdpNoHiDpi"`        // deprecated: RDPResolution "logical" (read for older configurations)

	// SSH
	SSHMode          string `json:"sshMode"`   // "embedded" or "external"
	SSHEngine        string `json:"sshEngine"` // embedded tabs: "openssh" (system client in a PTY) or "native" (Go)
	SSHPath          string `json:"sshPath"`
	SSHTerminal      string `json:"sshTerminal"` // custom external terminal command, "{ssh}" is replaced by the ssh argv
	TerminalFontSize int    `json:"terminalFontSize"`
	TerminalFont     string `json:"terminalFont"`
	// TerminalTheme is the color theme of the terminal tabs: "" follows the
	// application theme, otherwise a built-in theme ID (frontend/src/terminal/
	// themes.ts) or the ID of one of TerminalThemes.
	TerminalTheme  string          `json:"terminalTheme"`
	TerminalThemes []TerminalTheme `json:"terminalThemes"` // custom themes

	// Databases (PostgreSQL through the PAM database proxy)
	DBDefaultDatabase string `json:"dbDefaultDatabase"` // database opened first ("postgres")
	DBSSLMode         string `json:"dbSslMode"`         // "verify-full" or "require"
	DBMaxRows         int    `json:"dbMaxRows"`         // rows kept per result set in consoles
	PsqlPath          string `json:"psqlPath"`          // psql client of the CLI tabs
	MySQLPath         string `json:"mysqlPath"`         // mysql client of the CLI tabs (MySQL / MariaDB)

	// Diagnostic logs (RDP trace, SFTP starts), off by default.
	Diagnostics bool `json:"diagnostics"`

	// UI
	Language string `json:"language"` // "" = system language, or "fr", "en", "de", "es", "it"
	Theme    string `json:"theme"`    // "dark" or "light"
	GroupBy  string `json:"groupBy"`  // "domain", "platform", "access", "network", "none"
	// Closing the main window keeps the application in the system tray.
	CloseToTray bool `json:"closeToTray"`
	// The notice shown when the window is first closed ("still running") is not wanted.
	TrayNoticeDismissed bool `json:"trayNoticeDismissed"`
}

// Resolution returns the resolution mode of embedded sessions.
func (s Settings) Resolution() string {
	switch s.RDPResolution {
	case "auto", "hidpi", "logical":
		return s.RDPResolution
	}
	if s.RDPNoHiDPI {
		return "logical"
	}
	return "auto"
}

// Drive is a local folder redirected into RDP sessions (\\tsclient\<Name>).
type Drive struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// TerminalTheme is a custom terminal color theme. Colors maps the xterm.js
// theme keys (background, foreground, cursor, selectionBackground, black…
// brightWhite) to CSS colors; missing keys come from the built-in theme it
// was created from.
type TerminalTheme struct {
	ID     string            `json:"id"`
	Name   string            `json:"name"`
	Base   string            `json:"base"`
	Colors map[string]string `json:"colors"`
}

// DropDriveName is the name of the exchange folder in the sessions.
const DropDriveName = "Transferts"

// DefaultDropDir is the exchange folder used when none is configured.
func DefaultDropDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, "Privsock Transferts")
}

// DropDir returns the exchange folder.
func (s Settings) DropDir() string {
	if s.RDPDropDir != "" {
		return s.RDPDropDir
	}
	return DefaultDropDir()
}

// Entry is a connection defined locally by the user. It still goes through
// the PAM (MFA caching password / SSH key), it simply is not returned by the
// access portal (e.g. a ZSP target the user knows the address of).
type Entry struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Folder      string `json:"folder"`
	Protocol    string `json:"protocol"` // "rdp" or "ssh"
	Address     string `json:"address"`
	Port        int    `json:"port"`
	TargetUser  string `json:"targetUser"`
	Domain      string `json:"domain"`
	NetworkName string `json:"networkName"`
	Description string `json:"description"`
	Tenant      string `json:"tenant,omitempty"` // PAM tenant to connect through ("": the only one signed in)
}

// Data is the on-disk document.
type Data struct {
	Settings  Settings             `json:"settings"`
	Entries   []Entry              `json:"entries"`
	Favorites []string             `json:"favorites"`
	Recents   map[string]time.Time `json:"recents"`
}

// Store is a thread-safe handle on the JSON document.
type Store struct {
	mu   sync.Mutex
	path string
	data Data
}

// DefaultSettings returns the settings used on first launch.
func DefaultSettings() Settings {
	return Settings{
		RDPMode:              "password",
		RDPClient:            "embedded",
		RDPCodec:             "rfx",
		RDPGatewayHost:       "{subdomain}.rdp.{platformDomain}",
		RDPWidth:             1600,
		RDPHeight:            900,
		RDPDynamicResolution: true,
		RDPClipboard:         true,
		RDPDropFolder:        true,
		RDPKeyboard:          "scancode",
		DBDefaultDatabase:    "postgres",
		DBSSLMode:            "verify-full",
		DBMaxRows:            500,
		PsqlPath:             "psql",
		MySQLPath:            "mysql",
		SSHMode:              "embedded",
		SSHEngine:            "openssh",
		SSHPath:              "ssh",
		TerminalFontSize:     14,
		TerminalFont:         "Menlo, Consolas, 'DejaVu Sans Mono', monospace",
		Theme:                "dark",
		GroupBy:              "domain",
		CloseToTray:          true,
	}
}

// Dir returns (and creates) the application data directory.
func Dir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(base, appDirName)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return dir, nil
}

// Open loads the store from disk, creating defaults when missing.
func Open() (*Store, error) {
	dir, err := Dir()
	if err != nil {
		return nil, err
	}
	return openPath(filepath.Join(dir, "config.json"))
}

// openPath loads the store from the given file (Open with an explicit path).
func openPath(path string) (*Store, error) {
	s := &Store{
		path: path,
		data: Data{Settings: DefaultSettings(), Recents: map[string]time.Time{}},
	}
	raw, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return s, s.saveLocked()
	}
	if err != nil {
		return nil, err
	}
	// Unmarshal over the defaults so that options added in newer versions keep a sane value.
	if err := json.Unmarshal(raw, &s.data); err != nil {
		return nil, err
	}
	if s.data.Recents == nil {
		s.data.Recents = map[string]time.Time{}
	}
	return s, nil
}

func (s *Store) saveLocked() error {
	raw, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// Settings returns a copy of the current settings.
func (s *Store) Settings() Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return cloneSettings(s.data.Settings)
}

// cloneSettings deep-copies the slices and maps of the settings: callers must
// not share them with the store.
func cloneSettings(in Settings) Settings {
	out := in
	out.RDPDrives = slices.Clone(in.RDPDrives)
	if in.TerminalThemes != nil {
		out.TerminalThemes = make([]TerminalTheme, len(in.TerminalThemes))
		for i, th := range in.TerminalThemes {
			th.Colors = maps.Clone(th.Colors)
			out.TerminalThemes[i] = th
		}
	}
	return out
}

// SaveSettings replaces the settings.
func (s *Store) SaveSettings(settings Settings) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data.Settings = cloneSettings(settings)
	return s.saveLocked()
}

// UpdateSettings applies fn to the settings and persists them.
func (s *Store) UpdateSettings(fn func(*Settings)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	fn(&s.data.Settings)
	return s.saveLocked()
}

// Entries returns a copy of the local entries.
func (s *Store) Entries() []Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Entry(nil), s.data.Entries...)
}

// Entry returns the local entry with the given ID.
func (s *Store) Entry(id string) (Entry, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, e := range s.data.Entries {
		if e.ID == id {
			return e, true
		}
	}
	return Entry{}, false
}

// SaveEntry inserts or replaces a local entry.
func (s *Store) SaveEntry(entry Entry) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, e := range s.data.Entries {
		if e.ID == entry.ID {
			s.data.Entries[i] = entry
			return s.saveLocked()
		}
	}
	s.data.Entries = append(s.data.Entries, entry)
	return s.saveLocked()
}

// DeleteEntry removes a local entry.
func (s *Store) DeleteEntry(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.data.Entries[:0]
	for _, e := range s.data.Entries {
		if e.ID != id {
			out = append(out, e)
		}
	}
	s.data.Entries = out
	delete(s.data.Recents, id)
	s.data.Favorites = slices.DeleteFunc(s.data.Favorites, func(f string) bool { return f == id })
	return s.saveLocked()
}

// IsFavorite reports whether the connection ID is a favorite.
func (s *Store) IsFavorite(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, f := range s.data.Favorites {
		if f == id {
			return true
		}
	}
	return false
}

// ToggleFavorite flips the favorite flag and returns the new value.
func (s *Store) ToggleFavorite(id string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, f := range s.data.Favorites {
		if f == id {
			s.data.Favorites = append(s.data.Favorites[:i], s.data.Favorites[i+1:]...)
			return false, s.saveLocked()
		}
	}
	s.data.Favorites = append(s.data.Favorites, id)
	return true, s.saveLocked()
}

// LastUsed returns when the connection was last opened from this app.
func (s *Store) LastUsed(id string) (time.Time, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.data.Recents[id]
	return t, ok
}

// Touch records that the connection was just opened.
func (s *Store) Touch(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data.Recents[id] = time.Now()
	return s.saveLocked()
}
