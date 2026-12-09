package app

import (
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"privsock/internal/i18n"
	"privsock/internal/pam"
	"privsock/internal/store"
)

// fakeAccessAPI records the access request calls of one tenant.
type fakeAccessAPI struct {
	vault, zsp       []pam.AccessRequest
	vaultErr, zspErr error
	form             []pam.FormField
	createdVault     []pam.VaultAccessInput
	createdZSP       []pam.ZSPAccessInput
	canceled         []string
	zspListed        int
}

func (f *fakeAccessAPI) ListVault() ([]pam.AccessRequest, error) { return f.vault, f.vaultErr }
func (f *fakeAccessAPI) ListZSP() ([]pam.AccessRequest, error) {
	f.zspListed++
	return f.zsp, f.zspErr
}
func (f *fakeAccessAPI) CreateVault(in pam.VaultAccessInput) (pam.AccessRequest, error) {
	f.createdVault = append(f.createdVault, in)
	return pam.AccessRequest{ID: "v-new", Source: pam.SourceVault, AccountID: in.AccountID, Status: pam.StatusPending, From: in.From, To: in.To}, nil
}
func (f *fakeAccessAPI) CreateZSP(in pam.ZSPAccessInput) (pam.AccessRequest, error) {
	f.createdZSP = append(f.createdZSP, in)
	return pam.AccessRequest{ID: "z-new", Source: pam.SourceZSP, Target: in.TargetAddress, TargetType: in.TargetType, Status: pam.StatusPending}, nil
}
func (f *fakeAccessAPI) CancelVault(id string) error {
	f.canceled = append(f.canceled, "vault:"+id)
	return nil
}
func (f *fakeAccessAPI) CancelZSP(id, reason string) error {
	f.canceled = append(f.canceled, "zsp:"+id+":"+reason)
	return nil
}
func (f *fakeAccessAPI) ZSPForm() ([]pam.FormField, error) { return f.form, nil }

// useFakeAccess replaces the access requests API of the signed-in tenants.
func useFakeAccess(t *testing.T, a *App, fakes map[string]*fakeAccessAPI) {
	t.Helper()
	byClient := map[*pam.Client]*fakeAccessAPI{}
	a.mu.Lock()
	for _, tn := range a.tenants {
		if f, ok := fakes[tn.key]; ok {
			byClient[tn.client] = f
		}
	}
	a.mu.Unlock()
	old := accessOf
	accessOf = func(c *pam.Client) accessAPI {
		if f, ok := byClient[c]; ok {
			return f
		}
		return &fakeAccessAPI{vaultErr: errors.New("no fake")}
	}
	t.Cleanup(func() { accessOf = old })
}

func TestListAccessRequestsMergesAndMatches(t *testing.T) {
	a := newTestApp(t)
	fakeLogin(t, a)
	loginTenant(t, a, "beta")
	setAssets(a, "acme",
		pam.Asset{ID: "173_5", Name: "srv01", Protocol: "rdp", Address: "srv01.corp", AccessMethod: "vaulted", ApprovalStatus: "Pending"},
		pam.Asset{ID: "zsp-ssh", Name: "web01", Protocol: "ssh", Address: "web01.corp", AccessMethod: "zsp"},
		pam.Asset{ID: "zsp-rdp", Name: "web01 (rdp)", Protocol: "rdp", Address: "web01.corp", AccessMethod: "zsp"},
	)
	setAssets(a, "beta", pam.Asset{ID: "9_9", Name: "other", Protocol: "ssh", Address: "o.corp", AccessMethod: "vaulted"})
	created := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	acme := &fakeAccessAPI{
		vault: []pam.AccessRequest{
			{ID: "v1", Source: pam.SourceVault, AccountID: "173_5", Status: pam.StatusApproved, Created: created, To: created.Add(time.Hour)},
			{ID: "v2", Source: pam.SourceVault, AccountID: "unknown_1", Status: pam.StatusPending},
		},
		zsp: []pam.AccessRequest{{ID: "z1", Source: pam.SourceZSP, Target: "WEB01.corp", TargetType: "Windows", Status: pam.StatusPending, Created: created}},
	}
	beta := &fakeAccessAPI{vault: []pam.AccessRequest{{ID: "b1", Source: pam.SourceVault, AccountID: "9_9", Status: pam.StatusRejected}}}
	useFakeAccess(t, a, map[string]*fakeAccessAPI{"acme": acme, "beta": beta})

	list := a.ListAccessRequests()
	if len(list.Errors) != 0 || len(list.Requests) != 4 {
		t.Fatalf("%+v", list)
	}
	byID := map[string]AccessRequest{}
	for _, r := range list.Requests {
		byID[r.ID] = r
	}
	if r := byID["v1"]; r.ConnectionID != "pam:acme:173_5" || r.Tenant != "acme" || r.Target != "srv01.corp" || r.To != "2026-12-07T11:00:00Z" || r.Approvers == nil || r.Details == nil {
		t.Fatalf("v1: %+v", r)
	}
	if r := byID["v2"]; r.ConnectionID != "" || r.Target != "unknown_1" {
		t.Fatalf("v2: %+v", r)
	}
	// ZSP: same address for two protocols, the requested target type wins.
	if r := byID["z1"]; r.ConnectionID != "pam:acme:zsp-rdp" {
		t.Fatalf("z1: %+v", r)
	}
	if r := byID["b1"]; r.ConnectionID != "pam:beta:9_9" || r.Tenant != "beta" {
		t.Fatalf("b1: %+v", r)
	}
	// Pending first, then the most recent; no ZSP listing on a tenant without ZSP machines.
	if list.Requests[0].Status != pam.StatusPending || list.Requests[0].ID != "z1" {
		t.Fatalf("order: %+v", list.Requests)
	}
	if beta.zspListed != 0 || acme.zspListed != 1 {
		t.Fatalf("zsp listed: %d %d", acme.zspListed, beta.zspListed)
	}

	// A failing source is reported, the others are still listed.
	acme.zspErr = errors.New("service unavailable")
	list = a.ListAccessRequests()
	if len(list.Errors) != 1 || !strings.Contains(list.Errors[0], "acme") || !strings.Contains(list.Errors[0], "service unavailable") || len(list.Requests) != 3 {
		t.Fatalf("%+v", list)
	}
}

