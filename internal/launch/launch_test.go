package launch

import (
	"errors"
	"os"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// The gateway comes from the settings' template; extra arguments come last.
// The whole argv is compared (baseSettings: no local keyboard layout nor
// exchange folder read from the computer running the tests).
func TestBuildFreeRDPArgs(t *testing.T) {
	t.Parallel()
	s := baseSettings()
	s.FreeRDPExtraArgs = "/sound"
	tg := pamTarget()
	tg.Gateway = Expand(s.RDPGatewayHost, map[string]string{"subdomain": "acme", "platformDomain": "example.cloud"})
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
		"/sound",
	}
	if got := mustArgs(t, s, tg); !reflect.DeepEqual(got, want) {
		t.Fatalf("args:\n got %q\nwant %q", got, want)
	}

	// The .rdp file of the platform, full screen: no connection option of ours.
	s.FreeRDPExtraArgs = ""
	s.RDPFullscreen = true
	want = []string{
		"/tmp/x.rdp",
		"/f",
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
	if got := mustArgs(t, s, RDPTarget{RDPFile: "/tmp/x.rdp"}); !reflect.DeepEqual(got, want) {
		t.Fatalf("rdp file args:\n got %q\nwant %q", got, want)
	}
}

// The layout announced to the server (external client: no Unicode input).
func TestKeyboardLayoutArg(t *testing.T) {
	t.Parallel()
	s := baseSettings()
	s.RDPKeyboardLayout = "0x00000809"
	got := mustArgs(t, s, pamTarget())
	if i := slices.Index(got, "/kbd:layout:0x00000809"); i < 0 || got[i-1] != "/t:srv01" {
		t.Fatalf("layout not announced after the title: %q", got)
	}
	if hasPrefix(got, "/kbd:unicode") || slices.Contains(got, "/kbd:layout:0x00000809,unicode:on") {
		t.Fatalf("unicode input for the external client: %q", got)
	}
}

// Through a network proxy, FreeRDP gets the local relay (/proxy:), right
// after the connection options.
func TestBuildFreeRDPArgsProxy(t *testing.T) {
	t.Parallel()
	tg := pamTarget()
	tg.Proxy = "http://127.0.0.1:40000"
	got := mustArgs(t, baseSettings(), tg)
	if i := slices.Index(got, "/proxy:http://127.0.0.1:40000"); i != 5 || got[4] != "/sec:tls" {
		t.Fatalf("/proxy misplaced in %q", got)
	}
	if got := mustArgs(t, baseSettings(), pamTarget()); hasPrefix(got, "/proxy") {
		t.Fatalf("unexpected /proxy in %q", got)
	}
}

func TestMySQLProxy(t *testing.T) {
	if MySQLProxy("acme", "example.cloud") != "acme.mysql.example.cloud" || MySQLProxyPort != 3306 {
		t.Fatal(MySQLProxy("acme", "example.cloud"))
	}
}

// The mysql command line for each TLS setting: verified (default), not
// verified, and no TLS (development) without the clear text password.
func TestMySQLCommand(t *testing.T) {
	const tail = "--enable-cleartext-plugin"
	for _, c := range []struct {
		name string
		opts MySQLOptions
		want string
	}{
		{"default", MySQLOptions{Database: "shop"}, "mysql --host=h --port=3306 --user=john#acme@db " + tail + " --ssl-mode=VERIFY_IDENTITY --database=shop"},
		{"verify-full", MySQLOptions{SSLMode: "verify-full"}, "mysql --host=h --port=3306 --user=john#acme@db " + tail + " --ssl-mode=VERIFY_IDENTITY"},
		{"require", MySQLOptions{SSLMode: "require"}, "mysql --host=h --port=3306 --user=john#acme@db " + tail + " --ssl-mode=REQUIRED"},
		{"disable", MySQLOptions{SSLMode: "disable", Port: 33306, Database: "db"}, "mysql --host=h --port=33306 --user=john#acme@db --database=db"},
		{"forwarded", MySQLOptions{Port: 40001, Forwarded: true}, "mysql --host=h --port=40001 --user=john#acme@db " + tail + " --ssl-mode=VERIFY_CA"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := strings.Join(MySQLCommand("mysql", "h", "john#acme@db", c.opts), " "); got != c.want {
				t.Fatalf("command\n%s\nwant\n%s", got, c.want)
			}
		})
	}
}

func TestOracleConnect(t *testing.T) {
	if got, want := OracleConnect("tcps", "acme.oracle.example", OracleProxyPort, `al"ice#acme@db`, "S"), `"alice#acme@db"@tcps://acme.oracle.example:2484/S`; got != want {
		t.Fatalf("%s, want %s", got, want)
	}
	if got, want := OracleConnect("tcp", "127.0.0.1", 1521, "shop", "FREEPDB1"), `"shop"@tcp://127.0.0.1:1521/FREEPDB1`; got != want {
		t.Fatalf("%s, want %s", got, want)
	}
}

