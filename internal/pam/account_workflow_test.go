package pam

import (
	"reflect"
	"strings"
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

func TestAccountDetailsRemoteMachines(t *testing.T) {
	body := `{"Details":{"DualControlStatus":"RequestNotNeeded","OptionalProperties":{"LogonDomain":"CYBERARKLAB"},
		"AccessDomainList":"dc01.cyberarklab.com; ispss-tgtsvr01.cyberarklab.com;;DC01.cyberarklab.com","LimitDomainAccess":"DoNotRestrictToList"}}`
	d, err := parseAccountDetails([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	if d.LogonDomain != "CYBERARKLAB" || !d.ChoosesMachine() || d.RemoteMachinesOnly {
		t.Fatalf("details %+v", d)
	}
	if want := []string{"dc01.cyberarklab.com", "ispss-tgtsvr01.cyberarklab.com"}; !reflect.DeepEqual(d.RemoteMachines, want) {
		t.Fatalf("machines %v", d.RemoteMachines)
	}
	if !d.AllowsMachine("other.cyberarklab.com") {
		t.Fatal("unrestricted account refused a machine")
	}

	d, _ = parseAccountDetails([]byte(`{"Details":{"DualControlStatus":"RequestNotNeeded","AccessDomainList":"a.corp;b.corp","LimitDomainAccess":"RestrictToList"}}`))
	if !d.RemoteMachinesOnly || !d.ChoosesMachine() || !d.AllowsMachine("B.corp") || d.AllowsMachine("c.corp") {
		t.Fatalf("restricted %+v", d)
	}

	// A local account: no machine to choose.
	d, _ = parseAccountDetails([]byte(`{"Details":{"DualControlStatus":"RequestNotNeeded","AccessDomainList":"","LimitDomainAccess":""}}`))
	if d.ChoosesMachine() || d.RemoteMachinesOnly {
		t.Fatalf("local %+v", d)
	}
}

func TestValidMachine(t *testing.T) {
	for _, s := range []string{"srv01", "srv01.corp.local", "ispss-tgtsvr01.cyberarklab.com", "10.0.0.4", "fe80::1", "[fe80::1]", "SRV_01.corp."} {
		if !ValidMachine(s) {
			t.Errorf("%q refused", s)
		}
	}
	for _, s := range []string{"", "srv 01", "srv01 /u admin", "a/b", "-srv", "srv-.corp", "a..b", "srv01\t", "x;y", strings.Repeat("a", 254)} {
		if ValidMachine(s) {
			t.Errorf("%q accepted", s)
		}
	}
}
