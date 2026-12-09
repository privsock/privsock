package pam

import (
	"reflect"
	"testing"
)

// Account details as the vault sends them (demo tenant, trimmed).
func TestAccountDetailsScope(t *testing.T) {
	for _, c := range []struct{ body, want string }{
		{`{"Details":{"DualControlStatus":"RequestNeeded","SkipDualControlByPSM":true}}`, ApprovalScopePassword},
		{`{"Details":{"DualControlStatus":"RequestNeeded","SkipDualControlByPSM":false}}`, ApprovalScopeConnect},
		{`{"Details":{"DualControlStatus":"RequestNotNeeded","SkipDualControlByPSM":false}}`, ApprovalScopeNone},
		{`{"Details":{"DualControlStatus":"RequestNotNeeded","SkipDualControlByPSM":true}}`, ApprovalScopeNone},
		{`{"Details":{"DualControlStatus":"Approved"}}`, ApprovalScopeConnect},
	} {
		d, err := parseAccountDetails([]byte(c.body))
		if got := d.Scope(); err != nil || got != c.want {
			t.Errorf("%s: %q, %v; want %q", c.body, got, err, c.want)
		}
		if d.Components != nil {
			t.Errorf("%s: components %v", c.body, d.Components)
		}
	}
	for _, bad := range []string{`{}`, `{"Details":{}}`, `not json`} {
		if _, err := parseAccountDetails([]byte(bad)); err == nil {
			t.Errorf("%s: no error", bad)
		}
	}
}

// The components the vault offers the user: the default first, then by
// display name; PSMP-* left out; the ID when there is no name.
func TestAccountDetailsComponents(t *testing.T) {
	body := `{"ActionsToDisplay":{"ConnectionDisplay":{"ConnectionComponents":{"PSM-ADUC":"PSM-ADUC","PSM-DNS":"PSM-DNS",
		"PSM-RDP-LA":"PSM-RDP-LA","PSM-SQLServerMgmtStudio-Win":"SQL Server Mgmt Studio","PSM-SSH":"SSH","PSMP-SSH":"Proxy","PSM-X":""},
		"DefaultConnectionComponent":"PSM-RDP-LA"},"DisplyedActions":["SHOW","COPY","CONNECT"]},
		"Details":{"DualControlStatus":"RequestNeeded","SkipDualControlByPSM":true}}`
	d, err := parseAccountDetails([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	want := []PSMComponent{{"PSM-RDP-LA", "PSM-RDP-LA"}, {"PSM-ADUC", "PSM-ADUC"}, {"PSM-DNS", "PSM-DNS"}, {"PSM-X", "PSM-X"},
		{"PSM-SQLServerMgmtStudio-Win", "SQL Server Mgmt Studio"}, {"PSM-SSH", "SSH"}}
	if !reflect.DeepEqual(d.Components, want) {
		t.Fatalf("components %v\nwant %v", d.Components, want)
	}
	if d.Scope() != ApprovalScopePassword {
		t.Fatalf("scope %s", d.Scope())
	}
}
