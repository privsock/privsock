package sshterm

import (
	"strings"
	"testing"

	"privsock/internal/netproxy"
)

// Through a network proxy, OpenSSH reaches the gateway with the application
// itself as ProxyCommand (the local relay); directly, no ProxyCommand.
func TestOpenSSHProxyCommand(t *testing.T) {
	old := netproxy.Current()
	t.Cleanup(func() { _ = netproxy.Configure(old) })

	if err := netproxy.Configure(netproxy.Config{Mode: netproxy.ModeManual, URL: "http://proxy.invalid:3128"}); err != nil {
		t.Fatal(err)
	}
	args := strings.Join(OpenSSHArgs("/k", "/kh", "u", "acme.ssh.example.test", 22), "\n")
	if !strings.Contains(args, "ProxyCommand=\"") || !strings.Contains(args, netproxy.ConnectFlag+" 127.0.0.1:") || !strings.HasSuffix(strings.Split(args, "ProxyCommand=")[1], " %h:%p\n-t\nu@acme.ssh.example.test") {
		t.Fatalf("args through a proxy:\n%s", args)
	}

	if err := netproxy.Configure(netproxy.Config{Mode: netproxy.ModeNone}); err != nil {
		t.Fatal(err)
	}
	if args := strings.Join(OpenSSHArgs("/k", "/kh", "u", "acme.ssh.example.test", 22), " "); strings.Contains(args, "ProxyCommand") {
		t.Fatalf("direct args: %s", args)
	}
}
