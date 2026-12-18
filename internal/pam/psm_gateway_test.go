package pam

import (
	"testing"
)

func TestCheckGatewayURL(t *testing.T) {
	const platform, vault = "example.cloud", "acme.privilegecloud.example.cloud"
	for _, ok := range []string{
		"https://acme.privilegecloud.example.cloud/psm/gw/",
		"https://gw.example.cloud:8443/guac/?x=1",
		"https://example.cloud/",
		"https://GW.Example.Cloud./a",
	} {
		if err := CheckGatewayURL(ok, platform, vault); err != nil {
			t.Errorf("%s refused: %v", ok, err)
		}
	}
	for _, bad := range []string{
		"http://gw.example.cloud/",            // not https
		"https://gw.example.cloud.evil.test/", // suffix trick
		"https://evilexample.cloud/",          // no dot boundary
		"https://user:pw@gw.example.cloud/",   // credentials in the URL
		"https://10.0.0.5/guac/",              // IP address
		"https://gw.other.test/",
		"javascript:alert(1)",
		"https:///nohost",
		"::",
	} {
		if err := CheckGatewayURL(bad, platform, vault); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
	// Under the vault host's domain, whatever the platform domain.
	if err := CheckGatewayURL("https://gw.vault.corp.test/", "", "acme.vault.corp.test"); err != nil {
		t.Errorf("vault domain refused: %v", err)
	}
	// Never a public suffix: a vault host "vault.co.uk" does not allow every
	// domain under co.uk, nor a platform domain "com.au" every one under it.
	if err := CheckGatewayURL("https://evil.co.uk/", "", "vault.co.uk"); err == nil {
		t.Error("public suffix of the vault host accepted")
	}
	if err := CheckGatewayURL("https://evil.com.au/", "com.au", ""); err == nil {
		t.Error("public suffix as platform domain accepted")
	}
	if err := CheckGatewayURL("https://gw.vault.co.uk/", "", "acme.vault.co.uk"); err != nil {
		t.Errorf("registrable vault domain refused: %v", err)
	}
	// Never a whole top-level domain (platform "cloud", vault "acme.cloud").
	if err := CheckGatewayURL("https://evil.cloud/", "cloud", "acme.cloud"); err == nil {
		t.Error("top-level domain accepted")
	}
}
