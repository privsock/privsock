package app

// PSM connections and access requests through the bindings, against the
// fake platform's vault and access requests service (see
// platform_scenarios_test.go).

import (
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"privsock/internal/i18n"
	"privsock/internal/pam"
	"privsock/internal/pam/pamtest"
)

// psmTenant: a domain account (vault components and remote machines), an
// SSH account whose components come from its platform, a website (PSM only).
func psmTenant(t *testing.T, sub string) *pamtest.Tenant {
	ten := platformTenant(t, sub,
		vaultedAsset("12_3", "Domain admin", "RDP", "CORP.EXAMPLE", "adm", "WinDomain", map[string]any{
			"connectionComponents": []string{"PSM-RDP"}, "workflowStatus": map[string]any{"require_reason": true, "ticketing_systems": []any{"ServiceNow"}}}),
		vaultedAsset("12_4", "Unix root", "SSH", "unix01.corp", "root", "UnixSSH", nil),
		vaultedAsset("12_9", "Payroll site", "Other", "pay.corp", "web", "Website", map[string]any{"connectionComponents": []string{"PSM-WebApp"}}),
		zspAsset("z1", "zsp", "RDP", "zsp.corp"),
	)
	ten.Update(func(ten *pamtest.Tenant) {
		ten.Accounts["12_3"] = `{"ActionsToDisplay":{"ConnectionDisplay":{"ConnectionComponents":{"PSM-RDP":"RDP","PSM-RDP-LA":"Local admin","PSMP-SSH":"proxy"},"DefaultConnectionComponent":"PSM-RDP-LA"}},
			"Details":{"DualControlStatus":"RequestNotNeeded","AccessDomainList":"srv01;srv02","LimitDomainAccess":"RestrictToList","OptionalProperties":{"LogonDomain":"CORP"}}}`
		ten.Accounts["12_4"] = `{"Details":{"DualControlStatus":"RequestNotNeeded"}}`
		ten.Accounts["12_9"] = `{"Details":{"DualControlStatus":"RequestNotNeeded"}}`
		ten.TargetPlatforms = []map[string]any{{"ID": 7, "PlatformID": "UnixSSH"}}
		ten.PlatformSessions[7] = `{"PSMConnectors":[{"PSMConnectorID":"PSMP-SSH","Enabled":true},{"PSMConnectorID":"PSM-SSH-Admin","Enabled":true}]}`
	})
	return ten
}

// useRealPSM keeps the fake session windows and browser of usePSM, with
// the tenant's real vault client.
func useRealPSM(t *testing.T, windows bool) (*[]string, *psmWindows) {
	opened, w := usePSM(t, &fakePSM{}, windows)
	psmSource = func(c *pam.Client) psmConnector { return c }
	return opened, w
}

// psmCalls are the PSMConnect requests the vault received.
func psmCalls(ten *pamtest.Tenant) []pamtest.Call {
	var out []pamtest.Call
	for _, c := range ten.Calls(pamtest.ServiceVault) {
		if strings.HasSuffix(c.Path, "/PSMConnect") {
			out = append(out, c)
		}
	}
	return out
}

func vaultPaths(ten *pamtest.Tenant, part string) []string {
	var out []string
	for _, c := range ten.Calls(pamtest.ServiceVault) {
		if strings.Contains(c.Path, part) {
			out = append(out, c.Method+" "+c.Path)
		}
	}
	return out
}

