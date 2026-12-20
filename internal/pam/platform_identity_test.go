package pam

import (
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"privsock/internal/pam/pamtest"
)

// The authentication dialog against the identity service of the fake
// platform, then the session it gives (the token works on the services).

// flowRecorder runs a Flow and keeps what it emits and signs in.
type flowRecorder struct {
	flow   *Flow
	steps  chan Step
	mu     sync.Mutex
	result *Result
	urls   []string
}

func newFlowRecorder() *flowRecorder {
	r := &flowRecorder{steps: make(chan Step, 16)}
	r.flow = NewFlow(func(s Step) { r.steps <- s }, func(u string) {
		r.mu.Lock()
		r.urls = append(r.urls, u)
		r.mu.Unlock()
	}, func(res *Result) error {
		r.mu.Lock()
		r.result = res
		r.mu.Unlock()
		return nil
	})
	return r
}

func (r *flowRecorder) signedIn() *Result {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.result
}

// next waits for the next step pushed by a poll.
func (r *flowRecorder) next(t *testing.T) Step {
	t.Helper()
	select {
	case s := <-r.steps:
		return s
	case <-time.After(10 * time.Second):
		t.Fatal("no step pushed")
		return Step{}
	}
}

// session checks that the result of a sign-in is a working session.
func (r *flowRecorder) session(t *testing.T, ten *pamtest.Tenant) *Client {
	t.Helper()
	res := r.signedIn()
	if res == nil || res.Token == "" || res.RefreshToken == "" || res.TokenLifetime != 900 || res.IdentityURL != ten.IdentityURL() {
		t.Fatalf("result %+v", res)
	}
	c, err := NewClient(res)
	if err != nil {
		t.Fatal(err)
	}
	ten.Update(func(ten *pamtest.Tenant) { ten.Assets = []map[string]any{portalAsset(1)} })
	if list, err := c.ListAssetsProgress(nil); err != nil || len(list) != 1 {
		t.Fatalf("session: %v %v", list, err)
	}
	return c
}

func TestPlatformSignInPassword(t *testing.T) {
	ten := addTenant(t, "id-pw")
	r := newFlowRecorder()
	st, err := r.flow.Start(ten.User, "secret", "", ten.IdentityURL())
	if err != nil || st.Kind != StepDone {
		t.Fatalf("%+v %v", st, err)
	}
	c := r.session(t, ten)
	if claims, _ := c.Claims(); claims.UniqueName != ten.User || claims.Subdomain != "id-pw" {
		t.Fatalf("claims %+v", claims)
	}
	// Without the password on the form: asked, then a wrong one refused.
	r = newFlowRecorder()
	st, err = r.flow.Start(ten.User, "", "", ten.IdentityURL())
	if err != nil || st.Kind != StepPassword {
		t.Fatalf("%+v %v", st, err)
	}
	_, err = r.flow.Answer("wrong")
	wantErrContains(t, "wrong password", err, "authentication denied", "login or password")
	if st, err = r.flow.Answer("secret"); err != nil || st.Kind != StepDone {
		t.Fatalf("%+v %v", st, err)
	}
}

func TestPlatformSignInPushAndCode(t *testing.T) {
	ten := addTenant(t, "id-mfa")
	ten.Update(func(ten *pamtest.Tenant) {
		ten.Identity.MFA = []pamtest.Mechanism{pamtest.MechPush, pamtest.MechOATH, pamtest.MechU2F}
		ten.Identity.PushPolls = 2
	})
	r := newFlowRecorder()
	st, err := r.flow.Start(ten.User, "secret", "", ten.IdentityURL())
	if err != nil || st.Kind != StepMechanisms || len(st.Mechanisms) != 2 {
		t.Fatalf("%+v %v", st, err)
	}
	st, err = r.flow.Select("m-push")
	if err != nil || st.Kind != StepWaiting || st.GeneratedValue != "42" || !st.CanAnswer {
		t.Fatalf("%+v %v", st, err)
	}
	if s := r.next(t); s.Kind != StepDone {
		t.Fatalf("after the polls: %+v", s)
	}
	r.session(t, ten)
	polls := 0
	for _, c := range ten.Calls(pamtest.ServiceIdentity) {
		if c.JSON()["Action"] == "Poll" {
			polls++
		}
	}
	if polls != 3 {
		t.Fatalf("%d polls", polls)
	}

	// The OATH code.
	r = newFlowRecorder()
	if _, err := r.flow.Start(ten.User, "secret", "", ten.IdentityURL()); err != nil {
		t.Fatal(err)
	}
	st, err = r.flow.Select("m-oath")
	if err != nil || st.Kind != StepAnswer {
		t.Fatalf("%+v %v", st, err)
	}
	_, err = r.flow.Answer("000000")
	wantErrContains(t, "wrong code", err, "Invalid code")
	if st, err = r.flow.Answer(" 123456 "); err != nil || st.Kind != StepDone {
		t.Fatalf("%+v %v", st, err)
	}
}

