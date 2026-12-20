package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

// Configurations written by past versions (testdata/configs/<version>.json:
// the file each version's store wrote — generated from its store.go in the
// git history — with user choices on top). They must open with the user's
// choices, the current defaults for the settings added since, and survive
// the next save.

// legacyBase is what every golden file sets on top of its version's
// defaults: a local entry, a legacy favorite (asset ID alone), a recent.
func legacyBase(s *Settings) {
	s.LastUsername, s.TenantSubdomain = "alice@corp.example", "acme"
}

var legacyConfigs = []struct {
	version string
	want    func(s *Settings)
	data    bool // dbServices, networkOverrides, views and the entry's tenant (v1.4.0 and later)
}{
	{"v1.0.0", func(s *Settings) {
		s.RDPMode, s.RDPWidth, s.RDPHeight, s.SSHMode, s.Theme = "rdpfile", 1920, 1080, "external", "light"
	}, false},
	{"v1.0.4", func(s *Settings) {
		s.RDPClient, s.RDPCodec, s.RDPResolution, s.RDPLightProfile = "external", "h264", "logical", true
	}, false},
	{"v1.0.9", func(s *Settings) {
		s.RDPResolution, s.RDPKeyboard, s.RDPKeyboardLayout, s.Diagnostics, s.Language = "logical", "unicode", "0x0000040C", true, "en"
		s.RDPDropFolder, s.RDPDrives = false, []Drive{{Name: "Docs", Path: "/Users/alice/Docs"}}
	}, false},
	{"v1.1.0", func(s *Settings) {
		s.RDPResolution, s.DBSSLMode, s.DBMaxRows, s.PsqlPath = "hidpi", "require", 2000, "/opt/pg/bin/psql"
	}, false},
	{"v1.2.0", func(s *Settings) {
		s.TerminalTheme = "custom-1"
		s.TerminalThemes = []TerminalTheme{{ID: "custom-1", Name: "Mine", Base: "dark", Colors: map[string]string{"background": "#101010"}}}
	}, false},
	{"v1.4.0", func(s *Settings) {
		s.PSMComponentRDP, s.MySQLPath, s.OraclePath = "PSM-RDP-LA", "/opt/mysql/bin/mysql", "sql"
		s.CloseToTray, s.TrayNoticeDismissed, s.CurrentView, s.DefaultNetworks = false, true, "v1", map[string]string{"acme": "corp"}
	}, true},
	{"v1.5.0", func(s *Settings) { s.ConfirmCloseSession = false }, true},
	{"v1.5.1", func(s *Settings) { s.PSMComponentSSH = "PSM-SSH-Admin" }, true},
	{"current", func(s *Settings) {
		s.ProxyMode, s.ProxyURL, s.ProxyBypass = "manual", "http://proxy.corp:3128", "*.corp"
	}, true},
}

