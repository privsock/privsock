package app

// SSH and SFTP through a network proxy (manual mode), against a fake HTTP
// CONNECT proxy (internal/testutil/proxytest) that hands the gateway's name
// to the SSH server of the test: the native engine dials through it, OpenSSH
// goes through the application as ProxyCommand (this test binary, see
// init), the local relay, then the proxy.

import (
	"os"
	"slices"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"

	"privsock/internal/i18n"
	"privsock/internal/launch"
	"privsock/internal/netproxy"
	"privsock/internal/sshterm"
	"privsock/internal/testutil/proxytest"
	"privsock/internal/testutil/sshtest"
)

// The test binary stands for the application's executable as OpenSSH's
// ProxyCommand, as main does (before the tests, before TestMain).
func init() {
	if len(os.Args) > 1 && os.Args[1] == netproxy.ConnectFlag {
		os.Exit(netproxy.RunConnect(os.Args[2:]))
	}
}

// gatewayHost is the tenants' SSH gateway (offline session: acme on
// example.test), resolved by the proxy only.
const gatewayHost = "acme.ssh.example.test"

// proxiedGateway runs the SSH gateway behind a proxy (both ports lead to
// it), routes the App through the proxy and keeps the real gateway ports
// (22, then 443).
func proxiedGateway(t *testing.T, pub ssh.PublicKey, o proxytest.Options, so sshtest.Options) (*proxytest.Proxy, *sshtest.Server) {
	t.Helper()
	srv := gatewayServer(t, pub, so)
	o.Backends = map[string]string{gatewayHost + ":22": srv.Addr, gatewayHost + ":443": srv.Addr}
	p := proxytest.Start(t, o)
	withProxy(t, netproxy.Config{Mode: netproxy.ModeManual, URL: p.URL})
	useSSHGateway(t, gatewayHost, launch.SSHGatewayPort, launch.SSHGatewayFallbackPort)
	return p, srv
}

// A terminal through the proxy, with each engine.
func TestSSHThroughProxy(t *testing.T) {
	for _, engine := range engines {
		t.Run(engine, func(t *testing.T) {
			a := newTestApp(t)
			useEngine(t, a, engine)
			keyPEM, pub := sshtest.NewClientKey(t)
			id := sshTarget(t, a, keyPEM)
			p, srv := proxiedGateway(t, pub, proxytest.Options{}, sshtest.Options{})
			log := recordEvents(a)
			if err := a.SSHStart("ssh-1", id, 80, 24); err != nil {
				t.Fatal(err)
			}
			defer a.SSHClose("ssh-1")
			srv.WaitFor(t, "the shell", func() bool { return srv.Shells() == 1 })
			if err := a.SSHWrite("ssh-1", "through the proxy"); err != nil {
				t.Fatal(err)
			}
			log.wait(t, "the echo", func() bool {
				out, _ := log.sshOutput(t, "ssh-1")
				return strings.Contains(out, "welcome") && strings.Contains(out, "through the proxy")
			})
			// The probe, then the session: both through the proxy, on 22.
			if got := p.Targets(); !slices.Equal(got, []string{gatewayHost + ":22", gatewayHost + ":22"}) {
				t.Fatalf("CONNECT targets %v", got)
			}
			info, err := a.GetConnectionInfo(id)
			if err != nil || info.Command != "ssh '"+sshUser+"'@"+gatewayHost {
				t.Fatalf("info %+v %v", info, err)
			}
		})
	}
}

// A file transfer tab through the proxy, with each engine.
func TestSFTPThroughProxy(t *testing.T) {
	for _, engine := range engines {
		t.Run(engine, func(t *testing.T) {
			a := newTestApp(t)
			useEngine(t, a, engine)
			keyPEM, pub := sshtest.NewClientKey(t)
			id := sshTarget(t, a, keyPEM)
			remote := realDir(t)
			writeFile(t, remote+"/file.txt", "remote")
			p, _ := proxiedGateway(t, pub, proxytest.Options{}, sshtest.Options{SFTPDir: remote})
			info, err := a.SFTPOpen("sftp-1", id)
			if err != nil {
				t.Fatal(err)
			}
			defer a.SFTPClose("sftp-1")
			if info.RemoteHome != remote {
				t.Fatalf("remote home %q", info.RemoteHome)
			}
			l, err := a.FilesList("sftp-1", "remote", "")
			if err != nil || names(l.Entries) != "file.txt" {
				t.Fatalf("listing %+v %v", l, err)
			}
			if got := p.Targets(); len(got) != 2 || got[1] != gatewayHost+":22" {
				t.Fatalf("CONNECT targets %v", got)
			}
		})
	}
}

