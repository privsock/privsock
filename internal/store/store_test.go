package store

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sync"
	"testing"
	"time"
)

// openTemp opens a store backed by a file in a fresh temporary directory.
func openTemp(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	s, err := openPath(path)
	if err != nil {
		t.Fatalf("openPath: %v", err)
	}
	return s, path
}

func readDoc(t *testing.T, path string) Data {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var d Data
	if err := json.Unmarshal(raw, &d); err != nil {
		t.Fatalf("invalid JSON on disk: %v\n%s", err, raw)
	}
	return d
}

func TestDefaultSettings(t *testing.T) {
	t.Parallel()
	s := DefaultSettings()
	checks := []struct {
		name      string
		got, want any
	}{
		{"RDPMode", s.RDPMode, "password"},
		{"RDPClient", s.RDPClient, "embedded"},
		{"RDPCodec", s.RDPCodec, "rfx"},
		{"RDPGatewayHost", s.RDPGatewayHost, "{subdomain}.rdp.{platformDomain}"},
		{"RDPSize", [2]int{s.RDPWidth, s.RDPHeight}, [2]int{1600, 900}},
		{"RDPDynamicResolution", s.RDPDynamicResolution, true},
		{"RDPClipboard", s.RDPClipboard, true},
		{"RDPDropFolder", s.RDPDropFolder, true},
		{"RDPDropDir", s.RDPDropDir, ""},
		{"RDPDrives", len(s.RDPDrives), 0},
		{"RDPKeyboard", s.RDPKeyboard, "scancode"},
		{"ConfirmCloseSession", s.ConfirmCloseSession, true},
		{"RDPKeyboardLayout", s.RDPKeyboardLayout, ""},
		{"RDPNla", s.RDPNla, false},
		{"RDPIgnoreCert", s.RDPIgnoreCert, false},
		{"RDPLightProfile", s.RDPLightProfile, false},
		{"Resolution", s.Resolution(), "auto"},
		{"DBDefaultDatabase", s.DBDefaultDatabase, "postgres"},
		{"DBSSLMode", s.DBSSLMode, "verify-full"},
		{"DBMaxRows", s.DBMaxRows, 500},
		{"PsqlPath", s.PsqlPath, "psql"},
		{"SSHMode", s.SSHMode, "embedded"},
		{"SSHEngine", s.SSHEngine, "openssh"},
		{"SSHPath", s.SSHPath, "ssh"},
		{"TerminalFontSize", s.TerminalFontSize, 14},
		{"Diagnostics", s.Diagnostics, false},
		{"Language", s.Language, ""},
		{"Theme", s.Theme, "dark"},
		{"GroupBy", s.GroupBy, "domain"},
	}
	for _, c := range checks {
		if !reflect.DeepEqual(c.got, c.want) {
			t.Errorf("%s = %v, want %v", c.name, c.got, c.want)
		}
	}
}

func TestResolution(t *testing.T) {
	t.Parallel()
	cases := []struct {
		resolution string
		noHiDPI    bool
		want       string
	}{
		{"", false, "auto"},
		{"", true, "logical"}, // deprecated flag of older configurations
		{"auto", true, "auto"},
		{"hidpi", true, "hidpi"},
		{"logical", false, "logical"},
		{"bogus", false, "auto"},
		{"bogus", true, "logical"},
		{"HIDPI", false, "auto"}, // values are case sensitive
	}
	for _, c := range cases {
		s := Settings{RDPResolution: c.resolution, RDPNoHiDPI: c.noHiDPI}
		if got := s.Resolution(); got != c.want {
			t.Errorf("Resolution(%q, noHiDPI=%v) = %q, want %q", c.resolution, c.noHiDPI, got, c.want)
		}
	}
}

