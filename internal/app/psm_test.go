package app

import (
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"

	"privsock/internal/i18n"
	"privsock/internal/pam"
	"privsock/internal/psmwindow"
)

// fakePSM answers PSMConnect like the vault, and records the requests.
type fakePSM struct {
	mu   sync.Mutex
	conn *pam.PSMConnection
	err  error
	reqs []pam.PSMRequest
	// components: enabled components by platform (nil: the vault refuses to tell).
	components map[string][]string
}

func (f *fakePSM) PSMComponents(platform string) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.components == nil {
		return nil, errors.New("not readable")
	}
	return f.components[platform], nil
}

func (f *fakePSM) PlatformToken() (string, error) { return "plat-tok", nil }

func (f *fakePSM) PSMConnect(r pam.PSMRequest) (*pam.PSMConnection, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reqs = append(f.reqs, r)
	if f.err != nil {
		return nil, f.err
	}
	c := *f.conn
	return &c, nil
}

// psmWindows records the session windows: opened, focused, closed.
type psmWindows struct {
	opened  []psmwindow.Session
	closed  []string
	openErr error
	shown   map[string]bool
}

// usePSM installs the fake vault, session windows (or none: the browser
// fallback) and a browser that records the pages it is asked to open.
func usePSM(t *testing.T, f *fakePSM, windows bool) (*[]string, *psmWindows) {
	t.Helper()
	oldSrc, oldOpen := psmSource, openWithSystem
	oldSup, oldWin, oldFocus, oldClose := psmWindowSupported, openPSMWindow, focusPSMWindow, closePSMWindow
	var opened []string
	w := &psmWindows{shown: map[string]bool{}}
	psmSource = func(*pam.Client) psmConnector { return f }
	psmWindowSupported = windows
	openPSMWindow = func(s psmwindow.Session) error {
		if w.openErr != nil {
			return w.openErr
		}
		w.opened = append(w.opened, s)
		w.shown[s.ID] = true
		return nil
	}
	focusPSMWindow = func(id string) bool { return w.shown[id] }
	closePSMWindow = func(id string) {
		w.closed = append(w.closed, id)
		delete(w.shown, id)
	}
	openWithSystem = func(p string) error {
		opened = append(opened, p)
		return nil
	}
	t.Cleanup(func() {
		psmSource, openWithSystem = oldSrc, oldOpen
		psmWindowSupported, openPSMWindow, focusPSMWindow, closePSMWindow = oldSup, oldWin, oldFocus, oldClose
	})
	return &opened, w
}

func psmApp(t *testing.T) (*App, string) {
	t.Helper()
	a := newTestApp(t)
	fakeLogin(t, a)
	setAssets(a, "acme",
		pam.Asset{ID: "173_5", Name: "srv01", Protocol: "rdp", Address: "srv01.corp", AccessMethod: "vaulted"},
		pam.Asset{ID: "zsp-1", Name: "zsp", Protocol: "rdp", Address: "zsp.corp", AccessMethod: "zsp"},
	)
	return a, pamConnectionID("acme", "173_5")
}

