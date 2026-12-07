package pam

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cyberark/idsec-sdk-golang/pkg/config"
)

// fakeJWT builds an unsigned token carrying the claims the platform puts in it.
func fakeJWT(claims map[string]interface{}) string {
	enc := base64.RawURLEncoding
	h, _ := json.Marshal(map[string]string{"alg": "none", "typ": "JWT"})
	c, _ := json.Marshal(claims)
	return enc.EncodeToString(h) + "." + enc.EncodeToString(c) + ".sig"
}

// fakeIdentity simulates Identity with a password challenge followed by a
// choice between push (OOB, approved after a few polls) and OATH code.
func fakeIdentity(t *testing.T, token string) (*httptest.Server, *int32) {
	var polls int32
	mux := http.NewServeMux()
	reply := func(w http.ResponseWriter, v interface{}) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	mux.HandleFunc("/Security/StartAuthentication", func(w http.ResponseWriter, r *http.Request) {
		reply(w, map[string]interface{}{
			"Success": true,
			"Result": map[string]interface{}{
				"SessionId": "s1",
				"Challenges": []interface{}{
					map[string]interface{}{"Mechanisms": []interface{}{
						map[string]interface{}{"Name": "UP", "AnswerType": "Text", "MechanismId": "m-up", "PromptMechChosen": "Password"},
					}},
					map[string]interface{}{"Mechanisms": []interface{}{
						map[string]interface{}{"Name": "OTP", "AnswerType": "StartTextOob", "MechanismId": "m-push", "PromptMechChosen": "Approve"},
						map[string]interface{}{"Name": "OATH", "AnswerType": "Text", "MechanismId": "m-oath", "PromptMechChosen": "Code"},
						map[string]interface{}{"Name": "U2F", "AnswerType": "StartOob", "MechanismId": "m-u2f", "PromptMechChosen": "Key"},
					}},
				},
			},
		})
	})
	mux.HandleFunc("/Security/AdvanceAuthentication", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		success := map[string]interface{}{"Success": true, "Result": map[string]interface{}{
			"Summary": "LoginSuccess", "Token": token, "RefreshToken": "rt", "TokenLifetime": 3600,
		}}
		switch {
		case body["MechanismId"] == "m-up" && body["Answer"] == "secret":
			reply(w, map[string]interface{}{"Success": true, "Result": map[string]interface{}{"Summary": "StartNextChallenge"}})
		case body["MechanismId"] == "m-up":
			reply(w, map[string]interface{}{"Success": false, "Message": "Bad password"})
		case body["MechanismId"] == "m-push" && body["Action"] == "StartOOB":
			reply(w, map[string]interface{}{"Success": true, "Result": map[string]interface{}{"Summary": "OobPending", "GeneratedAuthValue": "42"}})
		case body["MechanismId"] == "m-push" && body["Action"] == "Poll":
			if atomic.AddInt32(&polls, 1) < 2 {
				reply(w, map[string]interface{}{"Success": true, "Result": map[string]interface{}{"Summary": "OobPending"}})
				return
			}
			reply(w, success)
		case body["MechanismId"] == "m-oath" && body["Answer"] == "123456":
			reply(w, success)
		default:
			reply(w, map[string]interface{}{"Success": false, "Message": "unexpected"})
		}
	})
	srv := httptest.NewTLSServer(mux)
	t.Cleanup(srv.Close)
	return srv, &polls
}

func newTestFlow(onEmit func(Step), onSuccess func(*Result)) *Flow {
	return NewFlow(onEmit, func(string) {}, func(r *Result) error {
		onSuccess(r)
		return nil
	})
}

