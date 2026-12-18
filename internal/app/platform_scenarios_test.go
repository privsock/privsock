package app

// End-to-end scenarios of the bindings against the fake PAM platform
// (internal/pam/pamtest): the real pam.Client and SDK clients, reaching
// https://<subdomain>.<service>.pam.test through the platform's proxy
// (installed once by TestMain: the SDK's settings are process-wide). Each
// test registers its own tenants (unique subdomains).

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"privsock/internal/i18n"
	"privsock/internal/pam"
	"privsock/internal/pam/pamtest"
)

// fakePAM is the fake PAM platform of the package's tests.
var fakePAM *pamtest.Platform

// startFakePlatform starts the fake platform and points the SDK at it (its
// proxy and its certificate authority); the returned function stops it.
func startFakePlatform() func() {
	p, err := pamtest.New()
	if err != nil {
		fmt.Fprintln(os.Stderr, "fake PAM platform:", err)
		os.Exit(1)
	}
	restore := p.Install()
	fakePAM = p
	return func() {
		restore()
		p.Close()
	}
}

// platformTenant registers a tenant of the fake platform for the test.
func platformTenant(t *testing.T, sub string, assets ...map[string]any) *pamtest.Tenant {
	t.Helper()
	ten := fakePAM.AddTenant(sub)
	ten.Update(func(ten *pamtest.Tenant) { ten.Assets = assets })
	t.Cleanup(func() { fakePAM.RemoveTenant(sub) })
	return ten
}

// zspAsset is a zero standing privileges machine as the portal sends it.
func zspAsset(id, name, protocol, address string) map[string]any {
	return map[string]any{"assetId": id, "name": name, "protocol": protocol, "address": address, "accessMethod": "ZSP"}
}

// vaultedAsset is a vaulted account as the portal sends it.
func vaultedAsset(id, name, protocol, address, user, platform string, extra map[string]any) map[string]any {
	a := map[string]any{"assetId": id, "name": name, "protocol": protocol, "address": address, "username": user,
		"accessMethod": "Vaulted", "platformId": platform}
	for k, v := range extra {
		a[k] = v
	}
	return a
}

// signIn signs in to the tenant through the identity dialog (password only).
func signIn(t *testing.T, a *App, ten *pamtest.Tenant) {
	t.Helper()
	step, err := a.AuthStart(ten.User, "secret", "", ten.IdentityURL())
	if err != nil || step.Kind != pam.StepDone {
		t.Fatalf("sign-in to %s: %+v %v", ten.Subdomain, step, err)
	}
}

// publishEvery sets inventoryPublishEvery for the test.
func publishEvery(t *testing.T, d time.Duration) {
	old := inventoryPublishEvery
	inventoryPublishEvery = d
	t.Cleanup(func() { inventoryPublishEvery = old })
}

// platformLog records what the App tells the interface; waitFor re-checks a
// condition at each event.
type platformLog struct {
	mu      sync.Mutex
	events  []string // inventory progress ("<tenant> <read>:<done>") and connections:updated
	steps   []pam.Step
	tenants [][]TenantInfo
	signal  chan struct{}
}

func recordPlatformEvents(a *App) *platformLog {
	l := &platformLog{signal: make(chan struct{}, 1)}
	a.onEmit = func(name string, data ...interface{}) {
		l.mu.Lock()
		switch name {
		case "inventory:progress":
			p := data[0].(InventoryProgress)
			l.events = append(l.events, fmt.Sprintf("%s %d:%v", p.Tenant, p.Read, p.Done))
		case "connections:updated":
			l.events = append(l.events, name)
		case "auth:step":
			l.steps = append(l.steps, data[0].(pam.Step))
		case "auth:tenants":
			l.tenants = append(l.tenants, data[0].([]TenantInfo))
		}
		l.mu.Unlock()
		select {
		case l.signal <- struct{}{}:
		default:
		}
	}
	return l
}

func (l *platformLog) take() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := l.events
	l.events = nil
	return out
}

