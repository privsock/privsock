package pam

import (
	"context"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

// The vault's answers seen on a tenant (target platforms, then the PSM
// connectors of one).
func fakeVaultGet(calls *[]string) getterFn {
	return func(_ context.Context, route string, _ interface{}) (*http.Response, error) {
		*calls = append(*calls, route)
		body, code := `{"ErrorCode":"PLTWS0002","ErrorMessage":"Platform id 0 was not found."}`, 404
		switch route {
		case targetPlatformsRoute:
			body, code = `{"Platforms":[{"ID":19,"PlatformID":"UnixSSHKeys"},{"ID":5,"PlatformID":"WinServerLocal"},{"ID":65,"PlatformID":"JCORP-WindowsDomainAccount"}],"Total":3}`, 200
		case "/PasswordVault/API/Platforms/Targets/19/PrivilegedSessionManagement":
			body, code = `{"PSMConnectors":[{"PSMConnectorID":"PSM-SSH","Enabled":true},{"PSMConnectorID":"PSM-WinSCP","Enabled":false},{"PSMConnectorID":"PSMP-SSH","Enabled":true}]}`, 200
		case "/PasswordVault/API/Platforms/Targets/65/PrivilegedSessionManagement":
			body, code = `{"PSMConnectors":[{"PSMConnectorID":"PSM-RDP-JCORP","Enabled":true}]}`, 200
		}
		return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body))}, nil
	}
}

func TestPSMComponentsLookup(t *testing.T) {
	var calls []string
	var pc psmComponentCache
	get := fakeVaultGet(&calls)
	list, err := pc.lookup(get, "unixsshkeys") // asset platform names are matched case-insensitively
	if err != nil || strings.Join(list, ",") != "PSM-SSH,PSMP-SSH" {
		t.Fatalf("UnixSSHKeys: %v %v", list, err)
	}
	if list, _ := pc.lookup(get, "JCORP-WindowsDomainAccount"); strings.Join(list, ",") != "PSM-RDP-JCORP" {
		t.Fatalf("JCORP: %v", list)
	}
	// Cached: the platform list once, each platform once.
	_, _ = pc.lookup(get, "UnixSSHKeys")
	if len(calls) != 3 {
		t.Fatalf("calls %v", calls)
	}
	if _, err := pc.lookup(get, "Unknown"); err == nil {
		t.Fatal("unknown platform accepted")
	}
	if _, err := pc.lookup(get, ""); err == nil {
		t.Fatal("empty platform accepted")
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
