//go:build freerdp && windows

package rdpembed

// configureTrustStore: on Windows certificates unknown to OpenSSL fall back to
// trust-on-first-use (/cert:tofu).
func configureTrustStore() {}
