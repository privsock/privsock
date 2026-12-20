package app

import (
	"encoding/json"
	"errors"
	"reflect"
	"regexp"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"privsock/internal/i18n"
	"privsock/internal/pam"
	"privsock/internal/store"
)

// ---------------------------------------------------------------- state / settings

func TestStateWithoutSession(t *testing.T) {
	a := newTestApp(t)
	st := a.GetState()
	if st.LoggedIn || st.Username != "" || st.ExpiresAt != "" {
		t.Fatalf("logged in without a session: %+v", st)
	}
	if st.Version != Version || st.Version == "" {
		t.Fatalf("version %q, want %q", st.Version, Version)
	}
	if st.OS != runtime.GOOS {
		t.Fatalf("os %q", st.OS)
	}
	if st.Language != "fr" {
		t.Fatalf("language %q, want fr", st.Language)
	}
	if st.DBDev || st.DBDevAutopilot {
		t.Fatalf("development database mode without PRIVSOCK_DB_DEV: %+v", st)
	}
	// Either a FreeRDP client is found, or the reason is given.
	if (st.FreeRDP == "") == (st.FreeRDPError == "") {
		t.Fatalf("freerdp %q / error %q", st.FreeRDP, st.FreeRDPError)
	}

	t.Setenv("PRIVSOCK_DB_DEV", "host=127.0.0.1")
	t.Setenv("PRIVSOCK_DB_DEV_AUTOPILOT", "1")
	if st := a.GetState(); !st.DBDev || !st.DBDevAutopilot {
		t.Fatalf("PRIVSOCK_DB_DEV not reported: %+v", st)
	}
}

func TestSettingsDefaultsSaveReload(t *testing.T) {
	testHome(t)
	a := openApp(t)
	// First launch: the factory settings are written.
	got := a.GetSettings()
	if !reflect.DeepEqual(got, store.DefaultSettings()) {
		t.Fatalf("first launch settings differ from the defaults:\n%+v\n%+v", got, store.DefaultSettings())
	}
	if !reflect.DeepEqual(a.GetDefaultSettings(), store.DefaultSettings()) {
		t.Fatal("GetDefaultSettings differs from store.DefaultSettings")
	}

	s := a.GetSettings()
	s.Theme = "light"
	s.SSHMode = "external"
	s.DBMaxRows = 42
	s.RDPDrives = []store.Drive{{Name: "Docs", Path: "/tmp/docs"}}
	s.Language = "en"
	if err := a.SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a.GetSettings(), s) {
		t.Fatalf("settings not kept: %+v", a.GetSettings())
	}
	// Modifying the returned copy does not change the store.
	c := a.GetSettings()
	c.RDPDrives[0].Name = "changed"
	c.Theme = "dark"
	if a.GetSettings().Theme != "light" {
		t.Fatal("GetSettings returned a live reference")
	}

	// A new App (next launch) reads them back, factory values stay for the rest.
	b := openApp(t)
	got = b.GetSettings()
	if got.Theme != "light" || got.SSHMode != "external" || got.DBMaxRows != 42 || got.Language != "en" ||
		len(got.RDPDrives) != 1 || got.RDPDrives[0].Path != "/tmp/docs" {
		t.Fatalf("settings not persisted: %+v", got)
	}
	if got.RDPGatewayHost != store.DefaultSettings().RDPGatewayHost {
		t.Fatalf("default lost: %q", got.RDPGatewayHost)
	}
	// Defaults stay the factory ones whatever was saved.
	if b.GetDefaultSettings().Theme != "dark" {
		t.Fatal("defaults changed by SaveSettings")
	}
}

func TestLanguageSetting(t *testing.T) {
	a := newTestApp(t)
	_, err := a.ConnectTo("missing", "", 0, 0, 100)
	wantErr(t, err, "connexion introuvable")

	for lang, msg := range map[string]string{
		"en": "connection not found",
		"de": "Verbindung nicht gefunden",
		"es": "no se encuentra la conexión",
		"it": "connessione non trovata",
		"fr": "connexion introuvable",
	} {
		s := a.GetSettings()
		s.Language = lang
		if err := a.SaveSettings(s); err != nil {
			t.Fatal(err)
		}
		if i18n.Lang() != lang || a.GetState().Language != lang {
			t.Fatalf("language %q: i18n %q, state %q", lang, i18n.Lang(), a.GetState().Language)
		}
		_, err := a.ConnectTo("missing", "", 0, 0, 100)
		wantErr(t, err, msg)
	}

	// The saved language is applied when the application starts.
	s := a.GetSettings()
	s.Language = "de"
	if err := a.SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	i18n.Set("fr")
	openApp(t)
	if i18n.Lang() != "de" {
		t.Fatalf("language at startup %q, want de", i18n.Lang())
	}

	// An unsupported language falls back to a supported one.
	s.Language = "xx"
	if err := a.SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, l := range i18n.Supported {
		found = found || l == i18n.Lang()
	}
	if !found {
		t.Fatalf("unsupported language resolved to %q", i18n.Lang())
	}
}

