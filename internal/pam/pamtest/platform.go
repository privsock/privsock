// Package pamtest is a fake PAM platform for the tests: the identity service,
// the access portal, the SSO service (MFA caching secrets), the vault, the
// access requests service and the connector management service of tenants,
// reached by the real SDK clients of internal/pam.
//
// The SDK always sends to https://<subdomain>.<service>.<domain> (port 443),
// but it honours the process-wide proxy address of its configuration: the
// platform is an HTTP CONNECT proxy that terminates TLS with certificates of
// its own authority (added to the SDK's trusted certificates, so certificate
// checks stay on) and routes the requests by host name to the tenants'
// services. Hosts outside the platform's domain are tunnelled only when they
// are loopback addresses (httptest servers of other tests); anything else is
// refused, so no test reaches the network through the SDK.
//
// The SDK configuration is global: Install once per test process (TestMain)
// and do not run the tests that use it in parallel with tests changing it.
package pamtest

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	sdkconfig "github.com/cyberark/idsec-sdk-golang/pkg/config"
)

// DefaultDomain is the platform domain of the tenants (claim platform_domain).
const DefaultDomain = "pam.test"

// Services of a tenant: the first label of their host after the subdomain
// (<subdomain>.<service>.<domain>, the access portal with a dash).
const (
	ServiceIdentity   = "id"
	ServicePortal     = "userportal"
	ServiceSSO        = "dpa"
	ServiceVault      = "privilegecloud"
	ServiceARS        = "uar"
	ServiceConnectors = "connectormanagement"
	ServiceGateway    = "webaccess" // PSM HTML5 gateway (only named in PSMConnect answers)
)

// Platform is the fake PAM platform and its CONNECT proxy.
type Platform struct {
	Domain string

	ln      net.Listener
	srv     *http.Server
	conns   chan net.Conn // TLS connections handed to srv
	caPEM   string
	caCert  *x509.Certificate
	caKey   *ecdsa.PrivateKey
	signKey []byte
	certs   sync.Map // host → *tls.Certificate

	mu      sync.Mutex
	tenants map[string]*Tenant
	calls   []Call
	closed  chan struct{}
	wg      sync.WaitGroup
}

// Call is a request received by the platform.
type Call struct {
	Tenant  string // subdomain
	Service string // Service* constant
	Method  string
	Path    string
	Query   url.Values
	Header  http.Header
	Body    []byte
}

// JSON decodes the body of the call (nil when it is not a JSON object).
func (c Call) JSON() map[string]any {
	var m map[string]any
	_ = json.Unmarshal(c.Body, &m)
	return m
}

// New starts a platform on a free loopback port.
func New() (*Platform, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "pamtest authority"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, err
	}
	ca, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, err
	}
	signKey := make([]byte, 32)
	if _, err := rand.Read(signKey); err != nil {
		return nil, err
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	p := &Platform{
		Domain:  DefaultDomain,
		ln:      ln,
		conns:   make(chan net.Conn),
		caPEM:   string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})),
		caCert:  ca,
		caKey:   key,
		signKey: signKey,
		tenants: map[string]*Tenant{},
		closed:  make(chan struct{}),
	}
	p.srv = &http.Server{Handler: http.HandlerFunc(p.serve), ReadHeaderTimeout: 10 * time.Second}
	p.wg.Add(2)
	go func() {
		defer p.wg.Done()
		_ = p.srv.Serve(chanListener{p})
	}()
	go func() {
		defer p.wg.Done()
		p.acceptLoop()
	}()
	return p, nil
}

// ProxyURL is the address of the platform's proxy (http://127.0.0.1:port).
func (p *Platform) ProxyURL() string { return "http://" + p.ln.Addr().String() }

// CAPEM is the authority of the platform's certificates (PEM).
func (p *Platform) CAPEM() string { return p.caPEM }

// Install points the SDK at the platform (proxy address, trusted authority)
// and returns the function restoring the previous configuration.
func (p *Platform) Install() (restore func()) {
	oldProxy, oldCA := sdkconfig.ProxyAddress(), sdkconfig.TrustedCertificate()
	sdkconfig.SetProxyAddress(p.ProxyURL())
	sdkconfig.SetTrustedCertificate(p.caPEM)
	return func() {
		sdkconfig.SetProxyAddress(oldProxy)
		sdkconfig.SetTrustedCertificate(oldCA)
	}
}