// The vault's account details, then PSM connections in their session
// windows with the request the vault expects: component (the vault's
// default, a chosen one, one the administrator removed), reason, ticket,
// the remote machine of a domain account; the platform's components for
// an account without list; the vault's component refusal explained.
func TestScenarioPSMConnect(t *testing.T) {
	ten := psmTenant(t, "psmapp")
	a := newTestApp(t)
	signIn(t, a, ten)
	conns, err := a.ListConnections(false)
	if err != nil {
		t.Fatal(err)
	}
	id3, id4 := "pam:psmapp:12_3", "pam:psmapp:12_4"
	if c := connByID(t, conns, id3); !reflect.DeepEqual(c.PSMComponents, []string{"PSM-RDP"}) || !c.RequireReason {
		t.Fatalf("portal view %+v", c)
	}
	if c := connByID(t, conns, "pam:psmapp:12_9"); c.Protocol != pam.ProtocolPSM {
		t.Fatalf("website %+v", c)
	}

	d, err := a.ConnectionDetails(id3)
	if err != nil {
		t.Fatal(err)
	}
	if want := []pam.PSMComponent{{ID: "PSM-RDP-LA", Name: "Local admin"}, {ID: "PSM-RDP", Name: "RDP"}}; !reflect.DeepEqual(d.PSMComponents, want) {
		t.Fatalf("components %+v", d.PSMComponents)
	}
	if d.ApprovalScope != pam.ApprovalScopeNone || !d.ChooseMachine || !d.RemoteMachinesOnly || !reflect.DeepEqual(d.RemoteMachines, []string{"srv01", "srv02"}) {
		t.Fatalf("details %+v", d)
	}
	// Kept a minute: no second call.
	if _, err := a.ConnectionDetails(id3); err != nil || len(vaultPaths(ten, "ExtendedAccounts")) != 1 {
		t.Fatalf("details again: %v, calls %v", err, vaultPaths(ten, "ExtendedAccounts"))
	}
	conns, _ = a.ListConnections(false)
	if c := connByID(t, conns, id3); !reflect.DeepEqual(c.PSMComponents, []string{"PSM-RDP-LA", "PSM-RDP"}) {
		t.Fatalf("list after the details %+v", c.PSMComponents)
	}
	_, err = a.ConnectionDetails("pam:psmapp:z1")
	wantErr(t, err, i18n.T("pam.psm_vaulted_only"))

	_, w := useRealPSM(t, true)
	res, err := a.ConnectPSMTicket("tab1", id3, " patching ", "", "srv01", "ServiceNow", " INC42 ")
	if err != nil {
		t.Fatal(err)
	}
	gateway := "https://psmapp.webaccess.pam.test/guac/direct"
	if res.Action != "psm-tab" || !res.Window || res.URL != gateway || res.SessionID != "tab1" {
		t.Fatalf("result %+v", res)
	}
	call := psmCalls(ten)[0]
	body := call.JSON()
	params, _ := body["ConnectionParams"].(map[string]any)
	machine, _ := params["PSMRemoteMachine"].(map[string]any)
	if call.Path != "/PasswordVault/API/Accounts/12_3/PSMConnect" || body["ConnectionComponent"] != "PSM-RDP-LA" || body["reason"] != "patching" ||
		body["TicketingSystemName"] != "ServiceNow" || body["TicketId"] != "INC42" || machine["value"] != "srv01" || machine["ShouldSave"] != false {
		t.Fatalf("PSMConnect %s %v", call.Path, body)
	}
	if len(w.opened) != 1 {
		t.Fatalf("windows %+v", w.opened)
	}
	s := w.opened[0]
	bearer := strings.TrimPrefix(call.Header.Get("Authorization"), "Bearer ")
	if s.ID != "tab1" || s.Title != "srv01 (Domain admin, PSM)" || s.URL != gateway || s.Request != "psm-request-12_3" || s.Bearer == "" || s.Bearer != bearer {
		t.Fatalf("window %+v", s)
	}
	cookies := map[string]string{}
	for _, c := range s.Cookies {
		cookies[c.Name] = c.Value
	}
	if cookies["idToken-T-psmapp"] != bearer || cookies["loggedIn-T-psmapp"] != "true" || cookies["tenantSubdomain"] != "psmapp" {
		t.Fatalf("cookies %+v", s.Cookies)
	}

	// A machine outside the account's list: refused before the vault.
	_, err = a.ConnectPSMTicket("tab2", id3, "x", "", "srv99", "", "")
	wantErr(t, err, "srv99")
	if n := len(psmCalls(ten)); n != 1 {
		t.Fatalf("%d PSMConnect calls after a refused machine", n)
	}
	// A chosen component; one removed since by the administrator.
	for asked, want := range map[string]string{"psm-rdp": "PSM-RDP", "PSM-Gone": "PSM-RDP-LA"} {
		if _, err := a.ConnectPSMTicket("tab-"+asked, id3, "x", asked, "srv02", "", ""); err != nil {
			t.Fatal(err)
		}
		calls := psmCalls(ten)
		if got := calls[len(calls)-1].JSON()["ConnectionComponent"]; got != want {
			t.Fatalf("asked %s: sent %v, want %s", asked, got, want)
		}
	}

	// No list for the account: the platform's enabled components (PSMP-*
	// left out); none named as configured, the one naming the protocol.
	if _, err := a.ConnectPSM("tab3", id4, "", ""); err != nil {
		t.Fatal(err)
	}
	calls := psmCalls(ten)
	if got := calls[len(calls)-1].JSON()["ConnectionComponent"]; got != "PSM-SSH-Admin" {
		t.Fatalf("SSH component %v", got)
	}
	if got := w.opened[len(w.opened)-1].Title; got != "Unix root (PSM)" {
		t.Fatalf("title %q", got)
	}
	// The vault refuses the component: the components it enables are named.
	ten.On(pamtest.ServiceVault, "POST", "/PasswordVault/API/Accounts/12_4/PSMConnect",
		pamtest.Reply(400, `{"ErrorCode":"PASWS999E","ErrorMessage":"EPVWA093E Failed to get the relevant connection component"}`))
	_, err = a.ConnectPSM("tab4", id4, "", "")
	wantErr(t, err, "PSM-SSH-Admin")
	wantErr(t, err, "UnixSSH")
	// Not a vaulted account.
	_, err = a.ConnectPSM("tab5", "pam:psmapp:z1", "", "")
	wantErr(t, err, i18n.T("pam.psm_vaulted_only"))
}