func TestRequestAccess(t *testing.T) {
	a := newTestApp(t)
	fakeLogin(t, a)
	setAssets(a, "acme",
		pam.Asset{ID: "173_5", Name: "srv01", Protocol: "rdp", Address: "srv01.corp", AccessMethod: "vaulted", RequireReason: true, ApprovalStatus: "Required", TicketingSystems: []string{"ServiceNow"}},
		pam.Asset{ID: "zsp-ssh", Name: "web01", Protocol: "ssh", Address: "web01.corp", AccessMethod: "zsp"},
		pam.Asset{ID: "zsp-pg", Name: "db", Protocol: "postgres", Address: "db.corp", AccessMethod: "zsp"},
	)
	local, err := a.SaveEntry(store.Entry{Protocol: "rdp", Address: "local.corp"})
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeAccessAPI{form: []pam.FormField{
		{Key: "reason", Managed: true, Required: true},
		{Key: "priority", Type: "CHOICE", Choices: []string{"Low", "High"}},
		{Key: "remote", Type: "BOOL"},
	}}
	useFakeAccess(t, a, map[string]*fakeAccessAPI{"acme": f})
	from, to := "2026-12-08T09:00:00Z", "2026-12-08T11:00:00Z"

	// Vaulted account: fixed fields, reason required, ticket.
	form, err := a.AccessRequestForm("pam:acme:173_5")
	if err != nil || form.Kind != "vault" || !form.RequireReason || !form.Multiple || len(form.TicketingSystems) != 1 || form.Fields == nil {
		t.Fatalf("vault form: %+v %v", form, err)
	}
	_, err = a.RequestAccess("pam:acme:173_5", AccessRequestInput{From: from, To: to})
	wantErr(t, err, i18n.T("app.access_reason_required"))
	for _, bad := range []AccessRequestInput{{Reason: "x", From: to, To: from}, {Reason: "x", From: "tomorrow", To: to}} {
		if _, err := a.RequestAccess("pam:acme:173_5", bad); err == nil {
			t.Fatalf("accepted: %+v", bad)
		}
	}
	r, err := a.RequestAccess("pam:acme:173_5", AccessRequestInput{Reason: " maintenance ", From: from, To: to, Multiple: true, TicketID: "INC1"})
	if err != nil {
		t.Fatal(err)
	}
	if r.ID != "v-new" || r.ConnectionID != "pam:acme:173_5" || r.Tenant != "acme" || r.From != from {
		t.Fatalf("created: %+v", r)
	}
	in := f.createdVault[0]
	if in.AccountID != "173_5" || in.Reason != "maintenance" || !in.Multiple || in.TicketID != "INC1" || in.TicketingSystem != "ServiceNow" || in.To.Format(time.RFC3339) != to {
		t.Fatalf("vault input: %+v", in)
	}

	// ZSP machine: the platform's form, answers converted to its types.
	form, err = a.AccessRequestForm("pam:acme:zsp-ssh")
	if err != nil || form.Kind != "zsp" || !form.RequireReason || form.Multiple || len(form.Fields) != 3 {
		t.Fatalf("zsp form: %+v %v", form, err)
	}
	if _, err := a.RequestAccess("pam:acme:zsp-ssh", AccessRequestInput{Reason: "deploy", From: from, To: to, Fields: map[string]string{"priority": "High", "remote": "true", "free": "x"}}); err != nil {
		t.Fatal(err)
	}
	z := f.createdZSP[0]
	if z.TargetType != "Linux" || z.TargetAddress != "web01.corp" || z.Reason != "deploy" || z.Fields["priority"] != "High" || z.Fields["remote"] != true || z.Fields["free"] != "x" {
		t.Fatalf("zsp input: %+v", z)
	}

	// Neither vaulted nor a ZSP machine: refused.
	for _, id := range []string{"pam:acme:zsp-pg", local.ID, "pam:acme:missing"} {
		if _, err := a.RequestAccess(id, AccessRequestInput{Reason: "x", From: from, To: to}); err == nil {
			t.Fatalf("%s accepted", id)
		}
		if _, err := a.AccessRequestForm(id); err == nil {
			t.Fatalf("form of %s", id)
		}
	}

	// Cancel, by source.
	if err := a.CancelAccessRequest("acme", "vault", "v1", "ignored"); err != nil {
		t.Fatal(err)
	}
	if err := a.CancelAccessRequest("acme", "zsp", "z1", " done "); err != nil {
		t.Fatal(err)
	}
	if strings.Join(f.canceled, ",") != "vault:v1,zsp:z1:done" {
		t.Fatalf("canceled: %v", f.canceled)
	}
	if err := a.CancelAccessRequest("acme", "other", "x", ""); err == nil {
		t.Fatal("unknown source accepted")
	}
	if err := a.CancelAccessRequest("nope", "vault", "x", ""); err == nil {
		t.Fatal("unknown tenant accepted")
	}
}

