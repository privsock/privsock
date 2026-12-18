package pam

import (
	"net"
	"net/url"
	"strings"

	"golang.org/x/net/publicsuffix"

	"privsock/internal/i18n"
)

// The HTML5 gateway of a PSM connection is shown in a session window of the
// application (see internal/psmwindow). Before that, the gateway URL given by
// the vault is checked: the user's platform token goes with the request.

// CheckGatewayURL accepts only an https gateway whose host is the tenant's
// platform domain or under it, or under the domain of the vault host that
// answered (its parent: acme.vault.example.cloud → vault.example.cloud).
func CheckGatewayURL(raw, platformDomain, vaultHost string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
		return i18n.Error("pam.psm_invalid_gateway_url")
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if net.ParseIP(host) != nil {
		return i18n.Errorf("pam.psm_gateway_not_allowed", host)
	}
	for _, d := range []string{platformDomain, parentDomain(vaultHost)} {
		d = strings.ToLower(strings.Trim(d, "."))
		// At least two labels, and never a public suffix ("co.uk", "com.au"):
		// under it, any domain of anyone.
		if strings.Count(d, ".") < 1 {
			continue
		}
		if _, err := publicsuffix.EffectiveTLDPlusOne(d); err != nil {
			continue
		}
		if host == d || strings.HasSuffix(host, "."+d) {
			return nil
		}
	}
	return i18n.Errorf("pam.psm_gateway_not_allowed", host)
}

// parentDomain is host without its first label ("" when that leaves less
// than two labels).
func parentDomain(host string) string {
	host = strings.Trim(host, ".")
	i := strings.IndexByte(host, '.')
	if i < 0 || net.ParseIP(host) != nil {
		return ""
	}
	p := host[i+1:]
	if !strings.Contains(p, ".") {
		return ""
	}
	return p
}