// The gateway URL of the vault's answer is checked against the platform's
// domains before any window opens.
func TestScenarioPSMGatewayCheck(t *testing.T) {
	ten := psmTenant(t, "psmgw")
	a := newTestApp(t)
	signIn(t, a, ten)
	if _, err := a.ListConnections(false); err != nil {
		t.Fatal(err)
	}
	_, w := useRealPSM(t, true)
	for i, tc := range []struct {
		url string
		ok  bool
	}{
		{"https://psmgw.webaccess.pam.test/guac/direct", true},
		{"HTTPS://PSMGW.WEBACCESS.PAM.TEST/guac", true},
		{"https://psmgw.webaccess.pam.test:8443/guac", true},
		{"https://psmgw.webaccess.pam.test./guac", true},
		{"https://pam.test/guac", true},
		{"http://psmgw.webaccess.pam.test/guac", false},
		{"https://10.0.0.1/guac", false},
		{"https://[::1]/guac", false},
		{"https://user:pw@psmgw.webaccess.pam.test/guac", false},
		{"https://pam.test.evil.example/guac", false},
		{"https://evilpam.test/guac", false},
		{"https://test/guac", false},
	} {
		ten.Update(func(ten *pamtest.Tenant) { ten.GatewayURL = tc.url })
		opened := len(w.opened)
		_, err := a.ConnectPSM("gw", "pam:psmgw:12_9", "", "")
		if tc.ok != (err == nil) || tc.ok != (len(w.opened) == opened+1) {
			t.Fatalf("case %d %s: err %v, windows %d → %d", i, tc.url, err, opened, len(w.opened))
		}
		if !tc.ok && !strings.Contains(err.Error(), strings.TrimSuffix(i18n.Tf("pam.psm_failed", "x"), "x")) {
			t.Fatalf("case %d %s: %v", i, tc.url, err)
		}
	}
}

