package app

import (
	"strings"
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
	// ChooseMachine: the user picks the machine to log on to (a domain
	// account: its address is the domain), among RemoteMachines when
	// RemoteMachinesOnly, else any (RemoteMachines then only suggested).
	ChooseMachine      bool     `json:"chooseMachine"`
	RemoteMachines     []string `json:"remoteMachines"`
	RemoteMachinesOnly bool     `json:"remoteMachinesOnly"`
}

// ConnectionDetails reads from the vault (or the last minute's answer) the
// connection components a vaulted account offers the user, what its
// approval is for and the machines it logs on to. The interface asks when it
// shows the account and before connecting; ListConnections then reflects them.
func (a *App) ConnectionDetails(id string) (ConnectionDetails, error) {
	c, err := a.findTarget(id)
	if err != nil {
		return ConnectionDetails{}, err
	}
	d, err := a.vaultDetails(c)
	if err != nil {
		return ConnectionDetails{}, err
	}
	out := ConnectionDetails{PSMComponents: d.Components, ApprovalScope: d.Scope(),
		ChooseMachine: d.ChoosesMachine(), RemoteMachines: d.RemoteMachines, RemoteMachinesOnly: d.RemoteMachinesOnly}
	if out.PSMComponents == nil {
		out.PSMComponents = []pam.PSMComponent{}
	}
	if out.RemoteMachines == nil {
		out.RemoteMachines = []string{}
	}
	return out, nil
}

// vaultDetails is what the vault says of a connection's vaulted account: the
// last minute's answer, or a new one.
func (a *App) vaultDetails(c Connection) (pam.AccountDetails, error) {
	accountID := vaultedAccountID(c)
	if accountID == "" {
		return pam.AccountDetails{}, i18n.Error("pam.psm_vaulted_only")
	}
	t := a.tenantOf(c)
	if t == nil {
		return pam.AccountDetails{}, i18n.Error("app.connection_not_found")
	}
	a.mu.Lock()
	d, ok := t.details[c.AssetID]
	a.mu.Unlock()
	if ok && time.Since(d.at) <= accountDetailTTL {
		return d.d, nil
	}
	fresh, err := accountDetails(t.client, accountID)
	if err != nil {
		return pam.AccountDetails{}, err
	}
	a.mu.Lock()
	t.setDetail(c.AssetID, fresh)
	a.mu.Unlock()
	return fresh, nil
}

// checkMachine checks the machine a vaulted account is to log on to
// (ConnectTo, ConnectPSMTicket): a host name or address, one of the
// account's remote machines when it is restricted to them. "" = the
// account's own address. When the vault does not answer, the gateway and the
// vault still enforce the restriction.
func (a *App) checkMachine(c Connection, machine string) (string, error) {
	machine = strings.TrimSpace(machine)
	if machine == "" {
		return "", nil
	}
	if vaultedAccountID(c) == "" {
		return "", i18n.Error("app.machine_vaulted_only")
	}
	if !pam.ValidMachine(machine) {
		return "", i18n.Error("pam.invalid_machine")
	}
	if d, err := a.vaultDetails(c); err == nil && !d.AllowsMachine(machine) {
		return "", i18n.Errorf("app.machine_not_allowed", machine, strings.Join(d.RemoteMachines, ", "))
	}
	return machine, nil
}