func TestKeyboardInfo(t *testing.T) {
	a := newTestApp(t)
	info := a.GetKeyboardInfo()
	if len(info.Layouts) == 0 {
		t.Fatal("no keyboard layout offered")
	}
	seen := map[string]bool{}
	for _, l := range info.Layouts {
		raw, _ := json.Marshal(l)
		if seen[string(raw)] {
			t.Fatalf("duplicate layout %s", raw)
		}
		seen[string(raw)] = true
	}
}

// ---------------------------------------------------------------- local entries

func TestEntriesLifecycle(t *testing.T) {
	a := newTestApp(t)

	list, err := a.ListConnections(false)
	if err != nil {
		t.Fatal(err)
	}
	if list == nil || len(list) != 0 {
		t.Fatalf("expected an empty (non nil) list, got %#v", list)
	}

	// Validation.
	_, err = a.SaveEntry(store.Entry{Protocol: "rdp", Address: "   "})
	wantErr(t, err, "l'adresse est obligatoire")
	_, err = a.SaveEntry(store.Entry{Protocol: "telnet", Address: "host"})
	wantErr(t, err, "protocole invalide")
	_, err = a.SaveEntry(store.Entry{Address: "host"})
	wantErr(t, err, "protocole invalide")

	// Creation: trimmed, name defaults to the address, generated ID.
	rdp, err := a.SaveEntry(store.Entry{Protocol: "rdp", Address: "  srv1.corp.test ", Folder: "Prod", Domain: "corp.test"})
	if err != nil {
		t.Fatal(err)
	}
	if rdp.Address != "srv1.corp.test" || rdp.Name != "srv1.corp.test" {
		t.Fatalf("not normalized: %+v", rdp)
	}
	if !regexp.MustCompile(`^local-[0-9a-f]{16}$`).MatchString(rdp.ID) {
		t.Fatalf("generated id %q", rdp.ID)
	}
	ssh, err := a.SaveEntry(store.Entry{Protocol: "ssh", Name: " Bastion ", Address: "10.0.0.6", Port: 2222, TargetUser: "root", Folder: "Prod/Linux"})
	if err != nil {
		t.Fatal(err)
	}
	if ssh.Name != "Bastion" || ssh.ID == rdp.ID {
		t.Fatalf("bad entry %+v", ssh)
	}
	db, err := a.SaveEntry(store.Entry{Protocol: "postgres", Name: "Shop DB", Address: "db.corp.test", TargetUser: "app", Description: "orders"})
	if err != nil {
		t.Fatal(err)
	}

	list, err = a.ListConnections(true) // refresh without a session: local entries only
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 {
		t.Fatalf("got %d connections", len(list))
	}
	byID := map[string]Connection{}
	for _, c := range list {
		if c.Source != "local" || c.AccessMethod != "local" {
			t.Fatalf("local entry exposed as %+v", c)
		}
		byID[c.ID] = c
	}
	if c := byID[ssh.ID]; c.Protocol != "ssh" || c.Port != 2222 || c.TargetUser != "root" || c.Folder != "Prod/Linux" {
		t.Fatalf("ssh entry %+v", c)
	}
	if c := byID[db.ID]; c.Description != "orders" || c.Protocol != "postgres" {
		t.Fatalf("db entry %+v", c)
	}

	// Edit: same ID, replaced in place (folder moved, renamed).
	ssh.Name = "Bastion 2"
	ssh.Folder = "Archive"
	if _, err := a.SaveEntry(ssh); err != nil {
		t.Fatal(err)
	}
	list, _ = a.ListConnections(false)
	if len(list) != 3 {
		t.Fatalf("edit duplicated the entry: %d", len(list))
	}
	for _, c := range list {
		if c.ID == ssh.ID && (c.Name != "Bastion 2" || c.Folder != "Archive") {
			t.Fatalf("edit not applied: %+v", c)
		}
	}

	// Favorites.
	on, err := a.ToggleFavorite(rdp.ID)
	if err != nil || !on {
		t.Fatalf("toggle on: %v %v", on, err)
	}
	if !favorite(t, a, rdp.ID) || favorite(t, a, ssh.ID) {
		t.Fatal("favorite flag not reported")
	}

	// Everything survives a restart.
	b := openApp(t)
	list, _ = b.ListConnections(false)
	if len(list) != 3 || !favorite(t, b, rdp.ID) {
		t.Fatalf("not persisted: %+v", list)
	}

	off, err := b.ToggleFavorite(rdp.ID)
	if err != nil || off {
		t.Fatalf("toggle off: %v %v", off, err)
	}
	if favorite(t, b, rdp.ID) {
		t.Fatal("still a favorite")
	}

	// Deletion.
	if err := b.DeleteEntry(ssh.ID); err != nil {
		t.Fatal(err)
	}
	if err := b.DeleteEntry("unknown"); err != nil {
		t.Fatalf("deleting an unknown entry: %v", err)
	}
	list, _ = b.ListConnections(false)
	if len(list) != 2 {
		t.Fatalf("got %d connections after delete", len(list))
	}
	for _, c := range list {
		if c.ID == ssh.ID {
			t.Fatal("deleted entry still listed")
		}
	}
	_, err = b.ConnectTo(ssh.ID, "", 0, 0, 100)
	wantErr(t, err, "connexion introuvable")
}

