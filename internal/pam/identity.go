package pam

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"
	"time"

	sdkidentity "github.com/cyberark/idsec-sdk-golang/pkg/auth/identity"
	"github.com/cyberark/idsec-sdk-golang/pkg/common"
	commonmodels "github.com/cyberark/idsec-sdk-golang/pkg/models/common"
	identitymodels "github.com/cyberark/idsec-sdk-golang/pkg/models/common/identity"

	"privsock/internal/i18n"
)

// The SDK drives the MFA through terminal prompts (survey), which cannot
// be used from a GUI. This file re-implements the same StartAuthentication /
// AdvanceAuthentication dialog as an explicit state machine driven by the UI.
// The resulting platform token is then handed to the SDK (see NewClient).

// Polling of an out-of-band challenge or of an IdP session (variables so
// that the tests do not wait on real seconds).
var (
	pollInterval = time.Second
	pollTimeout  = 6 * time.Minute
)

// maxPollFailures is the number of polls in a row that may fail (network
// error, HTTP error, unreadable answer) before the wait is given up: a single
// failed poll must not end a 6-minute wait for a push approval.
const maxPollFailures = 3

// Step kinds sent to the UI.
const (
	StepMechanisms  = "mechanisms"   // pick an MFA mechanism
	StepPassword    = "password"     // the password is required
	StepAnswer      = "answer"       // type a code (OATH, security question, IdP PIN)
	StepNewPassword = "new_password" // the password has expired: choose a new one (RESET mechanism)
	StepWaiting     = "waiting"      // out-of-band challenge in progress (push, SMS link, e-mail link, call)
	StepIdp         = "idp"          // external IdP authentication in the browser
	StepDone        = "done"
	StepError       = "error"
)

// Mechanism is an MFA mechanism as displayed in the UI.
type Mechanism struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Label string `json:"label"`
}

// Step describes what the UI must display next.
type Step struct {
	Kind           string      `json:"kind"`
	Prompt         string      `json:"prompt,omitempty"`
	Message        string      `json:"message,omitempty"`
	Mechanisms     []Mechanism `json:"mechanisms,omitempty"`
	Mechanism      *Mechanism  `json:"mechanism,omitempty"`
	GeneratedValue string      `json:"generatedValue,omitempty"`
	CanAnswer      bool        `json:"canAnswer,omitempty"`
	URL            string      `json:"url,omitempty"`
}

// Result is the outcome of a successful authentication.
type Result struct {
	Username      string
	IdentityURL   string
	Token         string
	RefreshToken  string
	TokenLifetime int
	Cookies       []byte // marshalled identity session cookies
}

// mechanismLabel returns the translated label of a mechanism ("" if unknown).
func mechanismLabel(name string) string {
	switch name {
	case "up":
		return i18n.T("pam.password")
	case "reset":
		return i18n.T("pam.new_password")
	case "otp":
		return i18n.T("pam.mobile_notification")
	case "oath":
		return i18n.T("pam.oath_totp_code")
	case "sms":
		return i18n.T("pam.sms")
	case "email":
		return i18n.T("pam.email")
	case "pf":
		return i18n.T("pam.phone_call")
	case "sq":
		return i18n.T("pam.security_question")
	}
	return ""
}

type advanceResponse struct {
	identitymodels.BaseIdentityAPIResponse
	Result struct {
		Summary            string                     `json:"Summary"`
		GeneratedAuthValue string                     `json:"GeneratedAuthValue"`
		Token              string                     `json:"Token"`
		Auth               string                     `json:"Auth"`
		RefreshToken       string                     `json:"RefreshToken"`
		TokenLifetime      int                        `json:"TokenLifetime"`
		State              string                     `json:"State"`
		Challenges         []identitymodels.Challenge `json:"Challenges"`
	} `json:"Result"`
}