func TestPlatformSignInIdP(t *testing.T) {
	ten := addTenant(t, "id-idp")
	ten.Update(func(ten *pamtest.Tenant) { ten.Identity.IdP, ten.Identity.IdPPolls = true, 2 })
	r := newFlowRecorder()
	st, err := r.flow.Start(ten.User, "", "", ten.IdentityURL())
	if err != nil || st.Kind != StepIdp || !strings.HasPrefix(st.URL, "https://idp.pam.test/s/") {
		t.Fatalf("%+v %v", st, err)
	}
	if s := r.next(t); s.Kind != StepDone {
		t.Fatalf("%+v", s)
	}
	r.session(t, ten)
	if len(r.urls) != 1 || r.urls[0] != st.URL {
		t.Fatalf("browser opened %v", r.urls)
	}

	// With a PIN: a wrong one, then the right one.
	ten.Update(func(ten *pamtest.Tenant) { ten.Identity.IdPPin = "9876" })
	r = newFlowRecorder()
	st, err = r.flow.Start(ten.User, "", "", ten.IdentityURL())
	if err != nil || st.Kind != StepAnswer || st.URL == "" {
		t.Fatalf("%+v %v", st, err)
	}
	_, err = r.flow.Answer("1111")
	wantErrContains(t, "wrong PIN", err, "PIN code rejected", "Invalid PIN")
	if st, err = r.flow.Answer("9876"); err != nil || st.Kind != StepDone {
		t.Fatalf("%+v %v", st, err)
	}
	r.session(t, ten)
}

func TestPlatformSignInExpiredPassword(t *testing.T) {
	ten := addTenant(t, "id-reset")
	ten.Update(func(ten *pamtest.Tenant) {
		ten.Identity.ExpiredPassword = true
		ten.Identity.PasswordHint = "At least 12 characters."
	})
	r := newFlowRecorder()
	st, err := r.flow.Start(ten.User, "secret", "", ten.IdentityURL())
	if err != nil || st.Kind != StepNewPassword || st.Message != "At least 12 characters." {
		t.Fatalf("%+v %v", st, err)
	}
	// The same password refused by the service, the flow stays on the step.
	_, err = r.flow.Answer("secret")
	wantErrContains(t, "same password", err, "must differ")
	if st, err = r.flow.Answer(" new secret 1 "); err != nil || st.Kind != StepDone {
		t.Fatalf("%+v %v", st, err)
	}
	if got := ten.NewPasswords(); len(got) != 1 || got[0] != " new secret 1 " {
		t.Fatalf("new passwords %q", got)
	}
	r.session(t, ten)
}

