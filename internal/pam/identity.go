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

	"pam-desktop-manager/internal/i18n"
)

// The SDK drives the MFA through terminal prompts (survey), which cannot
// be used from a GUI. This file re-implements the same StartAuthentication /
// AdvanceAuthentication dialog as an explicit state machine driven by the UI.
// The resulting platform token is then handed to the SDK (see NewClient).

const (
	pollInterval = time.Second
	pollTimeout  = 6 * time.Minute
)

// Step kinds sent to the UI.
const (
	StepMechanisms = "mechanisms" // pick an MFA mechanism
	StepPassword   = "password"   // the password is required
	StepAnswer     = "answer"     // type a code (OATH, security question, IdP PIN)
	StepWaiting    = "waiting"    // out-of-band challenge in progress (push, SMS link, e-mail link, call)
	StepIdp        = "idp"        // external IdP authentication in the browser
	StepDone       = "done"
	StepError      = "error"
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
		return i18n.T("Mot de passe")
	case "otp":
		return i18n.T("Notification mobile")
	case "oath":
		return i18n.T("Code OATH / TOTP")
	case "sms":
		return i18n.T("SMS")
	case "email":
		return i18n.T("E-mail")
	case "pf":
		return i18n.T("Appel téléphonique")
	case "sq":
		return i18n.T("Question de sécurité")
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
type Flow struct {
	mu sync.Mutex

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

	cancelPoll context.CancelFunc
	finished   bool
}

// NewFlow creates a flow. emit is called for asynchronous transitions
// (polling results), openURL opens the system browser, onSuccess receives the token.
func NewFlow(emit func(Step), openURL func(string), onSuccess func(*Result) error) *Flow {
	return &Flow{emit: emit, openURL: openURL, onSuccess: onSuccess}
}

// ResolveIdentityURL finds the Identity tenant URL for a user.
func ResolveIdentityURL(username, tenantSubdomain, identityURL string) (string, error) {
	if identityURL != "" {
		if !strings.HasPrefix(identityURL, "https://") {
			// "http://host" must not become "https://http://host".
			identityURL = "https://" + strings.TrimPrefix(identityURL, "http://")
		}
		return strings.TrimRight(identityURL, "/"), nil
	}
	if tenantSubdomain != "" {
		env, _ := commonmodels.GetAwsEnvFromList()
		return sdkidentity.ResolveTenantFqdnFromTenantSubdomain(tenantSubdomain, env.RootDomain)
	}
	at := strings.Index(username, "@")
	if at < 0 {
		return "", i18n.Error("le nom d'utilisateur doit contenir un suffixe (ex : prenom.nom@domaine.12345), ou renseignez le sous-domaine du tenant dans les options avancées")
	}
	return sdkidentity.ResolveTenantFqdnFromTenantSuffix(username[at:], "")
}

// Start begins the authentication.
func (f *Flow) Start(username, password, tenantSubdomain, identityURL string) (Step, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	url, err := ResolveIdentityURL(username, tenantSubdomain, identityURL)
	if err != nil {
		return Step{}, i18n.Errorf("impossible de trouver le tenant : %w", err)
	}
	f.username = username
	f.password = password
	f.identityURL = url
	f.client = common.NewSimpleIdsecClient(url)
	f.client.SetHeaders(sdkidentity.DefaultHeaders())

	var start identitymodels.StartAuthResponse
	if err := f.post("Security/StartAuthentication", map[string]interface{}{
		"User":                  username,
		"Version":               "1.0",
		"PlatformTokenResponse": true,
		"AssociatedEntityType":  "API",
		"MfaRequestor":          "DeviceAgent",
	}, &start); err != nil {
		return Step{}, err
	}
	if !start.Success {
		return Step{}, i18n.Errorf("échec du démarrage de l'authentification : %s", start.Message)
	}

	if start.Result.IdpRedirectURL != "" {
		return f.startIdpLocked(&start.Result)
	}
	if len(start.Result.Challenges) == 0 {
		return Step{}, i18n.Error("aucun challenge d'authentification retourné par le service d'identité")
	}
	f.sessionID = start.Result.SessionID
	f.challenges = start.Result.Challenges
	f.idx = 0
	return f.nextChallengeLocked()
}

// Select picks the mechanism of the current challenge.
func (f *Flow) Select(mechanismID string) (Step, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.idx >= len(f.challenges) {
		return Step{}, i18n.Error("aucun challenge en cours")
	}
	for _, m := range f.challenges[f.idx].Mechanisms {
		if m.MechanismID == mechanismID {
			mech := m
			return f.selectLocked(&mech)
		}
	}
	return Step{}, i18n.Error("méthode MFA inconnue")
}

// Answer submits a password, a code or an IdP PIN for the current mechanism.
func (f *Flow) Answer(answer string) (Step, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	answer = strings.TrimSpace(answer)
	if answer == "" {
		return Step{}, i18n.Error("la réponse ne peut pas être vide")
	}
	if f.idpPin {
		return f.answerIdpPinLocked(answer)
	}
	if f.mech == nil {
		return Step{}, i18n.Error("aucune méthode MFA sélectionnée")
	}
	if strings.EqualFold(f.mech.Name, "up") {
		f.password = answer
	}
	resp, err := f.advance("Answer", f.mech.MechanismID, answer)
	if err != nil {
		return Step{}, err
	}
	return f.handleAdvanceLocked(resp)
}

// Cancel stops any background polling.
func (f *Flow) Cancel() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.finished = true
	f.stopPollLocked()
}