// Flow is one interactive authentication attempt.
//
// Locking: op serializes the steps of the dialog (Start, Select, Answer and
// the outcome of a poll) and is held across their calls to the identity
// service; mu guards the cancellation state only and is never held across a
// call, so Cancel neither waits for a request (it aborts it) nor for
// onSuccess, which is called with no lock held. Lock order: op, then mu.
type Flow struct {
	op sync.Mutex

	emit      func(Step)
	openURL   func(string)
	onSuccess func(*Result) error

	username    string
	password    string
	identityURL string
	client      *common.IdsecClient

	sessionID  string
	challenges []identitymodels.Challenge
	idx        int
	mech       *identitymodels.Mechanism

	idpSessionID string
	idpPin       bool

	// Password rules of the RESET mechanisms (by mechanism ID), sent by the
	// identity service beside the challenges.
	passwordHints map[string]string
	restarted     bool    // started again after a password change
	result        *Result // successful outcome, handed to onSuccess once op is released

	mu         sync.Mutex
	ctx        context.Context // canceled by Cancel: aborts the requests in flight
	cancel     context.CancelFunc
	cancelPoll context.CancelFunc
	gen        uint64         // incremented when a poll is stopped: a poll applies its outcome only in its generation
	polls      sync.WaitGroup // poll goroutines (the tests wait for them to end)
	finished   bool           // signed in
	canceled   bool
}

// NewFlow creates a flow. emit is called for asynchronous transitions
// (polling results), openURL opens the system browser, onSuccess receives the token.
func NewFlow(emit func(Step), openURL func(string), onSuccess func(*Result) error) *Flow {
	f := &Flow{emit: emit, openURL: openURL, onSuccess: onSuccess}
	f.ctx, f.cancel = context.WithCancel(context.Background())
	return f
}

// ResolveIdentityURL finds the Identity tenant URL for a user.
func ResolveIdentityURL(username, tenantSubdomain, identityURL string) (string, error) {
	if identityURL != "" {
		// The scheme is case-insensitive: "HTTPS://host" is kept and
		// "http://host" must not become "https://http://host".
		switch lower := strings.ToLower(identityURL); {
		case strings.HasPrefix(lower, "https://"):
			identityURL = "https://" + identityURL[len("https://"):]
		case strings.HasPrefix(lower, "http://"):
			identityURL = "https://" + identityURL[len("http://"):]
		default:
			identityURL = "https://" + identityURL
		}
		return strings.TrimRight(identityURL, "/"), nil
	}
	if tenantSubdomain != "" {
		env, _ := commonmodels.GetAwsEnvFromList()
		return sdkidentity.ResolveTenantFqdnFromTenantSubdomain(tenantSubdomain, env.RootDomain)
	}
	at := strings.Index(username, "@")
	if at < 0 {
		return "", i18n.Error("pam.username_must_include_suffix")
	}
	return sdkidentity.ResolveTenantFqdnFromTenantSuffix(username[at:], "")
}

// step runs one step of the dialog under op, then hands a successful outcome
// to onSuccess with no lock held.
func (f *Flow) step(fn func() (Step, error)) (Step, error) {
	f.op.Lock()
	st, err := fn()
	res := f.result
	f.result = nil
	f.op.Unlock()
	return f.deliver(res, st, err)
}

// deliver calls onSuccess with the outcome of a step that signed in, unless
// the flow was canceled meanwhile.
func (f *Flow) deliver(res *Result, st Step, err error) (Step, error) {
	if err != nil || res == nil {
		return st, err
	}
	f.mu.Lock()
	canceled := f.canceled
	f.mu.Unlock()
	if canceled {
		return Step{}, i18n.Error("pam.authentication_canceled")
	}
	if err := f.onSuccess(res); err != nil {
		return Step{}, err
	}
	return st, nil
}

// Start begins the authentication.
func (f *Flow) Start(username, password, tenantSubdomain, identityURL string) (Step, error) {
	return f.step(func() (Step, error) {
		url, err := ResolveIdentityURL(username, tenantSubdomain, identityURL)
		if err != nil {
			return Step{}, i18n.Errorf("pam.unable_to_find_tenant", err)
		}
		f.username = username
		f.password = password
		f.identityURL = url
		return f.startLocked()
	})
}

// startLocked (re)starts the authentication of f.username on f.identityURL.
func (f *Flow) startLocked() (Step, error) {
	f.client = common.NewSimpleIdsecClient(f.identityURL)
	f.client.SetHeaders(sdkidentity.DefaultHeaders())
	f.mech = nil

	var start identitymodels.StartAuthResponse
	if err := f.post("Security/StartAuthentication", map[string]interface{}{
		"User":                  f.username,
		"Version":               "1.0",
		"PlatformTokenResponse": true,
		"AssociatedEntityType":  "API",
		"MfaRequestor":          "DeviceAgent",
	}, &start); err != nil {
		return Step{}, err
	}
	if !start.Success {
		return Step{}, i18n.Errorf("pam.failed_to_start_authentication", start.Message)
	}

	if start.Result.IdpRedirectURL != "" {
		return f.startIdpLocked(&start.Result)
	}
	if len(start.Result.Challenges) == 0 {
		return Step{}, i18n.Error("pam.no_authentication_challenge_returned")
	}
	f.sessionID = start.Result.SessionID
	f.challenges = start.Result.Challenges
	f.idx = 0
	return f.nextChallengeLocked()
}

