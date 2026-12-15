package launch

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"privsock/internal/store"
)

func TestSSHConnectionUser(t *testing.T) {
	cases := []struct {
		targetUser, address, network string
		port                         int
		want                         string
	}{
		{"ec2-user", "10.0.0.1", "", 0, "john@example.cloud.1#acme@ec2-user@10.0.0.1"},
		{"", "10.0.0.1", "", 22, "john@example.cloud.1#acme@10.0.0.1"},
		{"root", "srv", "aws-net", 2222, "john@example.cloud.1#acme@root@srv:2222#aws-net"},
	}
	for _, c := range cases {
		got := SSHConnectionUser("john@example.cloud.1", "acme", c.targetUser, c.address, c.port, c.network)
		if got != c.want {
			t.Errorf("got %q want %q", got, c.want)
		}
	}
	if gw := SSHGateway("acme", "example.cloud"); gw != "acme.ssh.example.cloud" {
		t.Errorf("gateway %q", gw)
	}
}

func TestSplitArgs(t *testing.T) {
	got, err := SplitArgs(`/sound /drive:home,"/Users/John Doe" 'a b'  c`)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"/sound", "/drive:home,/Users/John Doe", "a b", "c"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q", got)
	}
	if _, err := SplitArgs(`"open`); err == nil {
		t.Fatal("unterminated quote must fail")
	}
}

func TestRDPConnectionString(t *testing.T) {
	zsp := RDPConnectionString(RDPConnectionParams{Identity: "john@acme.example.cloud", Subdomain: "acme", Address: "srv01.corp.local", Domain: "corp.local", MFACaching: true})
	if zsp != "secureaccess /i john@acme.example.cloud /s acme /a srv01.corp.local /m" {
		t.Errorf("zsp: %q", zsp)
	}
	aws := RDPConnectionString(RDPConnectionParams{Identity: "john@acme.example.cloud", Subdomain: "acme", Address: "i-0127", Domain: "local", Network: "aws"})
	if aws != "secureaccess /i john@acme.example.cloud /s acme /a i-0127 /d local /n aws" {
		t.Errorf("aws: %q", aws)
	}
	vaulted := RDPConnectionString(RDPConnectionParams{Identity: "john@acme.example.cloud", Subdomain: "acme", Address: "srv01", TargetUser: "Administrator", Domain: "corp", AccountID: "12_34", Elevate: true, MFACaching: true})
	if vaulted != "secureaccess /i john@acme.example.cloud /s acme /a srv01 /u Administrator /d corp /v 12_34 /e /m" {
		t.Errorf("vaulted: %q", vaulted)
	}
}

func TestBuildFreeRDPArgs(t *testing.T) {
	s := store.DefaultSettings()
	s.FreeRDPExtraArgs = "/sound"
	gw := Expand(s.RDPGatewayHost, map[string]string{"subdomain": "acme", "platformDomain": "example.cloud"})
	args, err := BuildFreeRDPArgs(s, RDPTarget{Title: "srv01", Gateway: gw, Username: "secureaccess /i j /s acme /a srv01 /m", Password: "pw"})
	if err != nil {
		t.Fatal(err)
	}
	if !contains(args, "/u:secureaccess /i j /s acme /a srv01 /m") {
		t.Errorf("username must be a single argument: %q", args)
	}
	joined := strings.Join(args, " ")
	for _, want := range []string{"/v:acme.rdp.example.cloud", GatewayOption("acme.rdp.example.cloud"), "/p:pw", "/size:1600x900", "/sound", "/sec:tls", "/gfx:RFX,progressive", "+fonts", "+window-drag", "+menu-anims", "+aero", "/tls:enforce:1.2"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in %q", want, joined)
		}
	}

	s.RDPFullscreen = true
	args, _ = BuildFreeRDPArgs(s, RDPTarget{RDPFile: "/tmp/x.rdp"})
	if args[0] != "/tmp/x.rdp" || !contains(args, "/f") || contains(args, "/p:") {
		t.Fatalf("rdp file args %q", args)
	}
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func TestShellQuote(t *testing.T) {
	if got := ShellQuote("a#b@c"); got != "'a#b@c'" {
		t.Errorf("got %s", got)
	}
	if got := ShellQuote("it's"); got != `'it'\''s'` {
		t.Errorf("got %s", got)
	}
}

