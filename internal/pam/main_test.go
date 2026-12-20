package pam

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/cyberark/idsec-sdk-golang/pkg/config"

	"privsock/internal/pam/pamtest"
)

// platform is the fake PAM platform the SDK clients of the tests reach
// (pamtest: CONNECT proxy and trusted authority set once for the process).
var platform *pamtest.Platform

// The polls of the authentication flows tick every few milliseconds in the
// tests instead of every second.
func TestMain(m *testing.M) {
	pollInterval = 10 * time.Millisecond
	// The SDK must never phone home from the tests.
	os.Setenv("IDSEC_DISABLE_TELEMETRY_COLLECTION", "true")
	p, err := pamtest.New()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	platform = p
	restore := p.Install()
	code := m.Run()
	restore()
	p.Close()
	os.Exit(code)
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

// restStub completes a fake restClient: the calls a test does not expect fail.
type restStub struct{}

func (restStub) Get(context.Context, string, interface{}) (*http.Response, error) {
	return nil, errors.New("unexpected GET")
}
func (restStub) Post(context.Context, string, interface{}) (*http.Response, error) {
	return nil, errors.New("unexpected POST")
}
func (restStub) Delete(context.Context, string, interface{}, interface{}) (*http.Response, error) {
	return nil, errors.New("unexpected DELETE")
}
func (restStub) SetHeader(string, string) {}