func favorite(t *testing.T, a *App, id string) bool {
	t.Helper()
	list, err := a.ListConnections(false)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range list {
		if c.ID == id {
			return c.Favorite
		}
	}
	t.Fatalf("connection %s not listed", id)
	return false
}

// ---------------------------------------------------------------- connecting without / with a PAM session

func TestConnectRequiresPAMSession(t *testing.T) {
	a := newTestApp(t)
	var ids []string
	for _, p := range []string{"rdp", "ssh", "postgres"} {
		e, err := a.SaveEntry(store.Entry{Protocol: p, Address: p + ".corp.test"})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, e.ID)
	}
	for _, id := range ids {
		_, err := a.ConnectTo(id, "", 1280, 800, 200)
		wantErr(t, err, "vous n'êtes pas connecté au PAM")
		_, err = a.GetConnectionInfo(id)
		wantErr(t, err, "vous n'êtes pas connecté au PAM")
		wantErr(t, a.SSHStart("tab", id, 80, 24), "vous n'êtes pas connecté au PAM")
		_, err = a.SFTPOpen("tab", id)
		wantErr(t, err, "vous n'êtes pas connecté au PAM")
	}
	_, err := a.DBOpen("tab", ids[2])
	wantErr(t, err, "vous n'êtes pas connecté au PAM")
	_, err = a.DBOpen("tab", ids[1])
	wantErr(t, err, "protocole non supporté\u00a0: ssh")
	wantErr(t, a.DBPsqlStart("tab", ids[2], "", 80, 24), "vous n'êtes pas connecté au PAM")
	_, err = a.ConnectionMFAPassword(ids[0])
	wantErr(t, err, "vous n'êtes pas connecté au PAM")
	_, err = a.SaveConnectionMFASSHKey(ids[1])
	wantErr(t, err, "vous n'êtes pas connecté au PAM")
	_, err = a.ConnectionMFADBToken(ids[2])
	wantErr(t, err, "vous n'êtes pas connecté au PAM")

	// Unknown connections are reported before the session.
	_, err = a.ConnectTo("nope", "", 0, 0, 100)
	wantErr(t, err, "connexion introuvable")
	_, err = a.GetConnectionInfo("nope")
	wantErr(t, err, "connexion introuvable")
	// The development database is only reachable with PRIVSOCK_DB_DEV.
	_, err = a.DBOpen("tab", DevDBConnection)
	wantErr(t, err, "connexion introuvable")

	// A failed connection is not recorded as recent.
	list, _ := a.ListConnections(false)
	for _, c := range list {
		if c.LastUsed != "" {
			t.Fatalf("recent recorded without connecting: %+v", c)
		}
	}
}

func TestAuthenticationBindingsWithoutFlow(t *testing.T) {
	a := newTestApp(t)
	_, err := a.AuthSelect("mech")
	wantErr(t, err, "aucune authentification en cours")
	_, err = a.AuthAnswer("123456")
	wantErr(t, err, "aucune authentification en cours")
	_, err = a.AuthStart("   ", "pw", "acme", "")
	wantErr(t, err, "le nom d'utilisateur est obligatoire")
	if a.GetSettings().LastUsername != "" {
		t.Fatal("an invalid start must not remember the user name")
	}
	a.AuthCancel() // no flow: no-op
	a.Logout()     // no session: no-op
	if a.GetState().LoggedIn {
		t.Fatal("logged in")
	}
}

func TestSessionState(t *testing.T) {
	a := newTestApp(t)
	fakeLogin(t, a)
	st := a.GetState()
	if !st.LoggedIn || st.Username != "alice@corp.test" || st.Subdomain != "acme" || st.PlatformDomain != "example.test" {
		t.Fatalf("state %+v", st)
	}
	exp, err := time.Parse(time.RFC3339, st.ExpiresAt)
	if err != nil || time.Until(exp) < 50*time.Minute {
		t.Fatalf("expiry %q (%v)", st.ExpiresAt, err)
	}
	a.Logout()
	if st := a.GetState(); st.LoggedIn || st.Username != "" {
		t.Fatalf("still logged in after Logout: %+v", st)
	}
	_, err = a.GetConnectionInfo("x")
	wantErr(t, err, "connexion introuvable")
}