// The gateway in its session window: the request posted there with the
// platform token (and the portal's cookies), stages up to done; nothing kept
// for the browser. Focus and Close reach the window; its closing by the user
// reaches the interface.
func TestConnectPSMWindow(t *testing.T) {
	a, id := psmApp(t)
	f := &fakePSM{conn: &pam.PSMConnection{GatewayURL: "https://gw.example.test/guac/", GatewayRequest: "tok-1", VaultHost: "acme.privilegecloud.example.test"}}
	_, w := usePSM(t, f, true)
	log := recordStages(a)
	res, err := a.ConnectPSM("psm-1", id, " because ")
	if err != nil {
		t.Fatal(err)
	}
	if res.Action != "psm-tab" || res.URL != "https://gw.example.test/guac/" || !res.Window || res.SessionID != "psm-1" || res.Name != "srv01" {
		t.Fatalf("result %+v", res)
	}
	if r := f.reqs[0]; r.AccountID != "173_5" || r.ConnectionComponent != "PSM-RDP" || r.Reason != "because" {
		t.Fatalf("request %+v", r)
	}
	want := []psmwindow.Session{{ID: "psm-1", Title: "srv01 (PSM)", URL: "https://gw.example.test/guac/", Request: "tok-1", Bearer: "plat-tok",
		Cookies: []psmwindow.Cookie{{Name: "idToken-T1", Value: "plat-tok"}, {Name: "loggedIn-T1", Value: "true"}, {Name: "tenantSubdomain", Value: "acme"}}}}
	if !reflect.DeepEqual(w.opened, want) {
		t.Fatalf("windows %+v", w.opened)
	}
	log.want(t, "credentials", "gateway", "done")
	for _, ev := range log.all() {
		if ev.TabID != "psm-1" || ev.ConnectionID != id {
			t.Fatalf("event %+v", ev)
		}
	}
	if _, ok := a.psmPending.Load("psm-1"); ok {
		t.Fatal("token kept by the backend")
	}
	wantErr(t, a.PSMOpenInBrowser("psm-1"), i18n.T("app.psm_request_expired"))

	if !a.PSMFocus("psm-1") {
		t.Fatal("window not shown")
	}
	var events []string
	a.onEmit = func(name string, data ...any) { events = append(events, fmt.Sprint(name, data)) }
	a.psmWindowClosed("psm-1")
	if !reflect.DeepEqual(events, []string{"psm:closed[psm-1]"}) {
		t.Fatalf("events %v", events)
	}
	a.PSMClose("psm-1")
	if !reflect.DeepEqual(w.closed, []string{"psm-1"}) || a.PSMFocus("psm-1") {
		t.Fatalf("closed %v", w.closed)
	}

	// A window that cannot open: an error, the stages fail.
	w.openErr = errors.New("no window")
	_, err = a.ConnectPSM("psm-2", id, "")
	wantErr(t, err, "no window")
}

// No session windows: no token to the interface, kept for "Open in browser"
// (once), which writes a private page posting it.
func TestConnectPSMBrowser(t *testing.T) {
	a, id := psmApp(t)
	f := &fakePSM{conn: &pam.PSMConnection{GatewayURL: "https://gw.example.test/guac/", GatewayRequest: "tok-2"}}
	opened, _ := usePSM(t, f, false)
	res, err := a.ConnectPSMTicket("psm-2", id, "", "ServiceNow", " INC1 ")
	if err != nil {
		t.Fatal(err)
	}
	if res.Action != "psm-tab" || res.Window || res.URL == "" {
		t.Fatalf("result %+v", res)
	}
	if r := f.reqs[0]; r.TicketingSystem != "ServiceNow" || r.TicketID != "INC1" {
		t.Fatalf("request %+v", r)
	}
	if err := a.PSMOpenInBrowser("psm-2"); err != nil {
		t.Fatal(err)
	}
	if len(*opened) != 1 {
		t.Fatalf("opened %v", *opened)
	}
	page, err := os.ReadFile((*opened)[0])
	if err != nil || !strings.Contains(string(page), `value="tok-2"`) || !strings.Contains(string(page), `action="https://gw.example.test/guac/"`) {
		t.Fatalf("page %s %v", page, err)
	}
	if st, err := os.Stat((*opened)[0]); err == nil && st.Mode().Perm()&0o077 != 0 && os.PathSeparator == '/' {
		t.Fatalf("page mode %v", st.Mode())
	}
	// Used once.
	wantErr(t, a.PSMOpenInBrowser("psm-2"), i18n.T("app.psm_request_expired"))

	// Closing the tab forgets it.
	if _, err := a.ConnectPSM("psm-3", id, ""); err != nil {
		t.Fatal(err)
	}
	a.PSMClose("psm-3")
	wantErr(t, a.PSMOpenInBrowser("psm-3"), i18n.T("app.psm_request_expired"))
}

