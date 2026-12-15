package netproxy

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"time"
)

// ConnectFlag makes the application's executable a tunnel for OpenSSH
// (ProxyCommand): "privsock --privsock-connect <relay> <host:port>" connects
// to the target through the local relay of the running application and
// copies its standard input and output to it. main handles it before
// anything else.
const ConnectFlag = "--privsock-connect"

// OpenSSHProxyCommand is the ProxyCommand option of an OpenSSH connection to
// host:port ("" when it goes directly): the executable run with ConnectFlag
// and the relay's address, OpenSSH putting the host and port in place of
// %h:%p.
func OpenSSHProxyCommand(host string, port int) string {
	if RouteFor(host, port).Direct() {
		return ""
	}
	r, err := LocalRelay()
	if err != nil {
		return ""
	}
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return fmt.Sprintf(`"%s" %s %s %%h:%%p`, strings.ReplaceAll(exe, `"`, ""), ConnectFlag, r.Addr())
}

// RunConnect is the tunnel of ConnectFlag (args: the relay, the target);
// it returns the process's exit status.
func RunConnect(args []string) int {
	if len(args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: "+ConnectFlag+" <relay host:port> <target host:port>")
		return 2
	}
	relayAddr, target := args[0], args[1]
	if h, _, err := net.SplitHostPort(relayAddr); err != nil || !isLoopback(h) {
		fmt.Fprintln(os.Stderr, "the relay must be local: "+relayAddr)
		return 2
	}
	c, err := net.DialTimeout("tcp", relayAddr, 10*time.Second)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(dialTimeout + 10*time.Second))
	fmt.Fprintf(c, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n\r\n", target, target)
	br := bufio.NewReader(c)
	resp, err := http.ReadResponse(br, &http.Request{Method: http.MethodConnect})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		if len(msg) == 0 {
			msg = []byte(resp.Status)
		}
		fmt.Fprintln(os.Stderr, string(msg))
		return 1
	}
	_ = c.SetDeadline(time.Time{})
	go func() {
		_, _ = io.Copy(c, os.Stdin)
		_ = closeWrite(c)
	}()
	_, _ = io.Copy(os.Stdout, br)
	return 0
}
