package pam

import (
	"reflect"
	"strings"
	"testing"

	"github.com/cyberark/idsec-sdk-golang/pkg/services/pcloud/accounts"
	"github.com/cyberark/idsec-sdk-golang/pkg/services/pcloud/targetplatforms"
)

// vaultAt is the session's target platforms service (SDK) and vault client,
// sending to baseURL instead of the vault host they resolved from the token.
func vaultAt(t *testing.T, baseURL string) (platformsFn, getterFn) {
	t.Helper()
	c := testPAMClient(t)
	platforms, err := targetplatforms.NewIdsecPCloudTargetPlatformsService(c.isp)
	if err != nil {
		t.Fatal(err)
	}
	if got := platforms.ISPClient().BaseURL; got != "https://acme.privilegecloud.example.cloud/passwordvault" {
		t.Fatalf("vault host %q", got)
	}
	platforms.ISPClient().BaseURL = baseURL + "/passwordvault"
	vault, err := accounts.NewIdsecPCloudAccountsService(c.isp)
	if err != nil {
		t.Fatal(err)
	}
	vault.ISPClient().BaseURL = baseURL
	return platforms.List, vault.ISPClient().Get
}

// The vault's answers seen on a tenant (target platforms, then the PSM
// connectors of one).
func fakeVaultPlatforms(t *testing.T) *platformServer {
	return newPlatformServer(t, map[string]fakeReply{
		"GET /passwordvault/api/platforms/targets":                                {body: `{"Platforms":[{"ID":19,"PlatformID":"UnixSSHKeys","Name":"Unix via SSH Keys"},{"ID":5,"PlatformID":"WinServerLocal"},{"ID":65,"PlatformID":"JCORP-WindowsDomainAccount"}],"Total":3}`},
		"GET /PasswordVault/API/Platforms/Targets/19/PrivilegedSessionManagement": {body: `{"PSMConnectors":[{"PSMConnectorID":"PSM-SSH","Enabled":true},{"PSMConnectorID":"PSM-WinSCP","Enabled":false},{"PSMConnectorID":"PSMP-SSH","Enabled":true}]}`},
		"GET /PasswordVault/API/Platforms/Targets/65/PrivilegedSessionManagement": {body: `{"PSMConnectors":[{"PSMConnectorID":"PSM-RDP-JCORP","Enabled":true}]}`},
		"GET /PasswordVault/API/Platforms/Targets/5/PrivilegedSessionManagement":  {status: 404, body: `{"ErrorCode":"PLTWS0002","ErrorMessage":"Platform id 5 was not found."}`},
	})
}

func TestPSMComponentsLookup(t *testing.T) {
	srv := fakeVaultPlatforms(t)
	list, get := vaultAt(t, srv.URL)
	var pc psmComponentCache
	got, err := pc.lookup(list, get, "unixsshkeys") // asset platform names are matched case-insensitively; PSMP-* left out
	if err != nil || strings.Join(got, ",") != "PSM-SSH" {
		t.Fatalf("UnixSSHKeys: %v %v", got, err)
	}
	if got, _ := pc.lookup(list, get, "JCORP-WindowsDomainAccount"); strings.Join(got, ",") != "PSM-RDP-JCORP" {
		t.Fatalf("JCORP: %v", got)
	}
	// Cached: the platform list once, each platform once.
	_, _ = pc.lookup(list, get, "UnixSSHKeys")
	if srv.count() != 3 {
		t.Fatalf("calls %+v", srv.calls)
	}
	if _, err := pc.lookup(list, get, "WinServerLocal"); err == nil || !strings.Contains(err.Error(), "PLTWS0002: Platform id 5 was not found.") {
		t.Fatalf("vault refusal: %v", err)
	}
	if _, err := pc.lookup(list, get, "Unknown"); err == nil {
		t.Fatal("unknown platform accepted")
	}
	if _, err := pc.lookup(list, get, ""); err == nil {
		t.Fatal("empty platform accepted")
	}

	// The vault refuses to list its platforms: its message, nothing cached.
	srv = newPlatformServer(t, map[string]fakeReply{
		"GET /passwordvault/api/platforms/targets": {status: 403, body: `{"ErrorCode":"PASWS013E","ErrorMessage":"You are not authorized"}`},
	})
	list, get = vaultAt(t, srv.URL)
	pc = psmComponentCache{}
	if _, err := pc.lookup(list, get, "UnixSSHKeys"); err == nil || !strings.Contains(err.Error(), "PASWS013E: You are not authorized") {
		t.Fatalf("list refusal: %v", err)
	}
	if pc.platformID != nil {
		t.Fatal("refusal cached")
	}
}

func TestChoosePSMComponent(t *testing.T) {
	for _, c := range []struct {
		proto, configured string
		enabled           []string
		want              string
	}{
		{"rdp", "PSM-RDP", nil, "PSM-RDP"},                                           // unknown: the setting
		{"rdp", "PSM-RDP", []string{"PSM-RDP"}, "PSM-RDP"},                           // enabled: the setting
		{"ssh", "psm-ssh", []string{"PSM-SSH", "PSMP-SSH"}, "PSM-SSH"},               // case-insensitive
		{"rdp", "PSM-RDP", []string{"PSM-RDP-JCORP"}, "PSM-RDP-JCORP"},               // the platform's RDP one
		{"ssh", "PSM-SSH", []string{"PSMP-SSH", "PSM-SSH-Custom"}, "PSM-SSH-Custom"}, // never PSMP first
		{"ssh", "PSM-SSH", []string{"PSMP-SSH"}, "PSMP-SSH"},                         // last resort
		{"rdp", "PSM-RDP", []string{"PSM-WinSCP", "PSM-Custom"}, "PSM-WinSCP"},       // nothing of the protocol: the first
		{"ssh", "My-SSH", []string{"PSM-SSH", "My-SSH"}, "My-SSH"},                   // a configured custom one
	} {
		if got := ChoosePSMComponent(c.proto, c.configured, c.enabled); got != c.want {
			t.Errorf("%s %s %v: got %s, want %s", c.proto, c.configured, c.enabled, got, c.want)
		}
	}
}

func TestSessionComponentsOrder(t *testing.T) {
	list := []string{"PSM-RDP-LA", "PSM-RDP", "PSMP-SSH", "PSM-SSH", ""}
	if got := SessionComponents(list); !reflect.DeepEqual(got, []string{"PSM-RDP-LA", "PSM-RDP", "PSM-SSH"}) {
		t.Fatalf("session %v", got)
	}
	if got := OrderPSMComponents("rdp", "PSM-RDP", list); !reflect.DeepEqual(got, []string{"PSM-RDP", "PSM-RDP-LA", "PSM-SSH"}) {
		t.Fatalf("rdp %v", got)
	}
	if got := OrderPSMComponents("ssh", "PSM-SSH", list); got[0] != "PSM-SSH" {
		t.Fatalf("ssh %v", got)
	}
	// A PSM-only account (website): the first of its own.
	if got := OrderPSMComponents("psm", "PSM-RDP", []string{"PSM-WebAppSample", "PSM-PVWA-v10"}); !reflect.DeepEqual(got, []string{"PSM-WebAppSample", "PSM-PVWA-v10"}) {
		t.Fatalf("psm %v", got)
	}
	if got := OrderPSMComponents("rdp", "PSM-RDP", []string{"PSMP-SSH"}); len(got) != 0 {
		t.Fatalf("none %v", got)
	}
}