func TestDeprecatedNoHiDPIFromDisk(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"settings":{"rdpNoHiDpi":true}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := openPath(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Settings().Resolution(); got != "logical" {
		t.Fatalf("old rdpNoHiDpi configuration: Resolution() = %q, want logical", got)
	}
}

func TestDropDir(t *testing.T) {
	t.Parallel()
	if DropDriveName != "Transferts" {
		t.Fatalf("DropDriveName = %q", DropDriveName)
	}
	s := DefaultSettings()
	if got, want := s.DropDir(), DefaultDropDir(); got != want {
		t.Fatalf("DropDir() = %q, want default %q", got, want)
	}
	if home, err := os.UserHomeDir(); err == nil {
		if want := filepath.Join(home, "Privsock Transferts"); DefaultDropDir() != want {
			t.Fatalf("DefaultDropDir() = %q, want %q", DefaultDropDir(), want)
		}
	}
	s.RDPDropDir = filepath.Join(t.TempDir(), "custom")
	if s.DropDir() != s.RDPDropDir {
		t.Fatalf("configured exchange folder ignored: %q", s.DropDir())
	}
}

func TestOpenCreatesDefaults(t *testing.T) {
	t.Parallel()
	s, path := openTemp(t)
	if !reflect.DeepEqual(s.Settings(), DefaultSettings()) {
		t.Fatalf("first launch settings differ from defaults: %+v", s.Settings())
	}
	if len(s.Entries()) != 0 {
		t.Fatal("no entry expected on first launch")
	}
	d := readDoc(t, path)
	if !reflect.DeepEqual(d.Settings, DefaultSettings()) {
		t.Fatalf("defaults not written on first launch: %+v", d.Settings)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Fatalf("config file mode %o, want 600", perm)
		}
	}
	if _, err := os.Stat(path + ".tmp"); !os.IsNotExist(err) {
		t.Fatalf("temporary file left behind: %v", err)
	}
}

func TestSettingsRoundTrip(t *testing.T) {
	t.Parallel()
	s, path := openTemp(t)
	want := DefaultSettings()
	want.LastUsername = "john@example.cloud.1"
	want.TenantSubdomain = "acme"
	want.RDPClient = "external"
	want.RDPCodec = "h264"
	want.RDPDropFolder = false
	want.RDPDropDir = "/tmp/drop"
	want.RDPDrives = []Drive{{Name: "Docs", Path: "/tmp/docs"}, {Name: "Mes fichiers", Path: "/tmp/a b"}}
	want.RDPKeyboard = "unicode"
	want.RDPKeyboardLayout = "0x0000040C"
	want.RDPResolution = "hidpi"
	want.DBMaxRows = 2000
	want.DBSSLMode = "require"
	want.Diagnostics = true
	want.Language = "de"
	if err := s.SaveSettings(want); err != nil {
		t.Fatal(err)
	}
	if got := s.Settings(); !reflect.DeepEqual(got, want) {
		t.Fatalf("in memory: got %+v", got)
	}
	reopened, err := openPath(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := reopened.Settings(); !reflect.DeepEqual(got, want) {
		t.Fatalf("after reload:\n got %+v\nwant %+v", got, want)
	}

	if err := reopened.UpdateSettings(func(s *Settings) { s.Theme = "light"; s.DBMaxRows = 10 }); err != nil {
		t.Fatal(err)
	}
	d := readDoc(t, path)
	if d.Settings.Theme != "light" || d.Settings.DBMaxRows != 10 || d.Settings.Language != "de" {
		t.Fatalf("UpdateSettings not persisted: %+v", d.Settings)
	}
}

// Options missing from an older configuration keep their default value
// (the document is decoded over the defaults).
func TestOlderConfigKeepsNewDefaults(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "config.json")
	old := `{"settings":{"lastUsername":"jane","theme":"light"},"entries":null,"favorites":null,"recents":null}`
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := openPath(path)
	if err != nil {
		t.Fatal(err)
	}
	got := s.Settings()
	if got.LastUsername != "jane" || got.Theme != "light" {
		t.Fatalf("stored values lost: %+v", got)
	}
	if !got.RDPDropFolder || !got.ConfirmCloseSession || got.DBDefaultDatabase != "postgres" || got.DBSSLMode != "verify-full" || got.DBMaxRows != 500 || got.RDPClient != "embedded" {
		t.Fatalf("defaults of new options lost: %+v", got)
	}
	// A null "recents" must not make Touch panic on a nil map.
	if err := s.Touch("x"); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.LastUsed("x"); !ok {
		t.Fatal("Touch not recorded")
	}
}

