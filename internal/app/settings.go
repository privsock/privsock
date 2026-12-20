package app

import (
	"os"
	"path/filepath"
	"privsock/internal/i18n"
	"privsock/internal/launch"
	"privsock/internal/rdpembed"
	"privsock/internal/store"
	"runtime"
)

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