// Close stops the platform.
func (p *Platform) Close() {
	select {
	case <-p.closed:
		return
	default:
	}
	close(p.closed)
	_ = p.ln.Close()
	_ = p.srv.Close()
	p.wg.Wait()
}

// Host is the host name of a tenant's service.
func (p *Platform) Host(subdomain, service string) string {
	sep := "."
	if service == ServicePortal {
		sep = "-"
	}
	return subdomain + sep + service + "." + p.Domain
}

// URL is the https URL of a tenant's service.
func (p *Platform) URL(subdomain, service string) string {
	return "https://" + p.Host(subdomain, service)
}

// Calls returns the requests received for a tenant's service ("" = any),
// in order.
func (p *Platform) Calls(subdomain, service string) []Call {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []Call
	for _, c := range p.calls {
		if (subdomain == "" || c.Tenant == subdomain) && (service == "" || c.Service == service) {
			out = append(out, c)
		}
	}
	return out
}

// ---------------------------------------------------------------- proxy

// chanListener hands the TLS connections terminated by the proxy to the
// HTTP server.
type chanListener struct{ p *Platform }

func (l chanListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.p.conns:
		return c, nil
	case <-l.p.closed:
		return nil, net.ErrClosed
	}
}
func (l chanListener) Close() error   { return nil }
func (l chanListener) Addr() net.Addr { return l.p.ln.Addr() }

func (p *Platform) acceptLoop() {
	for {
		c, err := p.ln.Accept()
		if err != nil {
			return
		}
		p.wg.Add(1)
		go func() {
			defer p.wg.Done()
			p.handleProxy(c)
		}()
	}
}

// handleProxy answers one CONNECT: TLS terminated here for the platform's
// hosts, a raw tunnel to loopback addresses, refused otherwise.
func (p *Platform) handleProxy(c net.Conn) {
	br := bufio.NewReader(c)
	_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
	req, err := http.ReadRequest(br)
	if err != nil {
		_ = c.Close()
		return
	}
	_ = c.SetReadDeadline(time.Time{})
	if req.Method != http.MethodConnect {
		p.forwardPlain(c, br, req)
		return
	}
	host, port, err := net.SplitHostPort(req.Host)
	if err != nil {
		host, port = req.Host, "443"
	}
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	switch {
	case host == p.Domain || strings.HasSuffix(host, "."+p.Domain):
		if port != "443" {
			_, _ = io.WriteString(c, "HTTP/1.1 502 Bad Gateway\r\nContent-Length: 0\r\n\r\n")
			_ = c.Close()
			return
		}
		_, _ = io.WriteString(c, "HTTP/1.1 200 Connection established\r\n\r\n")
		tc := tls.Server(&bufferedConn{Conn: c, r: br}, &tls.Config{
			MinVersion: tls.VersionTLS12,
			GetCertificate: func(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
				name := hello.ServerName
				if name == "" {
					name = host
				}
				return p.certFor(name)
			},
		})
		select {
		case p.conns <- tc:
		case <-p.closed:
			_ = c.Close()
		}
	case isLoopback(host):
		target, err := net.DialTimeout("tcp", net.JoinHostPort(host, port), 5*time.Second)
		if err != nil {
			_, _ = io.WriteString(c, "HTTP/1.1 502 Bad Gateway\r\nContent-Length: 0\r\n\r\n")
			_ = c.Close()
			return
		}
		_, _ = io.WriteString(c, "HTTP/1.1 200 Connection established\r\n\r\n")
		done := make(chan struct{}, 2)
		go func() { _, _ = io.Copy(target, br); done <- struct{}{} }()
		go func() { _, _ = io.Copy(c, target); done <- struct{}{} }()
		select {
		case <-done:
		case <-p.closed:
		}
		_ = target.Close()
		_ = c.Close()
	default:
		// Never the network from a test.
		_, _ = io.WriteString(c, "HTTP/1.1 403 Forbidden\r\nContent-Length: 0\r\n\r\n")
		_ = c.Close()
	}
}

// plainTransport forwards the plain HTTP requests of loopback servers.
var plainTransport = &http.Transport{Proxy: nil, DisableKeepAlives: true}