// Select picks the mechanism of the current challenge.
func (f *Flow) Select(mechanismID string) (Step, error) {
	return f.step(func() (Step, error) {
		if f.idx >= len(f.challenges) {
			return Step{}, i18n.Error("pam.no_challenge_in_progress")
		}
		for _, m := range f.challenges[f.idx].Mechanisms {
			if m.MechanismID == mechanismID {
				mech := m
				return f.selectLocked(&mech)
			}
		}
		return Step{}, i18n.Error("pam.unknown_mfa_method")
	})
}

// isPasswordMech tells whether the answer of a mechanism is a password (the
// password, or a new one after it expired): it is sent as typed.
func isPasswordMech(m *identitymodels.Mechanism) bool {
	return m != nil && (strings.EqualFold(m.Name, "up") || strings.EqualFold(m.Name, "reset"))
}

// Answer submits a password, a code or an IdP PIN for the current mechanism.
func (f *Flow) Answer(answer string) (Step, error) {
	return f.step(func() (Step, error) {
		// A password is sent as typed; a code without its surrounding blanks.
		password := !f.idpPin && isPasswordMech(f.mech)
		if !password {
			answer = strings.TrimSpace(answer)
		}
		if strings.TrimSpace(answer) == "" {
			return Step{}, i18n.Error("pam.answer_cannot_empty")
		}
		if f.idpPin {
			return f.answerIdpPinLocked(answer)
		}
		if f.mech == nil {
			return Step{}, i18n.Error("pam.no_mfa_method_selected")
		}
		if password {
			f.password = answer
		}
		resp, err := f.advance("Answer", f.mech.MechanismID, answer)
		if err != nil {
			return Step{}, err
		}
		return f.handleAdvanceLocked(resp)
	})
}

// Cancel stops the flow: polling and requests in flight are aborted, and a
// sign-in that completes meanwhile is not handed to onSuccess. It never
// waits for a request.
func (f *Flow) Cancel() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.canceled = true
	f.gen++
	if f.cancelPoll != nil {
		f.cancelPoll()
		f.cancelPoll = nil
	}
	f.cancel()
}

// request sends one call to the identity service and returns the body of
// its answer. It uses no state of the flow: it runs without lock.
func request(ctx context.Context, client *common.IdsecClient, route string, body interface{}) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	resp, err := client.Post(ctx, route, body)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		return nil, i18n.Errorf("pam.identity_service_returned_for", resp.StatusCode, route)
	}
	return raw, nil
}

// post (op held) sends a call of the dialog and decodes its answer, keeping
// the password rules it carries.
func (f *Flow) post(route string, body interface{}, out interface{}) error {
	raw, err := request(f.ctx, f.client, route, body)
	if err != nil {
		return err
	}
	f.collectPasswordHints(raw)
	return json.Unmarshal(raw, out)
}

// collectPasswordHints keeps the password rules of the RESET mechanisms of a
// StartAuthentication / AdvanceAuthentication response.
func (f *Flow) collectPasswordHints(raw []byte) {
	var r struct {
		Result struct {
			Challenges []struct {
				Mechanisms []struct {
					MechanismID string `json:"MechanismId"`
					Hint        string `json:"PasswordComplexityHint"`
					Additional  string `json:"AdvancePasswordRequirementsList"`
				} `json:"Mechanisms"`
			} `json:"Challenges"`
		} `json:"Result"`
	}
	if json.Unmarshal(raw, &r) != nil {
		return
	}
	for _, ch := range r.Result.Challenges {
		for _, m := range ch.Mechanisms {
			hint := m.Hint
			if hint == "" {
				hint = m.Additional
			}
			if hint != "" {
				if f.passwordHints == nil {
					f.passwordHints = map[string]string{}
				}
				f.passwordHints[m.MechanismID] = hint
			}
		}
	}
}

const advanceRoute = "Security/AdvanceAuthentication"