func (f *Flow) post(route string, body interface{}, out interface{}) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	resp, err := f.client.Post(ctx, route, body)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode >= 400 {
		return i18n.Errorf("le service d'identité a répondu %d sur %s", resp.StatusCode, route)
	}
	return json.Unmarshal(raw, out)
}

func (f *Flow) advance(action, mechanismID, answer string) (*advanceResponse, error) {
	var resp advanceResponse
	err := f.post("Security/AdvanceAuthentication", map[string]interface{}{
		"SessionId":   f.sessionID,
		"MechanismId": mechanismID,
		"Action":      action,
		"Answer":      answer,
	}, &resp)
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
		return Step{}, i18n.Error("authentification incomplète : plus aucun challenge disponible")
	}
	mechs := usableMechanisms(f.challenges[f.idx])
	if len(mechs) == 0 {
		return Step{}, i18n.Error("aucune méthode MFA compatible (FIDO/U2F ne sont pas supportés)")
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
	step := Step{Kind: StepMechanisms, Prompt: i18n.T("Choisissez une méthode d'authentification")}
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
			return Step{Kind: StepPassword, Prompt: i18n.T("Mot de passe"), Mechanism: &ui}, nil
		}
		resp, err := f.advance("Answer", m.MechanismID, f.password)
		if err != nil {
			return Step{}, err
		}
		return f.handleAdvanceLocked(resp)
	}

	if strings.EqualFold(m.AnswerType, "Text") {
		return Step{Kind: StepAnswer, Prompt: m.PromptMechChosen, Mechanism: &ui}, nil
	}

	resp, err := f.advance("StartOOB", m.MechanismID, "")
	if err != nil {
		return Step{}, err
	}
	if !resp.Success {
		return Step{}, i18n.Errorf("impossible de démarrer la méthode %s : %s", ui.Label, resp.Message)
	}
	f.startPollLocked()
	return Step{
		Kind:           StepWaiting,
		Prompt:         m.PromptMechChosen,
		Mechanism:      &ui,
		GeneratedValue: resp.Result.GeneratedAuthValue,
		CanAnswer:      strings.EqualFold(m.AnswerType, "StartTextOob") || name == "otp" || name == "sms" || name == "email",
	}, nil
}

func (f *Flow) handleAdvanceLocked(resp *advanceResponse) (Step, error) {
	if !resp.Success {
		f.stopPollLocked()
		msg := resp.Message
		if msg == "" {
			msg = i18n.T("réponse refusée")
		}
		return Step{}, i18n.Errorf("authentification refusée : %s", msg)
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
			return Step{}, i18n.Error("la politique d'authentification a changé, veuillez recommencer")
		}
		f.challenges = resp.Result.Challenges
		f.idx = 0
		return f.nextChallengeLocked()
	case "OobPending":
		ui := toUIMechanism(f.mech)
		return Step{Kind: StepWaiting, Prompt: f.mech.PromptMechChosen, Mechanism: &ui, CanAnswer: true}, nil
	default:
		return Step{}, i18n.Errorf("réponse inattendue du service d'identité : %s", resp.Result.Summary)
	}
}

