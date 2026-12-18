package pam

import (
	"os"
	"testing"
	"time"

	"github.com/cyberark/idsec-sdk-golang/pkg/config"
)

// The polls of the authentication flows tick every few milliseconds in the
// tests instead of every second.
func TestMain(m *testing.M) {
	pollInterval = 10 * time.Millisecond
	os.Exit(m.Run())
}

// insecureTLS lets the SDK clients created by the test accept the
// self-signed certificate of httptest's TLS servers. The setting is
// process-wide: certificate verification is restored after the test.
func insecureTLS(t *testing.T) {
	t.Helper()
	was := config.IsVerifyingCertificates()
	config.DisableCertificateVerification()
	t.Cleanup(func() {
		if was {
			config.EnableCertificateVerification()
		}
	})
}