func (l *platformLog) lastStep() (pam.Step, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.steps) == 0 {
		return pam.Step{}, false
	}
	return l.steps[len(l.steps)-1], true
}

func (l *platformLog) waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.After(15 * time.Second)
	for !cond() {
		select {
		case <-l.signal:
		case <-deadline:
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

// waitStep waits for a step pushed by a poll (push approval, IdP).
func (l *platformLog) waitStep(t *testing.T, kind string) {
	t.Helper()
	l.waitFor(t, "step "+kind, func() bool {
		s, ok := l.lastStep()
		if ok && s.Kind == pam.StepError {
			t.Fatalf("poll failed: %s", s.Message)
		}
		return ok && s.Kind == kind
	})
}

func connIDs(conns []Connection) []string {
	ids := make([]string, len(conns))
	for i, c := range conns {
		ids[i] = c.ID
	}
	return ids
}

func connByID(t *testing.T, conns []Connection, id string) Connection {
	t.Helper()
	for _, c := range conns {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("connection %s missing from %v", id, connIDs(conns))
	return Connection{}
}

// blockPage holds the portal's answer for the page of token until release.
func blockPage(t *testing.T, ten *pamtest.Tenant, token string) (arrived <-chan struct{}, release func()) {
	in, rel := make(chan struct{}, 1), make(chan struct{})
	var once sync.Once
	release = func() { once.Do(func() { close(rel) }) }
	t.Cleanup(release)
	ten.On(pamtest.ServicePortal, "GET", "/api/assets", func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Query().Get("token") == token {
			select {
			case in <- struct{}{}:
			default:
			}
			select {
			case <-rel:
			case <-r.Context().Done():
			}
		}
		return false
	})
	return in, release
}

func manyAssets(prefix, protocol string, n int) []map[string]any {
	out := make([]map[string]any, n)
	for i := range out {
		out[i] = zspAsset(fmt.Sprintf("%s%03d", prefix, i), fmt.Sprintf("host%03d", i), protocol, fmt.Sprintf("10.0.%d.%d", i/250, i%250))
	}
	return out
}

// ---------------------------------------------------------------- sign-in and inventory

// Sign-in through the identity dialog, then the first fetch of the portal:
// pages chained, each published as it comes (partial lists then the final
// one), progress events; the list is then cached, and a refresh reports its
// progress only.
func TestScenarioSignInAndInventory(t *testing.T) {
	ten := platformTenant(t, "inventory", manyAssets("a", "SSH", 120)...)
	a := newTestApp(t)
	publishEvery(t, 0)
	log := recordPlatformEvents(a)
	signIn(t, a, ten)
	st := a.GetState()
	if !st.LoggedIn || st.Subdomain != "inventory" || st.PlatformDomain != pamtest.DefaultDomain || st.Username != ten.User || len(st.Tenants) != 1 {
		t.Fatalf("state %+v", st)
	}
	if s := a.GetSettings(); s.LastUsername != ten.User || s.IdentityURL != ten.IdentityURL() {
		t.Fatalf("sign-in fields not remembered: %q %q", s.LastUsername, s.IdentityURL)
	}

	conns, err := a.ListConnections(false)
	if err != nil || len(conns) != 120 {
		t.Fatalf("%d connections, %v", len(conns), err)
	}
	c := connByID(t, conns, "pam:inventory:a000")
	if c.Tenant != "inventory" || c.AssetID != "a000" || c.Protocol != "ssh" || c.Source != "pam" || c.AccessMethod != "zsp" || c.Address != "10.0.0.0" {
		t.Fatalf("connection %+v", c)
	}
	want := []string{"inventory 50:false", "connections:updated", "inventory 100:false", "connections:updated",
		"inventory 120:false", "connections:updated", "inventory 120:true", "connections:updated"}
	if got := log.take(); !reflect.DeepEqual(got, want) {
		t.Fatalf("events %v, want %v", got, want)
	}
	if n := len(ten.Calls(pamtest.ServicePortal)); n != 3 {
		t.Fatalf("%d portal calls", n)
	}

	// Cached: no call.
	if conns, err := a.ListConnections(false); err != nil || len(conns) != 120 || len(ten.Calls(pamtest.ServicePortal)) != 3 {
		t.Fatalf("cached list: %d %v", len(conns), err)
	}
	// A refresh: the new asset shows, progress only.
	ten.Update(func(ten *pamtest.Tenant) { ten.Assets = append(ten.Assets, zspAsset("new", "new", "RDP", "win01")) })
	conns, err = a.ListConnections(true)
	if err != nil || len(conns) != 121 || connByID(t, conns, "pam:inventory:new").Protocol != "rdp" {
		t.Fatalf("refresh: %d %v", len(conns), err)
	}
	want = []string{"inventory 50:false", "inventory 100:false", "inventory 121:false", "inventory 121:true"}
	if got := log.take(); !reflect.DeepEqual(got, want) {
		t.Fatalf("refresh events %v, want %v", got, want)
	}
}

// Every sign-in method of the identity dialog through the Auth* bindings.
func TestScenarioSignInMethods(t *testing.T) {
	signedIn := func(t *testing.T, a *App, sub string) {
		t.Helper()
		st := a.GetState()
		if !st.LoggedIn || st.Subdomain != sub {
			t.Fatalf("not signed in to %s: %+v", sub, st)
		}
		a.mu.Lock()
		flow := a.flow
		a.mu.Unlock()
		if flow != nil {
			t.Fatal("flow kept after the sign-in")
		}
		// The session works.
		if _, err := a.ListConnections(true); err != nil {
			t.Fatal(err)
		}
	}
	notSignedIn := func(t *testing.T, a *App) {
		t.Helper()
		if a.GetState().LoggedIn {
			t.Fatal("signed in too early")
		}
	}

	t.Run("password asked", func(t *testing.T) {
		ten := platformTenant(t, "signpw")
		a := newTestApp(t)
		step, err := a.AuthStart(" "+ten.User+" ", "", "", ten.IdentityURL())
		if err != nil || step.Kind != pam.StepPassword {
			t.Fatalf("%+v %v", step, err)
		}
		_, err = a.AuthAnswer("wrong")
		wantErr(t, err, "login or password")
		notSignedIn(t, a)
		if step, err = a.AuthAnswer("secret"); err != nil || step.Kind != pam.StepDone {
			t.Fatalf("%+v %v", step, err)
		}
		signedIn(t, a, "signpw")
	})

	t.Run("push", func(t *testing.T) {
		ten := platformTenant(t, "signpush")
		ten.Update(func(ten *pamtest.Tenant) {
			ten.Identity.MFA = []pamtest.Mechanism{pamtest.MechPush, pamtest.MechOATH}
			ten.Identity.PushPolls = 1
		})
		a := newTestApp(t)
		log := recordPlatformEvents(a)
		step, err := a.AuthStart(ten.User, "secret", "", ten.IdentityURL())
		if err != nil || step.Kind != pam.StepMechanisms || len(step.Mechanisms) != 2 {
			t.Fatalf("%+v %v", step, err)
		}
		step, err = a.AuthSelect("m-push")
		if err != nil || step.Kind != pam.StepWaiting || step.GeneratedValue != "42" {
			t.Fatalf("%+v %v", step, err)
		}
		notSignedIn(t, a)
		log.waitStep(t, pam.StepDone)
		signedIn(t, a, "signpush")
		polls := 0
		for _, c := range ten.Calls(pamtest.ServiceIdentity) {
			if c.JSON()["Action"] == "Poll" {
				polls++
			}
		}
		if polls != 2 {
			t.Fatalf("%d polls, want 2 (one pending)", polls)
		}
	})

	t.Run("one-time code", func(t *testing.T) {
		ten := platformTenant(t, "signotp")
		ten.Update(func(ten *pamtest.Tenant) { ten.Identity.MFA = []pamtest.Mechanism{pamtest.MechPush, pamtest.MechOATH} })
		a := newTestApp(t)
		if _, err := a.AuthStart(ten.User, "secret", "", ten.IdentityURL()); err != nil {
			t.Fatal(err)
		}
		step, err := a.AuthSelect("m-oath")
		if err != nil || step.Kind != pam.StepAnswer {
			t.Fatalf("%+v %v", step, err)
		}
		_, err = a.AuthAnswer("000000")
		wantErr(t, err, "Invalid code")
		notSignedIn(t, a)
		if step, err = a.AuthAnswer("123456"); err != nil || step.Kind != pam.StepDone {
			t.Fatalf("%+v %v", step, err)
		}
		signedIn(t, a, "signotp")
	})

	t.Run("identity provider", func(t *testing.T) {
		ten := platformTenant(t, "signidp")
		ten.Update(func(ten *pamtest.Tenant) { ten.Identity.IdP = true })
		a := newTestApp(t)
		log := recordPlatformEvents(a)
		step, err := a.AuthStart(ten.User, "", "", ten.IdentityURL())
		if err != nil || step.Kind != pam.StepIdp || step.URL == "" {
			t.Fatalf("%+v %v", step, err)
		}
		log.waitStep(t, pam.StepDone)
		signedIn(t, a, "signidp")
	})

	t.Run("identity provider with PIN", func(t *testing.T) {
		ten := platformTenant(t, "signpin")
		ten.Update(func(ten *pamtest.Tenant) { ten.Identity.IdP, ten.Identity.IdPPin = true, "9876" })
		a := newTestApp(t)
		step, err := a.AuthStart(ten.User, "", "", ten.IdentityURL())
		if err != nil || step.Kind != pam.StepAnswer || step.URL == "" {
			t.Fatalf("%+v %v", step, err)
		}
		_, err = a.AuthAnswer("1111")
		wantErr(t, err, "Invalid PIN")
		notSignedIn(t, a)
		if step, err = a.AuthAnswer("9876"); err != nil || step.Kind != pam.StepDone {
			t.Fatalf("%+v %v", step, err)
		}
		signedIn(t, a, "signpin")
	})

	t.Run("expired password", func(t *testing.T) {
		ten := platformTenant(t, "signreset")
		ten.Update(func(ten *pamtest.Tenant) {
			ten.Identity.ExpiredPassword = true
			ten.Identity.PasswordHint = "At least 12 characters."
		})
		a := newTestApp(t)
		step, err := a.AuthStart(ten.User, "secret", "", ten.IdentityURL())
		if err != nil || step.Kind != pam.StepNewPassword || step.Message != "At least 12 characters." {
			t.Fatalf("%+v %v", step, err)
		}
		_, err = a.AuthAnswer("secret")
		wantErr(t, err, "must differ")
		notSignedIn(t, a)
		if step, err = a.AuthAnswer("new secret 1"); err != nil || step.Kind != pam.StepDone {
			t.Fatalf("%+v %v", step, err)
		}
		if got := ten.NewPasswords(); !reflect.DeepEqual(got, []string{"new secret 1"}) {
			t.Fatalf("new passwords %q", got)
		}
		signedIn(t, a, "signreset")
	})

	t.Run("canceled", func(t *testing.T) {
		ten := platformTenant(t, "signcancel")
		ten.Update(func(ten *pamtest.Tenant) { ten.Identity.MFA = []pamtest.Mechanism{pamtest.MechOATH} })
		a := newTestApp(t)
		if _, err := a.AuthStart(ten.User, "secret", "", ten.IdentityURL()); err != nil {
			t.Fatal(err)
		}
		a.AuthCancel()
		_, err := a.AuthSelect("m-oath")
		wantErr(t, err, i18n.T("app.no_authentication_in_progress"))
		notSignedIn(t, a)
	})
}

// Two tenants, each against its own hosts: their machines side by side
// (unrelated asset IDs), connection strings and MFA caching secrets through
// the connection's own tenant, per-tenant sign-out.
func TestScenarioTwoTenants(t *testing.T) {
	one := platformTenant(t, "twoa",
		zspAsset("a000", "win", "RDP", "win01.corp"),
		zspAsset("pg1", "orders", "PostgreSQL", "db.corp"),
		zspAsset("my1", "shop", "MySQL", "my.corp"),
		zspAsset("ora1", "ledger", "Oracle", "ora.corp"),
	)
	two := platformTenant(t, "twob", zspAsset("a000", "web", "SSH", "web01.corp"))
	a := newTestApp(t)
	signIn(t, a, one)
	signIn(t, a, two)
	if st := a.GetState(); len(st.Tenants) != 2 || st.Tenants[0].Key != "twoa" || st.Tenants[1].Key != "twob" {
		t.Fatalf("tenants %+v", st.Tenants)
	}
	conns, err := a.ListConnections(false)
	if err != nil || len(conns) != 5 {
		t.Fatalf("connections %v %v", connIDs(conns), err)
	}
	protocols := map[string]string{"pam:twoa:a000": "rdp", "pam:twoa:pg1": "postgres", "pam:twoa:my1": "mysql", "pam:twoa:ora1": "oracle", "pam:twob:a000": "ssh"}
	for id, p := range protocols {
		if c := connByID(t, conns, id); c.Protocol != p {
			t.Fatalf("%s: protocol %q, want %q", id, c.Protocol, p)
		}
	}
	// Each portal read once, with its own tenant's token.
	c1, c2 := one.Calls(pamtest.ServicePortal), two.Calls(pamtest.ServicePortal)
	if len(c1) != 1 || len(c2) != 1 || c1[0].Header.Get("Authorization") == c2[0].Header.Get("Authorization") {
		t.Fatalf("portal calls %d / %d", len(c1), len(c2))
	}

	// Connection strings.
	info := func(id string) ConnectionInfo {
		t.Helper()
		ci, err := a.GetConnectionInfo(id)
		if err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		return ci
	}
	if ci := info("pam:twoa:a000"); ci.Host != "twoa.rdp.pam.test" || !strings.Contains(ci.Username, "/s twoa") || !strings.Contains(ci.Username, "/a win01.corp") ||
		!strings.Contains(ci.Username, "/i "+one.User) || !strings.HasPrefix(ci.Command, "sdl-freerdp3 /v:twoa.rdp.pam.test ") {
		t.Fatalf("RDP %+v", ci)
	}
	if ci := info("pam:twob:a000"); ci.Host != "twob.ssh.pam.test" || ci.Username != two.User+"#twob@web01.corp" || ci.Command != "ssh '"+two.User+"#twob@web01.corp'@twob.ssh.pam.test" {
		t.Fatalf("SSH %+v", ci)
	}
	if ci := info("pam:twoa:pg1"); ci.Host != "twoa.postgres.pam.test" || ci.Port != 5432 || ci.Username != one.User+"#twoa@db.corp" || !strings.Contains(ci.Command, "psql 'host=twoa.postgres.pam.test port=5432") {
		t.Fatalf("PostgreSQL %+v", ci)
	}
	if ci := info("pam:twoa:my1"); ci.Host != "twoa.mysql.pam.test" || ci.Port != 3306 || ci.Username != one.User+"#twoa@my.corp" || !strings.HasSuffix(ci.Command, " -p") {
		t.Fatalf("MySQL %+v", ci)
	}
	if ci := info("pam:twoa:ora1"); ci.Host != "twoa.oracle.pam.test" || ci.Port != 2484 || ci.Username != "/" || !strings.Contains(ci.Command, "ora.corp@<service>") {
		t.Fatalf("Oracle %+v", ci)
	}

	// MFA caching secrets, each from its connection's tenant.
	if pw, err := a.ConnectionMFAPassword("pam:twoa:a000"); err != nil || pw != "rdp-secret-twoa" {
		t.Fatalf("RDP password %q %v", pw, err)
	}
	for _, id := range []string{"pam:twoa:pg1", "pam:twoa:my1"} {
		if tok, err := a.ConnectionMFADBToken(id); err != nil || tok != "db-secret-twoa" {
			t.Fatalf("%s token %q %v", id, tok, err)
		}
	}
	unsupported := strings.TrimSuffix(i18n.Tf("common.unsupported_protocol", "x"), "x")
	_, err = a.ConnectionMFADBToken("pam:twoa:ora1")
	wantErr(t, err, unsupported)
	_, err = a.ConnectionMFAPassword("pam:twob:a000")
	wantErr(t, err, unsupported)
	_, err = a.SaveConnectionMFASSHKey("pam:twob:a000")
	wantErr(t, err, errNoUI.Error())

	// The SSH key: nothing fetched when the save dialog is canceled; an
	// existing file readable by others is overwritten user-only.
	ui := &fakeShell{}
	a.ui = ui
	if path, err := a.SaveConnectionMFASSHKey("pam:twob:a000"); err != nil || path != "" {
		t.Fatalf("canceled: %q %v", path, err)
	}
	if n := len(two.Calls(pamtest.ServiceSSO)); n != 0 {
		t.Fatalf("%d SSO calls after a canceled save", n)
	}
	ui.save = filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(ui.save, []byte("an older and longer content than the key, to be truncated entirely, really entirely"), 0o644); err != nil {
		t.Fatal(err)
	}
	path, err := a.SaveConnectionMFASSHKey("pam:twob:a000")
	if err != nil || path != ui.save {
		t.Fatalf("save: %q %v", path, err)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "-----BEGIN OPENSSH PRIVATE KEY-----\nfake-twob\n-----END OPENSSH PRIVATE KEY-----\n" {
		t.Fatalf("key file %q %v", b, err)
	}
	if fi, err := os.Stat(path); err != nil || (runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600) {
		t.Fatalf("key file mode %v %v", fi.Mode(), err)
	}
	if n1, n2 := len(one.Calls(pamtest.ServiceSSO)), len(two.Calls(pamtest.ServiceSSO)); n1 != 3 || n2 != 1 {
		t.Fatalf("SSO calls %d / %d", n1, n2)
	}
	// A blank secret from the platform is an error, not an empty password.
	one.Update(func(ten *pamtest.Tenant) { ten.Secrets.RDPPassword = "  " })
	_, err = a.ConnectionMFAPassword("pam:twoa:a000")
	wantErr(t, err, i18n.T("pam.mfa_caching_secret_empty"))

	// Signing out of one tenant keeps the other.
	a.LogoutTenant("twoa")
	if st := a.GetState(); !st.LoggedIn || len(st.Tenants) != 1 || st.Tenants[0].Key != "twob" {
		t.Fatalf("state %+v", st)
	}
	conns, err = a.ListConnections(false)
	if err != nil || !reflect.DeepEqual(connIDs(conns), []string{"pam:twob:a000"}) {
		t.Fatalf("after sign-out %v %v", connIDs(conns), err)
	}
	_, err = a.ConnectionMFAPassword("pam:twoa:a000")
	wantErr(t, err, i18n.T("app.connection_not_found"))
}

// The inventory under concurrency and failures: one fetch for concurrent
// calls, a failure after a partial publish, a tenant signed out during its
// fetch.
func TestScenarioInventoryConcurrency(t *testing.T) {
	publishEvery(t, 0)

	t.Run("one fetch", func(t *testing.T) {
		ten := platformTenant(t, "invonce", manyAssets("a", "SSH", 120)...)
		a := newTestApp(t)
		signIn(t, a, ten)
		arrived, release := blockPage(t, ten, "p50")
		type result struct {
			conns []Connection
			err   error
		}
		first := make(chan result, 1)
		go func() {
			conns, err := a.ListConnections(false)
			first <- result{conns, err}
		}()
		<-arrived
		// The interface asks again meanwhile: the first page published so
		// far, no second fetch.
		conns, err := a.ListConnections(false)
		if err != nil || len(conns) != 50 {
			t.Fatalf("during the fetch: %d %v", len(conns), err)
		}
		release()
		r := <-first
		if r.err != nil || len(r.conns) != 120 {
			t.Fatalf("first call: %d %v", len(r.conns), r.err)
		}
		if n := len(ten.Calls(pamtest.ServicePortal)); n != 3 {
			t.Fatalf("%d portal calls, want one fetch of 3 pages", n)
		}
	})

	t.Run("failure after a partial publish", func(t *testing.T) {
		ten := platformTenant(t, "invfail", manyAssets("a", "RDP", 120)...)
		a := newTestApp(t)
		log := recordPlatformEvents(a)
		signIn(t, a, ten)
		ten.On(pamtest.ServicePortal, "GET", "/api/assets", func(w http.ResponseWriter, r *http.Request) bool {
			if r.URL.Query().Get("token") == "p100" {
				return pamtest.Reply(500, `{"message":"portal down"}`)(w, r)
			}
			return false
		})
		conns, err := a.ListConnections(false)
		wantErr(t, err, "portal down")
		if len(conns) != 100 {
			t.Fatalf("%d connections kept, want the 100 published", len(conns))
		}
		if got := log.take(); len(got) == 0 || got[len(got)-1] != "connections:updated" {
			t.Fatalf("events %v: the last word must be connections:updated", got)
		}
		// The interface's follow-up call: the partial list, no new fetch.
		if conns, err := a.ListConnections(false); err != nil || len(conns) != 100 || len(ten.Calls(pamtest.ServicePortal)) != 3 {
			t.Fatalf("follow-up %d %v", len(conns), err)
		}
		// Retry once the portal answers again.
		ten.On(pamtest.ServicePortal, "GET", "/api/assets", nil)
		if conns, err := a.ListConnections(true); err != nil || len(conns) != 120 {
			t.Fatalf("retry %d %v", len(conns), err)
		}
	})

	t.Run("first fetch failing", func(t *testing.T) {
		ten := platformTenant(t, "invdown", manyAssets("a", "RDP", 3)...)
		a := newTestApp(t)
		signIn(t, a, ten)
		ten.On(pamtest.ServicePortal, "GET", "/api/assets", pamtest.Reply(403, `{"message":"Forbidden for this user"}`))
		conns, err := a.ListConnections(false)
		wantErr(t, err, "Forbidden for this user")
		if len(conns) != 0 || conns == nil {
			t.Fatalf("connections %v", conns)
		}
		// Remembered: the follow-up call does not fetch again.
		if _, err := a.ListConnections(false); err != nil || len(ten.Calls(pamtest.ServicePortal)) != 1 {
			t.Fatalf("follow-up: %v, %d calls", err, len(ten.Calls(pamtest.ServicePortal)))
		}
	})

	t.Run("sign-out during the fetch", func(t *testing.T) {
		gone := platformTenant(t, "invgone", manyAssets("g", "SSH", 60)...)
		kept := platformTenant(t, "invkept", zspAsset("k1", "kept", "SSH", "kept.corp"))
		a := newTestApp(t)
		signIn(t, a, gone)
		signIn(t, a, kept)
		arrived, release := blockPage(t, gone, "p50")
		type result struct {
			conns []Connection
			err   error
		}
		done := make(chan result, 1)
		go func() {
			conns, err := a.ListConnections(false)
			done <- result{conns, err}
		}()
		<-arrived
		a.LogoutTenant("invgone")
		release()
		r := <-done
		if r.err != nil || !reflect.DeepEqual(connIDs(r.conns), []string{"pam:invkept:k1"}) {
			t.Fatalf("connections of a signed-out tenant returned: %v %v", connIDs(r.conns), r.err)
		}
		if conns, _ := a.ListConnections(false); !reflect.DeepEqual(connIDs(conns), []string{"pam:invkept:k1"}) {
			t.Fatalf("later list %v", connIDs(conns))
		}
	})
}

// The platform token is renewed by the watcher before it expires (the
// identity service's refresh), the interface told; a token still valid is
// left to the SDK; a refused refresh ends the PAM session.
func TestScenarioTokenRenewal(t *testing.T) {
	ten := platformTenant(t, "renewal", zspAsset("a1", "web", "SSH", "web01"))
	ten.Update(func(ten *pamtest.Tenant) { ten.TokenLifetime = 30 * time.Second })
	a := newTestApp(t)
	log := recordPlatformEvents(a)
	signIn(t, a, ten)
	before, err := time.Parse(time.RFC3339, a.GetState().ExpiresAt)
	if err != nil || time.Until(before) > 31*time.Second {
		t.Fatalf("first expiry %v %v", before, err)
	}
	// Already about to expire at sign-in (the SDK refreshed it then).
	atSignIn := ten.Refreshes()
	ten.Update(func(ten *pamtest.Tenant) { ten.TokenLifetime = 10 * time.Minute })

	oldInterval, oldAhead := tokenWatchInterval, tokenRenewAhead
	t.Cleanup(func() { tokenWatchInterval, tokenRenewAhead = oldInterval, oldAhead })
	tokenWatchInterval = 5 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stopped := make(chan struct{})
	go func() {
		a.watchToken(ctx)
		close(stopped)
	}()
	renewed := func() (TenantInfo, bool) {
		log.mu.Lock()
		defer log.mu.Unlock()
		for _, infos := range log.tenants {
			if len(infos) == 1 && infos[0].RenewedAt != "" {
				return infos[0], true
			}
		}
		return TenantInfo{}, false
	}
	log.waitFor(t, "a renewal", func() bool { _, ok := renewed(); return ok })
	cancel()
	<-stopped
	info, _ := renewed()
	after, _ := time.Parse(time.RFC3339, info.ExpiresAt)
	if info.SessionExpired || !after.After(before.Add(9*time.Minute)) || ten.Refreshes() != atSignIn+1 {
		t.Fatalf("renewal %+v (expiry was %v), %d refreshes", info, before, ten.Refreshes())
	}
	// The session goes on with the renewed token.
	if _, err := a.ListConnections(true); err != nil {
		t.Fatal(err)
	}

	// Asked early (renew ahead longer than its life): the SDK refreshes
	// only in its last minute; the session stays valid.
	tokenRenewAhead = time.Hour
	refreshes := ten.Refreshes()
	a.checkToken("")
	if infos := a.tenantInfos(); infos[0].SessionExpired || ten.Refreshes() != refreshes {
		t.Fatalf("early renewal: %+v, %d refreshes (was %d)", infos, ten.Refreshes(), refreshes)
	}
	tokenRenewAhead = oldAhead

	// A refused refresh: the PAM session is over, the interface told once.
	ten.Update(func(ten *pamtest.Tenant) { ten.TokenLifetime = 30 * time.Second })
	signIn(t, a, ten) // replaces the session
	ten.Update(func(ten *pamtest.Tenant) { ten.Identity.RefuseRefresh = true })
	log.mu.Lock()
	log.tenants = nil
	log.mu.Unlock()
	last := a.checkToken("")
	if infos := a.tenantInfos(); len(infos) != 1 || !infos[0].SessionExpired {
		t.Fatalf("refused refresh: %+v", infos)
	}
	if a.checkToken(last) != last {
		t.Fatal("state changed again")
	}
	log.mu.Lock()
	events := log.tenants
	log.mu.Unlock()
	if len(events) != 1 || !events[0][0].SessionExpired {
		t.Fatalf("auth:tenants events %+v", events)
	}
	_, err = a.ListConnections(true)
	wantErr(t, err, "reconnectez-vous")
	if !slices.ContainsFunc(a.GetState().Tenants, func(ti TenantInfo) bool { return ti.SessionExpired }) {
		t.Fatal("expired session not shown")
	}
}
