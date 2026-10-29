package pam

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cyberark/idsec-sdk-golang/pkg/config"
)

// fakeIdpIdentity simulates a tenant federated to an external IdP: the start
// returns a redirect URL, then OobAuthStatus (or the PIN) completes the login.
func fakeIdpIdentity(t *testing.T, pinRequired bool, token string, states []string) *httptest.Server {
	t.Helper()
	var polls int32
	reply := func(w http.ResponseWriter, v interface{}) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/Security/StartAuthentication", func(w http.ResponseWriter, r *http.Request) {
		reply(w, map[string]interface{}{"Success": true, "Result": map[string]interface{}{
			"IdpRedirectUrl":        "https://idp.invalid/long",
			"IdpRedirectShortUrl":   "https://idp.invalid/s",
			"IdpLoginSessionId":     "idp-1",
			"IdpOobAuthPinRequired": pinRequired,
		}})
	})
	mux.HandleFunc("/Security/OobAuthStatus", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["SessionId"] != "idp-1" {
			reply(w, map[string]interface{}{"Success": false, "Message": "bad session"})
			return
		}
		i := int(atomic.AddInt32(&polls, 1)) - 1
		state := states[min(i, len(states)-1)]
		res := map[string]interface{}{"State": state}
		if state == "Success" {
			res["Token"], res["RefreshToken"], res["TokenLifetime"] = token, "rt", 3600
		}
		reply(w, map[string]interface{}{"Success": true, "Result": res})
	})
	mux.HandleFunc("/Security/AdvanceAuthentication", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["SessionId"] == "idp-1" && body["MechanismId"] == "OOBAUTHPIN" && body["Answer"] == "9876" {
			reply(w, map[string]interface{}{"Success": true, "Result": map[string]interface{}{"Summary": "LoginSuccess", "Token": token, "RefreshToken": "rt"}})
			return
		}
		reply(w, map[string]interface{}{"Success": false, "Message": "wrong PIN"})
	})
	srv := httptest.NewTLSServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestFlowIdpRedirectPolling(t *testing.T) {
	config.DisableCertificateVerification()
	token := fakeJWT(map[string]interface{}{"subdomain": "acme"})
	srv := fakeIdpIdentity(t, false, token, []string{"Pending", "Success"})

	steps := make(chan Step, 4)
	results := make(chan *Result, 1)
	var opened atomic.Value
	flow := NewFlow(func(s Step) { steps <- s }, func(u string) { opened.Store(u) }, func(r *Result) error { results <- r; return nil })
	t.Cleanup(flow.Cancel)

	step, err := flow.Start("john@example.cloud.1", "", "", srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if step.Kind != StepIdp || step.URL != "https://idp.invalid/s" {
		t.Fatalf("expected IdP step with the short URL, got %+v", step)
	}
	if u, _ := opened.Load().(string); u != "https://idp.invalid/s" {
		t.Fatalf("browser opened on %q", u)
	}
	select {
	case s := <-steps:
		if s.Kind != StepDone {
			t.Fatalf("expected done, got %+v", s)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("IdP completion not detected")
	}
	select {
	case r := <-results:
		if r.Token != token || r.RefreshToken != "rt" || r.IdentityURL != srv.URL {
			t.Fatalf("result %+v", r)
		}
	case <-time.After(time.Second):
		t.Fatal("onSuccess not called")
	}
}

func TestFlowIdpSessionNotFound(t *testing.T) {
	config.DisableCertificateVerification()
	srv := fakeIdpIdentity(t, false, "", []string{"NotFound"})
	steps := make(chan Step, 4)
	flow := NewFlow(func(s Step) { steps <- s }, func(string) {}, func(*Result) error {
		t.Error("must not succeed")
		return nil
	})
	t.Cleanup(flow.Cancel)
	if _, err := flow.Start("john@example.cloud.1", "", "", srv.URL); err != nil {
		t.Fatal(err)
	}
	select {
	case s := <-steps:
		if s.Kind != StepError || s.Message == "" {
			t.Fatalf("expected an error step, got %+v", s)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("expired IdP session not reported")
	}
}

func TestFlowIdpPin(t *testing.T) {
	config.DisableCertificateVerification()
	token := fakeJWT(map[string]interface{}{"subdomain": "acme"})
	srv := fakeIdpIdentity(t, true, token, []string{"Pending"})
	done := false
	flow := NewFlow(func(Step) {}, func(string) {}, func(*Result) error { done = true; return nil })

	step, err := flow.Start("john@example.cloud.1", "", "", srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if step.Kind != StepAnswer || step.URL == "" {
		t.Fatalf("expected a PIN prompt, got %+v", step)
	}
	if _, err := flow.Answer("0000"); err == nil {
		t.Fatal("a wrong PIN must be reported")
	}
	step, err = flow.Answer("9876")
	if err != nil {
		t.Fatal(err)
	}
	if step.Kind != StepDone || !done {
		t.Fatalf("expected done, got %+v (done=%v)", step, done)
	}
}

func TestFlowStartRejected(t *testing.T) {
	config.DisableCertificateVerification()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/Security/StartAuthentication":
			_, _ = w.Write([]byte(`{"Success":false,"Message":"Unknown user"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	flow := NewFlow(func(Step) {}, func(string) {}, func(*Result) error { return nil })
	_, err := flow.Start("nobody@example.cloud.1", "pw", "", srv.URL)
	if err == nil || !strings.Contains(err.Error(), "Unknown user") {
		t.Fatalf("rejected start must report the platform message, got %v", err)
	}

	// No challenge at all is an error too.
	empty := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"Success":true,"Result":{"SessionId":"s","Challenges":[]}}`))
	}))
	t.Cleanup(empty.Close)
	if _, err := NewFlow(func(Step) {}, func(string) {}, func(*Result) error { return nil }).Start("u@x.1", "pw", "", empty.URL); err == nil {
		t.Fatal("a start without challenge must fail")
	}
}

func TestFlowIdentityUnreachable(t *testing.T) {
	config.DisableCertificateVerification()
	srv := httptest.NewTLSServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close() // nothing listens any more
	flow := NewFlow(func(Step) {}, func(string) {}, func(*Result) error { return nil })
	if _, err := flow.Start("u@x.1", "pw", "", url); err == nil {
		t.Fatal("an unreachable identity service must be reported")
	}
}

func TestResolveIdentityURLExplicit(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"acme.id.example.com":          "https://acme.id.example.com",
		"https://acme.id.example.com/": "https://acme.id.example.com",
		"https://acme.id.example.com":  "https://acme.id.example.com",
		"http://acme.id.example.com":   "https://acme.id.example.com", // never plain HTTP
	}
	for in, want := range cases {
		got, err := ResolveIdentityURL("whatever", "", in)
		if err != nil || got != want {
			t.Errorf("ResolveIdentityURL(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	// No URL, no subdomain and no suffix in the user name: nothing to discover
	// (and no network call).
	if _, err := ResolveIdentityURL("john", "", ""); err == nil {
		t.Fatal("a user name without suffix must be reported")
	}
}