// The gateway splits the connection string on blanks: a value with a blank
// (cut, or a field of its own) or starting with "/" is refused.
func TestRDPConnectionParamsValidate(t *testing.T) {
	t.Parallel()
	ok := RDPConnectionParams{Identity: "john@acme", Subdomain: "acme", Address: "srv01.corp.local", TargetUser: "adm", Domain: "corp",
		Network: "aws-net", AccountID: "12_34", Port: 3390, Elevate: true, MFACaching: true}
	if err := ok.Validate(); err != nil {
		t.Fatalf("valid params refused: %v", err)
	}
	if err := (RDPConnectionParams{Identity: "john@acme", Subdomain: "acme", Address: "10.0.0.1"}).Validate(); err != nil {
		t.Fatalf("ZSP params refused: %v", err)
	}
	for name, edit := range map[string]func(*RDPConnectionParams){
		"user with a space":     func(p *RDPConnectionParams) { p.TargetUser = "John Smith" },
		"address injects /a":    func(p *RDPConnectionParams) { p.Address = "x /a other" },
		"domain with a tab":     func(p *RDPConnectionParams) { p.Domain = "corp\tlocal" },
		"network with newline":  func(p *RDPConnectionParams) { p.Network = "net\n/m" },
		"network is a field":    func(p *RDPConnectionParams) { p.Network = "/e" },
		"user is a field":       func(p *RDPConnectionParams) { p.TargetUser = "/m" },
		"account ID with space": func(p *RDPConnectionParams) { p.AccountID = "12 /e" },
		"identity with space":   func(p *RDPConnectionParams) { p.Identity = "john@acme /s other" },
		"subdomain with nbsp":   func(p *RDPConnectionParams) { p.Subdomain = "acme\u00a0x" },
	} {
		p := ok
		edit(&p)
		if err := p.Validate(); err == nil {
			t.Errorf("%s: accepted (%q)", name, RDPConnectionString(p))
		}
	}
}

// The terminal command of each system, without starting anything.
func TestTerminalCommand(t *testing.T) {
	t.Parallel()
	ssh := []string{"ssh", "-i", "/tmp/k", "-o", `ProxyCommand="/app/priv sock" --privsock-connect 127.0.0.1:1 %h:%p`, "u;x@gw"}
	only := func(names ...string) func(string) (string, error) {
		return func(name string) (string, error) {
			if slices.Contains(names, name) {
				return "/usr/bin/" + name, nil
			}
			return "", errors.New("not found")
		}
	}
	check := func(name string, got []string, err error, want []string) {
		t.Helper()
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s:\n got %q, %v\nwant %q", name, got, err, want)
		}
	}

	got, err := terminalCommand("darwin", only(), "", "t", []string{"ssh", `a"b`, `c\d`, "u@gw"})
	check("macOS", got, err, []string{"osascript", "-e", "tell application \"Terminal\"\n\tactivate\n\tdo script \"ssh 'a\\\"b' 'c\\\\d' 'u@gw'\"\nend tell"})

	got, err = terminalCommand("windows", only("wt.exe"), "", "srv; calc", ssh)
	check("Windows Terminal", got, err, []string{"/usr/bin/wt.exe", "new-tab", "--title", `srv\; calc`,
		"ssh", "-i", "/tmp/k", "-o", `ProxyCommand="/app/priv sock" --privsock-connect 127.0.0.1:1 %h:%p`, `u\;x@gw`})
	got, err = terminalCommand("windows", only(), "", "srv; calc", ssh)
	check("Windows console", got, err, append([]string{"cmd.exe", "/c", "start", ""}, ssh...))

	got, err = terminalCommand("linux", only("xterm", "konsole", "kitty"), "", "srv", []string{"ssh", "u@gw"})
	check("Linux: konsole before kitty and xterm", got, err, []string{"/usr/bin/konsole", "-e", "ssh", "u@gw"})
	got, err = terminalCommand("linux", only("xterm", "gnome-terminal"), "", "srv", []string{"ssh", "u@gw"})
	check("Linux: gnome-terminal", got, err, []string{"/usr/bin/gnome-terminal", "--title", "srv", "--", "ssh", "u@gw"})
	got, err = terminalCommand("linux", only("xterm"), "", "srv", []string{"ssh", "u@gw"})
	check("Linux: xterm last", got, err, []string{"/usr/bin/xterm", "-T", "srv", "-e", "ssh", "u@gw"})
	got, err = terminalCommand("freebsd", only("x-terminal-emulator", "xterm"), "", "srv", []string{"ssh", "u@gw"})
	check("the system's default first", got, err, []string{"/usr/bin/x-terminal-emulator", "-e", "ssh", "u@gw"})
	if _, err := terminalCommand("linux", only(), "", "srv", ssh); err == nil {
		t.Error("no terminal: error expected")
	}

	// A custom template, on any system.
	got, err = terminalCommand("windows", only("wt.exe"), "myterm --title '{title} (PAM)' -e {ssh}", "srv", []string{"ssh", "u@gw"})
	check("template", got, err, []string{"myterm", "--title", "srv (PAM)", "-e", "ssh", "u@gw"})
	for _, tpl := range []string{"myterm --title {title}", "myterm '{ssh} x'", "   "} {
		if _, err := terminalCommand("linux", only("xterm"), tpl, "srv", ssh); err == nil {
			t.Errorf("template %q: error expected", tpl)
		}
	}
}

// A terminal template without {ssh} is refused, and the key written for it
// is removed at once (not left 2 minutes). Not parallel: TMPDIR.
func TestLaunchExternalSSHWithoutSSHPlaceholder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("TMPDIR")
	}
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	if err := LaunchExternalSSH("ssh", "true --title {title}", "t", "PRIVATE-KEY", "u", "gw", SSHGatewayPort); err == nil {
		t.Fatal("a template without {ssh} was accepted")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("key file left behind: %v", entries)
	}
}