func advanceBody(sessionID, action, mechanismID, answer string) map[string]interface{} {
	return map[string]interface{}{
		"SessionId":   sessionID,
		"MechanismId": mechanismID,
		"Action":      action,
		"Answer":      answer,
	}
}

func (f *Flow) advance(action, mechanismID, answer string) (*advanceResponse, error) {
	var resp advanceResponse
	err := f.post(advanceRoute, advanceBody(f.sessionID, action, mechanismID, answer), &resp)
	return &resp, err
}

func usableMechanisms(ch identitymodels.Challenge) []identitymodels.Mechanism {
	var out []identitymodels.Mechanism
	for _, m := range ch.Mechanisms {
		name := strings.ToLower(m.Name)
		// FIDO/U2F/QR need a browser and are not usable from a native client.
		if strings.Contains(name, "u2f") || strings.Contains(name, "fido") || strings.Contains(name, "qr") {
			continue
		}
		out = append(out, m)
	}
	return out
}

func toUIMechanism(m *identitymodels.Mechanism) Mechanism {
	label := mechanismLabel(strings.ToLower(m.Name))
	if label == "" {
		label = m.PromptSelectMech
	}
	if label == "" {
		label = m.Name
	}
	return Mechanism{ID: m.MechanismID, Name: strings.ToLower(m.Name), Label: label}
}

func (f *Flow) nextChallengeLocked() (Step, error) {
	if f.idx >= len(f.challenges) {
		return Step{}, i18n.Error("pam.incomplete_authentication_no_more")
	}
	mechs := usableMechanisms(f.challenges[f.idx])
	if len(mechs) == 0 {
		return Step{}, i18n.Error("pam.no_compatible_mfa_method")
	}
	if len(mechs) == 1 {
		return f.selectLocked(&mechs[0])
	}
	// A password typed on the login form answers the password challenge directly.
	if f.password != "" {
		for i := range mechs {
			if strings.EqualFold(mechs[i].Name, "up") {
				return f.selectLocked(&mechs[i])
			}
		}
	}
	// No mechanism of this challenge is chosen yet: an answer typed now must
	// not go to the previous challenge's mechanism (the password).
	f.stopPollLocked()
	f.mech = nil
	step := Step{Kind: StepMechanisms, Prompt: i18n.T("pam.choose_authentication_method")}
	for i := range mechs {
		step.Mechanisms = append(step.Mechanisms, toUIMechanism(&mechs[i]))
	}
	return step, nil
}

func (f *Flow) selectLocked(m *identitymodels.Mechanism) (Step, error) {
	f.stopPollLocked()
	f.mech = m
	ui := toUIMechanism(m)
	name := strings.ToLower(m.Name)

	if name == "up" {
		if f.password == "" {
			return Step{Kind: StepPassword, Prompt: i18n.T("pam.password"), Mechanism: &ui}, nil
		}
		resp, err := f.advance("Answer", m.MechanismID, f.password)
		if err != nil {
			return Step{}, err
		}
		return f.handleAdvanceLocked(resp)
	}

	if name == "reset" {
		// Expired password: the answer is the new password.
		return Step{Kind: StepNewPassword, Prompt: i18n.T("pam.password_expired_choose_new"), Message: f.passwordHints[m.MechanismID], Mechanism: &ui}, nil
	}

	if strings.EqualFold(m.AnswerType, "Text") {
		return Step{Kind: StepAnswer, Prompt: m.PromptMechChosen, Mechanism: &ui}, nil
	}

	resp, err := f.advance("StartOOB", m.MechanismID, "")
	if err != nil {
		return Step{}, err
	}
	if !resp.Success {
		return Step{}, i18n.Errorf("pam.unable_to_start_method", ui.Label, resp.Message)
	}
	f.startOOBPollLocked()
	return Step{
		Kind:           StepWaiting,
		Prompt:         m.PromptMechChosen,
		Mechanism:      &ui,
		GeneratedValue: resp.Result.GeneratedAuthValue,
		CanAnswer:      strings.EqualFold(m.AnswerType, "StartTextOob") || name == "otp" || name == "sms" || name == "email",
	}, nil
}

