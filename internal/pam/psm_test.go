package pam

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"privsock/internal/i18n"
)

// fakeVault answers PSMConnect like the vault: the HTML5 gateway data when
// asked with "* / *" and a gateway exists, the RDP file to the PSM server
// otherwise (whatever the Accept header).
type fakeVault struct {
	restStub
	gateway bool
	status  int
	body    string
	headers map[string]string
	route   string
	sent    map[string]any
}

func (f *fakeVault) SetHeader(k, v string) {
	if f.headers == nil {
		f.headers = map[string]string{}
	}
	f.headers[k] = v
}

func (f *fakeVault) Post(_ context.Context, route string, body interface{}) (*http.Response, error) {
	f.route = route
	b, _ := json.Marshal(body)
	_ = json.Unmarshal(b, &f.sent)
	reply := func(ct, s string) *http.Response {
		code := f.status
		if code == 0 {
			code = 200
		}
		return &http.Response{StatusCode: code, Header: http.Header{"Content-Type": {ct}}, Body: io.NopCloser(strings.NewReader(s))}
	}
	if f.body != "" {
		return reply("application/json", f.body), nil
	}
	if f.gateway && f.headers["Accept"] == "* / *" {
		return reply("application/json; charset=utf-8", `{"PSMGWURL":"https://gw.example/guac/","PSMGWRequest":"tok123"}`), nil
	}
	return reply("application/octet-stream", "full address:s:psm.corp.local\nusername:s:localhost\\PSM@abc\n"), nil
}

func TestPSMConnect(t *testing.T) {
	// HTML5 gateway available: always asked with "* / *".
	f := &fakeVault{gateway: true}
	c, err := psmConnect(f, PSMRequest{AccountID: "173_5", ConnectionComponent: "PSM-RDP", Reason: "ticket 42"})
	if err != nil {
		t.Fatal(err)
	}
	if c.GatewayURL != "https://gw.example/guac/" || c.GatewayRequest != "tok123" || f.headers["Accept"] != "* / *" {
		t.Fatalf("gateway: %+v %v", c, f.headers)
	}
	if f.route != "/PasswordVault/API/Accounts/173_5/PSMConnect" || f.sent["ConnectionComponent"] != "PSM-RDP" || f.sent["reason"] != "ticket 42" {
		t.Fatalf("request: %s %v", f.route, f.sent)
	}

	if _, ok := f.sent["ConnectionParams"]; ok {
		t.Fatal("connection parameters sent without a machine")
	}

	// A domain account on a chosen machine: PSMRemoteMachine.
	f = &fakeVault{gateway: true}
	if _, err := psmConnect(f, PSMRequest{AccountID: "31_6", ConnectionComponent: "PSM-RDP-LA", RemoteMachine: "dc01.cyberarklab.com"}); err != nil {
		t.Fatal(err)
	}
	params, _ := f.sent["ConnectionParams"].(map[string]any)
	machine, _ := params["PSMRemoteMachine"].(map[string]any)
	if machine["value"] != "dc01.cyberarklab.com" || machine["ShouldSave"] != false {
		t.Fatalf("remote machine: %v", f.sent)
	}
	if _, err := psmConnect(&fakeVault{gateway: true}, PSMRequest{AccountID: "31_6", RemoteMachine: "dc01 x"}); err == nil {
		t.Fatal("invalid machine accepted")
	}

	// No gateway on the platform: the RDP file is not used (no direct PSM),
	// a clear error instead; no reason sent when empty.
	f = &fakeVault{}
	if _, err := psmConnect(f, PSMRequest{AccountID: "173_5", ConnectionComponent: "PSM-SSH"}); err == nil || err.Error() != i18n.T("pam.psm_no_html5_gateway") {
		t.Fatalf("no gateway: %v", err)
	}
	if _, ok := f.sent["reason"]; ok {
		t.Fatal("empty reason sent")
	}

	// Vault error message, non-vaulted IDs, gateway URL that is not https.
	if _, err := psmConnect(&fakeVault{status: 403, body: `{"ErrorCode":"PASWS013E","ErrorMessage":"You are not authorized"}`}, PSMRequest{AccountID: "1_2"}); err == nil || !strings.Contains(err.Error(), "PASWS013E: You are not authorized") {
		t.Fatalf("vault error: %v", err)
	}
	for _, id := range []string{"", "1_2/../x"} {
		if _, err := psmConnect(&fakeVault{}, PSMRequest{AccountID: id}); err == nil {
			t.Fatalf("account %q accepted", id)
		}
	}
	if _, err := psmConnect(&fakeVault{body: `{"PSMGWURL":"javascript:alert(1)","PSMGWRequest":"x"}`}, PSMRequest{AccountID: "1_2"}); err == nil {
		t.Fatal("non-https gateway accepted")
	}
	if _, err := psmConnect(&fakeVault{body: "null"}, PSMRequest{AccountID: "1_2"}); err == nil || err.Error() != i18n.T("pam.psm_no_connection_data") {
		t.Fatalf("empty answer: %v", err)
	}
}

func TestAssetWorkflow(t *testing.T) {
	a := Asset{}.withWorkflow(map[string]interface{}{
		"require_reason": true,
		"dual_control":   map[string]interface{}{"status": "Pending"},
	})
	if !a.RequireReason || a.ApprovalStatus != "Pending" {
		t.Fatalf("%+v", a)
	}
	if b := (Asset{}).withWorkflow(nil); b.RequireReason || b.ApprovalStatus != "" {
		t.Fatalf("%+v", b)
	}
}
