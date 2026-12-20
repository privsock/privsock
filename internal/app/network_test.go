package app

import (
	"strings"
	"sync"
	"testing"

	"privsock/internal/i18n"
	"privsock/internal/pam"
	"privsock/internal/store"
)

// connectionByID returns a connection of ListConnections.
func connectionByID(t *testing.T, a *App, id string) Connection {
	t.Helper()
	list, err := a.ListConnections(false)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range list {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("connection %s not listed", id)
	return Connection{}
}

// The network chosen on this computer (per connection, or the tenant's
// default) goes into the connection strings of targets without one; the
// portal's network always wins.
func TestNetworkOverrideAndDefault(t *testing.T) {
	a := newTestApp(t)
	fakeLogin(t, a)
	setAssets(a, "acme",
		pam.Asset{ID: "ssh-1", Name: "lin", Protocol: "ssh", Address: "10.1.1.2", AccessMethod: "zsp"},
		pam.Asset{ID: "db-1", Name: "pg", Protocol: "postgres", Address: "db.corp.test", TargetUser: "app", AccessMethod: "vaulted"},
		pam.Asset{ID: "rdp-1", Name: "win", Protocol: "rdp", Address: "10.1.1.3", AccessMethod: "zsp"},
		pam.Asset{ID: "net-1", Name: "lin-net", Protocol: "ssh", Address: "10.1.1.4", NetworkName: "portal-net", AccessMethod: "zsp"},
	)
	const sshID, dbID, rdpID, netID = "pam:acme:ssh-1", "pam:acme:db-1", "pam:acme:rdp-1", "pam:acme:net-1"
	user := func(id string) string {
		t.Helper()
		info, err := a.GetConnectionInfo(id)
		if err != nil {
			t.Fatal(err)
		}
		return info.Username
	}
	source := func(id, wantNet, wantSrc string) {
		t.Helper()
		if c := connectionByID(t, a, id); c.NetworkName != wantNet || c.NetworkSource != wantSrc {
			t.Fatalf("%s: network %q from %q, want %q from %q", id, c.NetworkName, c.NetworkSource, wantNet, wantSrc)
		}
	}

	// Nothing chosen: no network.
	source(sshID, "", "")
	source(netID, "portal-net", "portal")
	if u := user(sshID); u != "alice@corp.test#acme@10.1.1.2" {
		t.Fatalf("ssh user %q", u)
	}

	// Tenant default.
	var mu sync.Mutex
	var events []string
	a.onEmit = func(name string, _ ...interface{}) {
		mu.Lock()
		defer mu.Unlock()
		events = append(events, name)
	}
	setDefaultNetwork(t, a, "acme", " net-def ")
	mu.Lock()
	if !strings.Contains(strings.Join(events, " "), "settings:changed") {
		t.Fatalf("events %v", events)
	}
	mu.Unlock()
	if a.GetSettings().DefaultNetworks["acme"] != "net-def" {
		t.Fatalf("default networks %v", a.GetSettings().DefaultNetworks)
	}
	source(sshID, "net-def", "default")
	source(netID, "portal-net", "portal")
	if u := user(sshID); u != "alice@corp.test#acme@10.1.1.2#net-def" {
		t.Fatalf("ssh user with the default %q", u)
	}
	if u := user(dbID); u != "alice@corp.test#acme@app@db.corp.test#net-def" {
		t.Fatalf("db user with the default %q", u)
	}
	if u := user(netID); u != "alice@corp.test#acme@10.1.1.4#portal-net" {
		t.Fatalf("ssh user with the portal network %q", u)
	}

	// Per connection.
	if err := a.SetNetworkOverride(rdpID, "net-o"); err != nil {
		t.Fatal(err)
	}
	source(rdpID, "net-o", "override")
	source(sshID, "net-def", "default")
	if u := user(rdpID); u != "secureaccess /i alice@corp.test /s acme /a 10.1.1.3 /n net-o /m" {
		t.Fatalf("rdp user with the override %q", u)
	}
	if err := a.SetNetworkOverride(dbID, "net-db"); err != nil {
		t.Fatal(err)
	}
	if u := user(dbID); u != "alice@corp.test#acme@app@db.corp.test#net-db" {
		t.Fatalf("db user with the override %q", u)
	}
	// The SSH string of the SFTP tabs and terminals uses the same path.
	c, _, claims, err := a.resolveTarget(rdpID)
	if err != nil || c.NetworkName != "net-o" || claims == nil {
		t.Fatalf("resolveTarget %+v %v", c, err)
	}

	// A target with a portal network keeps it.
	wantErr(t, a.SetNetworkOverride(netID, "other"), i18n.T("app.network_set_by_portal"))
	// Unknown connection, invalid names.
	wantErr(t, a.SetNetworkOverride("pam:acme:missing", "n"), "connexion introuvable")
	for _, bad := range []string{"a b", "x@y", "x#y", "a/b", strings.Repeat("n", 129)} {
		wantErr(t, a.SetNetworkOverride(sshID, bad), i18n.T("app.invalid_network_name"))
		s := a.GetSettings()
		s.DefaultNetworks = map[string]string{"acme": bad}
		wantErr(t, a.SaveSettings(s), i18n.T("app.invalid_network_name"))
	}

	// Persisted, then cleared.
	b := openApp(t)
	if b.store.NetworkOverride(rdpID) != "net-o" || b.store.DefaultNetwork("acme") != "net-def" {
		t.Fatal("networks not persisted")
	}
	if err := a.SetNetworkOverride(rdpID, ""); err != nil {
		t.Fatal(err)
	}
	source(rdpID, "net-def", "default")
	s := a.GetSettings()
	s.DefaultNetworks = map[string]string{"acme": ""}
	if err := a.SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	if a.GetSettings().DefaultNetworks != nil {
		t.Fatalf("empty default kept: %v", a.GetSettings().DefaultNetworks)
	}
	source(rdpID, "", "")
	if u := user(rdpID); strings.Contains(u, "/n") {
		t.Fatalf("rdp user after clearing %q", u)
	}
}

// Local entries: their own network field first, then the default of their
// tenant (or of the only tenant signed in); "Set network…" writes their field.
func TestLocalEntryNetwork(t *testing.T) {
	a := newTestApp(t)
	fakeLogin(t, a)
	setAssets(a, "acme", []pam.Asset{}...) // fetched: empty portal
	free, _ := a.SaveEntry(store.Entry{Protocol: "ssh", Address: "10.5.5.5"})
	own, _ := a.SaveEntry(store.Entry{Protocol: "postgres", Address: "db", TargetUser: "app", NetworkName: "own-net"})
	setDefaultNetwork(t, a, "acme", "net-def")
	if c := connectionByID(t, a, free.ID); c.NetworkName != "net-def" || c.NetworkSource != "default" {
		t.Fatalf("free entry %+v", c)
	}
	if c := connectionByID(t, a, own.ID); c.NetworkName != "own-net" || c.NetworkSource != "portal" {
		t.Fatalf("entry with a network %+v", c)
	}
	info, err := a.GetConnectionInfo(free.ID)
	if err != nil || info.Username != "alice@corp.test#acme@10.5.5.5#net-def" {
		t.Fatalf("free entry user %+v %v", info, err)
	}
	// The default is not written into the entry.
	if e, _ := a.store.Entry(free.ID); e.NetworkName != "" {
		t.Fatalf("entry changed: %+v", e)
	}

	if err := a.SetNetworkOverride(free.ID, "chosen"); err != nil {
		t.Fatal(err)
	}
	if e, _ := a.store.Entry(free.ID); e.NetworkName != "chosen" || a.store.NetworkOverride(free.ID) != "" {
		t.Fatalf("entry network %+v", e)
	}
	if c := connectionByID(t, a, free.ID); c.NetworkName != "chosen" || c.NetworkSource != "portal" {
		t.Fatalf("entry after set %+v", c)
	}

	// Several tenants: an entry without a tenant has no default.
	loginTenant(t, a, "globex")
	setAssets(a, "globex", []pam.Asset{}...)
	if err := a.SetNetworkOverride(free.ID, ""); err != nil {
		t.Fatal(err)
	}
	if c := connectionByID(t, a, free.ID); c.NetworkName != "" || c.NetworkSource != "" {
		t.Fatalf("entry without a tenant among several %+v", c)
	}
	pinned, _ := a.SaveEntry(store.Entry{Protocol: "ssh", Address: "10.5.5.6", Tenant: "acme"})
	if c := connectionByID(t, a, pinned.ID); c.NetworkName != "net-def" {
		t.Fatalf("entry of acme %+v", c)
	}
}

func TestListNetworksNeedsTenant(t *testing.T) {
	a := newTestApp(t)
	_, err := a.ListNetworks("")
	wantErr(t, err, i18n.T("app.you_not_signed_in"))
	fakeLogin(t, a)
	_, err = a.ListNetworks("globex")
	wantErr(t, err, "globex")
}

// setDefaultNetwork saves a tenant's default network as Settings → PAM
// networks does: through SaveSettings.
func setDefaultNetwork(t *testing.T, a *App, tenant, network string) {
	t.Helper()
	s := a.GetSettings()
	if s.DefaultNetworks == nil {
		s.DefaultNetworks = map[string]string{}
	}
	s.DefaultNetworks[tenant] = network
	if err := a.SaveSettings(s); err != nil {
		t.Fatal(err)
	}
}
