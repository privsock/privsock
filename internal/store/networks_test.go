package store

import (
	"path/filepath"
	"reflect"
	"testing"
)

// The effective network: the target's own, then the one chosen for the
// connection, then the tenant's default.
func TestEffectiveNetworkPrecedence(t *testing.T) {
	t.Parallel()
	s, path := openTemp(t)
	check := func(id, tenant, own, wantNet, wantSrc string) {
		t.Helper()
		if n, src := s.EffectiveNetwork(id, tenant, own); n != wantNet || src != wantSrc {
			t.Fatalf("EffectiveNetwork(%q, %q, %q) = %q %q, want %q %q", id, tenant, own, n, src, wantNet, wantSrc)
		}
	}
	check("pam:acme:a1", "acme", "", "", "")
	if err := s.SetDefaultNetwork("acme", "net-default"); err != nil {
		t.Fatal(err)
	}
	check("pam:acme:a1", "acme", "", "net-default", NetworkFromDefault)
	check("pam:globex:a1", "globex", "", "", "") // another tenant
	check("local-1", "", "", "", "")             // no tenant: no default
	if err := s.SetNetworkOverride("pam:acme:a1", "net-chosen"); err != nil {
		t.Fatal(err)
	}
	check("pam:acme:a1", "acme", "", "net-chosen", NetworkFromOverride)
	check("pam:acme:a2", "acme", "", "net-default", NetworkFromDefault)
	check("pam:acme:a1", "acme", "net-portal", "net-portal", NetworkFromTarget)
	if s.NetworkOverride("pam:acme:a1") != "net-chosen" || s.DefaultNetwork("acme") != "net-default" {
		t.Fatal("getters")
	}

	// Persisted: overrides in the document, defaults in the settings.
	d := readDoc(t, path)
	if !reflect.DeepEqual(d.NetworkOverrides, map[string]string{"pam:acme:a1": "net-chosen"}) ||
		!reflect.DeepEqual(d.Settings.DefaultNetworks, map[string]string{"acme": "net-default"}) {
		t.Fatalf("on disk: %v %v", d.NetworkOverrides, d.Settings.DefaultNetworks)
	}
	reopened, err := openPath(path)
	if err != nil {
		t.Fatal(err)
	}
	if n, src := reopened.EffectiveNetwork("pam:acme:a1", "acme", ""); n != "net-chosen" || src != NetworkFromOverride {
		t.Fatalf("after reopen: %q %q", n, src)
	}
	if reopened.Settings().DefaultNetworks["acme"] != "net-default" {
		t.Fatal("default network lost on reopen")
	}

	// "" clears.
	if err := s.SetNetworkOverride("pam:acme:a1", ""); err != nil {
		t.Fatal(err)
	}
	check("pam:acme:a1", "acme", "", "net-default", NetworkFromDefault)
	if err := s.SetDefaultNetwork("acme", ""); err != nil {
		t.Fatal(err)
	}
	check("pam:acme:a1", "acme", "", "", "")
	if d := readDoc(t, path); len(d.NetworkOverrides) != 0 || len(d.Settings.DefaultNetworks) != 0 {
		t.Fatalf("cleared values still on disk: %v %v", d.NetworkOverrides, d.Settings.DefaultNetworks)
	}
}

// The settings returned are copies: changing their default networks does not
// change the store; saving the settings replaces them.
func TestDefaultNetworksCopyAndSave(t *testing.T) {
	t.Parallel()
	s, _ := openTemp(t)
	if err := s.SetDefaultNetwork("acme", "n1"); err != nil {
		t.Fatal(err)
	}
	st := s.Settings()
	st.DefaultNetworks["acme"] = "changed"
	if s.DefaultNetwork("acme") != "n1" {
		t.Fatal("the settings copy shares its map with the store")
	}
	st.DefaultNetworks = map[string]string{"globex": "n2"}
	if err := s.SaveSettings(st); err != nil {
		t.Fatal(err)
	}
	if s.DefaultNetwork("acme") != "" || s.DefaultNetwork("globex") != "n2" {
		t.Fatalf("saved defaults %v", s.Settings().DefaultNetworks)
	}
}

func TestDeleteEntryClearsNetworkOverride(t *testing.T) {
	t.Parallel()
	s, path := openTemp(t)
	if err := s.SaveEntry(Entry{ID: "local-1", Protocol: "ssh", Address: "a"}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"local-1", "pam:acme:a1"} {
		if err := s.SetNetworkOverride(id, "n"); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.DeleteEntry("local-1"); err != nil {
		t.Fatal(err)
	}
	if s.NetworkOverride("local-1") != "" || s.NetworkOverride("pam:acme:a1") != "n" {
		t.Fatal("deleting an entry must remove only its network")
	}
	if d := readDoc(t, path); !reflect.DeepEqual(d.NetworkOverrides, map[string]string{"pam:acme:a1": "n"}) {
		t.Fatalf("networks on disk = %v", d.NetworkOverrides)
	}
}

// A network that cannot be saved is not kept.
func TestFailedNetworkSave(t *testing.T) {
	t.Parallel()
	s, _ := openTemp(t)
	s.mu.Lock()
	s.path = filepath.Join(t.TempDir(), "missing", "config.json")
	s.mu.Unlock()
	if err := s.SetNetworkOverride("pam:acme:a1", "n"); err == nil || s.NetworkOverride("pam:acme:a1") != "" {
		t.Fatalf("override kept after a failed save: %v", err)
	}
	if err := s.SetDefaultNetwork("acme", "n"); err == nil || s.DefaultNetwork("acme") != "" {
		t.Fatalf("default kept after a failed save: %v", err)
	}
}