func TestPlatformIdentityErrors(t *testing.T) {
	start := "/Security/StartAuthentication"
	advance := "/Security/AdvanceAuthentication"
	cases := []struct {
		name    string
		setup   func(ten *pamtest.Tenant)
		run     func(t *testing.T, ten *pamtest.Tenant, r *flowRecorder) error
		want    string
		noCalls bool // no AdvanceAuthentication sent
	}{
		{name: "HTTP 500", setup: func(ten *pamtest.Tenant) {
			ten.On(pamtest.ServiceIdentity, "POST", start, pamtest.Reply(500, `{}`))
		}, want: "returned 500"},
		{name: "invalid JSON", setup: func(ten *pamtest.Tenant) {
			ten.On(pamtest.ServiceIdentity, "POST", start, pamtest.Reply(200, `{"Success":`))
		}, want: "JSON"},
		{name: "Success false without message", setup: func(ten *pamtest.Tenant) {
			ten.On(pamtest.ServiceIdentity, "POST", advance, pamtest.Reply(200, `{"Success":false}`))
		}, want: "authentication denied: answer rejected"},
		{name: "start refused", setup: func(ten *pamtest.Tenant) {
			ten.On(pamtest.ServiceIdentity, "POST", start, pamtest.Reply(200, `{"Success":false,"Message":"User locked"}`))
		}, want: "User locked"},
		{name: "no challenge", setup: func(ten *pamtest.Tenant) {
			ten.On(pamtest.ServiceIdentity, "POST", start, pamtest.Reply(200, `{"Success":true,"Result":{"SessionId":"s"}}`))
		}, want: "no authentication challenge"},
		{name: "unknown summary", setup: func(ten *pamtest.Tenant) {
			ten.On(pamtest.ServiceIdentity, "POST", advance, pamtest.Reply(200, `{"Success":true,"Result":{"Summary":"Weird"}}`))
		}, want: "unexpected response from the identity service: Weird"},
		{name: "empty token", setup: func(ten *pamtest.Tenant) {
			ten.On(pamtest.ServiceIdentity, "POST", advance, pamtest.Reply(200, `{"Success":true,"Result":{"Summary":"LoginSuccess","Token":""}}`))
		}, want: "no token"},
		{name: "blank answer", run: func(t *testing.T, ten *pamtest.Tenant, r *flowRecorder) error {
			if _, err := r.flow.Start(ten.User, "", "", ten.IdentityURL()); err != nil {
				t.Fatal(err)
			}
			_, err := r.flow.Answer(" \t ")
			return err
		}, want: "cannot be empty", noCalls: true},
		{name: "answer before select", setup: func(ten *pamtest.Tenant) {
			ten.Update(func(ten *pamtest.Tenant) { ten.Identity.MFA = []pamtest.Mechanism{pamtest.MechPush, pamtest.MechOATH} })
		}, run: func(t *testing.T, ten *pamtest.Tenant, r *flowRecorder) error {
			st, err := r.flow.Start(ten.User, "secret", "", ten.IdentityURL())
			if err != nil || st.Kind != StepMechanisms {
				t.Fatalf("%+v %v", st, err)
			}
			n := len(ten.Calls(pamtest.ServiceIdentity))
			_, err = r.flow.Answer("123456")
			if len(ten.Calls(pamtest.ServiceIdentity)) != n {
				t.Errorf("the code was sent before a mechanism was chosen: %+v", ten.Calls(pamtest.ServiceIdentity)[n:])
			}
			return err
		}, want: "no MFA method selected"},
		{name: "unknown mechanism", setup: func(ten *pamtest.Tenant) {
			ten.Update(func(ten *pamtest.Tenant) { ten.Identity.MFA = []pamtest.Mechanism{pamtest.MechPush, pamtest.MechOATH} })
		}, run: func(t *testing.T, ten *pamtest.Tenant, r *flowRecorder) error {
			if _, err := r.flow.Start(ten.User, "secret", "", ten.IdentityURL()); err != nil {
				t.Fatal(err)
			}
			_, err := r.flow.Select("m-nope")
			return err
		}, want: "unknown MFA method"},
		{name: "select without challenge", run: func(t *testing.T, ten *pamtest.Tenant, r *flowRecorder) error {
			_, err := r.flow.Select("m-push")
			return err
		}, want: "no challenge in progress", noCalls: true},
		{name: "FIDO and QR only", setup: func(ten *pamtest.Tenant) {
			ten.Update(func(ten *pamtest.Tenant) {
				ten.Identity.MFA = []pamtest.Mechanism{pamtest.MechFIDO, pamtest.MechQR, pamtest.MechU2F}
			})
		}, want: "no compatible MFA method"},
		{name: "start OOB refused", setup: func(ten *pamtest.Tenant) {
			ten.Update(func(ten *pamtest.Tenant) { ten.Identity.MFA = []pamtest.Mechanism{pamtest.MechPush, pamtest.MechOATH} })
			ten.On(pamtest.ServiceIdentity, "POST", advance, func(w http.ResponseWriter, r *http.Request) bool {
				if strings.Contains(bodyOf(r), `"StartOOB"`) {
					return pamtest.Reply(200, `{"Success":false,"Message":"Device unreachable"}`)(w, r)
				}
				return false
			})
		}, run: func(t *testing.T, ten *pamtest.Tenant, r *flowRecorder) error {
			if _, err := r.flow.Start(ten.User, "secret", "", ten.IdentityURL()); err != nil {
				t.Fatal(err)
			}
			_, err := r.flow.Select("m-push")
			return err
		}, want: "Device unreachable"},
		{name: "expired password twice", setup: func(ten *pamtest.Tenant) {
			ten.Update(func(ten *pamtest.Tenant) { ten.Identity.ExpiredPassword, ten.Identity.ExpiredTwice = true, true })
		}, run: func(t *testing.T, ten *pamtest.Tenant, r *flowRecorder) error {
			if st, err := r.flow.Start(ten.User, "secret", "", ten.IdentityURL()); err != nil || st.Kind != StepNewPassword {
				t.Fatalf("%+v %v", st, err)
			}
			st, err := r.flow.Answer("first new")
			if err != nil || st.Kind != StepNewPassword {
				t.Fatalf("the second change must be asked: %+v %v", st, err)
			}
			st, err = r.flow.Answer("second new")
			if err == nil && st.Kind != StepDone {
				t.Fatalf("second change: %+v", st)
			}
			return err
		}},
		{name: "unreachable identity", run: func(t *testing.T, ten *pamtest.Tenant, r *flowRecorder) error {
			_, err := r.flow.Start(ten.User, "secret", "", "https://unknown.id."+pamtest.DefaultDomain)
			return err
		}, want: "404"},
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ten := addTenant(t, "id-err"+string(rune('a'+i)))
			if tc.setup != nil {
				tc.setup(ten)
			}
			r := newFlowRecorder()
			run := tc.run
			if run == nil {
				run = func(t *testing.T, ten *pamtest.Tenant, r *flowRecorder) error {
					_, err := r.flow.Start(ten.User, "secret", "", ten.IdentityURL())
					return err
				}
			}
			err := run(t, ten, r)
			if tc.want == "" {
				// The outcome is either an error or a sign-in, never a hang.
				if err == nil && r.signedIn() == nil {
					t.Fatal("neither an error nor a sign-in")
				}
				return
			}
			wantErrContains(t, tc.name, err, tc.want)
			if r.signedIn() != nil {
				t.Fatal("signed in after an error")
			}
			if tc.noCalls {
				for _, c := range ten.Calls(pamtest.ServiceIdentity) {
					if strings.HasSuffix(c.Path, "AdvanceAuthentication") {
						t.Fatalf("request sent: %+v", c)
					}
				}
			}
		})
	}
}

