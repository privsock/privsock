package pam

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cyberark/idsec-sdk-golang/pkg/config"
)

// blockingIdentity is an identity service whose password is accepted, then
// whose push poll and OATH answer wait for release before answering
// LoginSuccess (arrived receives each such waiting request).
func blockingIdentity(t *testing.T) (srv *httptest.Server, arrived chan string, release chan struct{}) {
	arrived, release = make(chan string, 16), make(chan struct{})
	token := fakeJWT(map[string]interface{}{"subdomain": "acme"})
	mux := http.NewServeMux()
	reply := func(w http.ResponseWriter, v interface{}) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	mux.HandleFunc("/Security/StartAuthentication", func(w http.ResponseWriter, r *http.Request) {
		reply(w, map[string]interface{}{"Success": true, "Result": map[string]interface{}{"SessionId": "s1", "Challenges": []interface{}{
			map[string]interface{}{"Mechanisms": []interface{}{
				map[string]interface{}{"Name": "OTP", "AnswerType": "StartTextOob", "MechanismId": "m-push"},
				map[string]interface{}{"Name": "OATH", "AnswerType": "Text", "MechanismId": "m-oath"},
			}},
		}}})
	})
	mux.HandleFunc("/Security/AdvanceAuthentication", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["Action"] == "StartOOB" {
			reply(w, map[string]interface{}{"Success": true, "Result": map[string]interface{}{"Summary": "OobPending"}})
			return
		}
		arrived <- body["MechanismId"]
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		reply(w, map[string]interface{}{"Success": true, "Result": map[string]interface{}{"Summary": "LoginSuccess", "Token": token}})
	})
	srv = httptest.NewTLSServer(mux)
	t.Cleanup(func() {
		select {
		case <-release:
		default:
			close(release)
		}
		srv.Close()
	})
	return srv, arrived, release
}

// within fails the test if fn does not return in time (a deadlock).
func within(t *testing.T, d time.Duration, what string, fn func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { fn(); close(done) }()
	select {
	case <-done:
	case <-time.After(d):
		t.Fatalf("%s: blocked (deadlock)", what)
	}
}

// The application cancels the flow while holding its own lock, the lock
// onSuccess needs to record the session: Cancel must not wait for the
// sign-in being delivered (it used to wait for the flow's lock, held by
// the poll while it called onSuccess).
func TestFlowCancelWhileDelivering(t *testing.T) {
	config.DisableCertificateVerification()
	srv, arrived, release := blockingIdentity(t)
	var appMu sync.Mutex // the application's lock (App.mu)
	entered, holding := make(chan struct{}), make(chan struct{})
	steps := make(chan Step, 4)
	flow := NewFlow(func(s Step) { steps <- s }, func(string) {}, func(*Result) error {
		close(entered)
		<-holding
		appMu.Lock() // addTenant
		defer appMu.Unlock()
		return nil
	})
	if _, err := flow.Start("john@example.cloud.1", "", "", srv.URL); err != nil {
		t.Fatal(err)
	}
	if _, err := flow.Select("m-push"); err != nil {
		t.Fatal(err)
	}
	<-arrived
	close(release)
	<-entered
	within(t, 5*time.Second, "Cancel while onSuccess waits for the application", func() {
		appMu.Lock() // AuthCancel / Logout
		close(holding)
		flow.Cancel()
		appMu.Unlock()
	})
	select {
	case s := <-steps:
		if s.Kind != StepDone {
			t.Fatalf("step %+v", s)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the sign-in delivered before the cancel was not reported")
	}
}

// Cancel does not wait for a request in flight (poll or answer): it aborts
// it, and the sign-in it would bring is dropped.
func TestFlowCancelDuringRequest(t *testing.T) {
	config.DisableCertificateVerification()
	for _, mech := range []string{"m-push", "m-oath"} {
		t.Run(mech, func(t *testing.T) {
			srv, arrived, _ := blockingIdentity(t)
			var signedIn atomic.Bool
			steps := make(chan Step, 4)
			flow := NewFlow(func(s Step) { steps <- s }, func(string) {}, func(*Result) error {
				signedIn.Store(true)
				return nil
			})
			if _, err := flow.Start("john@example.cloud.1", "", "", srv.URL); err != nil {
				t.Fatal(err)
			}
			if _, err := flow.Select(mech); err != nil {
				t.Fatal(err)
			}
			answered := make(chan error, 1)
			if mech == "m-oath" {
				go func() { _, err := flow.Answer("123456"); answered <- err }()
			}
			<-arrived
			within(t, time.Second, "Cancel during a request", flow.Cancel)
			if mech == "m-oath" {
				select {
				case err := <-answered:
					if err == nil {
						t.Fatal("the canceled answer succeeded")
					}
				case <-time.After(5 * time.Second):
					t.Fatal("the answer was not aborted")
				}
			}
			select {
			case s := <-steps:
				t.Fatalf("step after cancel: %+v", s)
			case <-time.After(3 * pollInterval):
			}
			if signedIn.Load() {
				t.Fatal("signed in after cancel")
			}
		})
	}
}

// Cancel races a completing sign-in: never a deadlock, and onSuccess is
// called at most once.
func TestFlowCancelRace(t *testing.T) {
	config.DisableCertificateVerification()
	for i := 0; i < 5; i++ { // canceled from before the first poll to around the approval
		srv, _ := fakeIdentity(t, fakeJWT(map[string]interface{}{"subdomain": "acme"}))
		var appMu sync.Mutex
		var calls atomic.Int32
		flow := NewFlow(func(Step) {}, func(string) {}, func(*Result) error {
			appMu.Lock()
			defer appMu.Unlock()
			calls.Add(1)
			return nil
		})
		if _, err := flow.Start("john@example.cloud.1", "secret", "", srv.URL); err != nil {
			t.Fatal(err)
		}
		if _, err := flow.Select("m-push"); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Duration(i) * pollInterval / 2)
		within(t, 5*time.Second, "Cancel racing the sign-in", func() {
			appMu.Lock()
			flow.Cancel()
			appMu.Unlock()
		})
		if calls.Load() > 1 {
			t.Fatalf("onSuccess called %d times", calls.Load())
		}
	}
}

// The password is not kept in memory once signed in.
func TestFlowForgetsPassword(t *testing.T) {
	config.DisableCertificateVerification()
	srv, _ := fakeIdentity(t, fakeJWT(map[string]interface{}{"subdomain": "acme"}))
	flow := newTestFlow(func(Step) {}, func(*Result) {})
	if _, err := flow.Start("john@example.cloud.1", "secret", "", srv.URL); err != nil {
		t.Fatal(err)
	}
	if _, err := flow.Select("m-oath"); err != nil {
		t.Fatal(err)
	}
	if step, err := flow.Answer("123456"); err != nil || step.Kind != StepDone {
		t.Fatalf("%+v %v", step, err)
	}
	flow.op.Lock()
	defer flow.op.Unlock()
	if flow.password != "" || flow.result != nil {
		t.Fatal("password or result kept after the sign-in")
	}
}