func (f *Flow) handleAdvanceLocked(resp *advanceResponse) (Step, error) {
	// Any outcome but "still pending" ends the challenge being polled (an
	// answer typed during a push wait moves to the next challenge): a poll
	// left running would apply its answer to the next challenge.
	if !resp.Success || resp.Result.Summary != "OobPending" {
		f.stopPollLocked()
	}
	if !resp.Success {
		msg := resp.Message
		if msg == "" {
			msg = i18n.T("pam.answer_rejected")
		}
		return Step{}, i18n.Errorf("pam.authentication_denied", msg)
	}
	switch resp.Result.Summary {
	case "LoginSuccess":
		token := resp.Result.Token
		if token == "" {
			token = resp.Result.Auth
		}
		return f.finishLocked(token, resp.Result.RefreshToken, resp.Result.TokenLifetime)
	case "StartNextChallenge":
		f.idx++
		return f.nextChallengeLocked()
	case "NewPackage":
		if len(resp.Result.Challenges) == 0 {
			return Step{}, i18n.Error("pam.authentication_policy_has_changed")
		}
		f.challenges = resp.Result.Challenges
		f.idx = 0
		return f.nextChallengeLocked()
	case "NoncommitalSuccess":
		// After a password change the identity service confirms without
		// logging in: start again, with the new password.
		if f.mech != nil && strings.EqualFold(f.mech.Name, "reset") && !f.restarted {
			f.restarted = true
			return f.startLocked()
		}
		return Step{}, i18n.Errorf("pam.unexpected_response_from_identity", resp.Result.Summary)
	case "OobPending":
		ui := toUIMechanism(f.mech)
		return Step{Kind: StepWaiting, Prompt: f.mech.PromptMechChosen, Mechanism: &ui, CanAnswer: true}, nil
	default:
		return Step{}, i18n.Errorf("pam.unexpected_response_from_identity", resp.Result.Summary)
	}
}

// finishLocked records the outcome of a successful sign-in (handed to
// onSuccess by step once op is released) and forgets the password.
func (f *Flow) finishLocked(token, refresh string, lifetime int) (Step, error) {
	f.stopPollLocked()
	if token == "" {
		return Step{}, i18n.Error("pam.authentication_succeeded_but_no")
	}
	cookies, err := common.MarshalCookies(f.client.GetCookieJar())
	if err != nil {
		return Step{}, err
	}
	f.mu.Lock()
	f.finished = true
	f.mu.Unlock()
	f.password = ""
	f.result = &Result{
		Username:      f.username,
		IdentityURL:   f.identityURL,
		Token:         token,
		RefreshToken:  refresh,
		TokenLifetime: lifetime,
		Cookies:       cookies,
	}
	return Step{Kind: StepDone}, nil
}

// stopPollLocked (op held) stops the poll in progress: a request in flight is
// aborted and an outcome it would bring is dropped.
func (f *Flow) stopPollLocked() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.gen++
	if f.cancelPoll != nil {
		f.cancelPoll()
		f.cancelPoll = nil
	}
}

// current tells whether a poll of generation gen may still apply its outcome.
func (f *Flow) current(gen uint64) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return !f.canceled && !f.finished && f.gen == gen
}

// pollCheck asks the identity service once whether a pending challenge is
// complete, without lock. It returns nil and no error to poll again, an
// error to end the flow, or the outcome to apply (with op held).
type pollCheck func(ctx context.Context) (apply func() (Step, error), err error)

// startPollLocked (op held) runs check every pollInterval until it brings an
// outcome, the poll is stopped (another step, Cancel) or pollTimeout passes
// (timeoutKey). The outcome is pushed to the UI through emit.
func (f *Flow) startPollLocked(timeoutKey string, check pollCheck) {
	f.stopPollLocked()
	f.mu.Lock()
	ctx, cancel := context.WithTimeout(f.ctx, pollTimeout)
	f.cancelPoll = cancel
	gen := f.gen
	f.mu.Unlock()
	interval := pollInterval
	f.polls.Add(1)
	go func() {
		defer f.polls.Done()
		defer cancel()
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		failures := 0
		for {
			select {
			case <-ctx.Done():
				if errors.Is(ctx.Err(), context.DeadlineExceeded) && f.current(gen) {
					f.emit(Step{Kind: StepError, Message: i18n.T(timeoutKey)})
				}
				return
			case <-ticker.C:
			}
			apply, checkErr := check(ctx)
			if ctx.Err() != nil {
				continue // stopped or timed out during the request
			}
			var transient *transientPollError
			if errors.As(checkErr, &transient) {
				if failures++; failures < maxPollFailures {
					continue // poll again at the next tick
				}
				checkErr = transient.err
			} else {
				failures = 0
			}
			if checkErr == nil && apply == nil {
				continue
			}
			st, err := f.step(func() (Step, error) {
				if !f.current(gen) {
					return Step{}, errStalePoll
				}
				if checkErr != nil {
					return Step{}, checkErr
				}
				return apply()
			})
			switch {
			case errors.Is(err, errStalePoll):
			case err != nil:
				f.emit(Step{Kind: StepError, Message: err.Error()})
			default:
				f.emit(st)
			}
			return
		}
	}()
}

