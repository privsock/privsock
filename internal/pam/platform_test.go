package pam

import (
	"archive/zip"
	"bytes"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"privsock/internal/pam/pamtest"
)

// The SDK-wired methods of Client against the fake platform (pamtest): the
// real SDK clients build https://<subdomain>.<service>.<domain> and reach
// it through the platform's proxy (TestMain).

// addTenant registers a tenant on the platform for the test.
func addTenant(t *testing.T, sub string) *pamtest.Tenant {
	t.Helper()
	ten := platform.AddTenant(sub)
	t.Cleanup(func() { platform.RemoveTenant(sub) })
	return ten
}

// clientOf is a session of the tenant's user, as after a sign-in (a token
// issued by the platform, its refresh token, the identity URL).
func clientOf(t *testing.T, ten *pamtest.Tenant) *Client {
	t.Helper()
	tok, refresh, life := ten.Token()
	c, err := NewClient(&Result{Username: ten.User, IdentityURL: ten.IdentityURL(), Token: tok, RefreshToken: refresh, TokenLifetime: life, Cookies: []byte("[]")})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func wantErrContains(t *testing.T, what string, err error, parts ...string) {
	t.Helper()
	if err == nil {
		t.Fatalf("%s: no error, want %q", what, parts)
	}
	for _, p := range parts {
		if !strings.Contains(err.Error(), p) {
			t.Fatalf("%s: error %q, want %q", what, err, p)
		}
	}
}

func portalAsset(i int) map[string]any {
	return map[string]any{"assetId": fmt.Sprintf("a%03d", i), "name": fmt.Sprintf("host%03d", i), "protocol": "SSH",
		"address": fmt.Sprintf("10.0.%d.%d", i/250, i%250), "accessMethod": "ZSP"}
}

func TestPlatformListAssetsPages(t *testing.T) {
	ten := addTenant(t, "assets")
	ten.Update(func(ten *pamtest.Tenant) {
		for i := range 120 {
			ten.Assets = append(ten.Assets, portalAsset(i))
		}
	})
	c := clientOf(t, ten)
	var reads []int
	var snapshots []int
	list, err := c.ListAssetsProgress(func(read int, snapshot func() []Asset) {
		reads = append(reads, read)
		snapshots = append(snapshots, len(snapshot()))
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 120 || list[0].ID != "a000" || list[119].Name != "host119" || list[0].Protocol != "ssh" || list[0].AccessMethod != "zsp" {
		t.Fatalf("%d assets, first %+v", len(list), list[0])
	}
	if fmt.Sprint(reads) != "[50 100 120]" || fmt.Sprint(snapshots) != "[50 100 120]" {
		t.Fatalf("progress %v, snapshots %v", reads, snapshots)
	}
	calls := ten.Calls(pamtest.ServicePortal)
	if len(calls) != 3 {
		t.Fatalf("%d portal calls", len(calls))
	}
	for i, tok := range []string{"", "p50", "p100"} {
		if q := calls[i].Query; q.Get("limit") != "50" || q.Get("token") != tok {
			t.Fatalf("call %d: %v", i, q)
		}
		if !strings.HasPrefix(calls[i].Header.Get("Authorization"), "Bearer ") {
			t.Fatalf("call %d without the platform token", i)
		}
	}
	// ListAssets is the same without progress.
	if list, err := c.ListAssetsProgress(nil); err != nil || len(list) != 120 {
		t.Fatalf("ListAssets: %d %v", len(list), err)
	}
}

func TestPlatformListAssetsErrors(t *testing.T) {
	ten := addTenant(t, "assets-err")
	ten.Update(func(ten *pamtest.Tenant) {
		for i := range 140 {
			ten.Assets = append(ten.Assets, portalAsset(i))
		}
	})
	c := clientOf(t, ten)

	// A later page fails: an error, not a truncated list, after the progress
	// of the pages read.
	ten.On(pamtest.ServicePortal, "GET", "/api/assets", func(w http.ResponseWriter, r *http.Request) bool {
		if ten.AssetPage(r) == 3 {
			return pamtest.Reply(500, `{"message":"boom"}`)(w, r)
		}
		return false
	})
	var reads []int
	list, err := c.ListAssetsProgress(func(read int, _ func() []Asset) { reads = append(reads, read) })
	wantErrContains(t, "page 3", err, "500", "boom")
	if list != nil || fmt.Sprint(reads) != "[50 100]" {
		t.Fatalf("list %v, progress %v", list, reads)
	}

	// A portal giving the same token again (cycle): an error.
	ten.On(pamtest.ServicePortal, "GET", "/api/assets", pamtest.Reply(200, `{"assets":[{"assetId":"x","protocol":"ssh","address":"h"}],"nextToken":"p50"}`))
	_, err = c.ListAssetsProgress(nil)
	wantErrContains(t, "cycle", err, "same page token")

	for name, reply := range map[string]pamtest.Handler{
		"403":       pamtest.Reply(403, `{"message":"Forbidden"}`),
		"500":       pamtest.Reply(500, `oops`),
		"malformed": pamtest.Reply(200, `{"assets":[`),
		"empty":     pamtest.Reply(200, ``),
		"not a map": pamtest.Reply(200, `[1,2]`),
		"bad items": pamtest.Reply(200, `{"assets":[1]}`),
	} {
		ten.On(pamtest.ServicePortal, "GET", "/api/assets", reply)
		if list, err := c.ListAssetsProgress(nil); err == nil {
			t.Errorf("%s: no error (%d assets)", name, len(list))
		}
	}
	ten.On(pamtest.ServicePortal, "GET", "/api/assets", nil)
	if list, err := c.ListAssetsProgress(nil); err != nil || len(list) != 140 {
		t.Fatalf("after the errors: %d %v", len(list), err)
	}
}

// A token the platform no longer accepts (401) is refreshed by the SDK with
// the refresh token, and the request sent again.
func TestPlatformRefreshOn401(t *testing.T) {
	ten := addTenant(t, "revoked")
	ten.Update(func(ten *pamtest.Tenant) { ten.Assets = []map[string]any{portalAsset(1)} })
	c := clientOf(t, ten)
	before, _ := c.PlatformToken()
	ten.RevokeTokens()
	list, err := c.ListAssetsProgress(nil)
	if err != nil || len(list) != 1 {
		t.Fatalf("%d %v", len(list), err)
	}
	if ten.Refreshes() != 1 {
		t.Fatalf("%d refreshes", ten.Refreshes())
	}
	if after, _ := c.PlatformToken(); after == before {
		t.Fatal("token not replaced after the refresh")
	}
	// The refresh refused as well: the session is over.
	ten.Update(func(ten *pamtest.Tenant) { ten.Identity.RefuseRefresh = true })
	ten.RevokeTokens()
	if _, err := c.ListAssetsProgress(nil); err == nil {
		t.Fatal("revoked token and refused refresh accepted")
	}
}

// Renew refreshes a token about to expire (the SDK's last minute) and moves
// the expiry forward; a refused refresh means the PAM session is over.
func TestPlatformRenew(t *testing.T) {
	ten := addTenant(t, "renew")
	ten.Update(func(ten *pamtest.Tenant) { ten.TokenLifetime = 30 * time.Second })
	c := clientOf(t, ten)
	exp := c.ExpiresAt()
	if d := time.Until(exp); d <= 0 || d > 31*time.Second {
		t.Fatalf("first expiry in %v", d)
	}
	// The renewed tokens live 15 minutes.
	ten.Update(func(ten *pamtest.Tenant) { ten.TokenLifetime = 15 * time.Minute })
	if err := c.Renew(); err != nil {
		t.Fatal(err)
	}
	if !c.ExpiresAt().After(exp.Add(10*time.Minute)) || ten.Refreshes() != 1 {
		t.Fatalf("expiry %v (was %v), %d refreshes", c.ExpiresAt(), exp, ten.Refreshes())
	}
	// Far from its expiry: nothing to do, no call.
	if err := c.Renew(); err != nil || ten.Refreshes() != 1 {
		t.Fatalf("renew of a fresh token: %v, %d refreshes", err, ten.Refreshes())
	}
	claims, err := c.Claims()
	if err != nil || claims.Subdomain != "renew" || claims.PlatformDomain != pamtest.DefaultDomain || claims.TenantID != "T-renew" {
		t.Fatalf("claims %+v %v", claims, err)
	}

	// Refused refresh of a token about to expire.
	ten.Update(func(ten *pamtest.Tenant) { ten.TokenLifetime = 30 * time.Second })
	c2 := clientOf(t, ten)
	ten.Update(func(ten *pamtest.Tenant) { ten.Identity.RefuseRefresh = true })
	err = c2.Renew()
	wantErrContains(t, "refused refresh", err, "sign in again")
	for name, call := range map[string]func() error{
		"assets":   func() error { _, err := c2.ListAssetsProgress(nil); return err },
		"password": func() error { _, err := c2.MFACachingPassword(); return err },
		"token":    func() error { _, err := c2.PlatformToken(); return err },
		"networks": func() error { _, err := c2.ListNetworks(); return err },
		"psm":      func() error { _, err := c2.PSMConnect(PSMRequest{AccountID: "1_2"}); return err },
		"details":  func() error { _, err := c2.AccountDetails("1_2"); return err },
		"vault":    func() error { _, err := c2.Access().ListVault(); return err },
		"zsp":      func() error { _, err := c2.Access().ListZSP(); return err },
	} {
		// The token is still valid for a few seconds, but the SDK asks for a
		// refresh in its last minute: every call reports the end of the session.
		if err := call(); err == nil || !strings.Contains(err.Error(), "sign in again") {
			t.Errorf("%s after a refused refresh: %v", name, err)
		}
	}
	for _, call := range ten.Calls("") {
		if call.Service != pamtest.ServiceIdentity {
			t.Fatalf("a service was called with a session over: %+v", call)
		}
	}
}

// pemWallet is an Oracle PEM wallet: a client certificate, its key and the
// authority.
func pemWallet(t *testing.T) []byte {
	t.Helper()
	ca, caKey, caDER := testCert(t, "proxy CA", true, nil, nil)
	_, key, leafDER := testCert(t, "alice@tenant", false, ca, caKey)
	keyDER, _ := x509.MarshalPKCS8PrivateKey(key)
	data := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leafDER})
	data = append(data, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})...)
	return append(data, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})...)
}

