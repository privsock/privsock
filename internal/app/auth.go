package app

import (
	"privsock/internal/i18n"
	"privsock/internal/pam"
	"privsock/internal/store"
	"slices"
	"strings"
)

// newFlow creates an authentication flow. Its sign-in is recorded only if
// the flow is still the current one (not canceled, no other sign-in
// started), and the flow is then dropped with the password it held.
func (a *App) newFlow() *pam.Flow {
	var flow *pam.Flow
	flow = pam.NewFlow(
		func(step pam.Step) { a.emit("auth:step", step) },
		func(url string) {
			if a.ui != nil {
				a.ui.OpenURL(url)
			}
		},
		func(res *pam.Result) error {
			client, err := pam.NewClient(res)
			if err != nil {
				return err
			}
			t := newTenant(client) // before locking: may use the network
			a.mu.Lock()
			defer a.mu.Unlock()
			if a.flow != flow {
				return i18n.Error("pam.authentication_canceled")
			}
			a.flow = nil
			a.addTenantLocked(t)
			return nil
		},
	)
	return flow
}

func (a *App) addTenantLocked(t *tenant) {
	for i, old := range a.tenants {
		if old.key == t.key {
			a.tenants[i] = t
			return
		}
	}
	a.tenants = append(a.tenants, t)
}

// AuthStart begins the PAM identity authentication (of an additional tenant
// when already signed in).
func (a *App) AuthStart(username, password, tenantSubdomain, identityURL string) (pam.Step, error) {
	username = strings.TrimSpace(username)
	if username == "" {
		return pam.Step{}, i18n.Error("app.username_required")
	}
	_ = a.store.UpdateSettings(func(s *store.Settings) {
		s.LastUsername = username
		s.TenantSubdomain = strings.TrimSpace(tenantSubdomain)
		s.IdentityURL = strings.TrimSpace(identityURL)
	})
	flow := a.newFlow()
	a.mu.Lock()
	old := a.flow
	a.flow = flow
	a.mu.Unlock()
	// Canceled without a.mu: a flow delivering its sign-in needs it.
	if old != nil {
		old.Cancel()
	}
	return flow.Start(username, password, strings.TrimSpace(tenantSubdomain), strings.TrimSpace(identityURL))
}

func (a *App) currentFlow() (*pam.Flow, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.flow == nil {
		return nil, i18n.Error("app.no_authentication_in_progress")
	}
	return a.flow, nil
}

// AuthSelect picks an MFA mechanism.
func (a *App) AuthSelect(mechanismID string) (pam.Step, error) {
	flow, err := a.currentFlow()
	if err != nil {
		return pam.Step{}, err
	}
	return flow.Select(mechanismID)
}

// AuthAnswer answers the current challenge (password, OTP code, PIN).
func (a *App) AuthAnswer(answer string) (pam.Step, error) {
	flow, err := a.currentFlow()
	if err != nil {
		return pam.Step{}, err
	}
	return flow.Answer(answer)
}

// AuthCancel aborts the authentication in progress.
func (a *App) AuthCancel() {
	a.mu.Lock()
	flow := a.flow
	a.flow = nil
	a.mu.Unlock()
	// Canceled without a.mu: a flow delivering its sign-in needs it.
	if flow != nil {
		flow.Cancel()
	}
}

// Logout forgets every PAM session and closes every session.
func (a *App) Logout() {
	a.AuthCancel()
	a.closeAllSessions()
	a.mu.Lock()
	a.tenants = nil
	a.mu.Unlock()
}

// LogoutTenant forgets the session of one tenant (the UI closes its tabs).
// The last one signs out completely.
func (a *App) LogoutTenant(key string) {
	a.mu.Lock()
	rest := slices.DeleteFunc(slices.Clone(a.tenants), func(t *tenant) bool { return t.key == key })
	last := len(rest) == 0
	if !last {
		a.tenants = rest
	}
	a.mu.Unlock()
	if last {
		a.Logout()
	}
}
