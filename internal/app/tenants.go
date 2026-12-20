package app

import (
	"context"
	"fmt"
	"privsock/internal/i18n"
	"privsock/internal/pam"
	"strings"
	"time"
)

// tokenWatchInterval is how often the platform token's expiry is checked
// (a variable for the tests).
var tokenWatchInterval = 15 * time.Second

// watchToken tells the UI when the platform token's expiry changes: the SDK
// refreshes the token by itself (refresh token) during calls, without the UI
// knowing it.
func (a *App) watchToken(ctx context.Context) {
	tick := time.NewTicker(tokenWatchInterval)
	defer tick.Stop()
	var last string
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			last = a.checkToken(last)
		}
	}
}

// tokenRenewAhead: the platform token (about 15 minutes) is renewed when it
// expires within this delay, longer than the watch interval so that a tick
// always falls inside the SDK's refresh window (its last minute). A
// variable for the tests.
var tokenRenewAhead = tokenWatchInterval + time.Minute

// checkToken renews the tokens about to expire, then emits "auth:tenants"
// (the signed-in tenants with their token state) if it changed since last,
// and returns the current signature.
func (a *App) checkToken(last string) string {
	a.renewTokens(time.Now())
	infos := a.tenantInfos()
	var sig strings.Builder
	for _, t := range infos {
		fmt.Fprintf(&sig, "%s=%s,%s,%t;", t.Key, t.ExpiresAt, t.RenewedAt, t.SessionExpired)
	}
	if cur := sig.String(); cur != last {
		a.emit("auth:tenants", infos)
		return cur
	}
	return last
}

// renewTokens renews the platform token of each tenant that expires before
// now+tokenRenewAhead (or has already expired, e.g. after sleep), so that it
// never runs out while the PAM session lasts; a failed renewal marks the
// session expired. The network calls run without a.mu held.
func (a *App) renewTokens(now time.Time) {
	a.mu.Lock()
	list := append([]*tenant(nil), a.tenants...)
	a.mu.Unlock()
	for _, t := range list {
		before := t.client.ExpiresAt()
		if !before.IsZero() && before.After(now.Add(tokenRenewAhead)) {
			continue
		}
		err := t.client.Renew()
		after := t.client.ExpiresAt()
		a.mu.Lock()
		switch {
		case err != nil:
			t.expired = true
		case after.After(before):
			t.expired, t.renewedAt = false, now
		case !after.IsZero() && after.After(now):
			t.expired = false // still valid: the SDK refreshes only in its last minute
		}
		a.mu.Unlock()
	}
}

// tenantInfos describes the signed-in tenants. It makes no network call
// (the claims are those read at sign-in; the expiry is the current token's):
// it runs every tokenWatchInterval and on each GetState.
func (a *App) tenantInfos() []TenantInfo {
	a.mu.Lock()
	list := append([]*tenant(nil), a.tenants...)
	a.mu.Unlock()
	infos := []TenantInfo{}
	for _, t := range list {
		info := TenantInfo{Key: t.key, Username: t.client.Username()}
		if t.claims != nil {
			info.Subdomain, info.PlatformDomain = t.claims.Subdomain, t.claims.PlatformDomain
		}
		if exp := t.client.ExpiresAt(); !exp.IsZero() {
			info.ExpiresAt = exp.Format(time.RFC3339)
		}
		a.mu.Lock()
		if !t.renewedAt.IsZero() {
			info.RenewedAt = t.renewedAt.Format(time.RFC3339)
		}
		info.SessionExpired = t.expired
		a.mu.Unlock()
		infos = append(infos, info)
	}
	return infos
}

// tenantClient returns the client of a signed-in tenant; with key "", the
// only tenant signed in (an error if there are several).
func (a *App) tenantClient(key string) (*pam.Client, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.tenants) == 0 {
		return nil, i18n.Error("app.you_not_signed_in")
	}
	if key == "" {
		if len(a.tenants) > 1 {
			return nil, i18n.Error("app.choose_tenant")
		}
		return a.tenants[0].client, nil
	}
	if t := a.tenantLocked(key); t != nil {
		return t.client, nil
	}
	return nil, i18n.Errorf("app.tenant_not_signed_in", key)
}

// tenantLocked is the signed-in tenant key (nil: none); a.mu held.
func (a *App) tenantLocked(key string) *tenant {
	for _, t := range a.tenants {
		if t.key == key {
			return t
		}
	}
	return nil
}

// clientFor returns the client to open a connection with: its tenant's.
func (a *App) clientFor(c Connection) (*pam.Client, error) { return a.tenantClient(c.Tenant) }

// session returns what opening a connection needs: its tenant's client and
// the claims of the session (a fresh token: an expired session is reported
// here).
func (a *App) session(c Connection) (*pam.Client, *pam.Claims, error) {
	client, err := a.clientFor(c)
	if err != nil {
		return nil, nil, err
	}
	claims, err := client.Claims()
	if err != nil {
		return nil, nil, err
	}
	return client, claims, nil
}

// resolveTarget finds a connection and its session (see session).
func (a *App) resolveTarget(id string) (Connection, *pam.Client, *pam.Claims, error) {
	c, err := a.findConnection(id)
	if err != nil {
		return Connection{}, nil, nil, err
	}
	client, claims, err := a.session(c)
	if err != nil {
		return Connection{}, nil, nil, err
	}
	return c, client, claims, nil
}