func zipWallet(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range map[string]string{"wallet/cwallet.sso": "sso", "wallet/ewallet.p12": "p12", "wallet/": ""} {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(content))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestPlatformMFACachingSecrets(t *testing.T) {
	ten := addTenant(t, "secrets")
	ten.Update(func(ten *pamtest.Tenant) {
		ten.Secrets.WalletPEM = pemWallet(t)
		ten.Secrets.WalletZip = zipWallet(t)
	})
	c := clientOf(t, ten)

	if pw, err := c.MFACachingPassword(); err != nil || pw != "rdp-secret-secrets" {
		t.Fatalf("RDP password %q %v", pw, err)
	}
	if pw, err := c.MFACachingDBPassword(); err != nil || pw != "db-secret-secrets" {
		t.Fatalf("DB password %q %v", pw, err)
	}
	if key, err := c.MFACachingSSHKey(); err != nil || !strings.Contains(key, "fake-secrets") {
		t.Fatalf("SSH key %q %v", key, err)
	}
	w, err := c.MFACachingOracleWallet()
	if err != nil || w.Certificate.Leaf.Subject.CommonName != "alice@tenant" || len(w.CAs) != 1 {
		t.Fatalf("PEM wallet %v %v", w, err)
	}
	files, err := c.MFACachingOracleWalletFiles()
	if err != nil || string(files["cwallet.sso"]) != "sso" || string(files["ewallet.p12"]) != "p12" || len(files) != 2 {
		t.Fatalf("SSO wallet %v %v", files, err)
	}
	path, err := c.RDPFile(RDPFileRequest{Address: "srv01.corp", Domain: "corp", TargetUser: "admin", VaultedAccountID: "12_3", Elevated: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(filepath.Dir(path)) })
	if data, _ := os.ReadFile(path); !strings.HasPrefix(string(data), "full address:s:secrets.rdp.") || filepath.Ext(path) != ".rdp" {
		t.Fatalf("RDP file %s: %q", path, data)
	}

	// What was asked: the service of each secret, the RDP file's target.
	var services []string
	for _, call := range ten.Calls(pamtest.ServiceSSO) {
		if call.Method == "POST" {
			b := call.JSON()
			services = append(services, fmt.Sprintf("%v/%v", b["token_type"], b["service"]))
			if b["token_type"] == "rdp_file" {
				p, _ := b["token_parameters"].(map[string]any)
				if p["targetAddress"] != "srv01.corp" || p["targetDomain"] != "corp" || p["targetUser"] != "admin" || p["vaultedAccountID"] != "12_3" || p["elevatedPrivileges"] != true {
					t.Fatalf("RDP file parameters %v", p)
				}
			}
		} else if call.Query.Get("format") != "openssh" {
			t.Fatalf("SSH key format %v", call.Query)
		}
	}
	if got := strings.Join(services, " "); got != "password/DPA-RDP password/DPA-DB oracle_wallet/DPA-DB oracle_wallet/DPA-DB rdp_file/DPA-RDP" {
		t.Fatalf("SSO requests %s", got)
	}
}

func TestPlatformMFACachingSecretsErrors(t *testing.T) {
	ten := addTenant(t, "secrets-err")
	c := clientOf(t, ten)
	calls := map[string]func() error{
		"password":     func() error { _, err := c.MFACachingPassword(); return err },
		"db password":  func() error { _, err := c.MFACachingDBPassword(); return err },
		"wallet":       func() error { _, err := c.MFACachingOracleWallet(); return err },
		"wallet files": func() error { _, err := c.MFACachingOracleWalletFiles(); return err },
		"rdp file": func() error {
			p, err := c.RDPFile(RDPFileRequest{Address: "srv01"})
			if err == nil {
				os.RemoveAll(filepath.Dir(p))
			}
			return err
		},
	}
	replies := map[string]pamtest.Handler{
		"403":            pamtest.Reply(403, `{"message":"Forbidden"}`),
		"500":            pamtest.Reply(500, `{"message":"Internal"}`),
		"malformed":      pamtest.Reply(201, `{"token":`),
		"empty":          pamtest.Reply(201, ``),
		"no token field": pamtest.Reply(201, `{"token":{}}`),
		"wrong type":     pamtest.Reply(201, `{"token":{"key":5,"text":5,"pem_wallet":5,"wallet":5}}`),
		"empty values":   pamtest.Reply(201, `{"token":{"key":"","text":"","pem_wallet":"","wallet":""}}`),
		"blank values":   pamtest.Reply(201, `{"token":{"key":"  ","text":"\n","pem_wallet":"","wallet":""}}`),
	}
	for rname, reply := range replies {
		ten.On(pamtest.ServiceSSO, "POST", "/api/adb/sso/acquire", reply)
		for cname, call := range calls {
			func() {
				defer func() {
					if r := recover(); r != nil {
						t.Errorf("%s / %s: panic %v", cname, rname, r)
					}
				}()
				if err := call(); err == nil {
					t.Errorf("%s / %s: no error", cname, rname)
				}
			}()
		}
	}
	// Wallets that are not wallets.
	ten.On(pamtest.ServiceSSO, "POST", "/api/adb/sso/acquire", pamtest.Reply(201, `{"token":{"pem_wallet":"bm90IGEgd2FsbGV0","wallet":"bm90IGEgemlw"}}`))
	if _, err := c.MFACachingOracleWallet(); err == nil {
		t.Error("PEM wallet without certificate accepted")
	}
	if _, err := c.MFACachingOracleWalletFiles(); err == nil {
		t.Error("SSO wallet that is not a ZIP accepted")
	}
	ten.On(pamtest.ServiceSSO, "POST", "/api/adb/sso/acquire", pamtest.Reply(201, `{"token":{"pem_wallet":"%%%"}}`))
	if _, err := c.MFACachingOracleWallet(); err == nil {
		t.Error("invalid base64 accepted")
	}

	for name, reply := range map[string]pamtest.Handler{
		"403": pamtest.Reply(403, `{"message":"Forbidden"}`),
		"500": pamtest.Reply(500, ``),
	} {
		ten.On(pamtest.ServiceSSO, "GET", "/api/ssh/sso/key", reply)
		if key, err := c.MFACachingSSHKey(); err == nil {
			t.Errorf("SSH key / %s: %q", name, key)
		}
	}
	// The SDK takes any 200 body as the key: an empty one is not a key.
	ten.On(pamtest.ServiceSSO, "GET", "/api/ssh/sso/key", pamtest.Reply(200, ``))
	if key, err := c.MFACachingSSHKey(); err == nil {
		t.Errorf("empty SSH key accepted: %q", key)
	}
}

func TestPlatformPSMConnect(t *testing.T) {
	ten := addTenant(t, "psm")
	c := clientOf(t, ten)
	conn, err := c.PSMConnect(PSMRequest{AccountID: "12_3", ConnectionComponent: "PSM-RDP", Reason: "fix", TicketingSystem: "SN", TicketID: "INC1", RemoteMachine: "srv01.corp"})
	if err != nil {
		t.Fatal(err)
	}
	if conn.GatewayURL != "https://psm.webaccess.pam.test/guac/direct" || conn.GatewayRequest != "psm-request-12_3" || conn.VaultHost != "psm.privilegecloud.pam.test" {
		t.Fatalf("connection %+v", conn)
	}
	if err := CheckGatewayURL(conn.GatewayURL, pamtest.DefaultDomain, conn.VaultHost); err != nil {
		t.Fatalf("gateway refused: %v", err)
	}
	call := ten.Calls(pamtest.ServiceVault)[0]
	b := call.JSON()
	params, _ := b["ConnectionParams"].(map[string]any)
	machine, _ := params["PSMRemoteMachine"].(map[string]any)
	if call.Path != "/PasswordVault/API/Accounts/12_3/PSMConnect" || call.Header.Get("Accept") != "* / *" || b["ConnectionComponent"] != "PSM-RDP" ||
		b["reason"] != "fix" || b["TicketingSystemName"] != "SN" || b["TicketId"] != "INC1" || machine["value"] != "srv01.corp" || machine["ShouldSave"] != false {
		t.Fatalf("request %s %v %v", call.Path, call.Header, b)
	}

	path := "/PasswordVault/API/Accounts/12_3/PSMConnect"
	for name, tc := range map[string]struct {
		reply pamtest.Handler
		want  string
	}{
		"403":          {pamtest.Reply(403, `{"ErrorCode":"PASWS041E","ErrorMessage":"You are not authorized"}`), "PASWS041E: You are not authorized"},
		"500":          {pamtest.Reply(500, ``), "HTTP 500"},
		"malformed":    {pamtest.Reply(200, `{"PSMGWURL":`), "no HTML5 gateway data"},
		"empty":        {pamtest.Reply(200, ``), "no HTML5 gateway data"},
		"null":         {pamtest.Reply(200, `null`), "no HTML5 gateway data"},
		"no request":   {pamtest.Reply(200, `{"PSMGWURL":"https://gw.pam.test/guac"}`), "no HTML5 gateway data"},
		"rdp file":     {replyText(200, "application/octet-stream", "full address:s:psm01:3389\n"), "administrator"},
		"http gateway": {pamtest.Reply(200, `{"PSMGWURL":"http://gw.pam.test/guac","PSMGWRequest":"r"}`), "PSM"},
	} {
		ten.On(pamtest.ServiceVault, "POST", path, tc.reply)
		_, err := c.PSMConnect(PSMRequest{AccountID: "12_3", ConnectionComponent: "PSM-RDP"})
		wantErrContains(t, name, err, tc.want)
	}
	if _, err := c.PSMConnect(PSMRequest{AccountID: "../x"}); err == nil {
		t.Fatal("account ID with a path accepted")
	}
	if _, err := c.PSMConnect(PSMRequest{AccountID: "12_3", RemoteMachine: "a b"}); err == nil {
		t.Fatal("invalid machine accepted")
	}
}

func replyText(status int, contentType, body string) pamtest.Handler {
	return func(w http.ResponseWriter, _ *http.Request) bool {
		w.Header().Set("Content-Type", contentType)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
		return true
	}
}

func TestPlatformPSMComponents(t *testing.T) {
	ten := addTenant(t, "psm-comp")
	ten.Update(func(ten *pamtest.Tenant) {
		ten.TargetPlatforms = []map[string]any{{"ID": 19, "PlatformID": "UnixSSHKeys"}, {"ID": 5, "PlatformID": "WinServerLocal"}}
		ten.PlatformSessions[19] = `{"PSMConnectors":[{"PSMConnectorID":"PSM-SSH","Enabled":true},{"PSMConnectorID":"PSMP-SSH","Enabled":true},{"PSMConnectorID":"PSM-WinSCP","Enabled":false}]}`
	})
	c := clientOf(t, ten)
	list, err := c.PSMComponents("unixsshkeys")
	if err != nil || strings.Join(list, ",") != "PSM-SSH" {
		t.Fatalf("components %v %v", list, err)
	}
	// Cached for the session: no new call.
	n := len(ten.Calls(pamtest.ServiceVault))
	if list, err := c.PSMComponents("UnixSSHKeys"); err != nil || len(list) != 1 || len(ten.Calls(pamtest.ServiceVault)) != n {
		t.Fatalf("cache: %v %v", list, err)
	}
	if _, err := c.PSMComponents("WinServerLocal"); err == nil {
		t.Fatal("platform the vault does not describe: no error")
	}
	if _, err := c.PSMComponents("Unknown"); err == nil {
		t.Fatal("unknown platform: no error")
	}
	if _, err := c.PSMComponents(""); err == nil {
		t.Fatal("no platform: no error")
	}
	// The platforms list refused.
	ten2 := addTenant(t, "psm-comp2")
	ten2.On(pamtest.ServiceVault, "GET", "/passwordvault/api/platforms/targets", pamtest.Reply(403, `{"ErrorCode":"PASWS041E","ErrorMessage":"Forbidden"}`))
	if _, err := clientOf(t, ten2).PSMComponents("UnixSSHKeys"); err == nil {
		t.Fatal("refused platforms list: no error")
	}
}

func TestPlatformAccountDetails(t *testing.T) {
	ten := addTenant(t, "details")
	ten.Update(func(ten *pamtest.Tenant) {
		ten.Accounts["12_3"] = `{"ActionsToDisplay":{"ConnectionDisplay":{"ConnectionComponents":{"PSM-RDP":"RDP","PSM-RDP-LA":"Local admin","PSMP-SSH":"x"},"DefaultConnectionComponent":"PSM-RDP-LA"}},
			"Details":{"DualControlStatus":"RequestNeeded","SkipDualControlByPSM":true,"AccessDomainList":"srv01;srv02","LimitDomainAccess":"RestrictToList","OptionalProperties":{"LogonDomain":"CORP"}}}`
		ten.Accounts["12_4"] = `{"Details":{}}`
		ten.Accounts["12_5"] = `{"Details":`
	})
	c := clientOf(t, ten)
	d, err := c.AccountDetails("12_3")
	if err != nil {
		t.Fatal(err)
	}
	if d.Scope() != ApprovalScopePassword || len(d.Components) != 2 || d.Components[0].ID != "PSM-RDP-LA" || d.LogonDomain != "CORP" ||
		strings.Join(d.RemoteMachines, ",") != "srv01,srv02" || !d.RemoteMachinesOnly {
		t.Fatalf("details %+v", d)
	}
	if call := ten.Calls(pamtest.ServiceVault)[0]; call.Path != "/PasswordVault/API/ExtendedAccounts/12_3" {
		t.Fatalf("route %s", call.Path)
	}
	calls := len(ten.Calls(pamtest.ServiceVault))
	for _, id := range []string{"", ".", "..", "12_3/../x", "a?b", "a#b", "a%2Fb", `a\b`} {
		if _, err := c.AccountDetails(id); err == nil {
			t.Errorf("account ID %q accepted", id)
		}
	}
	if n := len(ten.Calls(pamtest.ServiceVault)); n != calls {
		t.Fatalf("an invalid account ID reached the vault (%d calls)", n-calls)
	}
	for id, want := range map[string]string{"12_4": "dual control", "12_5": "", "99_9": "PASWS013E"} {
		_, err := c.AccountDetails(id)
		wantErrContains(t, id, err, want)
	}
	ten.On(pamtest.ServiceVault, "GET", "/PasswordVault/API/ExtendedAccounts/12_3", pamtest.Reply(500, ``))
	_, err = c.AccountDetails("12_3")
	wantErrContains(t, "500", err, "HTTP 500")
}

func TestPlatformListNetworks(t *testing.T) {
	ten := addTenant(t, "networks")
	ten.Update(func(ten *pamtest.Tenant) {
		for _, n := range []string{"west", "east", "north", "south", "lab"} {
			ten.Networks = append(ten.Networks, map[string]any{"id": "n-" + n, "name": n})
		}
		ten.Networks = append(ten.Networks, map[string]any{"id": "n-noname"})
		ten.Pools = []map[string]any{{"id": "p1", "name": "pool-a", "assignedNetworkIds": []string{"n-west", "n-lab"}}, {"id": "p2", "name": "pool-b", "assignedNetworkIds": []string{"n-west"}}}
	})
	c := clientOf(t, ten)
	nets, err := c.ListNetworks()
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, n := range nets {
		got = append(got, n.Name+":"+strings.Join(n.Pools, "+"))
	}
	if strings.Join(got, " ") != "east: lab:pool-a north: south: west:pool-a+pool-b" {
		t.Fatalf("networks %v", got)
	}
	// Pages followed with continuationToken (2 per page): 3 + 1 calls.
	var tokens []string
	for _, call := range ten.Calls(pamtest.ServiceConnectors) {
		tokens = append(tokens, call.Path+"?"+call.Query.Get("continuationToken"))
	}
	if strings.Join(tokens, " ") != "/api/pool-service/networks? /api/pool-service/networks?c2 /api/pool-service/networks?c4 /api/pool-service/pools?" {
		t.Fatalf("calls %v", tokens)
	}

	// The pools refused: the networks without their pools.
	ten.On(pamtest.ServiceConnectors, "GET", "/api/pool-service/pools", pamtest.Reply(403, `{"message":"Forbidden"}`))
	if nets, err := c.ListNetworks(); err != nil || len(nets) != 5 || len(nets[4].Pools) != 0 {
		t.Fatalf("without pools: %v %v", nets, err)
	}
	for name, reply := range map[string]pamtest.Handler{
		"403":       pamtest.Reply(403, `{"message":"Forbidden"}`),
		"500":       pamtest.Reply(500, ``),
		"malformed": pamtest.Reply(200, `{"resources":[`),
		"empty":     pamtest.Reply(200, ``),
	} {
		ten.On(pamtest.ServiceConnectors, "GET", "/api/pool-service/networks", reply)
		if nets, err := c.ListNetworks(); err == nil {
			t.Errorf("%s: no error (%v)", name, nets)
		}
	}
}

// The access requests of the vault and of ARS through the SDK's hosts.
func TestPlatformAccessRequests(t *testing.T) {
	ten := addTenant(t, "access")
	c := clientOf(t, ten)
	x := c.Access()
	from := time.Now().Add(time.Hour).Truncate(time.Second)
	to := from.Add(2 * time.Hour)

	r, err := x.CreateVault(VaultAccessInput{AccountID: "12_3", Reason: "patch", From: from, To: to, Multiple: true, TicketingSystem: "SN", TicketID: "INC7"})
	if err != nil {
		t.Fatal(err)
	}
	if r.ID != "Safe%2012_1" || r.AccountID != "12_3" || r.Status != StatusPending || !r.From.Equal(from) {
		t.Fatalf("vault request %+v", r)
	}
	post := ten.Calls(pamtest.ServiceVault)[0].JSON()
	if post["accountId"] != "12_3" || post["reason"] != "patch" || post["multipleAccessRequired"] != true || post["fromDate"] != float64(from.Unix()) ||
		post["toDate"] != float64(to.Unix()) || post["TicketingSystemName"] != "SN" || post["TicketId"] != "INC7" {
		t.Fatalf("vault body %v", post)
	}
	list, err := x.ListVault()
	if err != nil || len(list) != 1 || list[0].ID != "Safe%2012_1" || list[0].Reason != "patch" {
		t.Fatalf("vault list %+v %v", list, err)
	}
	// The escaped ID goes into the route escaped once (by the SDK).
	if err := x.CancelVault(list[0].ID); err != nil {
		t.Fatal(err)
	}
	if list, err := x.ListVault(); err != nil || len(list) != 0 {
		t.Fatalf("after cancel %+v %v", list, err)
	}
	if err := x.CancelVault("Safe%2012_1"); err == nil {
		t.Fatal("canceling a gone request: no error")
	}

	z, err := x.CreateZSP(ZSPAccessInput{TargetType: "Linux", TargetAddress: "web01", Reason: "deploy", From: from, To: to, Fields: map[string]any{"priority": "High"}})
	if err != nil || z.ID != "zsp-1" || z.Status != StatusPending || z.Target != "web01" {
		t.Fatalf("ZSP request %+v %v", z, err)
	}
	zl, err := x.ListZSP()
	if err != nil || len(zl) != 1 || zl[0].Target != "web01" || zl[0].Details["priority"] != "High" {
		t.Fatalf("ZSP list %+v %v", zl, err)
	}
	if err := x.CancelZSP("zsp-1", ""); err != nil {
		t.Fatal(err)
	}
	if zl, _ := x.ListZSP(); zl[0].Status != StatusCanceled {
		t.Fatalf("after cancel %+v", zl[0])
	}
	form, err := x.ZSPForm()
	if err != nil || len(form) != 4 || !form[1].Managed || form[2].Choices[1] != "High" {
		t.Fatalf("form %+v %v", form, err)
	}
	for _, call := range ten.Calls(pamtest.ServiceARS) {
		if !strings.HasPrefix(call.Path, "/api/workflows/") {
			t.Fatalf("ARS route %s", call.Path)
		}
	}

	// Errors of each source.
	ten.On(pamtest.ServiceVault, "GET", "/PasswordVault/API/MyRequests", pamtest.Reply(500, `{"ErrorCode":"X","ErrorMessage":"vault down"}`))
	_, err = x.ListVault()
	wantErrContains(t, "vault", err, "vault down")
	ten.On(pamtest.ServiceVault, "GET", "/PasswordVault/API/MyRequests", pamtest.Reply(200, `not json`))
	if _, err := x.ListVault(); err == nil {
		t.Fatal("unreadable vault list accepted")
	}
	ten.On(pamtest.ServiceARS, "GET", "/api/workflows/requests", pamtest.Reply(403, `{"message":"Not allowed"}`))
	_, err = x.ListZSP()
	wantErrContains(t, "ars", err, "Not allowed")
	ten.On(pamtest.ServiceARS, "GET", "/api/workflows/request-forms", pamtest.Reply(500, `{"message":"forms down"}`))
	_, err = x.ZSPForm()
	wantErrContains(t, "forms", err, "forms down")
}