// Refusals: a gateway outside the platform's domains, a platform without
// HTML5 gateway (the vault's error), a target that is not a vaulted account.
func TestConnectPSMRefused(t *testing.T) {
	a, id := psmApp(t)
	f := &fakePSM{conn: &pam.PSMConnection{GatewayURL: "https://gw.attacker.test/", GatewayRequest: "tok-3", VaultHost: "acme.privilegecloud.example.test"}}
	usePSM(t, f, true)
	log := recordStages(a)
	_, err := a.ConnectPSM("psm-4", id, "")
	wantErr(t, err, "gw.attacker.test")
	log.want(t, "credentials", "credentials!")

	f.conn.GatewayURL = "http://gw.example.test/"
	_, err = a.ConnectPSM("psm-4", id, "")
	wantErr(t, err, i18n.T("pam.psm_invalid_gateway_url"))

	f.err = i18n.Error("pam.psm_no_html5_gateway")
	_, err = a.ConnectPSM("psm-4", id, "")
	wantErr(t, err, i18n.T("pam.psm_no_html5_gateway"))

	f.err = errors.New("unused")
	_, err = a.ConnectPSM("psm-5", pamConnectionID("acme", "zsp-1"), "")
	wantErr(t, err, i18n.T("pam.psm_vaulted_only"))
}

// The connection component comes from the account's platform: the configured
// one when enabled there, else the platform's own; a component refused by the
// vault (EPVWA093E) gives a clear message with the enabled ones.
func TestConnectPSMComponent(t *testing.T) {
	a := newTestApp(t)
	fakeLogin(t, a)
	setAssets(a, "acme",
		pam.Asset{ID: "173_5", Name: "srv01", Protocol: "rdp", Address: "srv01.corp", AccessMethod: "vaulted", PlatformID: "WinServerLocal"},
		pam.Asset{ID: "180_1", Name: "dc01", Protocol: "rdp", Address: "dc01.corp", AccessMethod: "vaulted", PlatformID: "JCORP-WindowsDomainAccount"},
		pam.Asset{ID: "176_4", Name: "lnx", Protocol: "ssh", Address: "lnx.corp", AccessMethod: "vaulted", PlatformID: "UnixSSHKeys"},
	)
	f := &fakePSM{
		conn: &pam.PSMConnection{GatewayURL: "https://gw.example.test/guac/", GatewayRequest: "tok", VaultHost: "acme.privilegecloud.example.test"},
		components: map[string][]string{
			"WinServerLocal":             {"PSM-RDP"},
			"JCORP-WindowsDomainAccount": {"PSM-RDP-JCORP"},
			"UnixSSHKeys":                {"PSMP-SSH", "PSM-SSH"},
		},
	}
	usePSM(t, f, true)
	for i, c := range []struct{ asset, want string }{{"173_5", "PSM-RDP"}, {"180_1", "PSM-RDP-JCORP"}, {"176_4", "PSM-SSH"}} {
		if _, err := a.ConnectPSM(fmt.Sprintf("psm-c%d", i), pamConnectionID("acme", c.asset), ""); err != nil {
			t.Fatal(err)
		}
		if got := f.reqs[len(f.reqs)-1].ConnectionComponent; got != c.want {
			t.Errorf("%s: component %s, want %s", c.asset, got, c.want)
		}
	}

	// The vault refuses the component.
	f.err = errors.New("PSM connection failed: CAWS00001E: EPVWA093E Failed to get the relevant connection component")
	_, err := a.ConnectPSM("psm-c9", pamConnectionID("acme", "180_1"), "")
	wantErr(t, err, i18n.Tf("pam.psm_component_unavailable", "PSM-RDP-JCORP", "JCORP-WindowsDomainAccount", "PSM-RDP-JCORP"))

	// Components unknown (the vault does not describe its platforms): the setting.
	f.err, f.components = nil, nil
	if _, err := a.ConnectPSM("psm-c10", pamConnectionID("acme", "180_1"), ""); err != nil {
		t.Fatal(err)
	}
	if got := f.reqs[len(f.reqs)-1].ConnectionComponent; got != "PSM-RDP" {
		t.Fatalf("fallback component %s", got)
	}
}
