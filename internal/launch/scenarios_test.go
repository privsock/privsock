package launch

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"privsock/internal/i18n"
	"privsock/internal/store"
)

// baseSettings are the defaults made hermetic: no detection of the local
// keyboard layout and no exchange folder (its default lives in the real home).
func baseSettings() store.Settings {
	s := store.DefaultSettings()
	s.RDPKeyboardLayout = "none"
	s.RDPDropFolder = false
	return s
}

func defaultCertArg() string {
	if runtime.GOOS == "windows" {
		return "/cert:tofu"
	}
	return "/cert:deny"
}

const testGatewayOpt = "/gateway:g:acme.rdp.example.cloud,u:secureaccess@cyberark,p:cyberark,access-token:secureaccess,type:http,usage-method:direct"

func pamTarget() RDPTarget {
	return RDPTarget{
		Title:    "srv01",
		Gateway:  "acme.rdp.example.cloud",
		Username: "secureaccess /i john@acme /s acme /a srv01 /m",
		Password: "mfa-token",
	}
}

func mustArgs(t *testing.T, s store.Settings, tg RDPTarget) []string {
	t.Helper()
	args, err := BuildFreeRDPArgs(s, tg)
	if err != nil {
		t.Fatalf("BuildFreeRDPArgs: %v", err)
	}
	return args
}

func TestFreeRDPArgsExternalDefaults(t *testing.T) {
	t.Parallel()
	got := mustArgs(t, baseSettings(), pamTarget())
	want := []string{
		"/v:acme.rdp.example.cloud",
		"/u:secureaccess /i john@acme /s acme /a srv01 /m",
		"/p:mfa-token",
		testGatewayOpt,
		"/sec:tls",
		"/size:1600x900",
		"/t:srv01",
		"+dynamic-resolution",
		"+clipboard",
		defaultCertArg(),
		"/gfx:RFX,progressive",
		"/cache:bitmap:on,offscreen:on",
		"+fonts",
		"+window-drag", "+menu-anims", "+aero",
		"/tls:enforce:1.2",
		"+auto-reconnect",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("external default args:\n got %q\nwant %q", got, want)
	}
}

func TestFreeRDPArgsEmbedded(t *testing.T) {
	t.Parallel()
	s := baseSettings()
	s.RDPKeyboardLayout = "0x0000040C"
	tg := pamTarget()
	tg.EmbedWidth, tg.EmbedHeight, tg.EmbedScale = 2881, 1721, 200 // odd width is rounded down
	got := mustArgs(t, s, tg)
	want := []string{
		"/v:acme.rdp.example.cloud",
		"/u:secureaccess /i john@acme /s acme /a srv01 /m",
		"/p:mfa-token",
		testGatewayOpt,
		"/sec:tls",
		"/size:2880x1721",
		"/scale-desktop:200", "/scale-device:180",
		"/kbd:layout:0x0000040C,unicode:on",
		"+dynamic-resolution",
		"+clipboard",
		defaultCertArg(),
		"/gfx:RFX,progressive",
		"/cache:bitmap:on,offscreen:on",
		"+fonts",
		"+window-drag", "+menu-anims", "+aero",
		"/tls:enforce:1.2",
		"+auto-reconnect",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("embedded args:\n got %q\nwant %q", got, want)
	}
	// The embedded engine ignores the window options of the external client.
	s.RDPFullscreen = true
	got = mustArgs(t, s, tg)
	if slices.Contains(got, "/f") || slices.Contains(got, "/t:srv01") {
		t.Fatalf("window options with the embedded engine: %q", got)
	}
	// Unicode input is requested even without an announced layout.
	s.RDPKeyboardLayout = "none"
	if got := mustArgs(t, s, tg); !slices.Contains(got, "/kbd:unicode:on") {
		t.Fatalf("unicode input missing without layout: %q", got)
	}
}