func TestListAccessRequestsSignedOut(t *testing.T) {
	a := newTestApp(t)
	list := a.ListAccessRequests()
	if list.Requests == nil || list.Errors == nil || len(list.Requests) != 0 {
		t.Fatalf("%+v", list)
	}
}

func TestConnectionTicketingSystems(t *testing.T) {
	a := newTestApp(t)
	fakeLogin(t, a)
	setAssets(a, "acme", pam.Asset{ID: "1_2", Name: "x", Protocol: "ssh", Address: "x", AccessMethod: "vaulted", TicketingSystems: []string{"Jira"}})
	list, err := a.ListConnections(false)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range list {
		if c.ID == "pam:acme:1_2" && (len(c.TicketingSystems) != 1 || c.TicketingSystems[0] != "Jira") {
			t.Fatalf("%+v", c)
		}
	}
}

// What the approval of vaulted accounts is for comes from the vault after the
// list, only for those the portal marks, one account per platform (the next
// one when the vault refuses): password only, connecting, none for the
// account asked; the interface is told; a later fetch wins.
func TestLoadApprovals(t *testing.T) {
	a := newTestApp(t)
	fakeLogin(t, a)
	va := func(id, platform, status string) pam.Asset {
		return pam.Asset{ID: id, Name: id, Protocol: "rdp", Address: "dc", AccessMethod: "vaulted", PlatformID: platform, ApprovalStatus: status}
	}
	assets := []pam.Asset{
		va("31_6", "WinDomain", "Required"), va("31_7", "WinDomain", "Required"), va("31_8", "WinDomain", "Required"),
		va("31_17", "WinTicketing", "Required"), va("31_18", "WinTicketing", "Required"),
		va("40_1", "WinDomain", "Not_Required"),
		va("50_1", "Broken", "Required"), va("50_2", "Broken", "Required"), va("50_3", "Broken", "Required"), va("50_4", "Broken", "Required"),
		va("60_1", "Mumbai", "Required"), va("60_2", "Mumbai", "Required"),
		{ID: "zsp-1", Name: "zsp", Protocol: "rdp", Address: "dc", AccessMethod: "zsp", ApprovalStatus: "Required"},
	}
	setAssets(a, "acme", assets...)
	var mu sync.Mutex
	var asked []string
	old := accountDetails
	accountDetails = func(_ *pam.Client, id string) (pam.AccountDetails, error) {
		mu.Lock()
		asked = append(asked, id)
		mu.Unlock()
		switch {
		case strings.HasPrefix(id, "31_6"):
			return pam.AccountDetails{RequestNeeded: true, SkipByPSM: true}, nil
		case id == "31_17":
			return pam.AccountDetails{RequestNeeded: true}, nil
		case id == "60_1":
			return pam.AccountDetails{RequestNeeded: false}, nil // access without confirmation
		}
		return pam.AccountDetails{}, errors.New("refused")
	}
	t.Cleanup(func() { accountDetails = old })
	events := 0
	a.onEmit = func(name string, _ ...interface{}) {
		if name == "connections:updated" {
			events++
		}
	}
	a.mu.Lock()
	tn := a.tenants[0]
	tn.fetch = 1
	a.mu.Unlock()

	a.loadApprovals(tn, 1, assets)
	sort.Strings(asked)
	if want := []string{"31_17", "31_6", "50_1", "50_2", "50_3", "60_1"}; !reflect.DeepEqual(asked, want) {
		t.Fatalf("asked %v, want %v", asked, want)
	}
	if events != 1 {
		t.Fatalf("%d events", events)
	}
	conns, _ := a.ListConnections(false)
	got := map[string]string{}
	for _, c := range conns {
		got[c.AssetID] = c.ApprovalScope
	}
	want := map[string]string{
		"31_6": "password", "31_7": "password", "31_8": "password", "31_17": "connect", "31_18": "connect", "40_1": "",
		"50_1": "", "50_2": "", "50_3": "", "50_4": "", "60_1": "none", "60_2": "connect", "zsp-1": "",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("scopes %v, want %v", got, want)
	}
	if c, _ := a.findConnection(pamConnectionID("acme", "31_18")); c.ApprovalScope != "connect" {
		t.Fatalf("findConnection scope %q", c.ApprovalScope)
	}

	// A result of an older fetch is dropped.
	a.mu.Lock()
	tn.fetch = 2
	a.mu.Unlock()
	accountDetails = func(*pam.Client, string) (pam.AccountDetails, error) { return pam.AccountDetails{}, nil }
	a.loadApprovals(tn, 1, assets)
	if c, _ := a.findConnection(pamConnectionID("acme", "31_6")); c.ApprovalScope != "password" || events != 1 {
		t.Fatalf("stale fetch applied: %q, %d events", c.ApprovalScope, events)
	}
}