func TestExplicitFalseOverridesDefault(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"settings":{"rdpDropFolder":false,"rdpClipboard":false,"confirmCloseSession":false}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := openPath(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Settings(); got.RDPDropFolder || got.RDPClipboard || got.ConfirmCloseSession {
		t.Fatalf("explicit false replaced by the default: %+v", got)
	}
}

func TestCorruptedConfig(t *testing.T) {
	t.Parallel()
	for name, content := range map[string]string{
		"truncated":  `{"settings":{"theme":"li`,
		"not json":   "garbage",
		"wrong type": `{"settings":{"dbMaxRows":"many"}}`,
		"array":      `[1,2,3]`,
	} {
		path := filepath.Join(t.TempDir(), "config.json")
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := openPath(path); err == nil {
			t.Errorf("%s: a corrupted configuration must be reported", name)
		}
		// The user's file must not be overwritten by defaults.
		raw, _ := os.ReadFile(path)
		if string(raw) != content {
			t.Errorf("%s: corrupted configuration was overwritten: %q", name, raw)
		}
	}
}

func TestEmptyObjectConfig(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := openPath(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(s.Settings(), DefaultSettings()) {
		t.Fatalf("empty document must give the defaults: %+v", s.Settings())
	}
}

func TestUnreadableConfigPath(t *testing.T) {
	t.Parallel()
	// A directory in place of the file: reading fails with an error other than "not exist".
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := openPath(path); err == nil {
		t.Fatal("unreadable configuration must be reported")
	}
}

func TestEntriesCRUD(t *testing.T) {
	t.Parallel()
	s, path := openTemp(t)
	a := Entry{ID: "a", Name: "srv-a", Folder: "Prod", Protocol: "rdp", Address: "10.0.0.1", Port: 3389, TargetUser: "admin", Domain: "corp"}
	b := Entry{ID: "b", Name: "srv-b", Folder: "Prod/Linux", Protocol: "ssh", Address: "10.0.0.2", Port: 2222, NetworkName: "aws"}
	c := Entry{ID: "c", Name: "db", Protocol: "postgres", Address: "db.corp"}
	for _, e := range []Entry{a, b, c} {
		if err := s.SaveEntry(e); err != nil {
			t.Fatal(err)
		}
	}
	if got := s.Entries(); !reflect.DeepEqual(got, []Entry{a, b, c}) {
		t.Fatalf("entries = %+v", got)
	}

	// Update in place keeps the order.
	b.Name, b.Folder = "srv-b2", "Archive"
	if err := s.SaveEntry(b); err != nil {
		t.Fatal(err)
	}
	if got, ok := s.Entry("b"); !ok || got != b {
		t.Fatalf("Entry(b) = %+v, %v", got, ok)
	}
	if got := s.Entries(); len(got) != 3 || got[1] != b {
		t.Fatalf("update must replace in place: %+v", got)
	}
	if _, ok := s.Entry("missing"); ok {
		t.Fatal("unknown entry found")
	}

	// The returned slice is a copy.
	list := s.Entries()
	list[0].Name = "mutated"
	if got, _ := s.Entry("a"); got.Name != "srv-a" {
		t.Fatal("Entries() must return a copy")
	}

	// Delete also forgets the recent use.
	if err := s.Touch("a"); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteEntry("a"); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.LastUsed("a"); ok {
		t.Fatal("recent use of a deleted entry kept")
	}
	if err := s.DeleteEntry("missing"); err != nil {
		t.Fatalf("deleting an unknown entry: %v", err)
	}
	// list (taken before the deletion) must not have been rewritten by it.
	if list[1] != b || list[2] != c {
		t.Fatalf("snapshot altered by DeleteEntry: %+v", list)
	}

	reopened, err := openPath(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := reopened.Entries(); !reflect.DeepEqual(got, []Entry{b, c}) {
		t.Fatalf("after reload: %+v", got)
	}
}

func TestFavorites(t *testing.T) {
	t.Parallel()
	s, path := openTemp(t)
	if s.IsFavorite("x") {
		t.Fatal("nothing is a favorite on first launch")
	}
	for _, id := range []string{"x", "y", "z"} {
		on, err := s.ToggleFavorite(id)
		if err != nil || !on {
			t.Fatalf("ToggleFavorite(%s) = %v, %v", id, on, err)
		}
	}
	on, err := s.ToggleFavorite("y")
	if err != nil || on {
		t.Fatalf("second toggle must remove: %v, %v", on, err)
	}
	if !s.IsFavorite("x") || s.IsFavorite("y") || !s.IsFavorite("z") {
		t.Fatal("favorites state wrong")
	}
	if d := readDoc(t, path); !reflect.DeepEqual(d.Favorites, []string{"x", "z"}) {
		t.Fatalf("favorites on disk = %v", d.Favorites)
	}
	reopened, err := openPath(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reopened.IsFavorite("z") || reopened.IsFavorite("y") {
		t.Fatal("favorites not reloaded")
	}
}

func TestRecents(t *testing.T) {
	t.Parallel()
	s, path := openTemp(t)
	if _, ok := s.LastUsed("x"); ok {
		t.Fatal("no recent use on first launch")
	}
	before := time.Now()
	if err := s.Touch("x"); err != nil {
		t.Fatal(err)
	}
	got, ok := s.LastUsed("x")
	if !ok || got.Before(before) || got.After(time.Now()) {
		t.Fatalf("LastUsed = %v, %v", got, ok)
	}
	reopened, err := openPath(path)
	if err != nil {
		t.Fatal(err)
	}
	again, ok := reopened.LastUsed("x")
	if !ok || !again.Equal(got) {
		t.Fatalf("recent use not reloaded: %v vs %v", again, got)
	}
}

func TestDrivesCopyIsolation(t *testing.T) {
	t.Parallel()
	s, _ := openTemp(t)
	in := DefaultSettings()
	in.RDPDrives = []Drive{{Name: "Docs", Path: "/docs"}}
	if err := s.SaveSettings(in); err != nil {
		t.Fatal(err)
	}
	// Neither the slice given to SaveSettings nor the one returned by
	// Settings may alias the stored drive list.
	in.RDPDrives[0].Name = "changed by caller"
	got := s.Settings()
	if got.RDPDrives[0].Name != "Docs" {
		t.Fatalf("SaveSettings kept the caller's slice: %+v", got.RDPDrives)
	}
	got.RDPDrives[0].Name = "changed by reader"
	if s.Settings().RDPDrives[0].Name != "Docs" {
		t.Fatal("Settings() returned the stored drive list")
	}
	if err := s.UpdateSettings(func(st *Settings) {
		st.RDPDrives = append(st.RDPDrives, Drive{Name: "Two", Path: "/two"})
	}); err != nil {
		t.Fatal(err)
	}
	if n := len(s.Settings().RDPDrives); n != 2 {
		t.Fatalf("UpdateSettings drives = %d", n)
	}
}

func TestConcurrentAccess(t *testing.T) {
	t.Parallel()
	s, path := openTemp(t)
	const workers = 8
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < 10; i++ {
				id := fmt.Sprintf("e%d-%d", w, i)
				if err := s.SaveEntry(Entry{ID: id, Name: id, Protocol: "ssh", Address: "h"}); err != nil {
					t.Error(err)
					return
				}
				_ = s.Touch(id)
				_, _ = s.ToggleFavorite(id)
				_ = s.UpdateSettings(func(st *Settings) { st.DBMaxRows++ })
				_ = s.Settings()
				_ = s.Entries()
				_ = s.IsFavorite(id)
			}
		}(w)
	}
	wg.Wait()
	if n := len(s.Entries()); n != workers*10 {
		t.Fatalf("entries = %d, want %d", n, workers*10)
	}
	if got := s.Settings().DBMaxRows; got != 500+workers*10 {
		t.Fatalf("lost settings updates: DBMaxRows = %d", got)
	}
	d := readDoc(t, path)
	if len(d.Entries) != workers*10 || len(d.Favorites) != workers*10 || len(d.Recents) != workers*10 {
		t.Fatalf("document on disk incomplete: %d entries, %d favorites, %d recents", len(d.Entries), len(d.Favorites), len(d.Recents))
	}
}

// TestOpenUsesConfigDir exercises Open and Dir with a temporary user config
// directory (not parallel: it changes the environment).
func TestOpenUsesConfigDir(t *testing.T) {
	base := t.TempDir()
	switch runtime.GOOS {
	case "windows":
		t.Setenv("AppData", base)
	case "darwin", "ios":
		t.Setenv("HOME", base)
		base = filepath.Join(base, "Library", "Application Support")
	case "plan9":
		t.Skip("unsupported")
	default:
		t.Setenv("XDG_CONFIG_HOME", base)
	}
	dir, err := Dir()
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(base, appDirName); dir != want {
		t.Fatalf("Dir() = %q, want %q", dir, want)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(dir)
		if err != nil {
			t.Fatal(err)
		}
		if perm := info.Mode().Perm(); perm != 0o700 {
			t.Fatalf("data dir mode %o, want 700", perm)
		}
	}
	s, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SaveEntry(Entry{ID: "a", Name: "a"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "config.json")); err != nil {
		t.Fatalf("config.json not in the data dir: %v", err)
	}
	reopened, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := reopened.Entry("a"); !ok {
		t.Fatal("entry not reloaded through Open")
	}
}

func TestDeleteEntryClearsFavorite(t *testing.T) {
	t.Parallel()
	s, path := openTemp(t)
	if err := s.SaveEntry(Entry{ID: "local-1", Name: "srv", Protocol: "ssh", Address: "10.0.0.1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ToggleFavorite("local-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ToggleFavorite("pam-2"); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteEntry("local-1"); err != nil {
		t.Fatal(err)
	}
	if s.IsFavorite("local-1") || !s.IsFavorite("pam-2") {
		t.Fatal("deleting an entry must remove only its favorite")
	}
	if d := readDoc(t, path); !reflect.DeepEqual(d.Favorites, []string{"pam-2"}) {
		t.Fatalf("favorites on disk = %v", d.Favorites)
	}
}

// Custom terminal themes are saved, reloaded and deep-copied: editing the
// returned colors must not change the stored settings.
func TestTerminalThemes(t *testing.T) {
	t.Parallel()
	s, path := openTemp(t)
	if got := s.Settings(); got.TerminalTheme != "" || len(got.TerminalThemes) != 0 {
		t.Fatalf("defaults: %q %v", got.TerminalTheme, got.TerminalThemes)
	}
	err := s.UpdateSettings(func(st *Settings) {
		st.TerminalTheme = "custom-1"
		st.TerminalThemes = []TerminalTheme{{ID: "custom-1", Name: "Mine", Base: "darcula", Colors: map[string]string{"background": "#101010"}}}
	})
	if err != nil {
		t.Fatal(err)
	}
	got := s.Settings()
	got.TerminalThemes[0].Colors["background"] = "#ffffff"
	got.TerminalThemes[0].Name = "changed"
	if again := s.Settings(); again.TerminalThemes[0].Colors["background"] != "#101010" || again.TerminalThemes[0].Name != "Mine" {
		t.Fatalf("the store shares its themes: %+v", again.TerminalThemes)
	}
	reopened, err := openPath(path)
	if err != nil {
		t.Fatal(err)
	}
	st := reopened.Settings()
	if st.TerminalTheme != "custom-1" || len(st.TerminalThemes) != 1 || st.TerminalThemes[0].Base != "darcula" || st.TerminalThemes[0].Colors["background"] != "#101010" {
		t.Fatalf("after reload: %q %+v", st.TerminalTheme, st.TerminalThemes)
	}
}

// Deleting an entry also forgets the Oracle service name chosen for it.
func TestDeleteEntryClearsDBService(t *testing.T) {
	t.Parallel()
	s, path := openTemp(t)
	if err := s.SaveEntry(Entry{ID: "local-1", Protocol: "oracle", Address: "db"}); err != nil {
		t.Fatal(err)
	}
	for id, svc := range map[string]string{"local-1": "PDB1", "pam:acme:ora": "PDB2"} {
		if err := s.SetDBService(id, svc); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.DeleteEntry("local-1"); err != nil {
		t.Fatal(err)
	}
	if s.DBService("local-1") != "" || s.DBService("pam:acme:ora") != "PDB2" {
		t.Fatal("deleting an entry must remove only its service name")
	}
	if d := readDoc(t, path); !reflect.DeepEqual(d.DBServices, map[string]string{"pam:acme:ora": "PDB2"}) {
		t.Fatalf("service names on disk = %v", d.DBServices)
	}
}

// A change that cannot be saved is not kept in memory either: what the
// store returns is always what is on disk.
func TestFailedSaveKeepsState(t *testing.T) {
	t.Parallel()
	s, _ := openTemp(t)
	if err := s.SaveEntry(Entry{ID: "local-1", Protocol: "ssh", Address: "a"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ToggleFavorite("local-1"); err != nil {
		t.Fatal(err)
	}
	before := s.Settings()
	s.mu.Lock()
	s.path = filepath.Join(t.TempDir(), "missing", "config.json") // its folder does not exist
	s.mu.Unlock()

	changed := before
	changed.Theme = "light"
	if err := s.SaveSettings(changed); err == nil {
		t.Fatal("save to a missing folder succeeded")
	}
	if err := s.UpdateSettings(func(st *Settings) { st.Theme = "light" }); err == nil {
		t.Fatal("update to a missing folder succeeded")
	}
	if !reflect.DeepEqual(s.Settings(), before) {
		t.Fatalf("settings changed by a failed save: %+v", s.Settings())
	}
	if err := s.SaveEntry(Entry{ID: "local-2", Protocol: "ssh", Address: "b"}); err == nil {
		t.Fatal("entry saved")
	}
	if err := s.DeleteEntry("local-1"); err == nil {
		t.Fatal("entry deleted")
	}
	if len(s.Entries()) != 1 {
		t.Fatalf("entries changed by a failed save: %+v", s.Entries())
	}
	if on, err := s.ToggleFavorite("local-1"); err == nil || !on || !s.IsFavorite("local-1") {
		t.Fatalf("favorite toggled by a failed save: %v %v", on, err)
	}
	if err := s.Touch("local-1"); err == nil {
		t.Fatal("touch saved")
	}
	if _, ok := s.LastUsed("local-1"); ok {
		t.Fatal("recent kept after a failed save")
	}
	if err := s.SetDBService("local-1", "PDB"); err == nil || s.DBService("local-1") != "" {
		t.Fatal("service name kept after a failed save")
	}
}

// The former PSM mode setting (direct PSM through the RDP file, removed) of
// an old configuration is ignored; the connection components are kept.
func TestOldPSMModeIgnored(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"settings":{"psmMode":"rdp","psmComponentRdp":"PSM-RDP-X"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := openPath(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Settings(); got.PSMComponentRDP != "PSM-RDP-X" || got.PSMComponentSSH != "PSM-SSH" {
		t.Fatalf("settings %+v", got)
	}
}

func TestRecentsPruned(t *testing.T) {
	t.Parallel()
	recents := map[string]time.Time{}
	base := time.Now()
	for i := range 5 {
		recents[fmt.Sprint(i)] = base.Add(time.Duration(i) * time.Minute)
	}
	pruneRecents(recents, 3)
	if len(recents) != 3 {
		t.Fatalf("kept %d, want 3", len(recents))
	}
	for _, id := range []string{"2", "3", "4"} {
		if _, ok := recents[id]; !ok {
			t.Fatalf("most recent %q dropped: %v", id, recents)
		}
	}

	s, _ := openTemp(t)
	for i := range maxRecents + 5 {
		if err := s.Touch(fmt.Sprint("c", i)); err != nil {
			t.Fatal(err)
		}
	}
	if _, ok := s.LastUsed(fmt.Sprint("c", maxRecents+4)); !ok {
		t.Fatal("the last connection opened is not a recent")
	}
	s.mu.Lock()
	n := len(s.data.Recents)
	s.mu.Unlock()
	if n != maxRecents {
		t.Fatalf("%d recents kept, want %d", n, maxRecents)
	}
}
