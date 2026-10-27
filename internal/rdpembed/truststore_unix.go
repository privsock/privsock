//go:build freerdp && !windows

package rdpembed

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

// configureTrustStore points OpenSSL at the system root certificates. A
// statically linked OpenSSL looks in its build-time directory, which does not
// exist on the user's machine; without roots, certificates would only be
// accepted on first use (/cert:tofu).
func configureTrustStore() {
	if os.Getenv("SSL_CERT_FILE") != "" {
		return
	}
	if runtime.GOOS == "darwin" {
		out, err := exec.Command("/usr/bin/security", "find-certificate", "-a", "-p",
			"/System/Library/Keychains/SystemRootCertificates.keychain").Output()
		if err != nil || len(out) == 0 {
			return
		}
		dir, err := os.UserCacheDir()
		if err != nil {
			return
		}
		path := filepath.Join(dir, "SIADesktopManager", "roots.pem")
		if os.MkdirAll(filepath.Dir(path), 0o700) == nil && os.WriteFile(path, out, 0o600) == nil {
			os.Setenv("SSL_CERT_FILE", path)
		}
		return
	}
	for _, p := range []string{
		"/etc/ssl/certs/ca-certificates.crt", // Debian, Ubuntu, Arch
		"/etc/pki/tls/certs/ca-bundle.crt",   // Fedora, RHEL
		"/etc/ssl/ca-bundle.pem",             // openSUSE
	} {
		if _, err := os.Stat(p); err == nil {
			os.Setenv("SSL_CERT_FILE", p)
			return
		}
	}
}