// A first fetch publishes the assets read so far (the interface shows them),
// with progress events; a refresh keeps the previous list until done; a
// tenant being fetched is not fetched twice.
func TestListConnectionsProgress(t *testing.T) {
	a := newTestApp(t)
	fakeLogin(t, a)
	var mu sync.Mutex
	var events []string
	var partial []int
	a.onEmit = func(name string, data ...interface{}) {
		mu.Lock()
		defer mu.Unlock()
		switch name {
		case "inventory:progress":
			p := data[0].(InventoryProgress)
			events = append(events, fmt.Sprintf("%d:%v", p.Read, p.Done))
		case "connections:updated":
			events = append(events, "updated")
			conns, _ := a.ListConnections(false) // what the interface asks meanwhile
			partial = append(partial, len(conns))
		}
	}
	oldEvery, oldList := inventoryPublishEvery, listAssets
	t.Cleanup(func() { inventoryPublishEvery, listAssets = oldEvery, oldList })
	inventoryPublishEvery = 0
	calls := 0
	listAssets = func(_ *pam.Client, progress func(int, func() []pam.Asset)) ([]pam.Asset, error) {
		calls++
		var all []pam.Asset
		for page := range 3 {
			for i := range 2 {
				all = append(all, pam.Asset{ID: fmt.Sprintf("a%d-%d", page, i), Name: "n", Protocol: "ssh", Address: "h"})
			}
			snap := append([]pam.Asset(nil), all...)
			progress(len(all), func() []pam.Asset { return snap })
		}
		return all, nil
	}
	conns, err := a.ListConnections(true)
	if err != nil || len(conns) != 6 || calls != 1 {
		t.Fatalf("%d connections, %d calls, %v", len(conns), calls, err)
	}
	if want := []string{"2:false", "updated", "4:false", "updated", "6:false", "updated", "6:true", "updated"}; !reflect.DeepEqual(events, want) {
		t.Fatalf("events %v, want %v", events, want)
	}
	if want := []int{2, 4, 6, 6}; !reflect.DeepEqual(partial, want) {
		t.Fatalf("lists seen meanwhile %v, want %v", partial, want)
	}

	// A refresh: progress only, the previous list stays until the end.
	events, partial = nil, nil
	if _, err := a.ListConnections(true); err != nil {
		t.Fatal(err)
	}
	if want := []string{"2:false", "4:false", "6:false", "6:true"}; !reflect.DeepEqual(events, want) {
		t.Fatalf("refresh events %v, want %v", events, want)
	}
}