// Without session windows: the request kept for "Open in browser", used
// once, its page removed after its delay; expired requests pruned.
func TestScenarioPSMBrowserFallback(t *testing.T) {
	ten := psmTenant(t, "psmweb")
	a := newTestApp(t)
	signIn(t, a, ten)
	if _, err := a.ListConnections(false); err != nil {
		t.Fatal(err)
	}
	opened, _ := useRealPSM(t, false)
	oldTTL := psmPageTTL
	t.Cleanup(func() { psmPageTTL = oldTTL })
	psmPageTTL = 20 * time.Millisecond

	a.psmPending.Store("stale", psmTicket{name: "old", url: "https://x.pam.test", request: "r", expires: time.Now().Add(-time.Second)})
	res, err := a.ConnectPSM("tabB", "pam:psmweb:12_3", "why", "")
	if err != nil || res.Window || res.URL != "https://psmweb.webaccess.pam.test/guac/direct" {
		t.Fatalf("%+v %v", res, err)
	}
	if _, ok := a.psmPending.Load("stale"); ok {
		t.Fatal("expired request kept")
	}
	if _, ok := a.psmPending.Load("tabB"); !ok {
		t.Fatal("request not kept for the browser")
	}
	if err := a.PSMOpenInBrowser("tabB"); err != nil {
		t.Fatal(err)
	}
	if len(*opened) != 1 {
		t.Fatalf("opened %v", *opened)
	}
	page := (*opened)[0]
	if b, err := os.ReadFile(page); err != nil || !strings.Contains(string(b), `value="psm-request-12_3"`) {
		t.Fatalf("page %q %v", b, err)
	}
	wantErr(t, a.PSMOpenInBrowser("tabB"), i18n.T("app.psm_request_expired"))
	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, err := os.Stat(page); os.IsNotExist(err) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("browser page not removed")
		}
		time.Sleep(5 * time.Millisecond)
	}
	// An expired request is refused.
	a.psmPending.Store("late", psmTicket{name: "old", url: "https://x.pam.test", request: "r", expires: time.Now().Add(-time.Second)})
	wantErr(t, a.PSMOpenInBrowser("late"), i18n.T("app.psm_request_expired"))
}