// copyConfig puts a golden file in a fresh folder as config.json.
func copyConfig(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "configs", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLegacyConfigs(t *testing.T) {
	t.Parallel()
	recent := time.Date(2026, 11, 2, 9, 30, 0, 0, time.FixedZone("", 3600))
	for _, tc := range legacyConfigs {
		t.Run(tc.version, func(t *testing.T) {
			t.Parallel()
			path := copyConfig(t, tc.version)
			check := func(s *Store, when string) {
				t.Helper()
				want := DefaultSettings()
				legacyBase(&want)
				tc.want(&want)
				if got := s.Settings(); !reflect.DeepEqual(got, want) {
					t.Fatalf("%s: settings\n got %+v\nwant %+v", when, got, want)
				}
				entry := Entry{ID: "local-1", Name: "Jump host", Protocol: "ssh", Address: "jump.corp"}
				if tc.data {
					entry.Tenant = "acme"
				}
				if got := s.Entries(); !reflect.DeepEqual(got, []Entry{entry}) {
					t.Fatalf("%s: entries %+v", when, got)
				}
				if !s.IsFavorite("12_3") {
					t.Fatalf("%s: favorite lost", when)
				}
				if at, ok := s.LastUsed("local-1"); !ok || !at.Equal(recent) {
					t.Fatalf("%s: recent %v %v", when, at, ok)
				}
				if tc.data {
					views := s.Views()
					if s.DBService("local-ora") != "ORCL" || s.NetworkOverride("pam:acme:12_3") != "lab" ||
						len(views) != 1 || views[0].ID != "v1" || !reflect.DeepEqual(views[0].Sections[0].Items, []string{"local-1", "pam:acme:12_3"}) {
						t.Fatalf("%s: data %v %v %+v", when, s.DBService("local-ora"), s.NetworkOverride("pam:acme:12_3"), views)
					}
				}
			}
			s, err := openPath(path)
			if err != nil {
				t.Fatal(err)
			}
			check(s, "opened")
			// The next save writes the current shape, keeping everything.
			if err := s.Touch("local-1"); err != nil {
				t.Fatal(err)
			}
			if err := s.SetDBService("x", ""); err != nil {
				t.Fatal(err)
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			// The former PSM mode and "no HiDPI" flag are dropped by the save.
			for _, key := range []string{"psmMode", "rdpNoHiDpi"} {
				if strings.Contains(string(raw), key) {
					t.Fatalf("obsolete key %s written back:\n%s", key, raw)
				}
			}
			again, err := openPath(path)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(again.Settings(), s.Settings()) || !reflect.DeepEqual(again.Entries(), s.Entries()) {
				t.Fatalf("reopened after a save:\n%+v\n%+v", again.Settings(), s.Settings())
			}
		})
	}
}

// The deprecated "no HiDPI" choice of v1.0.4 becomes the logical
// resolution, unless a resolution was chosen (v1.1.0 and later).
func TestLegacyConfigResolution(t *testing.T) {
	t.Parallel()
	for version, want := range map[string]string{"v1.0.0": "auto", "v1.0.4": "logical", "v1.0.9": "logical", "v1.1.0": "hidpi", "current": "auto"} {
		s, err := openPath(copyConfig(t, version))
		if err != nil {
			t.Fatal(err)
		}
		if got := s.Settings().Resolution(); got != want {
			t.Fatalf("%s: resolution %q, want %q", version, got, want)
		}
	}
}

// Odd documents: null lists and maps, unknown keys (ignored, dropped by the
// next save), a leftover temporary file of an interrupted save.
func TestConfigOddities(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	doc := `{"settings":{"theme":"light","futureOption":{"a":1},"rdpDrives":null,"terminalThemes":null},
		"entries":null,"favorites":null,"recents":null,"views":null,"futureList":[1,2]}`
	if err := os.WriteFile(path, []byte(doc), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := openPath(path)
	if err != nil {
		t.Fatal(err)
	}
	want := DefaultSettings()
	want.Theme = "light"
	if got := s.Settings(); !reflect.DeepEqual(got, want) {
		t.Fatalf("settings %+v", got)
	}
	if len(s.Entries()) != 0 || s.IsFavorite("x") || len(s.Views()) != 0 {
		t.Fatal("null lists not empty")
	}
	// "recents": null must not break the first recent.
	if err := s.Touch("local-1"); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.LastUsed("local-1"); !ok {
		t.Fatal("recent lost")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "future") {
		t.Fatalf("unknown keys written back:\n%s", raw)
	}
	var d Data
	if err := json.Unmarshal(raw, &d); err != nil || d.Settings.Theme != "light" {
		t.Fatalf("saved document %v %s", err, raw)
	}
}

// A temporary file left by an interrupted save (even read-only, or readable
// by others) neither breaks the next save nor makes the configuration
// readable by others.
func TestLeftoverTempFile(t *testing.T) {
	t.Parallel()
	for name, mode := range map[string]os.FileMode{"read-only": 0o400, "readable by others": 0o644} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, path := openTemp(t)
			if err := os.WriteFile(path+".tmp", []byte(`{"settings":{"theme":"half writ`), mode); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(path+".tmp", mode); err != nil {
				t.Fatal(err)
			}
			// Opening ignores it.
			again, err := openPath(path)
			if err != nil || again.Settings().Theme != "dark" {
				t.Fatalf("open with a leftover temporary file: %v", err)
			}
			if err := s.UpdateSettings(func(st *Settings) { st.Theme = "light" }); err != nil {
				t.Fatalf("save with a leftover temporary file: %v", err)
			}
			if got := readDoc(t, path); got.Settings.Theme != "light" {
				t.Fatalf("saved theme %q", got.Settings.Theme)
			}
			if _, err := os.Stat(path + ".tmp"); !os.IsNotExist(err) {
				t.Fatalf("temporary file left: %v", err)
			}
			if fi, err := os.Stat(path); err != nil || (runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600) {
				t.Fatalf("config mode %v %v", fi.Mode(), err)
			}
		})
	}
}
