package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/cyberark/idsec-sdk-golang/pkg/config"
)

// fakeIdentityServer accepts the password of a single password challenge;
// with block, the answer waits for release (arrived tells it came).
func fakeIdentityServer(t *testing.T, token string, block bool) (srv *httptest.Server, arrived, release chan struct{}) {
	if config.IsVerifyingCertificates() {
		config.DisableCertificateVerification()
		t.Cleanup(config.EnableCertificateVerification)
	}
	arrived, release = make(chan struct{}, 4), make(chan struct{})
	reply := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/Security/StartAuthentication", func(w http.ResponseWriter, r *http.Request) {
		reply(w, map[string]any{"Success": true, "Result": map[string]any{"SessionId": "s1", "Challenges": []any{
			map[string]any{"Mechanisms": []any{map[string]any{"Name": "UP", "AnswerType": "Text", "MechanismId": "m-up"}}},
		}}})
	})
	mux.HandleFunc("/Security/AdvanceAuthentication", func(w http.ResponseWriter, r *http.Request) {
		if block {
			arrived <- struct{}{}
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
		}
		reply(w, map[string]any{"Success": true, "Result": map[string]any{"Summary": "LoginSuccess", "Token": token}})
	})
	srv = httptest.NewTLSServer(mux)
	t.Cleanup(func() {
		close(release)
		srv.Close()
	})
	return srv, arrived, release
}

// A sign-in adds the tenant and drops the flow (and the password it held).
func TestAuthSignInDropsFlow(t *testing.T) {
	a := newTestApp(t)
	srv, _, _ := fakeIdentityServer(t, fakeToken(t), false)
	step, err := a.AuthStart("alice@corp.test", "secret", "", srv.URL)
	if err != nil || step.Kind != "done" {
		t.Fatalf("step %+v %v", step, err)
	}
	if st := a.GetState(); !st.LoggedIn || st.Subdomain != "acme" {
		t.Fatalf("state %+v", st)
	}
	a.mu.Lock()
	flow := a.flow
	a.mu.Unlock()
	if flow != nil {
		t.Fatal("flow kept after the sign-in")
	}
	_, err = a.AuthAnswer("x")
	wantErr(t, err, "aucune authentification en cours")
}

// Canceling (or signing out) while the identity service has not answered
// returns at once (it used to wait for the request, holding the
// application's lock), and the late answer signs nobody in.
func TestAuthCancelDuringRequest(t *testing.T) {
	a := newTestApp(t)
	srv, arrived, _ := fakeIdentityServer(t, fakeToken(t), true)
	started := make(chan error, 1)
	go func() {
		_, err := a.AuthStart("alice@corp.test", "secret", "", srv.URL)
		started <- err
	}()
	<-arrived
	done := make(chan struct{})
	go func() { a.Logout(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Logout blocked by the authentication in progress")
	}
	select {
	case err := <-started:
		if err == nil {
			t.Fatal("the canceled authentication succeeded")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the authentication was not aborted")
	}
	if a.GetState().LoggedIn {
		t.Fatal("signed in after cancel")
	}
}