// forwardPlain forwards the plain HTTP requests of a proxy connection
// (absolute URLs) to loopback servers (httptest servers of other tests);
// anything else is refused.
func (p *Platform) forwardPlain(c net.Conn, br *bufio.Reader, req *http.Request) {
	defer c.Close()
	for {
		if req.URL == nil || !isLoopback(req.URL.Hostname()) {
			_, _ = io.WriteString(c, "HTTP/1.1 403 Forbidden\r\nContent-Length: 0\r\nConnection: close\r\n\r\n")
			return
		}
		req.RequestURI = ""
		resp, err := plainTransport.RoundTrip(req)
		if err != nil {
			_, _ = io.WriteString(c, "HTTP/1.1 502 Bad Gateway\r\nContent-Length: 0\r\nConnection: close\r\n\r\n")
			return
		}
		err = resp.Write(c)
		resp.Body.Close()
		if err != nil {
			return
		}
		next, err := http.ReadRequest(br)
		if err != nil {
			return
		}
		req = next
	}
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}

// bufferedConn reads first what the proxy's reader buffered.
type bufferedConn struct {
	net.Conn
	r *bufio.Reader
}

func (b *bufferedConn) Read(p []byte) (int, error) { return b.r.Read(p) }

// certFor returns (and caches) a certificate of the platform's authority for host.
func (p *Platform) certFor(host string) (*tls.Certificate, error) {
	if c, ok := p.certs.Load(host); ok {
		return c.(*tls.Certificate), nil
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	serial, _ := rand.Int(rand.Reader, big.NewInt(1<<62))
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: host},
		DNSNames:     []string{host},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, p.caCert, &key.PublicKey, p.caKey)
	if err != nil {
		return nil, err
	}
	cert := &tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
	actual, _ := p.certs.LoadOrStore(host, cert)
	return actual.(*tls.Certificate), nil
}

// ---------------------------------------------------------------- routing

// serve routes a request terminated by the proxy to its tenant's service.
func (p *Platform) serve(w http.ResponseWriter, r *http.Request) {
	host := strings.ToLower(strings.TrimSuffix(r.Host, "."))
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	prefix, ok := strings.CutSuffix(host, "."+p.Domain)
	if !ok {
		http.NotFound(w, r)
		return
	}
	body, _ := io.ReadAll(io.LimitReader(r.Body, 16<<20))
	r.Body = io.NopCloser(strings.NewReader(string(body)))

	p.mu.Lock()
	var ten *Tenant
	service := ""
	for sub, t := range p.tenants {
		for _, sep := range []string{".", "-"} {
			// The longest subdomain wins ("a-b-userportal" is tenant "a-b"
			// when both "a" and "a-b" exist).
			if s, ok := strings.CutPrefix(prefix, sub+sep); ok && !strings.ContainsAny(s, ".") && (ten == nil || len(sub) > len(ten.Subdomain)) {
				ten, service = t, s
			}
		}
	}
	if ten != nil {
		p.calls = append(p.calls, Call{Tenant: ten.Subdomain, Service: service, Method: r.Method, Path: r.URL.Path,
			Query: r.URL.Query(), Header: r.Header.Clone(), Body: body})
	}
	p.mu.Unlock()
	if ten == nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "unknown host " + host})
		return
	}
	ten.serve(service, w, r, body)
}

// ---------------------------------------------------------------- helpers

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// Reply is an override answering status with body (Content-Type JSON).
func Reply(status int, body string) Handler {
	return func(w http.ResponseWriter, _ *http.Request) bool {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
		return true
	}
}

// Once is an override applying h to the first request only (the default
// answers the next ones).
func Once(h Handler) Handler {
	var mu sync.Mutex
	used := false
	return func(w http.ResponseWriter, r *http.Request) bool {
		mu.Lock()
		first := !used
		used = true
		mu.Unlock()
		return first && h(w, r)
	}
}

// errUnknown is returned for a tenant that does not exist.
var errUnknown = errors.New("pamtest: unknown tenant")

// Tenant returns a tenant registered on the platform.
func (p *Platform) Tenant(subdomain string) (*Tenant, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	t, ok := p.tenants[subdomain]
	if !ok {
		return nil, errUnknown
	}
	return t, nil
}

// RemoveTenant forgets a tenant and its calls (its hosts answer 404 from
// then on).
func (p *Platform) RemoveTenant(subdomain string) {
	p.mu.Lock()
	delete(p.tenants, subdomain)
	p.forgetCallsLocked(subdomain)
	p.mu.Unlock()
}

// forgetCallsLocked drops the calls recorded for a tenant (p.mu held).
func (p *Platform) forgetCallsLocked(subdomain string) {
	p.calls = slices.DeleteFunc(p.calls, func(c Call) bool { return c.Tenant == subdomain })
}

func sprintf(format string, a ...any) string { return fmt.Sprintf(format, a...) }
