package app

import (
	"time"

	"privsock/internal/i18n"
	"privsock/internal/pam"
)

// What the vault says of a vaulted account for the user (pam.AccountDetails:
// the connection components it offers with their names and its default,
// what the approval is for). The portal's list of components may differ
// (components the user cannot use, e.g. PSM-RDP on an account offering only
// PSM-RDP-LA): the vault's wins once read. Read when the interface shows the
// account or opens it through PSM (ConnectionDetails), kept per session.

// accountDetailTTL: how long details read from the vault are reused without
// asking again (an approval granted meanwhile changes them).
const accountDetailTTL = time.Minute

// accountDetail is an account's details and when they were read.
type accountDetail struct {
	at time.Time
	d  pam.AccountDetails
}

// apply puts the details on the account's connection: the vault's
// components (when it gave some) and the approval scope.
func (d accountDetail) apply(c *Connection) {
	if d.d.Components != nil {
		c.PSMComponents = make([]string, len(d.d.Components))
		for i, cc := range d.d.Components {
			c.PSMComponents[i] = cc.ID
		}
		c.psmFromVault = true
	}
	c.ApprovalScope = d.d.Scope()
}

// setDetail records an account's details (a.mu held). The maps are replaced,
// never changed: ListConnections reads them without the lock.
func (t *tenant) setDetail(id string, d pam.AccountDetails) {
	details := make(map[string]accountDetail, len(t.details)+1)
	for k, v := range t.details {
		details[k] = v
	}
	details[id] = accountDetail{at: time.Now(), d: d}
	t.details = details
	approvals := make(map[string]string, len(t.approvals)+1)
	for k, v := range t.approvals {
		approvals[k] = v
	}
	approvals[id] = d.Scope()
	t.approvals = approvals
}

// tenantOf is the tenant of a portal connection (nil: signed out).
func (a *App) tenantOf(c Connection) *tenant {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, t := range a.tenants {
		if t.key == c.Tenant {
			return t
		}
	}
	return nil
}

// accountDetails reads a vaulted account's details from the vault (replaced
// in the tests).
var accountDetails = func(c *pam.Client, accountID string) (pam.AccountDetails, error) { return c.AccountDetails(accountID) }

// ConnectionDetails is what the vault says of a vaulted account.
type ConnectionDetails struct {
	// PSMComponents the user can open the account with, the default first
	// (empty: the vault gives none, the portal's list applies).
	PSMComponents []pam.PSMComponent `json:"psmComponents"`
	// ApprovalScope: what the approval is for ("none", "password", "connect").
	ApprovalScope string `json:"approvalScope"`
}

// ConnectionDetails reads from the vault (or the last minute's answer) the
// connection components a vaulted account offers the user and what its
// approval is for. The interface asks when it shows the account and before
// a PSM connection; ListConnections then reflects them.
func (a *App) ConnectionDetails(id string) (ConnectionDetails, error) {
	c, err := a.findTarget(id)
	if err != nil {
		return ConnectionDetails{}, err
	}
	accountID := vaultedAccountID(c)
	if accountID == "" {
		return ConnectionDetails{}, i18n.Error("pam.psm_vaulted_only")
	}
	t := a.tenantOf(c)
	if t == nil {
		return ConnectionDetails{}, i18n.Error("app.connection_not_found")
	}
	a.mu.Lock()
	d, ok := t.details[c.AssetID]
	a.mu.Unlock()
	if !ok || time.Since(d.at) > accountDetailTTL {
		fresh, err := accountDetails(t.client, accountID)
		if err != nil {
			return ConnectionDetails{}, err
		}
		a.mu.Lock()
		t.setDetail(c.AssetID, fresh)
		a.mu.Unlock()
		d = accountDetail{d: fresh}
	}
	out := ConnectionDetails{PSMComponents: d.d.Components, ApprovalScope: d.d.Scope()}
	if out.PSMComponents == nil {
		out.PSMComponents = []pam.PSMComponent{}
	}
	return out, nil
}
