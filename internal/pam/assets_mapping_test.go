package pam

import (
	"strings"
	"testing"

	assetsmodels "github.com/cyberark/idsec-sdk-golang/pkg/services/access/assets/models"

	"privsock/internal/pam/pamtest"
)

// Platform and OS names that contain "win" without being Windows must not
// map to RDP (they used to: "win" was searched anywhere in the hints).
func TestInferProtocolWindowsHints(t *testing.T) {
	cases := map[string]string{
		"Windows": "rdp", "WinServerLocal": "rdp", "WinDomain": "rdp", "WIN2019": "rdp", "Win": "rdp",
		"JCORP-WindowsDomainAccount": "rdp", "MyWinServer": "rdp", "corp_windows_admin": "rdp",
		"Darwin": "", "Twin": "", "macOS Darwin": "", "Edwin-Server": "", "Erwin": "", "darwin": "", "TWIN": "",
		"Darwin Unix": "ssh", "UnixSSH": "ssh",
	}
	for hint, want := range cases {
		for _, a := range []assetsmodels.IdsecAccessAssetsAsset{{PlatformType: hint}, {OsType: hint}, {PlatformID: hint}, {AssetType: hint}} {
			if got := inferProtocol(&a); got != want {
				t.Errorf("%q (%+v): %q, want %q", hint, a, got, want)
			}
		}
	}
}

// Targets without asset ID get an ID from their protocol, user and address:
// two of them differing by network or protocol keep IDs of their own, the
// same target listed twice is listed once.
func TestPortalAssetsIDCollisions(t *testing.T) {
	list := []*assetsmodels.IdsecAccessAssetsAsset{
		{Name: "web01", Protocol: "ssh", Address: "10.0.0.1", Username: "ops", AccessMethod: "ZSP"},
		{Name: "web01 (lab)", Protocol: "ssh", Address: "10.0.0.1", Username: "ops", NetworkName: "lab", AccessMethod: "ZSP"},
		{Name: "web01 again", Protocol: "ssh", Address: "10.0.0.1", Username: "ops", AccessMethod: "ZSP"}, // the first one, again
		{Name: "web01 (lab, 2)", Protocol: "ssh", Address: "10.0.0.1", Username: "ops", NetworkName: "lab", AccessMethod: "ZSP"},
		{Name: "web01 rdp", Protocol: "rdp", Address: "10.0.0.1", Username: "ops", AccessMethod: "ZSP"},
		{AssetID: "12_3", Name: "srv", Protocol: "rdp", Address: "srv01", AccessMethod: "Vaulted"},
		{AssetID: "12_3", Name: "srv", Protocol: "rdp", Address: "srv01", AccessMethod: "Vaulted"}, // page overlap
		{AssetID: "z1", Name: "multi ssh", Protocol: "ssh", Address: "m01", AccessMethod: "ZSP"},
		{AssetID: "z1", Name: "multi rdp", Protocol: "rdp", Address: "m01", AccessMethod: "ZSP"},
	}
	got := map[string]string{}
	for _, a := range portalAssets(list) {
		if prev, dup := got[a.ID]; dup {
			t.Fatalf("ID %s given to %q and %q", a.ID, prev, a.Name)
		}
		got[a.ID] = a.Name
	}
	want := map[string]string{
		"ssh:ops@10.0.0.1": "web01", "ssh:ops@10.0.0.1#lab": "web01 (lab)", "rdp:ops@10.0.0.1": "web01 rdp",
		"12_3": "srv", "z1": "multi ssh", "z1~rdp": "multi rdp",
	}
	for id, name := range want {
		if got[id] != name {
			t.Errorf("%s: %q, want %q (all: %v)", id, got[id], name, got)
		}
	}
	// The same lab target listed twice is listed once.
	if len(got) != len(want) {
		t.Fatalf("connections %v", got)
	}
	// Stable: the same list gives the same IDs.
	again := portalAssets(list)
	for _, a := range again {
		if got[a.ID] != a.Name {
			t.Fatalf("unstable ID %s for %q", a.ID, a.Name)
		}
	}
}

// The mapping on the portal's real answer (through the SDK): PSM-only
// accounts, ZSP and vaulted targets, workflow, IPs, components.
func TestPlatformAssetMapping(t *testing.T) {
	ten := addTenant(t, "mapping")
	ten.Update(func(ten *pamtest.Tenant) {
		ten.Assets = []map[string]any{
			{"assetId": "153_3", "name": "Payroll site", "protocol": "Other", "address": "pay.example", "username": "web", "accessMethod": "Vaulted",
				"platformType": "Website", "connectionComponents": []string{"PSM-WebApp", "PSM-PVWA-v10"}},
			{"assetId": "153_4", "name": "Cluster", "protocol": "Kubernetes", "address": "k8s", "accessMethod": "Vaulted"},
			{"assetId": "153_5", "name": "Mac", "address": "mac01", "accessMethod": "Vaulted", "platformType": "Darwin", "connectionComponents": []string{"PSMP-SSH"}},
			{"name": "zsp-win", "address": "", "ips": []string{"10.1.1.1"}, "accessMethod": "ZSP", "osType": "Windows", "networkName": "lab"},
			{"assetId": "12_3", "name": "Domain admin", "protocol": "RDP", "address": "CORP.EXAMPLE", "username": "adm", "domain": "corp", "accessMethod": "Vaulted",
				"platformId": "WinDomain", "workflowStatus": map[string]any{"require_reason": true, "dual_control": map[string]any{"status": "Required"},
					"ticketing_systems": []any{"ServiceNow"}}, "connectionComponents": []string{"PSM-RDP"}},
			{"assetId": "db1", "name": "Orders", "protocol": "PostgreSQL", "address": "db.corp", "accessMethod": "ZSP"},
		}
	})
	list, err := clientOf(t, ten).ListAssetsProgress(nil)
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]Asset{}
	for _, a := range list {
		byName[a.Name] = a
	}
	if len(list) != 5 {
		t.Fatalf("assets %+v", list)
	}
	if a := byName["Payroll site"]; a.Protocol != ProtocolPSM || strings.Join(a.ConnectionComponents, ",") != "PSM-WebApp,PSM-PVWA-v10" || a.AccessMethod != "vaulted" {
		t.Fatalf("PSM-only %+v", a)
	}
	// Darwin is not Windows; its PSM for SSH proxy component makes it SSH.
	if a := byName["Mac"]; a.Protocol != "ssh" {
		t.Fatalf("Darwin %+v", a)
	}
	if a := byName["zsp-win"]; a.Protocol != "rdp" || a.Address != "10.1.1.1" || a.ID != "rdp:@10.1.1.1" || a.NetworkName != "lab" || a.AccessMethod != "zsp" {
		t.Fatalf("ZSP %+v", a)
	}
	if a := byName["Domain admin"]; a.Protocol != "rdp" || !a.RequireReason || a.ApprovalStatus != "Required" || strings.Join(a.TicketingSystems, ",") != "ServiceNow" ||
		a.Domain != "corp" || a.TargetUser != "adm" || a.PlatformID != "WinDomain" {
		t.Fatalf("vaulted %+v", a)
	}
	if a := byName["Orders"]; a.Protocol != "postgres" || a.ConnectionComponents == nil {
		t.Fatalf("database %+v", a)
	}
}