func TestFreeRDPArgsScale(t *testing.T) {
	t.Parallel()
	cases := []struct {
		scale int
		want  []string
	}{
		{0, nil},
		{100, nil},
		{125, []string{"/scale-desktop:125", "/scale-device:100"}},
		{150, []string{"/scale-desktop:150", "/scale-device:140"}},
		{180, []string{"/scale-desktop:180", "/scale-device:180"}},
		{900, []string{"/scale-desktop:500", "/scale-device:180"}}, // clamped
	}
	for _, c := range cases {
		tg := pamTarget()
		tg.EmbedWidth, tg.EmbedHeight, tg.EmbedScale = 800, 600, c.scale
		var got []string
		for _, a := range mustArgs(t, baseSettings(), tg) {
			if strings.HasPrefix(a, "/scale") {
				got = append(got, a)
			}
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("scale %d: got %q want %q", c.scale, got, c.want)
		}
	}
	for in, want := range map[int]int{0: 100, 139: 100, 140: 140, 179: 140, 180: 180, 300: 180} {
		if got := DeviceScale(in); got != want {
			t.Errorf("DeviceScale(%d) = %d, want %d", in, got, want)
		}
	}
}

func TestFreeRDPArgsWindowModes(t *testing.T) {
	t.Parallel()
	s := baseSettings()
	s.RDPFullscreen = true
	got := mustArgs(t, s, pamTarget())
	if !slices.Contains(got, "/f") || hasPrefix(got, "/size:") {
		t.Errorf("fullscreen: %q", got)
	}
	s.RDPFullscreen = false
	s.RDPWidth, s.RDPHeight = 0, 0
	if got := mustArgs(t, s, pamTarget()); slices.Contains(got, "/f") || hasPrefix(got, "/size:") {
		t.Errorf("no size configured: %q", got)
	}
	s.RDPWidth, s.RDPHeight = 1280, 720
	if got := mustArgs(t, s, pamTarget()); !slices.Contains(got, "/size:1280x720") {
		t.Errorf("custom size: %q", got)
	}
	tg := pamTarget()
	tg.Title = ""
	if got := mustArgs(t, s, tg); hasPrefix(got, "/t:") {
		t.Errorf("empty title must not produce /t: %q", got)
	}
	// Embedding needs both dimensions.
	tg.EmbedWidth = 800
	if got := mustArgs(t, s, tg); !slices.Contains(got, "/size:1280x720") || !slices.Contains(got, "+clipboard") {
		t.Errorf("half-specified embed size must fall back to the external profile: %q", got)
	}
}