// Access requests across two tenants: the vault's and the access requests
// service's lists merged and matched to the connections, each service asked
// only where it applies, errors per source; requests created (period,
// reason, ticket, form answers) and canceled; the approval scope read from
// the vault, one account per platform.
func TestScenarioAccessRequests(t *testing.T) {
	required := map[string]any{"workflowStatus": map[string]any{"dual_control": map[string]any{"status": "Required"}}}
	one := platformTenant(t, "accone",
		vaultedAsset("12_3", "dc", "RDP", "dc.corp", "adm", "WinDomain", map[string]any{"workflowStatus": map[string]any{
			"dual_control": map[string]any{"status": "Required"}, "require_reason": true, "ticketing_systems": []any{"ServiceNow"}}}),
		vaultedAsset("12_5", "dc2", "RDP", "dc2.corp", "adm", "WinDomain", required),
		vaultedAsset("12_6", "dc3", "RDP", "dc3.corp", "adm", "windomain", required),
		vaultedAsset("13_1", "unix", "SSH", "unix.corp", "root", "UnixSSH", required),
		vaultedAsset("13_2", "free", "SSH", "free.corp", "root", "UnixSSH", nil),
		zspAsset("zwin", "win", "RDP", "win01.corp"),
	)
	one.Update(func(ten *pamtest.Tenant) {
		// 12_3 unknown to the vault: the next account of its platform is asked.
		ten.Accounts["12_5"] = `{"Details":{"DualControlStatus":"RequestNeeded","SkipDualControlByPSM":true}}`
		ten.Accounts["13_1"] = `{"Details":{"DualControlStatus":"RequestNeeded","SkipDualControlByPSM":false}}`
	})
	two := platformTenant(t, "acctwo", zspAsset("zweb", "web", "SSH", "web01.corp"))
	two.On(pamtest.ServiceARS, "GET", "/api/workflows/requests", pamtest.Reply(500, `{"message":"requests down"}`))

	a := newTestApp(t)
	log := recordPlatformEvents(a)
	signIn(t, a, one)
	signIn(t, a, two)
	if _, err := a.ListConnections(false); err != nil {
		t.Fatal(err)
	}
	scope := func(id string) string {
		c, err := a.findConnection(id)
		if err != nil {
			t.Fatal(err)
		}
		return c.ApprovalScope
	}
	log.waitFor(t, "the approval scopes", func() bool { return scope("pam:accone:13_1") != "" })
	for id, want := range map[string]string{"12_3": pam.ApprovalScopePassword, "12_5": pam.ApprovalScopePassword, "12_6": pam.ApprovalScopePassword,
		"13_1": pam.ApprovalScopeConnect, "13_2": "", "zwin": ""} {
		if got := scope("pam:accone:" + id); got != want {
			t.Fatalf("%s: scope %q, want %q", id, got, want)
		}
	}
	asked := vaultPaths(one, "ExtendedAccounts")
	slices.Sort(asked)
	if want := []string{"GET /PasswordVault/API/ExtendedAccounts/12_3", "GET /PasswordVault/API/ExtendedAccounts/12_5", "GET /PasswordVault/API/ExtendedAccounts/13_1"}; !reflect.DeepEqual(asked, want) {
		t.Fatalf("accounts asked %v, want %v", asked, want)
	}

	// Nothing yet; the second tenant's service fails, named.
	list := a.ListAccessRequests()
	if len(list.Requests) != 0 || len(list.Errors) != 1 || !strings.HasPrefix(list.Errors[0], "acctwo — ") || !strings.Contains(list.Errors[0], "requests down") {
		t.Fatalf("list %+v", list)
	}
	if got := vaultPaths(two, "MyRequests"); len(got) != 0 {
		t.Fatalf("vault asked on a tenant without vaulted accounts: %v", got)
	}

	from := time.Now().Add(time.Hour).Truncate(time.Second).UTC()
	to := from.Add(2 * time.Hour)
	period := AccessRequestInput{From: from.Format(time.RFC3339), To: to.Format(time.RFC3339)}
	_, err := a.RequestAccess("pam:accone:12_3", period)
	wantErr(t, err, i18n.T("app.access_reason_required"))
	_, err = a.RequestAccess("pam:accone:12_3", AccessRequestInput{Reason: "x", From: period.To, To: period.From})
	wantErr(t, err, i18n.T("pam.access_invalid_period"))
	_, err = a.RequestAccess("pam:accone:missing", period)
	wantErr(t, err, i18n.T("app.connection_not_found"))

	form, err := a.AccessRequestForm("pam:accone:12_3")
	if err != nil || form.Kind != pam.SourceVault || !form.RequireReason || !form.Multiple || !reflect.DeepEqual(form.TicketingSystems, []string{"ServiceNow"}) {
		t.Fatalf("vault form %+v %v", form, err)
	}
	in := period
	in.Reason, in.Multiple, in.TicketID = " deploy ", true, " INC9 "
	vr, err := a.RequestAccess("pam:accone:12_3", in)
	if err != nil {
		t.Fatal(err)
	}
	if vr.ID != "Safe%2012_1" || vr.Source != pam.SourceVault || vr.Tenant != "accone" || vr.ConnectionID != "pam:accone:12_3" || vr.Status != pam.StatusPending {
		t.Fatalf("vault request %+v", vr)
	}
	post := one.Calls(pamtest.ServiceVault)
	body := post[len(post)-1].JSON()
	if body["accountId"] != "12_3" || body["reason"] != "deploy" || body["multipleAccessRequired"] != true || body["fromDate"] != float64(from.Unix()) ||
		body["toDate"] != float64(to.Unix()) || body["TicketingSystemName"] != "ServiceNow" || body["TicketId"] != "INC9" {
		t.Fatalf("vault body %v", body)
	}

	zform, err := a.AccessRequestForm("pam:accone:zwin")
	if err != nil || zform.Kind != pam.SourceZSP || !zform.RequireReason || len(zform.Fields) != 4 || len(zform.TicketingSystems) != 0 {
		t.Fatalf("ZSP form %+v %v", zform, err)
	}
	in = period
	in.Reason, in.Fields = "maintenance", map[string]string{"priority": "High", "remote": "true"}
	zr, err := a.RequestAccess("pam:accone:zwin", in)
	if err != nil {
		t.Fatal(err)
	}
	if zr.ID != "zsp-1" || zr.Source != pam.SourceZSP || zr.ConnectionID != "pam:accone:zwin" || zr.Status != pam.StatusPending {
		t.Fatalf("ZSP request %+v", zr)
	}
	ars := one.Calls(pamtest.ServiceARS)
	var create map[string]any
	for _, c := range ars {
		if c.Method == "POST" && c.Path == "/api/workflows/requests" {
			create = c.JSON()
		}
	}
	details, _ := create["request_details"].(map[string]any)
	if details["priority"] != "High" || details["remote"] != true {
		t.Fatalf("ZSP body %v", create)
	}

	// Both listed, matched to their connections.
	list = a.ListAccessRequests()
	if len(list.Requests) != 2 || len(list.Errors) != 1 {
		t.Fatalf("list %+v", list)
	}
	byID := map[string]AccessRequest{}
	for _, r := range list.Requests {
		byID[r.ID] = r
	}
	if r := byID["Safe%2012_1"]; r.ConnectionID != "pam:accone:12_3" || r.Status != pam.StatusPending || r.Reason != "deploy" || r.Target != "dc.corp" {
		t.Fatalf("vault request listed %+v", r)
	}
	if r := byID["zsp-1"]; r.ConnectionID != "pam:accone:zwin" || r.Target != "win01.corp" || r.Status != pam.StatusPending {
		t.Fatalf("ZSP request listed %+v", r)
	}

	// Canceled.
	if err := a.CancelAccessRequest("accone", pam.SourceVault, "Safe%2012_1", ""); err != nil {
		t.Fatal(err)
	}
	if got := vaultPaths(one, "MyRequests/"); !reflect.DeepEqual(got, []string{"DELETE /PasswordVault/API/MyRequests/Safe 12_1"}) {
		t.Fatalf("cancel route %v", got)
	}
	if err := a.CancelAccessRequest("accone", pam.SourceZSP, "zsp-1", " done "); err != nil {
		t.Fatal(err)
	}
	wantErr(t, a.CancelAccessRequest("accone", "other", "x", ""), i18n.T("pam.access_request_not_found"))
	if err := a.CancelAccessRequest("nobody", pam.SourceVault, "x", ""); err == nil {
		t.Fatal("cancel on an unknown tenant: no error")
	}
	list = a.ListAccessRequests()
	if len(list.Requests) != 1 || list.Requests[0].ID != "zsp-1" || list.Requests[0].Status != pam.StatusCanceled {
		t.Fatalf("after cancel %+v", list)
	}

	// The vault list refused: its error, the other source's requests kept.
	one.On(pamtest.ServiceVault, "GET", "/PasswordVault/API/MyRequests", pamtest.Reply(500, `{"ErrorCode":"X","ErrorMessage":"vault down"}`))
	list = a.ListAccessRequests()
	if len(list.Requests) != 1 || len(list.Errors) != 2 || !strings.HasPrefix(list.Errors[0], "accone — ") || !strings.Contains(list.Errors[0], "vault down") {
		t.Fatalf("vault refused %+v", list)
	}
}