func bodyOf(r *http.Request) string {
	b := make([]byte, 4096)
	n, _ := r.Body.Read(b)
	return string(b[:n])
}

// The IdP status answering HTTP 500: a few failed polls are tolerated, then
// the wait ends with an error pushed to the interface.
func TestPlatformIdPStatusErrors(t *testing.T) {
	ten := addTenant(t, "id-idp500")
	ten.Update(func(ten *pamtest.Tenant) { ten.Identity.IdP = true })
	ten.On(pamtest.ServiceIdentity, "POST", "/Security/OobAuthStatus", pamtest.Reply(500, `{}`))
	r := newFlowRecorder()
	if st, err := r.flow.Start(ten.User, "", "", ten.IdentityURL()); err != nil || st.Kind != StepIdp {
		t.Fatalf("%+v %v", st, err)
	}
	s := r.next(t)
	if s.Kind != StepError || !strings.Contains(s.Message, "500") {
		t.Fatalf("%+v", s)
	}
	if n := len(ten.Calls(pamtest.ServiceIdentity)); n != 1+maxPollFailures {
		t.Fatalf("%d identity calls", n)
	}
	// One failure only: the next poll signs in.
	ten.On(pamtest.ServiceIdentity, "POST", "/Security/OobAuthStatus", pamtest.Once(pamtest.Reply(500, `{}`)))
	r = newFlowRecorder()
	if _, err := r.flow.Start(ten.User, "", "", ten.IdentityURL()); err != nil {
		t.Fatal(err)
	}
	if s := r.next(t); s.Kind != StepDone {
		t.Fatalf("%+v", s)
	}
	r.session(t, ten)
}
