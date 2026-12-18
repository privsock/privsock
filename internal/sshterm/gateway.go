package sshterm

import (
	"bufio"
	"context"
	"io"
	"log"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"privsock/internal/i18n"
	"privsock/internal/netproxy"
)

// The PAM SSH gateway also answers on port 443, for networks (or proxies)
// that only let HTTPS out. GatewayPort picks the port before a session: the
// first of the ports whose server sends an SSH banner in time, remembered a
// while per gateway and route, so that a blocked port 22 costs its timeout
// once, not at every session.

// probeTimeout bounds the connection and the banner of each port tried (a
// variable for the tests).
var probeTimeout = 6 * time.Second

// gatewayTTL is how long a port found stays chosen.
const gatewayTTL = 30 * time.Minute

// now is the clock of the choices (replaced in the tests).
var now = time.Now

type gatewayChoice struct {
	port int
	at   time.Time
}

var (
	gatewayMu    sync.Mutex
	gatewayPorts = map[string]gatewayChoice{}
)

// gatewayKey: the gateway and the route to it (a proxy changed meanwhile
// may let other ports through).
func gatewayKey(host string, ports []int) string {
	k := strings.ToLower(host) + "|" + netproxy.RouteFor(host, ports[0]).String()
	for _, p := range ports {
		k += "|" + strconv.Itoa(p)
	}
	return k
}

// KnownGatewayPort is the port chosen lately for host (ports[0] when none):
// the connection strings shown to the user.
func KnownGatewayPort(host string, ports ...int) int {
	key := gatewayKey(host, ports) // not under the lock: the route may ask the system
	gatewayMu.Lock()
	defer gatewayMu.Unlock()
	if c, ok := gatewayPorts[key]; ok && now().Sub(c.at) < gatewayTTL {
		return c.port
	}
	return ports[0]
}

// GatewayPort returns the first of ports (in order: 22, then 443) on which
// host answers as an SSH server, through the network proxy when one applies.
// When none does, the error names each port and its failure.
func GatewayPort(host string, ports ...int) (int, error) {
	if len(ports) == 1 {
		return ports[0], nil
	}
	key := gatewayKey(host, ports)
	gatewayMu.Lock()
	c, ok := gatewayPorts[key]
	gatewayMu.Unlock()
	if ok && now().Sub(c.at) < gatewayTTL {
		return c.port, nil
	}
	var failures []string
	for _, port := range ports {
		err := probeSSH(host, port)
		if err == nil {
			if port != ports[0] {
				log.Printf("ssh gateway %s: port %d (%s), not %d", host, port, strings.Join(failures, "; "), ports[0])
			}
			gatewayMu.Lock()
			gatewayPorts[key] = gatewayChoice{port: port, at: now()}
			gatewayMu.Unlock()
			return port, nil
		}
		failures = append(failures, i18n.Tf("ssh.gateway_port_failed", port, err))
	}
	return 0, i18n.Errorf("ssh.gateway_unreachable", host, strings.Join(failures, "; "))
}

// ForgetGatewayPort drops the port chosen for host (the next session tries
// them again).
func ForgetGatewayPort(host string, ports ...int) {
	key := gatewayKey(host, ports)
	gatewayMu.Lock()
	delete(gatewayPorts, key)
	gatewayMu.Unlock()
}

// probeSSH connects to host:port and waits for an SSH banner ("SSH-…",
// possibly after other lines, RFC 4253 §4.2), then closes.
func probeSSH(host string, port int) error {
	ctx, cancel := context.WithTimeout(context.Background(), probeTimeout)
	defer cancel()
	conn, err := netproxy.Dial(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		return err
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	_ = conn.SetReadDeadline(deadline)
	r := bufio.NewReaderSize(conn, 512)
	for range 20 {
		line, err := r.ReadSlice('\n')
		if strings.HasPrefix(string(line), "SSH-") {
			return nil
		}
		if err != nil {
			// Silent, or closed before any banner.
			if ne, ok := err.(net.Error); (ok && ne.Timeout()) || err == io.EOF {
				return i18n.Error("ssh.gateway_no_banner")
			}
			if err == bufio.ErrBufferFull {
				break
			}
			return err
		}
	}
	return i18n.Error("ssh.gateway_not_ssh")
}