func TestConnectionInfoAndConnectWithSession(t *testing.T) {
	a := newTestApp(t)
	token := fakeLogin(t, a)

	rdp, _ := a.SaveEntry(store.Entry{Protocol: "rdp", Name: "Win", Address: "win1.corp.test", Domain: "other.test", NetworkName: "net1"})
	ssh, _ := a.SaveEntry(store.Entry{Protocol: "ssh", Name: "Lin", Address: "10.0.0.6", Port: 2222, TargetUser: "root"})
	db, _ := a.SaveEntry(store.Entry{Protocol: "postgres", Name: "DB", Address: "db.corp.test", TargetUser: "app", NetworkName: "net1"})

	info, err := a.GetConnectionInfo(rdp.ID)
	if err != nil {
		t.Fatal(err)
	}
	if info.Protocol != "rdp" || info.Host != "acme.rdp.example.test" || info.Gateway != info.Host {
		t.Fatalf("rdp info %+v", info)
	}
	if want := "secureaccess /i alice@corp.test /s acme /a win1.corp.test /d other.test /n net1 /m"; info.Username != want {
		t.Fatalf("rdp user %q, want %q", info.Username, want)
	}
	if !strings.HasPrefix(info.Command, "sdl-freerdp3 /v:acme.rdp.example.test /u:'secureaccess") ||
		!strings.Contains(info.Command, "<jeton MFA caching>") || !strings.Contains(info.Command, "/gateway:g:acme.rdp.example.test") {
		t.Fatalf("rdp command %q", info.Command)
	}

	info, err = a.GetConnectionInfo(ssh.ID)
	if err != nil {
		t.Fatal(err)
	}
	if want := (ConnectionInfo{
		Protocol: "ssh", Host: "acme.ssh.example.test", Port: 22,
		Username: "alice@corp.test#acme@root@10.0.0.6:2222",
		Command:  "ssh 'alice@corp.test#acme@root@10.0.0.6:2222'@acme.ssh.example.test",
	}); info != want {
		t.Fatalf("ssh info\n%+v\nwant\n%+v", info, want)
	}

	info, err = a.GetConnectionInfo(db.ID)
	if err != nil {
		t.Fatal(err)
	}
	if want := (ConnectionInfo{
		Protocol: "postgres", Host: "acme.postgres.example.test", Port: 5432,
		Username: "alice@corp.test#acme@app@db.corp.test#net1",
		Command:  "PGSSLROOTCERT=system psql 'host=acme.postgres.example.test port=5432 user=alice@corp.test#acme@app@db.corp.test#net1 dbname=postgres sslmode=verify-full'",
	}); info != want {
		t.Fatalf("postgres info\n%+v\nwant\n%+v", info, want)
	}
	// "No verification" setting: sslmode=require, no system authorities.
	s := a.GetSettings()
	s.DBSSLMode, s.DBDefaultDatabase = "require", "shop"
	if err := a.SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	if info, err := a.GetConnectionInfo(db.ID); err != nil ||
		info.Command != "psql 'host=acme.postgres.example.test port=5432 user=alice@corp.test#acme@app@db.corp.test#net1 dbname=shop sslmode=require'" {
		t.Fatalf("postgres command without verification %q %v", info.Command, err)
	}
	s.DBSSLMode, s.DBDefaultDatabase = "verify-full", "postgres"
	if err := a.SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	for _, c := range []string{info.Command, info.Username} {
		if strings.Contains(c, token) {
			t.Fatal("the platform token leaked into the connection info")
		}
	}

	// SSH (embedded mode) and PostgreSQL only tell the UI which tab to open.
	before := time.Now().Add(-time.Second)
	res, err := a.ConnectTo(ssh.ID, "", 0, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	if res.Action != "ssh-embedded" || !strings.HasPrefix(res.SessionID, "ssh-") || res.Name != "Lin" {
		t.Fatalf("ssh connect %+v", res)
	}
	res, err = a.ConnectTo(db.ID, "", 0, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	if res.Action != "db" || !strings.HasPrefix(res.SessionID, "db-") || res.Name != "DB" {
		t.Fatalf("db connect %+v", res)
	}

	// Both are now recents (persisted).
	b := openApp(t)
	list, _ := b.ListConnections(false)
	for _, c := range list {
		switch c.ID {
		case ssh.ID, db.ID:
			used, err := time.Parse(time.RFC3339, c.LastUsed)
			if err != nil || used.Before(before.Truncate(time.Second)) {
				t.Fatalf("recent of %s: %q", c.Name, c.LastUsed)
			}
		case rdp.ID:
			if c.LastUsed != "" {
				t.Fatalf("rdp never connected but recent: %q", c.LastUsed)
			}
		}
	}

	// Deleting an entry forgets its recent.
	if err := b.DeleteEntry(ssh.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := b.store.LastUsed(ssh.ID); ok {
		t.Fatal("recent kept after delete")
	}
}

func TestPortalAssetsMergedWithLocalEntries(t *testing.T) {
	a := newTestApp(t)
	fakeLogin(t, a)
	// Assets already fetched from the portal (ListConnections does not call
	// the platform again without refresh).
	setAssets(a, "acme",
		pam.Asset{ID: "12_34", Name: "WIN-VAULT", Protocol: "rdp", Address: "10.1.1.1", TargetUser: "adm", Domain: "corp.test", AccessMethod: "vaulted", PlatformID: "WinDomain"},
		pam.Asset{ID: "zsp-1", Name: "lin-zsp", Protocol: "ssh", Address: "10.1.1.2", AccessMethod: "zsp", Favorite: true},
	)
	local, _ := a.SaveEntry(store.Entry{Protocol: "ssh", Address: "10.1.1.3"})
	if _, err := a.ToggleFavorite("pam:acme:12_34"); err != nil {
		t.Fatal(err)
	}

	list, err := a.ListConnections(false)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 {
		t.Fatalf("got %d connections", len(list))
	}
	if list[0].ID != "pam:acme:12_34" || list[0].Source != "pam" || list[0].Tenant != "acme" || !list[0].Favorite || list[0].PlatformID != "WinDomain" {
		t.Fatalf("vaulted asset %+v", list[0])
	}
	if list[1].ID != "pam:acme:zsp-1" || !list[1].Favorite {
		t.Fatalf("portal favorite lost: %+v", list[1])
	}
	if list[2].ID != local.ID || list[2].Source != "local" {
		t.Fatalf("local entry %+v", list[2])
	}

	// The vaulted account ID goes into the RDP connection string.
	info, err := a.GetConnectionInfo("pam:acme:12_34")
	if err != nil {
		t.Fatal(err)
	}
	if want := "secureaccess /i alice@corp.test /s acme /a 10.1.1.1 /u adm /d corp.test /v 12_34 /m"; info.Username != want {
		t.Fatalf("vaulted user %q, want %q", info.Username, want)
	}
	res, err := a.ConnectTo("pam:acme:zsp-1", "", 0, 0, 100)
	if err != nil || res.Action != "ssh-embedded" {
		t.Fatalf("connect asset: %+v %v", res, err)
	}

	// Logout forgets the assets: only local entries remain.
	a.Logout()
	list, err = a.ListConnections(false)
	if err != nil || len(list) != 1 || list[0].ID != local.ID {
		t.Fatalf("after logout: %+v %v", list, err)
	}
	_, err = a.GetConnectionInfo("pam:acme:12_34")
	wantErr(t, err, "connexion introuvable")
}

// setAssets installs the portal machines of a signed-in tenant, as if fetched.
func setAssets(a *App, key string, assets ...pam.Asset) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, t := range a.tenants {
		if t.key == key {
			t.assets = assets
		}
	}
}

// loginTenant signs in to another tenant (subdomain), as the authentication flow would.
func loginTenant(t *testing.T, a *App, subdomain string) {
	t.Helper()
	client, err := pam.NewClient(&pam.Result{Username: "alice@corp.test", IdentityURL: "https://id.example.test",
		Token: fakeTenantToken(t, subdomain), Cookies: []byte("[]")})
	if err != nil {
		t.Fatal(err)
	}
	a.addTenant(client)
}

// Several tenants at once: each portal's machines, connected through their own
// tenant; local entries through the chosen one; per-tenant sign-out.
func TestMultiTenant(t *testing.T) {
	a := newTestApp(t)
	fakeLogin(t, a)
	loginTenant(t, a, "globex")
	loginTenant(t, a, "acme") // signing in again replaces the session, no duplicate
	// The same asset ID on both portals: two distinct connections.
	setAssets(a, "acme", pam.Asset{ID: "a1", Name: "srv-acme", Protocol: "ssh", Address: "10.0.0.1"})
	setAssets(a, "globex", pam.Asset{ID: "a1", Name: "srv-globex", Protocol: "ssh", Address: "10.9.0.1"})

	st := a.GetState()
	if !st.LoggedIn || len(st.Tenants) != 2 || st.Tenants[0].Key != "acme" || st.Tenants[1].Key != "globex" || st.Tenants[1].Subdomain != "globex" {
		t.Fatalf("tenants %+v", st.Tenants)
	}

	list, err := a.ListConnections(false)
	if err != nil || len(list) != 2 {
		t.Fatalf("connections %+v %v", list, err)
	}
	if list[0].ID != "pam:acme:a1" || list[1].ID != "pam:globex:a1" || list[1].Tenant != "globex" {
		t.Fatalf("connections %+v", list)
	}
	info, err := a.GetConnectionInfo("pam:globex:a1")
	if err != nil || !strings.Contains(info.Username, "#globex@") || !strings.Contains(info.Host, "globex.ssh.") {
		t.Fatalf("globex connection string %+v %v", info, err)
	}

	// Local entries: through their tenant; without one, ambiguous.
	free, _ := a.SaveEntry(store.Entry{Protocol: "ssh", Address: "10.5.5.5"})
	_, err = a.GetConnectionInfo(free.ID)
	wantErr(t, err, i18n.T("app.choose_tenant"))
	pinned, _ := a.SaveEntry(store.Entry{Protocol: "ssh", Address: "10.5.5.6", Tenant: "globex"})
	if info, err := a.GetConnectionInfo(pinned.ID); err != nil || !strings.Contains(info.Username, "#globex@") {
		t.Fatalf("local entry through globex %+v %v", info, err)
	}
	_, err = a.SaveConnectionMFASSHKey(free.ID)
	wantErr(t, err, i18n.T("app.choose_tenant"))
	_, err = a.ConnectionMFAPassword(free.ID)
	wantErr(t, err, i18n.Tf("common.unsupported_protocol", "ssh"))

	// Signing out of one tenant keeps the other.
	a.LogoutTenant("globex")
	st = a.GetState()
	if len(st.Tenants) != 1 || st.Tenants[0].Key != "acme" {
		t.Fatalf("after globex sign-out %+v", st.Tenants)
	}
	_, err = a.GetConnectionInfo(pinned.ID)
	wantErr(t, err, "globex")
	if info, err := a.GetConnectionInfo(free.ID); err != nil || !strings.Contains(info.Username, "#acme@") {
		t.Fatalf("local entry through the only tenant %+v %v", info, err)
	}
	a.LogoutTenant("acme")
	if a.GetState().LoggedIn {
		t.Fatal("still signed in after the last tenant")
	}
}

// Favorites and recents saved before tenants (asset ID alone) still apply.
func TestLegacyFavorites(t *testing.T) {
	a := newTestApp(t)
	fakeLogin(t, a)
	setAssets(a, "acme", pam.Asset{ID: "old-1", Name: "srv", Protocol: "ssh", Address: "10.0.0.1"})
	if _, err := a.store.ToggleFavorite("old-1"); err != nil {
		t.Fatal(err)
	}
	_ = a.store.Touch("old-1")
	list, _ := a.ListConnections(false)
	if len(list) != 1 || !list[0].Favorite || list[0].LastUsed == "" {
		t.Fatalf("legacy favorite / recent lost: %+v", list)
	}
	if fav, err := a.ToggleFavorite(list[0].ID); err != nil || fav {
		t.Fatalf("unfavorite: %v %v", fav, err)
	}
	if list, _ = a.ListConnections(false); list[0].Favorite {
		t.Fatal("legacy favorite not removed")
	}
}

// ---------------------------------------------------------------- version / viewer / helpers

func TestVersion(t *testing.T) {
	if Version == "" {
		t.Fatal("empty version")
	}
	bi := func(kv ...string) *debug.BuildInfo {
		info := &debug.BuildInfo{}
		for i := 0; i < len(kv); i += 2 {
			info.Settings = append(info.Settings, debug.BuildSetting{Key: kv[i], Value: kv[i+1]})
		}
		return info
	}
	for _, c := range []struct {
		info *debug.BuildInfo
		want string
	}{
		{nil, "dev"},
		{bi(), "dev"},
		{bi("vcs.modified", "true"), "dev"},
		{bi("vcs.revision", "1bd5186f00aa77"), "g1bd5186"},
		{bi("vcs.revision", "1bd5186f00aa77", "vcs.modified", "false"), "g1bd5186"},
		{bi("vcs.revision", "1bd5186f00aa77", "vcs.modified", "true"), "g1bd5186-dirty"},
		{bi("vcs.revision", "abc"), "gabc"},
	} {
		if got := buildInfoVersion(c.info); got != c.want {
			t.Errorf("buildInfoVersion(%v) = %q, want %q", c.info, got, c.want)
		}
	}
}

// fakeShell is the user interface of the tests: it records what the App asks.
type fakeShell struct {
	mu      sync.Mutex
	events  []string
	viewers map[string]func() // open detached windows and their close callbacks
	opened  int               // detached windows opened
	focused []string          // detached windows brought forward
	tray    TrayState
	infos   map[string]ViewerInfo // what the detached windows were opened with
	save    string                // answer of the save dialog ("" = canceled)
}

func (f *fakeShell) Emit(name string, args []any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	raw, _ := json.Marshal(args)
	f.events = append(f.events, name+" "+string(raw))
}
func (f *fakeShell) OpenFile(string) (string, error)      { return "", nil }
func (f *fakeShell) OpenDirectory(string) (string, error) { return "", nil }
func (f *fakeShell) SaveFile(saveOptions) (string, error) { return f.save, nil }
func (f *fakeShell) OpenURL(string)                       {}
func (f *fakeShell) ClipboardText() (string, error)       { return "", nil }
func (f *fakeShell) SetClipboardText(string) error        { return nil }
func (f *fakeShell) OpenViewer(info ViewerInfo, onClosed func()) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.viewers[info.SessionID] = onClosed
	if f.infos != nil {
		f.infos[info.SessionID] = info
	}
	f.opened++
	return nil
}
func (f *fakeShell) FocusViewer(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.focused = append(f.focused, id)
}
func (f *fakeShell) CloseViewer(id string) {
	f.mu.Lock()
	onClosed := f.viewers[id]
	delete(f.viewers, id)
	f.mu.Unlock()
	if onClosed != nil {
		onClosed() // as the window's closing event
	}
}
func (f *fakeShell) SetTray(state TrayState) {
	f.mu.Lock()
	f.tray = state
	f.mu.Unlock()
}

// A detached window shows the session of its URL (?viewer=<id>); closing it
// (or re-attaching) tells the interface, which shows the session in its tab again.
func TestDetachedViewer(t *testing.T) {
	a := newTestApp(t)
	ui := &fakeShell{viewers: map[string]func(){}}
	a.start(ui)
	if _, err := a.rdp.StartSynthetic("rdp-1", 640, 400, false, func(string) {}); err != nil {
		t.Fatal(err)
	}
	url, _ := a.rdp.URL("rdp-1")

	if err := a.RDPDetach("rdp-1", "Win", 1280, 800); err != nil {
		t.Fatal(err)
	}
	// Detaching again shows the window already open, not a second one.
	if err := a.RDPDetach("rdp-1", "Win", 1280, 800); err != nil {
		t.Fatal(err)
	}
	ui.mu.Lock()
	if ui.opened != 1 || !slices.Equal(ui.focused, []string{"rdp-1"}) {
		t.Fatalf("opened %d windows, focused %v", ui.opened, ui.focused)
	}
	ui.mu.Unlock()
	info, err := a.ViewerInfo("rdp-1")
	if want := (ViewerInfo{Kind: "rdp", SessionID: "rdp-1", URL: url, Title: "Win", Width: 1280, Height: 800}); err != nil || info != want {
		t.Fatalf("viewer info %+v %v, want %+v", info, err, want)
	}
	if _, err := a.ViewerInfo("other"); err == nil {
		t.Fatal("info of a session that is not detached")
	}
	if err := a.RDPDetach("nope", "x", 0, 0); err == nil {
		t.Fatal("detached an unknown session")
	}

	a.RDPAttach("rdp-1")
	if _, err := a.ViewerInfo("rdp-1"); err == nil {
		t.Fatal("viewer info kept after re-attaching")
	}
	ui.mu.Lock()
	defer ui.mu.Unlock()
	if len(ui.viewers) != 0 || !slices.Contains(ui.events, `rdp:attached ["rdp-1"]`) {
		t.Fatalf("viewers %v, events %v", ui.viewers, ui.events)
	}
}

// Events reach the interface with their arguments as one array, and the tray
// menu is what the interface sent.
func TestShellEventsAndTray(t *testing.T) {
	a := newTestApp(t)
	ui := &fakeShell{viewers: map[string]func(){}}
	a.start(ui)
	a.emit("ssh:closed", "tab-1", "bye")
	a.emit("sessions:changed")
	a.SetTray(TrayState{Sessions: []TrayItem{{ID: "tab-1", Label: "srv"}}})
	ui.mu.Lock()
	defer ui.mu.Unlock()
	if !slices.Equal(ui.events, []string{`ssh:closed ["tab-1","bye"]`, `sessions:changed null`}) {
		t.Fatalf("events %v", ui.events)
	}
	if len(ui.tray.Sessions) != 1 || ui.tray.Sessions[0].Label != "srv" {
		t.Fatalf("tray %+v", ui.tray)
	}
}

func TestPgQuote(t *testing.T) {
	for in, want := range map[string]string{
		"":                       `''`,
		"postgres":               `'postgres'`,
		"alice@corp#acme@db":     `'alice@corp#acme@db'`,
		"with space":             `'with space'`,
		"o'brien":                `'o\'brien'`,
		`back\slash`:             `'back\\slash'`,
		`'\`:                     `'\'\\'`,
		"dbname=x host=evil.com": `'dbname=x host=evil.com'`,
	} {
		if got := pgQuote(in); got != want {
			t.Errorf("pgQuote(%q) = %s, want %s", in, got, want)
		}
	}
}

func TestDevDBParams(t *testing.T) {
	t.Setenv("PRIVSOCK_DB_DEV", "host=127.0.0.1 port=55432 user=postgres password=pw dbname=shop sslmode=require junk")
	dialect, p := devDBParams("")
	if dialect != "postgres" || p.Host != "127.0.0.1" || p.Port != 55432 || p.User != "postgres" || p.Password != "pw" || p.Database != "shop" || p.SSLMode != "require" {
		t.Fatalf("params %s %+v", dialect, p)
	}
	if _, p := devDBParams("other"); p.Database != "other" {
		t.Fatalf("database override: %+v", p)
	}
	t.Setenv("PRIVSOCK_DB_DEV", "host=localhost")
	if _, p := devDBParams(""); p.Port != 5432 || p.Database != "postgres" || p.SSLMode != "disable" {
		t.Fatalf("defaults %+v", p)
	}
	// MySQL development server: its port, no default database.
	t.Setenv("PRIVSOCK_DB_DEV", "dialect=mysql host=localhost user=root")
	if dialect, p := devDBParams(""); dialect != "mysql" || p.Port != 3306 || p.Database != "" {
		t.Fatalf("mysql defaults %s %+v", dialect, p)
	}
}

func TestTargetWithPort(t *testing.T) {
	for _, c := range []struct {
		addr      string
		port, def int
		want      string
	}{
		{"h", 0, 3389, "h"},
		{"h", 3389, 3389, "h"},
		{"h", 3390, 3389, "h:3390"},
	} {
		if got := targetWithPort(c.addr, c.port, c.def); got != c.want {
			t.Errorf("targetWithPort(%q, %d, %d) = %q", c.addr, c.port, c.def, got)
		}
	}
}

// The UI learns about token refreshes done by the SDK: the tenants are
// re-emitted when an expiry changes, once, and cleared on sign-out.
func TestTokenExpiryEvents(t *testing.T) {
	a := newTestApp(t)
	var mu sync.Mutex
	var got [][]TenantInfo
	a.onEmit = func(name string, data ...interface{}) {
		if name == "auth:tenants" {
			mu.Lock()
			got = append(got, data[0].([]TenantInfo))
			mu.Unlock()
		}
	}
	login := func(lifetime int) {
		client, err := pam.NewClient(&pam.Result{Username: "alice@corp.test", IdentityURL: "https://id.example.test",
			Token: fakeToken(t), Cookies: []byte("[]"), TokenLifetime: lifetime})
		if err != nil {
			t.Fatal(err)
		}
		a.addTenant(client)
	}

	last := a.checkToken("") // signed out: nothing to tell
	login(600)
	last = a.checkToken(last)
	last = a.checkToken(last) // unchanged: no event
	login(7200)               // refreshed token, later expiry
	last = a.checkToken(last)
	a.Logout()
	a.checkToken(last)

	mu.Lock()
	defer mu.Unlock()
	if len(got) != 3 || len(got[0]) != 1 || len(got[1]) != 1 || len(got[2]) != 0 || got[0][0].ExpiresAt == got[1][0].ExpiresAt {
		t.Fatalf("auth:tenants events = %+v", got)
	}
	if exp, err := time.Parse(time.RFC3339, got[1][0].ExpiresAt); err != nil || time.Until(exp) < time.Hour {
		t.Fatalf("refreshed expiry %q (%v)", got[1][0].ExpiresAt, err)
	}
}

// The platform token lives about 15 minutes and is renewed automatically: a
// token far from its expiry is left alone, one about to expire is renewed,
// and only a failed renewal (refresh refused: the PAM session is over) marks
// the session expired — the one state the interface warns about.
func TestTokenRenewal(t *testing.T) {
	a := newTestApp(t)
	login := func(identity string, lifetime int) *tenant {
		client, err := pam.NewClient(&pam.Result{Username: "alice@corp.test", IdentityURL: identity,
			Token: fakeToken(t), Cookies: []byte("[]"), TokenLifetime: lifetime})
		if err != nil {
			t.Fatal(err)
		}
		a.addTenant(client)
		a.mu.Lock()
		defer a.mu.Unlock()
		return a.tenants[len(a.tenants)-1]
	}

	// Valid for 10 minutes: no renewal attempt, no warning.
	ok := login("https://127.0.0.1:1", 600)
	a.renewTokens(time.Now())
	if infos := a.tenantInfos(); len(infos) != 1 || infos[0].SessionExpired || infos[0].RenewedAt != "" {
		t.Fatalf("valid token: %+v", infos)
	}
	if ok.expired {
		t.Fatal("valid token marked expired")
	}

	// About to expire, and the identity service refuses the refresh (here,
	// unreachable): the PAM session is over.
	a.Logout()
	login("https://127.0.0.1:1", 30)
	last := a.checkToken("")
	infos := a.tenantInfos()
	if len(infos) != 1 || !infos[0].SessionExpired {
		t.Fatalf("failed renewal: %+v", infos)
	}
	if again := a.checkToken(last); again != last {
		t.Fatal("state changed without a new event reason")
	}
}

// A connection becomes recent once it opened, not when the attempt fails.
func TestRecentAfterSuccess(t *testing.T) {
	a := newTestApp(t)
	fakeLogin(t, a)
	rdp, err := a.SaveEntry(store.Entry{Protocol: "rdp", Name: "Win", Address: "win1.corp.test"})
	if err != nil {
		t.Fatal(err)
	}
	useSecrets(t, fakeSecrets{err: errors.New("platform down")})
	if _, err := a.ConnectTo(rdp.ID, "", 1280, 800, 100); err == nil {
		t.Fatal("connected without a password")
	}
	if _, ok := a.store.LastUsed(rdp.ID); ok {
		t.Fatal("failed attempt recorded as recent")
	}
	ssh, err := a.SaveEntry(store.Entry{Protocol: "ssh", Name: "Lin", Address: "10.0.0.6"})
	if err != nil {
		t.Fatal(err)
	}
	if res, err := a.ConnectTo(ssh.ID, "", 0, 0, 100); err != nil || res.Action != "ssh-embedded" {
		t.Fatalf("connect %+v %v", res, err)
	}
	if _, ok := a.store.LastUsed(ssh.ID); !ok {
		t.Fatal("opened connection not recent")
	}
}

// Signing out closes every session: external FreeRDP clients, PSM session
// windows and the requests kept for the browser too, and the sessions still
// opening once open.
func TestLogoutClosesEverySession(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX sleep as the FreeRDP client")
	}
	a, id := psmApp(t)
	f := &fakePSM{conn: &pam.PSMConnection{GatewayURL: "https://gw.example.test/guac/", GatewayRequest: "tok", VaultHost: "acme.privilegecloud.example.test"}}
	_, w := usePSM(t, f, true)
	if _, err := a.ConnectPSM("psm-1", id, "", ""); err != nil {
		t.Fatal(err)
	}
	// Now without session windows (the fake's windows are another's: w2).
	_, w2 := usePSM(t, f, false)
	if _, err := a.ConnectPSM("psm-2", id, "", ""); err != nil {
		t.Fatal(err)
	}
	if err := a.procs.Start("rdp-ext", "c1", "Win", protoRDP, "win1", "sleep", []string{"30"}, nil); err != nil {
		t.Fatal(err)
	}
	opening := a.beginOpen("db-1")
	defer a.endOpen(opening)

	a.Logout()
	if a.GetState().LoggedIn {
		t.Fatal("still signed in")
	}
	if len(w.opened) != 1 || !slices.Equal(w2.closed, []string{"psm-1"}) {
		t.Fatalf("PSM windows closed %v", w2.closed)
	}
	if _, ok := a.psmPending.Load("psm-2"); ok {
		t.Fatal("PSM request kept after signing out")
	}
	if !a.openClosed(opening) {
		t.Fatal("opening session not closed")
	}
	for deadline := time.Now().Add(5 * time.Second); len(a.procs.List()) > 0; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("external clients still running: %+v", a.procs.List())
		}
	}
}