func TestFlowPasswordThenPush(t *testing.T) {
	config.DisableCertificateVerification()
	token := fakeJWT(map[string]interface{}{"subdomain": "acme", "platform_domain": "example.cloud", "unique_name": "john@example.cloud.1", "tenant_id": "t1"})
	srv, _ := fakeIdentity(t, token)

	steps := make(chan Step, 4)
	var mu sync.Mutex
	var got *Result
	flow := newTestFlow(func(s Step) { steps <- s }, func(r *Result) { mu.Lock(); got = r; mu.Unlock() })

	step, err := flow.Start("john@example.cloud.1", "secret", "", srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if step.Kind != StepMechanisms {
		t.Fatalf("expected mechanism choice after password, got %+v", step)
	}
	for _, m := range step.Mechanisms {
		if m.Name == "u2f" {
			t.Fatal("U2F must be filtered out")
		}
	}
	if len(step.Mechanisms) != 2 {
		t.Fatalf("expected 2 mechanisms, got %d", len(step.Mechanisms))
	}

	step, err = flow.Select("m-push")
	if err != nil {
		t.Fatal(err)
	}
	if step.Kind != StepWaiting || step.GeneratedValue != "42" || !step.CanAnswer {
		t.Fatalf("unexpected waiting step %+v", step)
	}

	select {
	case s := <-steps:
		if s.Kind != StepDone {
			t.Fatalf("expected done, got %+v", s)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("push approval was not detected by polling")
	}
	mu.Lock()
	defer mu.Unlock()
	if got == nil || got.Token != token || got.RefreshToken != "rt" || got.IdentityURL != srv.URL {
		t.Fatalf("unexpected result %+v", got)
	}

	// The token is handed to the SDK: services must build without network calls.
	client, err := NewClient(got)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	claims, err := client.Claims()
	if err != nil {
		t.Fatal(err)
	}
	if claims.Subdomain != "acme" || claims.UniqueName != "john@example.cloud.1" {
		t.Fatalf("unexpected claims %+v", claims)
	}
}

func TestFlowOathCode(t *testing.T) {
	config.DisableCertificateVerification()
	srv, _ := fakeIdentity(t, fakeJWT(map[string]interface{}{"subdomain": "acme"}))
	done := false
	flow := newTestFlow(func(Step) {}, func(*Result) { done = true })

	if _, err := flow.Start("john@example.cloud.1", "secret", "", srv.URL); err != nil {
		t.Fatal(err)
	}
	step, err := flow.Select("m-oath")
	if err != nil {
		t.Fatal(err)
	}
	if step.Kind != StepAnswer {
		t.Fatalf("expected code entry, got %+v", step)
	}
	step, err = flow.Answer("123456")
	if err != nil {
		t.Fatal(err)
	}
	if step.Kind != StepDone || !done {
		t.Fatalf("expected done, got %+v", step)
	}
}

func TestFlowMissingPasswordAndRejection(t *testing.T) {
	config.DisableCertificateVerification()
	srv, _ := fakeIdentity(t, fakeJWT(map[string]interface{}{}))
	flow := newTestFlow(func(Step) {}, func(*Result) {})

	step, err := flow.Start("john@example.cloud.1", "", "", srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if step.Kind != StepPassword {
		t.Fatalf("expected password prompt, got %+v", step)
	}
	if _, err := flow.Answer("wrong"); err == nil {
		t.Fatal("a wrong password must be reported")
	}
}

// An expired password: after the password, the identity service sends a new
// package with a RESET mechanism whose answer is the new password (sent as
// typed, spaces included); it then confirms without logging in
// (NoncommitalSuccess) and the flow starts again with the new password.
func TestFlowExpiredPasswordReset(t *testing.T) {
	config.DisableCertificateVerification()
	mux := http.NewServeMux()
	reply := func(w http.ResponseWriter, v interface{}) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	mux.HandleFunc("/Security/StartAuthentication", func(w http.ResponseWriter, r *http.Request) {
		reply(w, map[string]interface{}{"Success": true, "Result": map[string]interface{}{"SessionId": "s1", "Challenges": []interface{}{
			map[string]interface{}{"Mechanisms": []interface{}{map[string]interface{}{"Name": "UP", "AnswerType": "Text", "MechanismId": "m-up", "PromptMechChosen": "Password"}}},
		}}})
	})
	var newPassword string
	mux.HandleFunc("/Security/AdvanceAuthentication", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch body["MechanismId"] {
		case "m-up":
			if body["Answer"] == newPassword {
				reply(w, map[string]interface{}{"Success": true, "Result": map[string]interface{}{"Summary": "LoginSuccess", "Token": fakeJWT(map[string]interface{}{"subdomain": "acme"})}})
				return
			}
			reply(w, map[string]interface{}{"Success": true, "Result": map[string]interface{}{"Summary": "NewPackage", "Challenges": []interface{}{
				map[string]interface{}{"Mechanisms": []interface{}{map[string]interface{}{
					"Name": "RESET", "AnswerType": "Text", "MechanismId": "m-reset",
					"PasswordComplexityHint": "Must be at least 8 characters long.",
				}}},
			}}})
		case "m-reset":
			// As the real service: the change is confirmed without logging
			// in, the authentication starts again with the new password.
			newPassword = body["Answer"]
			reply(w, map[string]interface{}{"Success": true, "Result": map[string]interface{}{"Summary": "NoncommitalSuccess"}})
		}
	})
	srv := httptest.NewTLSServer(mux)
	defer srv.Close()

	done := false
	flow := newTestFlow(func(Step) {}, func(*Result) { done = true })
	step, err := flow.Start("john@example.cloud.1", "old", "", srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if step.Kind != StepNewPassword || step.Message != "Must be at least 8 characters long." || step.Mechanism == nil || step.Mechanism.Name != "reset" {
		t.Fatalf("expected the new password step, got %+v", step)
	}
	step, err = flow.Answer(" New pass 1 ")
	if err != nil {
		t.Fatal(err)
	}
	if step.Kind != StepDone || !done || newPassword != " New pass 1 " {
		t.Fatalf("step %+v, done %v, sent %q", step, done, newPassword)
	}
}