func (f *Flow) finishLocked(token, refresh string, lifetime int) (Step, error) {
	f.stopPollLocked()
	if token == "" {
		return Step{}, i18n.Error("authentification réussie mais aucun jeton reçu")
	}
	cookies, err := common.MarshalCookies(f.client.GetCookieJar())
	if err != nil {
		return Step{}, err
	}
	f.finished = true
	err = f.onSuccess(&Result{
		Username:      f.username,
		IdentityURL:   f.identityURL,
		Token:         token,
		RefreshToken:  refresh,
		TokenLifetime: lifetime,
		Cookies:       cookies,
	})
	if err != nil {
		return Step{}, err
	}
	return Step{Kind: StepDone}, nil
}

func (f *Flow) stopPollLocked() {
	if f.cancelPoll != nil {
		f.cancelPoll()
		f.cancelPoll = nil
	}
}

// startPollLocked polls AdvanceAuthentication while an out-of-band challenge
// (push, e-mail link...) is pending, and pushes transitions to the UI.
func (f *Flow) startPollLocked() {
	f.stopPollLocked()
	ctx, cancel := context.WithTimeout(context.Background(), pollTimeout)
	f.cancelPoll = cancel
	mech := f.mech
	go func() {
		ticker := time.NewTicker(pollInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				if errors.Is(ctx.Err(), context.DeadlineExceeded) {
					f.emit(Step{Kind: StepError, Message: i18n.T("délai dépassé en attente de la validation MFA")})
				}
				return
			case <-ticker.C:
			}
			f.mu.Lock()
			if ctx.Err() != nil || f.finished || f.mech != mech {
				f.mu.Unlock()
				return
			}
			resp, err := f.advance("Poll", mech.MechanismID, "")
			if err == nil && resp.Success && resp.Result.Summary == "OobPending" {
				f.mu.Unlock()
				continue
			}
			var step Step
			if err == nil {
				step, err = f.handleAdvanceLocked(resp)
			}
			f.mu.Unlock()
			if err != nil {
				f.emit(Step{Kind: StepError, Message: err.Error()})
				return
			}
			f.emit(step)
			return
		}
	}()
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
		return Step{Kind: StepAnswer, URL: url, Prompt: i18n.T("Saisissez le code PIN affiché après la connexion à votre fournisseur d'identité")}, nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), pollTimeout)
	f.cancelPoll = cancel
	go func() {
		ticker := time.NewTicker(pollInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				if errors.Is(ctx.Err(), context.DeadlineExceeded) {
					f.emit(Step{Kind: StepError, Message: i18n.T("délai dépassé en attente de l'authentification auprès du fournisseur d'identité")})
				}
				return
			case <-ticker.C:
			}
			f.mu.Lock()
			if ctx.Err() != nil || f.finished {
				f.mu.Unlock()
				return
			}
			var status identitymodels.IdpAuthStatusResponse
			err := f.post("Security/OobAuthStatus", map[string]interface{}{"SessionId": f.idpSessionID}, &status)
			if err == nil && !status.Success {
				err = i18n.Errorf("échec de l'authentification IdP : %s", status.Message)
			}
			if err == nil && status.Result.State == "NotFound" {
				err = i18n.Error("la session IdP a expiré ou n'a pas été trouvée")
			}
			if err != nil {
				f.mu.Unlock()
				f.emit(Step{Kind: StepError, Message: err.Error()})
				return
			}
			token := status.Result.Token
			if token == "" {
				token = status.Result.Auth
			}
			if (status.Result.State == "Success" || status.Result.State == "LoginSuccess") && token != "" {
				step, err := f.finishLocked(token, status.Result.RefreshToken, status.Result.TokenLifetime)
				f.mu.Unlock()
				if err != nil {
					f.emit(Step{Kind: StepError, Message: err.Error()})
				} else {
					f.emit(step)
				}
				return
			}
			f.mu.Unlock()
		}
	}()
	return Step{Kind: StepIdp, URL: url, Prompt: i18n.T("Terminez l'authentification dans votre navigateur")}, nil
}

func (f *Flow) answerIdpPinLocked(pin string) (Step, error) {
	var status identitymodels.IdpAuthStatusResponse
	if err := f.post("Security/AdvanceAuthentication", map[string]interface{}{
		"SessionId":   f.idpSessionID,
		"MechanismId": "OOBAUTHPIN",
		"Action":      "Answer",
		"Answer":      pin,
	}, &status); err != nil {
		return Step{}, err
	}
	if !status.Success || status.Result.Summary != "LoginSuccess" || status.Result.Token == "" {
		return Step{}, i18n.Errorf("code PIN refusé : %s", status.Message)
	}
	return f.finishLocked(status.Result.Token, status.Result.RefreshToken, status.Result.TokenLifetime)
}