// transientPollError is a failed poll that may succeed at the next tick
// (network or HTTP error, unreadable answer), as opposed to an answer of the
// identity service that ends the flow.
type transientPollError struct{ err error }

func (e *transientPollError) Error() string { return e.err.Error() }
func (e *transientPollError) Unwrap() error { return e.err }

// errStalePoll ends a poll whose challenge was answered, changed or canceled
// while its request was in flight.
var errStalePoll = errors.New("stale poll")

// startOOBPollLocked polls AdvanceAuthentication while an out-of-band
// challenge (push, e-mail link...) is pending.
func (f *Flow) startOOBPollLocked() {
	client, body := f.client, advanceBody(f.sessionID, "Poll", f.mech.MechanismID, "")
	f.startPollLocked("pam.timed_out_waiting_for", func(ctx context.Context) (func() (Step, error), error) {
		raw, err := request(ctx, client, advanceRoute, body)
		if err != nil {
			return nil, &transientPollError{err}
		}
		var resp advanceResponse
		if err := json.Unmarshal(raw, &resp); err != nil {
			return nil, &transientPollError{err}
		}
		if resp.Success && resp.Result.Summary == "OobPending" {
			return nil, nil
		}
		return func() (Step, error) {
			f.collectPasswordHints(raw)
			return f.handleAdvanceLocked(&resp)
		}, nil
	})
}

func (f *Flow) startIdpLocked(start *identitymodels.StartAuthResult) (Step, error) {
	f.idpSessionID = start.IdpLoginSessionID
	url := start.IdpRedirectShortURL
	if url == "" {
		url = start.IdpRedirectURL
	}
	f.openURL(url)
	if start.IdpOobAuthPinRequired {
		f.idpPin = true
		return Step{Kind: StepAnswer, URL: url, Prompt: i18n.T("pam.enter_pin_code_displayed")}, nil
	}

	// The IdP session is polled until the user completes it in the browser.
	client, body := f.client, map[string]interface{}{"SessionId": f.idpSessionID}
	f.startPollLocked("pam.timed_out_waiting_for_authentication", func(ctx context.Context) (func() (Step, error), error) {
		raw, err := request(ctx, client, "Security/OobAuthStatus", body)
		if err != nil {
			return nil, &transientPollError{err}
		}
		var status identitymodels.IdpAuthStatusResponse
		if err := json.Unmarshal(raw, &status); err != nil {
			return nil, &transientPollError{err}
		}
		if !status.Success {
			return nil, i18n.Errorf("pam.idp_authentication_failed", status.Message)
		}
		if status.Result.State == "NotFound" {
			return nil, i18n.Error("pam.idp_session_has_expired")
		}
		token := status.Result.Token
		if token == "" {
			token = status.Result.Auth
		}
		if (status.Result.State == "Success" || status.Result.State == "LoginSuccess") && token != "" {
			return func() (Step, error) {
				return f.finishLocked(token, status.Result.RefreshToken, status.Result.TokenLifetime)
			}, nil
		}
		return nil, nil
	})
	return Step{Kind: StepIdp, URL: url, Prompt: i18n.T("pam.complete_authentication_in_browser")}, nil
}

func (f *Flow) answerIdpPinLocked(pin string) (Step, error) {
	var status identitymodels.IdpAuthStatusResponse
	if err := f.post(advanceRoute, advanceBody(f.idpSessionID, "Answer", "OOBAUTHPIN", pin), &status); err != nil {
		return Step{}, err
	}
	if !status.Success || status.Result.Summary != "LoginSuccess" || status.Result.Token == "" {
		return Step{}, i18n.Errorf("pam.pin_code_rejected", status.Message)
	}
	return f.finishLocked(status.Result.Token, status.Result.RefreshToken, status.Result.TokenLifetime)
}