func TestBuildFreeRDPArgsHiDPI(t *testing.T) {
	s := store.DefaultSettings()
	t2 := RDPTarget{Gateway: "gw", Username: "u", Password: "p", EmbedWidth: 2880, EmbedHeight: 1720, EmbedScale: 200}
	argv, err := BuildFreeRDPArgs(s, t2)
	if err != nil {
		t.Fatal(err)
	}
	args := strings.Join(argv, " ")
	for _, want := range []string{"/size:2880x1720", "/scale-desktop:200", "/scale-device:180"} {
		if !strings.Contains(args, want) {
			t.Errorf("missing %s in %s", want, args)
		}
	}
	t2.EmbedScale = 100
	argv, _ = BuildFreeRDPArgs(s, t2)
	if args := strings.Join(argv, " "); strings.Contains(args, "/scale") {
		t.Errorf("unexpected scaling at 100%%: %s", args)
	}
}

func TestRedirectedDrives(t *testing.T) {
	drop, docs := t.TempDir(), t.TempDir()
	s := store.DefaultSettings()
	s.RDPDropDir = drop
	s.RDPDrives = []store.Drive{
		{Name: "Mes documents", Path: docs},
		{Name: "transferts", Path: docs},                 // duplicate name
		{Name: "Absent", Path: filepath.Join(docs, "x")}, // missing folder
		{Name: "Virgule", Path: docs + ",x"},
	}
	argv, err := BuildFreeRDPArgs(s, RDPTarget{Gateway: "gw", Username: "u", Password: "p"})
	if err != nil {
		t.Fatal(err)
	}
	var drives []string
	for _, a := range argv {
		if strings.HasPrefix(a, "/drive:") {
			drives = append(drives, a)
		}
	}
	want := []string{"/drive:Transferts," + drop, "/drive:Mes_documents," + docs}
	if !reflect.DeepEqual(drives, want) {
		t.Fatalf("drives = %q, want %q", drives, want)
	}
	s.RDPDropFolder = false
	s.RDPDrives = nil
	if got := RedirectedDrives(s); len(got) != 0 {
		t.Fatalf("no drive expected, got %v", got)
	}
}

func TestKeyboardLayoutArg(t *testing.T) {
	s := store.DefaultSettings()
	s.RDPKeyboardLayout = "0x00000809"
	argv, err := BuildFreeRDPArgs(s, RDPTarget{Gateway: "gw", Username: "u", Password: "p"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(argv, " "), "/kbd:layout:0x00000809") {
		t.Fatalf("layout not announced: %q", argv)
	}
	// Embedded engine: Unicode input must be negotiated (characters dropped otherwise).
	argv, _ = BuildFreeRDPArgs(s, RDPTarget{Gateway: "gw", Username: "u", Password: "p", EmbedWidth: 800, EmbedHeight: 600})
	if !strings.Contains(strings.Join(argv, " "), "/kbd:layout:0x00000809,unicode:on") {
		t.Fatalf("unicode input not requested: %q", argv)
	}
	s.RDPKeyboardLayout = "none"
	argv, _ = BuildFreeRDPArgs(s, RDPTarget{Gateway: "gw", Username: "u", Password: "p"})
	if strings.Contains(strings.Join(argv, " "), "/kbd:") {
		t.Fatalf("layout announced although disabled: %q", argv)
	}
	if ParseKeyboardLayout("0000040C") != 0x40C || ParseKeyboardLayout("x") != 0 {
		t.Fatal("ParseKeyboardLayout")
	}
}

func TestDBConnectionUser(t *testing.T) {
	if got := DBConnectionUser("john@example.cloud.1", "acme", "", "db.corp", ""); got != "john@example.cloud.1#acme@db.corp" {
		t.Fatal(got)
	}
	if got := DBConnectionUser("john@example.cloud.1", "acme", "app", "db.corp", "aws"); got != "john@example.cloud.1#acme@app@db.corp#aws" {
		t.Fatal(got)
	}
	if DBProxy("acme", "example.cloud") != "acme.postgres.example.cloud" {
		t.Fatal(DBProxy("acme", "example.cloud"))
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

// Through a network proxy, FreeRDP gets the local relay (/proxy:).
func TestBuildFreeRDPArgsProxy(t *testing.T) {
	s := store.DefaultSettings()
	args, err := BuildFreeRDPArgs(s, RDPTarget{Gateway: "acme.rdp.example", Username: "u", Password: "p", Proxy: "http://127.0.0.1:40000"})
	if err != nil {
		t.Fatal(err)
	}
	if !contains(args, "/proxy:http://127.0.0.1:40000") {
		t.Fatalf("no /proxy in %v", args)
	}
	args, _ = BuildFreeRDPArgs(s, RDPTarget{Gateway: "acme.rdp.example", Username: "u", Password: "p"})
	for _, a := range args {
		if strings.HasPrefix(a, "/proxy") {
			t.Fatalf("unexpected %s", a)
		}
	}
}