func TestFreeRDPArgsProfileOptions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name      string
		set       func(*store.Settings)
		present   []string
		absent    []string
		ordered   []string // must appear in this relative order
		wantError bool
	}{
		{
			name:    "h264",
			set:     func(s *store.Settings) { s.RDPCodec = "h264" },
			present: []string{"/gfx:AVC444,AVC420,RFX,progressive"},
			absent:  []string{"/gfx:RFX,progressive"},
		},
		{
			name:    "unknown codec falls back to RemoteFX",
			set:     func(s *store.Settings) { s.RDPCodec = "bogus" },
			present: []string{"/gfx:RFX,progressive"},
		},
		{
			name:    "light profile",
			set:     func(s *store.Settings) { s.RDPLightProfile = true },
			present: []string{"+fonts", "/cache:bitmap:on,offscreen:on"},
			absent:  []string{"+window-drag", "+menu-anims", "+aero"},
		},
		{
			name:    "NLA",
			set:     func(s *store.Settings) { s.RDPNla = true },
			absent:  []string{"/sec:tls"},
			present: []string{"/tls:enforce:1.2"},
		},
		{
			name:    "ignore certificate",
			set:     func(s *store.Settings) { s.RDPIgnoreCert = true },
			present: []string{"/cert:ignore"},
			absent:  []string{"/cert:deny", "/cert:tofu"},
		},
		{
			name:    "no dynamic resolution, no clipboard",
			set:     func(s *store.Settings) { s.RDPDynamicResolution, s.RDPClipboard = false, false },
			present: []string{"-clipboard"},
			absent:  []string{"+dynamic-resolution", "+clipboard"},
		},
		{
			name:    "extra arguments come last",
			set:     func(s *store.Settings) { s.FreeRDPExtraArgs = `/sound /drive:home,"/Users/John Doe"` },
			ordered: []string{"+auto-reconnect", "/sound", "/drive:home,/Users/John Doe"},
		},
		{
			name:      "unterminated quote in extra arguments",
			set:       func(s *store.Settings) { s.FreeRDPExtraArgs = `/sound "oops` },
			wantError: true,
		},
	}
	for _, c := range cases {
		s := baseSettings()
		c.set(&s)
		got, err := BuildFreeRDPArgs(s, pamTarget())
		if c.wantError {
			if err == nil {
				t.Errorf("%s: error expected", c.name)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		for _, p := range c.present {
			if !slices.Contains(got, p) {
				t.Errorf("%s: missing %q in %q", c.name, p, got)
			}
		}
		for _, a := range c.absent {
			if slices.Contains(got, a) {
				t.Errorf("%s: unexpected %q in %q", c.name, a, got)
			}
		}
		last := -1
		for _, o := range c.ordered {
			i := slices.Index(got, o)
			if i <= last {
				t.Errorf("%s: %q out of order in %q", c.name, o, got)
			}
			last = i
		}
	}
}

func TestFreeRDPArgsRDPFile(t *testing.T) {
	t.Parallel()
	s := baseSettings()
	tg := RDPTarget{RDPFile: filepath.Join("dir with space", "target.rdp"), Gateway: "gw", Username: "u", Password: "secret"}
	got := mustArgs(t, s, tg)
	if got[0] != tg.RDPFile {
		t.Fatalf("the .rdp file must be the first argument: %q", got)
	}
	for _, a := range got {
		if strings.HasPrefix(a, "/v:") || strings.HasPrefix(a, "/u:") || strings.HasPrefix(a, "/p:") || strings.HasPrefix(a, "/gateway:") || a == "/sec:tls" || strings.Contains(a, "secret") {
			t.Fatalf("connection options must come from the .rdp file only: %q", got)
		}
	}
}

func TestFreeRDPArgsDrives(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	mk := func(name string) string {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(p, 0o700); err != nil {
			t.Fatal(err)
		}
		return p
	}
	drop := mk("Privsock Transferts")
	docs := mk("My Docs")
	other := mk("other")
	file := filepath.Join(root, "file.txt")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s := baseSettings()
	s.RDPDropFolder = true
	s.RDPDropDir = drop
	s.RDPDrives = []store.Drive{
		{Name: `  a:b<c>"d/e\f|g,h  `, Path: docs}, // characters FreeRDP cannot use
		{Name: "TRANSFERTS", Path: other},          // case-insensitive clash with the exchange folder
		{Name: "", Path: other},                    // no name
		{Name: "NoPath", Path: ""},                 // no path
		{Name: "File", Path: file},                 // not a directory
		{Name: "Comma", Path: other + ",x"},        // a comma ends FreeRDP's path
		{Name: "Other", Path: other},
	}
	var drives []string
	for _, a := range mustArgs(t, s, pamTarget()) {
		if strings.HasPrefix(a, "/drive:") {
			drives = append(drives, a)
		}
	}
	want := []string{
		"/drive:" + store.DropDriveName + "," + drop,
		"/drive:a_b_c__d_e_f_g_h," + docs,
		"/drive:Other," + other,
	}
	if !reflect.DeepEqual(drives, want) {
		t.Fatalf("drives:\n got %q\nwant %q", drives, want)
	}

	// The exchange folder alone, when it does not exist yet, is skipped.
	s.RDPDrives = nil
	s.RDPDropDir = filepath.Join(root, "missing")
	if got := RedirectedDrives(s); len(got) != 0 {
		t.Fatalf("missing exchange folder redirected: %v", got)
	}
	// Exchange folder disabled, no folder: nothing redirected.
	s.RDPDropDir = drop
	s.RDPDropFolder = false
	if got := RedirectedDrives(s); len(got) != 0 {
		t.Fatalf("disabled exchange folder redirected: %v", got)
	}
}

// Values coming from the portal, a local entry or the settings are passed as
// single argv elements (no shell): hostile characters cannot split them into
// extra options.
func TestFreeRDPArgsHostileValues(t *testing.T) {
	t.Parallel()
	hostile := []string{
		`O'Brien; rm -rf / #`,
		`admin" /cert:ignore "`,
		"evil\n/cert:ignore",
		"$(touch /tmp/pwned) `id` | & > <",
	}
	for _, h := range hostile {
		user := RDPConnectionString(RDPConnectionParams{Identity: "john@acme", Subdomain: "acme", Address: "srv", TargetUser: h, MFACaching: true})
		tg := RDPTarget{Title: h, Gateway: "gw", Username: user, Password: h}
		got := mustArgs(t, baseSettings(), tg)
		for _, want := range []string{"/u:" + user, "/p:" + h, "/t:" + h} {
			if !slices.Contains(got, want) {
				t.Errorf("%q not passed as a single argument: %q", want, got)
			}
		}
		if slices.Contains(got, "/cert:ignore") {
			t.Errorf("injected option accepted: %q", got)
		}
	}
}

func TestLastLinesHidesPassword(t *testing.T) {
	t.Parallel()
	logs := "starting\n[ERROR] cmdline: sdl-freerdp /v:gw /u:x /p:SuperSecret\nline a\nline b\n"
	got := lastLines(logs, 12)
	if strings.Contains(got, "SuperSecret") || strings.Contains(got, "/p:") {
		t.Fatalf("password leaked in client output: %q", got)
	}
	if got != "starting\nline a\nline b" {
		t.Fatalf("lastLines = %q", got)
	}
	if got := lastLines("1\n2\n3\n4\n", 2); got != "3\n4" {
		t.Fatalf("tail = %q", got)
	}
}

func TestTailBuffer(t *testing.T) {
	t.Parallel()
	var b tailBuffer
	chunk := strings.Repeat("x", 1000) + "\n"
	for i := 0; i < 40; i++ {
		_, _ = b.Write([]byte(chunk))
	}
	_, _ = b.Write([]byte("END\n"))
	out := b.String()
	if len(out) > 16384 {
		t.Fatalf("buffer not bounded: %d bytes", len(out))
	}
	if !strings.HasSuffix(out, "END\n") {
		t.Fatal("the latest output must be kept")
	}
}

func TestGatewayOptionHasNoSecret(t *testing.T) {
	t.Parallel()
	opt := GatewayOption("acme.rdp.example.cloud")
	if opt != "/gateway:g:acme.rdp.example.cloud,u:secureaccess@cyberark,p:cyberark,access-token:secureaccess,type:http" {
		t.Fatalf("gateway option = %q", opt)
	}
}

func TestRDPConnectionStringVariants(t *testing.T) {
	t.Parallel()
	base := RDPConnectionParams{Identity: "john@acme", Subdomain: "acme", Address: "srv.CORP.local"}
	cases := []struct {
		name string
		edit func(*RDPConnectionParams)
		want string
	}{
		{"zsp, FQDN in domain (case-insensitive)", func(p *RDPConnectionParams) { p.Domain = "corp.LOCAL" }, "secureaccess /i john@acme /s acme /a srv.CORP.local"},
		{"zsp, other domain", func(p *RDPConnectionParams) { p.Domain = "other" }, "secureaccess /i john@acme /s acme /a srv.CORP.local /d other"},
		{"zsp ignores vaulted-only fields", func(p *RDPConnectionParams) { p.Port, p.AccountID, p.Elevate = 3390, "1_2", true }, "secureaccess /i john@acme /s acme /a srv.CORP.local"},
		{"vaulted, default port omitted", func(p *RDPConnectionParams) { p.TargetUser, p.Port = "adm", 3389 }, "secureaccess /i john@acme /s acme /a srv.CORP.local /u adm"},
		{"vaulted, custom port, domain always", func(p *RDPConnectionParams) {
			p.TargetUser, p.Port, p.Domain = "adm", 3390, "corp.local"
		}, "secureaccess /i john@acme /s acme /a srv.CORP.local /u adm /d corp.local /p 3390"},
		{"network and MFA caching", func(p *RDPConnectionParams) { p.Network, p.MFACaching = "aws", true }, "secureaccess /i john@acme /s acme /a srv.CORP.local /n aws /m"},
		{"zsp, domain not needed, MFA caching", func(p *RDPConnectionParams) {
			p.Address, p.Domain, p.MFACaching = "srv01.corp.local", "corp.local", true
		}, "secureaccess /i john@acme /s acme /a srv01.corp.local /m"},
		{"zsp, short name, domain and network", func(p *RDPConnectionParams) { p.Address, p.Domain, p.Network = "i-0127", "local", "aws" }, "secureaccess /i john@acme /s acme /a i-0127 /d local /n aws"},
		{"vaulted, every field", func(p *RDPConnectionParams) {
			p.Address, p.TargetUser, p.Domain, p.AccountID, p.Elevate, p.MFACaching = "srv01", "Administrator", "corp", "12_34", true, true
		}, "secureaccess /i john@acme /s acme /a srv01 /u Administrator /d corp /v 12_34 /e /m"},
	}
	for _, c := range cases {
		p := base
		c.edit(&p)
		if got := RDPConnectionString(p); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
}

func TestKeyboardArgAndLayouts(t *testing.T) {
	t.Parallel()
	cases := []struct {
		layout  uint32
		unicode bool
		want    string
	}{
		{0, false, ""},
		{0, true, "/kbd:unicode:on"},
		{0x40C, false, "/kbd:layout:0x0000040C"},
		{0x20409, true, "/kbd:layout:0x00020409,unicode:on"},
	}
	for _, c := range cases {
		if got := KeyboardArg(c.layout, c.unicode); got != c.want {
			t.Errorf("KeyboardArg(%#x, %v) = %q, want %q", c.layout, c.unicode, got, c.want)
		}
	}
	for in, want := range map[string]uint32{
		"0x0000040C": 0x40C, "0X0000040c": 0x40C, " 0000080c ": 0x80C, "00020409": 0x20409,
		"": 0, "none": 0, "0x": 0, "zz": 0, "-1": 0, "0x100000000": 0,
	} {
		if got := ParseKeyboardLayout(in); got != want {
			t.Errorf("ParseKeyboardLayout(%q) = %#x, want %#x", in, got, want)
		}
	}
	for cfg, want := range map[string]uint32{"none": 0, "0x00000407": 0x407, "garbage": 0} {
		s := baseSettings()
		s.RDPKeyboardLayout = cfg
		if got := AnnouncedKeyboardLayout(s); got != want {
			t.Errorf("AnnouncedKeyboardLayout(%q) = %#x, want %#x", cfg, got, want)
		}
	}
	// Every layout detected from the local system can be selected in the settings.
	offered := map[uint32]bool{}
	for _, l := range KeyboardLayouts() {
		if offered[l.ID] {
			t.Errorf("duplicate layout %#x", l.ID)
		}
		offered[l.ID] = true
		if l.Name == "" {
			t.Errorf("layout %#x has no name", l.ID)
		}
	}
	for name, id := range macLayouts {
		if !offered[id] && id != 0x1809 { // Irish: announced, not offered
			t.Errorf("macOS layout %q (%#x) not offered in the settings", name, id)
		}
	}
	for name, id := range xkbLayouts {
		if !offered[id] && id != 0x1809 {
			t.Errorf("X layout %q (%#x) not offered in the settings", name, id)
		}
	}
}

// Not parallel: switches the global language.
func TestKeyboardLayoutNamesTranslated(t *testing.T) {
	defer i18n.Set("fr")
	i18n.Set("fr")
	fr := KeyboardLayouts()
	i18n.Set("en")
	en := KeyboardLayouts()
	if fr[0].Name != "Français (France)" {
		t.Fatalf("source name = %q", fr[0].Name)
	}
	translated := 0
	for i := range fr {
		if fr[i].ID != en[i].ID {
			t.Fatal("layout order depends on the language")
		}
		if fr[i].Name != en[i].Name {
			translated++
		}
	}
	if translated == 0 {
		t.Fatal("no layout name translated in English")
	}
}

func TestSSHAndDBStrings(t *testing.T) {
	t.Parallel()
	if got := SSHConnectionUser("u@x.1", "acme", "", "h", 22, ""); got != "u@x.1#acme@h" {
		t.Errorf("port 22 must be omitted: %q", got)
	}
	if got := SSHConnectionUser("u@x.1", "acme", "", "h", 0, "net"); got != "u@x.1#acme@h#net" {
		t.Errorf("network: %q", got)
	}
	if got := SSHConnectionUser("u@x.1", "acme", "ec2-user", "10.0.0.1", 0, ""); got != "u@x.1#acme@ec2-user@10.0.0.1" {
		t.Errorf("target user: %q", got)
	}
	if got := SSHConnectionUser("u@x.1", "acme", "root", "srv", 2222, "aws-net"); got != "u@x.1#acme@root@srv:2222#aws-net" {
		t.Errorf("all parts: %q", got)
	}
	if gw := SSHGateway("acme", "example.cloud"); gw != "acme.ssh.example.cloud" {
		t.Errorf("gateway %q", gw)
	}
	if SSHGatewayPort != 22 {
		t.Errorf("SSHGatewayPort = %d", SSHGatewayPort)
	}
	if DBProxyPort != 5432 {
		t.Errorf("DBProxyPort = %d", DBProxyPort)
	}
	if got := DBProxy("acme", "example.cloud"); got != "acme.postgres.example.cloud" {
		t.Errorf("DBProxy = %q", got)
	}
	if got := DBConnectionUser("u@x.1", "acme", "", "db", "net"); got != "u@x.1#acme@db#net" {
		t.Errorf("DBConnectionUser = %q", got)
	}
	if got := DBConnectionUser("u@x.1", "acme", "app", "db.corp", "aws"); got != "u@x.1#acme@app@db.corp#aws" {
		t.Errorf("DBConnectionUser with account = %q", got)
	}
	if got := DBConnectionUser("u@x.1", "acme", "", "db.corp", ""); got != "u@x.1#acme@db.corp" {
		t.Errorf("DBConnectionUser alone = %q", got)
	}
}

func TestSplitArgsEdgeCases(t *testing.T) {
	t.Parallel()
	cases := map[string][]string{
		"":                        nil,
		"   \t\n ":                nil,
		`a  b`:                    {"a", "b"},
		"a\tb\nc":                 {"a", "b", "c"},
		`""`:                      {""},
		`a"b c"d`:                 {"ab cd"},
		`"it's" 'say "hi"'`:       {"it's", `say "hi"`},
		`/drive:x,"C:\My Dir"`:    {`/drive:x,C:\My Dir`},
		`--title '{title}' {ssh}`: {"--title", "{title}", "{ssh}"},
		`/sound /drive:home,"/Users/John Doe" 'a b'  c`: {"/sound", "/drive:home,/Users/John Doe", "a b", "c"},
	}
	for in, want := range cases {
		got, err := SplitArgs(in)
		if err != nil {
			t.Errorf("SplitArgs(%q): %v", in, err)
			continue
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("SplitArgs(%q) = %q, want %q", in, got, want)
		}
	}
	for _, bad := range []string{`'open`, `a "b`, `"`} {
		if _, err := SplitArgs(bad); err == nil {
			t.Errorf("SplitArgs(%q) must fail", bad)
		}
	}
}

func TestExpand(t *testing.T) {
	t.Parallel()
	got := Expand("{subdomain}.rdp.{platformDomain}/{unknown}", map[string]string{"subdomain": "acme", "platformDomain": "example.cloud"})
	if got != "acme.rdp.example.cloud/{unknown}" {
		t.Fatalf("Expand = %q", got)
	}
}

func TestShellQuoteSafeForShell(t *testing.T) {
	t.Parallel()
	inputs := []string{
		"", "plain", "a b", "it's", `"double"`, `back\slash`, "$HOME", "`id`", "$(id)",
		"a;b", "a&&b", "a|b", "a>b", "a<b", "*", "?", "[x]", "{a,b}", "~", "!", "#c",
		"john@acme#sub@root@srv:2222#net@acme.ssh.example.cloud", "new\nline", "tab\there",
		"'; rm -rf / #",
	}
	if got := ShellQuote("a#b@c"); got != "'a#b@c'" {
		t.Errorf("ShellQuote(a#b@c) = %s", got)
	}
	if got := ShellQuote("it's"); got != `'it'\''s'` {
		t.Errorf("ShellQuote(it's) = %s", got)
	}
	for _, in := range inputs {
		q := ShellQuote(in)
		if in != "" && q == in && strings.ContainsAny(in, " \t\n'\"\\$`;&|<>*?[]{}~!#@()") {
			t.Errorf("ShellQuote(%q) left a special character unquoted", in)
		}
	}
	if runtime.GOOS == "windows" {
		return
	}
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no POSIX shell")
	}
	// Round trip through a real shell: each value must come back unchanged as one word.
	for _, in := range inputs {
		out, err := exec.Command(sh, "-c", "printf '%s|' "+ShellQuote(in)).Output()
		if err != nil {
			t.Errorf("sh failed for %q: %v", in, err)
			continue
		}
		if string(out) != in+"|" {
			t.Errorf("shell round trip of %q gave %q", in, out)
		}
	}
}

func TestWriteSecretFile(t *testing.T) {
	t.Parallel()
	path, err := WriteSecretFile("pam_test_*", "KEY-MATERIAL", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Remove(path) })
	raw, err := os.ReadFile(path)
	if err != nil || string(raw) != "KEY-MATERIAL" {
		t.Fatalf("content = %q, %v", raw, err)
	}
	if runtime.GOOS != "windows" {
		info, _ := os.Stat(path)
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Fatalf("secret file mode %o, want 600", perm)
		}
	}

	short, err := WriteSecretFile("pam_test_*", "x", 20*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(short); os.IsNotExist(err) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("secret file not removed after its TTL")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestFindFreeRDPCustomPath(t *testing.T) {
	t.Parallel()
	exe := filepath.Join(t.TempDir(), "my-freerdp")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if got, err := FindFreeRDP(exe); err != nil || got != exe {
		t.Fatalf("FindFreeRDP(custom) = %q, %v", got, err)
	}
	if _, err := FindFreeRDP(filepath.Join(t.TempDir(), "absent-freerdp")); err == nil {
		t.Fatal("a missing custom client must be reported")
	}
}

// fakeTerminal writes a script that records its arguments, one per line.
func fakeTerminal(t *testing.T) (script, out string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell script")
	}
	dir := t.TempDir()
	out = filepath.Join(dir, "argv.txt")
	script = filepath.Join(dir, "term")
	body := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + ShellQuote(out+".tmp") + " && mv " + ShellQuote(out+".tmp") + " " + ShellQuote(out) + "\n"
	if err := os.WriteFile(script, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	return script, out
}

func waitFile(t *testing.T, path string) string {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if raw, err := os.ReadFile(path); err == nil {
			return string(raw)
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("%s never written", path)
	return ""
}

func TestLaunchExternalSSHCustomTerminal(t *testing.T) {
	t.Parallel()
	script, out := fakeTerminal(t)
	title := `srv "01"; rm -rf ~ $(id)`
	connUser := "john@acme#acme@root@srv:2222#net"
	tpl := "'" + script + "' --title '{title}' -- {ssh}"
	if err := LaunchExternalSSH("/usr/bin/ssh", tpl, title, "PRIVATE-KEY", connUser, "acme.ssh.example.cloud", SSHGatewayPort); err != nil {
		t.Fatal(err)
	}
	argv := strings.Split(strings.TrimSuffix(waitFile(t, out), "\n"), "\n")
	if len(argv) != 11 {
		t.Fatalf("argv = %q", argv)
	}
	keyPath := argv[5]
	want := []string{"--title", title, "--", "/usr/bin/ssh", "-i", keyPath, "-o", "IdentitiesOnly=yes", "-p", "22", connUser + "@acme.ssh.example.cloud"}
	if !reflect.DeepEqual(argv, want) {
		t.Fatalf("terminal argv:\n got %q\nwant %q", argv, want)
	}
	t.Cleanup(func() { os.Remove(keyPath) })
	raw, err := os.ReadFile(keyPath)
	if err != nil || string(raw) != "PRIVATE-KEY" {
		t.Fatalf("key file = %q, %v", raw, err)
	}
	if info, _ := os.Stat(keyPath); info.Mode().Perm() != 0o600 {
		t.Fatalf("key file mode %o", info.Mode().Perm())
	}
	if strings.Contains(strings.Join(argv, " "), "PRIVATE-KEY") {
		t.Fatal("key material on the command line")
	}
}

func TestLaunchExternalSSHDefaultsAndErrors(t *testing.T) {
	t.Parallel()
	script, out := fakeTerminal(t)
	// Empty ssh path: "ssh" is used.
	if err := LaunchExternalSSH("", "'"+script+"' {ssh}", "t", "k", "u", "gw", SSHGatewayPort); err != nil {
		t.Fatal(err)
	}
	argv := strings.Split(strings.TrimSuffix(waitFile(t, out), "\n"), "\n")
	if argv[0] != "ssh" || argv[len(argv)-1] != "u@gw" {
		t.Fatalf("argv = %q", argv)
	}
	t.Cleanup(func() { os.Remove(argv[2]) })

	if err := LaunchExternalSSH("ssh", "   ", "t", "k", "u", "gw", SSHGatewayPort); err == nil {
		t.Fatal("blank terminal command must be reported")
	}
	if err := LaunchExternalSSH("ssh", `"unterminated {ssh}`, "t", "k", "u", "gw", SSHGatewayPort); err == nil {
		t.Fatal("unterminated quote must be reported")
	}
}

func TestProcessesLifecycle(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell")
	}
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no POSIX shell")
	}
	var mu sync.Mutex
	changes := 0
	exits := make(chan ExitInfo, 1)
	p := NewProcesses(func() { mu.Lock(); changes++; mu.Unlock() }, func(e ExitInfo) { exits <- e })
	cleaned := make(chan struct{})
	err = p.Start("s1", "c1", "srv", "rdp", "target", sh,
		[]string{"-c", "echo connecting; echo 'cmd: /v:gw /p:TopSecret'; echo failed >&2; exit 3"},
		func() { close(cleaned) })
	if err != nil {
		t.Fatal(err)
	}
	select {
	case e := <-exits:
		if e.ID != "s1" || e.Name != "srv" || e.ExitCode != 3 {
			t.Fatalf("exit info %+v", e)
		}
		if strings.Contains(e.Output, "TopSecret") {
			t.Fatalf("password surfaced in the exit output: %q", e.Output)
		}
		if !strings.Contains(e.Output, "connecting") || !strings.Contains(e.Output, "failed") {
			t.Fatalf("client output lost: %q", e.Output)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("exit not reported")
	}
	select {
	case <-cleaned:
	case <-time.After(5 * time.Second):
		t.Fatal("cleanup not called")
	}
	if err := p.Kill("unknown"); err == nil {
		t.Fatal("killing an unknown session must fail")
	}

	// Start failure: the cleanup still runs and nothing is tracked.
	called := false
	if err := p.Start("s2", "c2", "x", "rdp", "t", filepath.Join(t.TempDir(), "absent"), nil, func() { called = true }); err == nil || !called {
		t.Fatalf("start failure: err=%v cleanup=%v", err, called)
	}
	deadline := time.Now().Add(5 * time.Second)
	for len(p.List()) != 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if n := len(p.List()); n != 0 {
		t.Fatalf("%d sessions still tracked", n)
	}
}

func TestProcessesKill(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX sleep")
	}
	sleep, err := exec.LookPath("sleep")
	if err != nil {
		t.Skip("no sleep binary")
	}
	exits := make(chan ExitInfo, 1)
	p := NewProcesses(func() {}, func(e ExitInfo) { exits <- e })
	if err := p.Start("s1", "c1", "srv", "rdp", "t", sleep, []string{"30"}, nil); err != nil {
		t.Fatal(err)
	}
	list := p.List()
	if len(list) != 1 || list[0].PID == 0 || list[0].ConnectionID != "c1" {
		t.Fatalf("List = %+v", list)
	}
	if err := p.Kill("s1"); err != nil {
		t.Fatal(err)
	}
	select {
	case e := <-exits:
		if e.ExitCode == 0 {
			t.Fatalf("killed process reported success: %+v", e)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("killed process not reported")
	}
}

func hasPrefix(list []string, prefix string) bool {
	for _, a := range list {
		if strings.HasPrefix(a, prefix) {
			return true
		}
	}
	return false
}