// A proxy refusing port 22 (only HTTPS allowed): the gateway is used on 443,
// shown in the connection info, and the external terminal gets the port
// and the ProxyCommand.
func TestSSHThroughProxyFallback(t *testing.T) {
	for _, engine := range engines {
		t.Run(engine, func(t *testing.T) {
			a := newTestApp(t)
			useEngine(t, a, engine)
			keyPEM, pub := sshtest.NewClientKey(t)
			id := sshTarget(t, a, keyPEM)
			p, srv := proxiedGateway(t, pub, proxytest.Options{Status: map[int]int{22: 403}}, sshtest.Options{})
			if err := a.SSHStart("ssh-1", id, 80, 24); err != nil {
				t.Fatal(err)
			}
			srv.WaitFor(t, "the shell", func() bool { return srv.Shells() == 1 })
			a.SSHClose("ssh-1")
			if got := p.Targets(); !slices.Equal(got, []string{gatewayHost + ":22", gatewayHost + ":443", gatewayHost + ":443"}) {
				t.Fatalf("CONNECT targets %v", got)
			}
			info, err := a.GetConnectionInfo(id)
			if err != nil || info.Port != 443 || info.Command != "ssh -p 443 '"+sshUser+"'@"+gatewayHost {
				t.Fatalf("info %+v %v", info, err)
			}

			if engine != sshterm.EngineNative {
				return
			}
			template, argsFile := fakeTerminal(t)
			useExternalTerminal(t, a, template)
			if _, err := a.ConnectTo(id, "", 0, 0, 100); err != nil {
				t.Fatal(err)
			}
			args := terminalArgs(t, argsFile)
			if port, _ := argAfter(args, "-p", ""); port != "443" {
				t.Fatalf("port %q in %q", port, args)
			}
			relay, err := netproxy.LocalRelay()
			if err != nil {
				t.Fatal(err)
			}
			i := slices.IndexFunc(args, func(s string) bool { return strings.HasPrefix(s, "ProxyCommand=") })
			ok := i > 0 && args[i-1] == "-o"
			pc := ""
			if ok {
				pc = args[i]
			}
			if !ok || !strings.HasSuffix(pc, netproxy.ConnectFlag+" "+relay.Addr()+" %h:%p") {
				t.Fatalf("ProxyCommand %q in %q", pc, args)
			}
		})
	}
}

// A proxy refusing every port: the explicit refusal of each port, at the
// gateway stage; nothing reaches the gateway.
func TestSSHProxyRefusesEverything(t *testing.T) {
	a := newTestApp(t)
	useEngine(t, a, sshterm.EngineNative)
	keyPEM, pub := sshtest.NewClientKey(t)
	id := sshTarget(t, a, keyPEM)
	p, srv := proxiedGateway(t, pub, proxytest.Options{Status: map[int]int{0: 403}}, sshtest.Options{})
	log := recordEvents(a)
	err := a.SSHStart("ssh-1", id, 80, 24)
	for _, port := range []string{"22", "443"} {
		wantErr(t, err, i18n.Tf("netproxy.refused", p.URL, gatewayHost+":"+port, "403 Forbidden"))
	}
	if got := log.stages("ssh-1"); !slices.Equal(got, []string{"credentials", "gateway", "gateway!"}) {
		t.Fatalf("stages %v", got)
	}
	_, err = a.SFTPOpen("sftp-1", id)
	wantErr(t, err, i18n.Tf("netproxy.refused", p.URL, gatewayHost+":443", "403 Forbidden"))
	if srv.Connections() != 0 {
		t.Fatalf("%d connections reached the gateway", srv.Connections())
	}
}
