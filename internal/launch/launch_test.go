package launch

import (
	"reflect"
	"strings"
	"testing"

	"sia-desktop-manager/internal/store"
)

func TestSSHConnectionUser(t *testing.T) {
	cases := []struct {
		targetUser, address, network string
		port                         int
		want                         string
	}{
		{"ec2-user", "10.0.0.1", "", 0, "john@cyberark.cloud.1#acme@ec2-user@10.0.0.1"},
		{"", "10.0.0.1", "", 22, "john@cyberark.cloud.1#acme@10.0.0.1"},
		{"root", "srv", "aws-net", 2222, "john@cyberark.cloud.1#acme@root@srv:2222#aws-net"},
	}
	for _, c := range cases {
		got := SSHConnectionUser("john@cyberark.cloud.1", "acme", c.targetUser, c.address, c.port, c.network)
		if got != c.want {
			t.Errorf("got %q want %q", got, c.want)
		}
	}
	if gw := SSHGateway("acme", "cyberark.cloud"); gw != "acme.ssh.cyberark.cloud" {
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
	zsp := RDPConnectionString(RDPConnectionParams{Identity: "john@acme.cyberark.cloud", Subdomain: "acme", Address: "srv01.corp.local", Domain: "corp.local", MFACaching: true})
	if zsp != "secureaccess /i john@acme.cyberark.cloud /s acme /a srv01.corp.local /m" {
		t.Errorf("zsp: %q", zsp)
	}
	aws := RDPConnectionString(RDPConnectionParams{Identity: "john@acme.cyberark.cloud", Subdomain: "acme", Address: "i-0127", Domain: "local", Network: "aws"})
	if aws != "secureaccess /i john@acme.cyberark.cloud /s acme /a i-0127 /d local /n aws" {
		t.Errorf("aws: %q", aws)
	}
	vaulted := RDPConnectionString(RDPConnectionParams{Identity: "john@acme.cyberark.cloud", Subdomain: "acme", Address: "srv01", TargetUser: "Administrator", Domain: "corp", AccountID: "12_34", Elevate: true, MFACaching: true})
	if vaulted != "secureaccess /i john@acme.cyberark.cloud /s acme /a srv01 /u Administrator /d corp /v 12_34 /e /m" {
		t.Errorf("vaulted: %q", vaulted)
	}
}

func TestBuildFreeRDPArgs(t *testing.T) {
	s := store.DefaultSettings()
	s.FreeRDPExtraArgs = "/sound"
	gw := Expand(s.RDPGatewayHost, map[string]string{"subdomain": "acme", "platformDomain": "cyberark.cloud"})
	args, err := BuildFreeRDPArgs(s, RDPTarget{Title: "srv01", Gateway: gw, Username: "secureaccess /i j /s acme /a srv01 /m", Password: "pw"})
	if err != nil {
		t.Fatal(err)
	}
	if !contains(args, "/u:secureaccess /i j /s acme /a srv01 /m") {
		t.Errorf("username must be a single argument: %q", args)
	}
	joined := strings.Join(args, " ")
	for _, want := range []string{"/v:acme.rdp.cyberark.cloud", "/gateway:g:acme.rdp.cyberark.cloud,u:secureaccess@cyberark,p:cyberark,access-token:secureaccess,type:http", "/p:pw", "/size:1600x900", "/sound", "/sec:tls", "/gfx:RFX,progressive", "+fonts", "+window-drag", "+menu-anims", "+aero", "/tls:enforce:1.2"} {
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
