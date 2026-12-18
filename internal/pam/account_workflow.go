package pam

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"regexp"
	"sort"
	"strings"

	"github.com/cyberark/idsec-sdk-golang/pkg/services/pcloud/accounts"

	"privsock/internal/i18n"
)

// The portal says only whether an approval (dual control) is required for a
// vaulted account (workflowStatus.dual_control.status, access_type always 0),
// not what for. The vault's account details tell it (checked on the demo
// tenant with an end-user token):
//
//	GET /PasswordVault/API/ExtendedAccounts/{id}
//	→ {"Details":{"DualControlStatus":"RequestNeeded","SkipDualControlByPSM":true,…},…}
//
// DualControlStatus is the user's (RequestNeeded / RequestNotNeeded, the
// latter also where the portal says Required: access without confirmation);
// SkipDualControlByPSM, set by the account's platform, means that PSM
// connections need no approval: it is then for showing the password only.
const extendedAccountRoute = "/PasswordVault/API/ExtendedAccounts/"

// Approval scopes of a vaulted account.
const (
	ApprovalScopeNone     = "none"     // no request needed
	ApprovalScopePassword = "password" // only for showing / copying the password
	ApprovalScopeConnect  = "connect"  // for connecting too
)

// PSMComponent is a connection component a user can open an account with.
type PSMComponent struct {
	ID   string `json:"id"`
	Name string `json:"name"` // display name (the ID when the vault gives none)
}

// AccountDetails is what the vault says of a vaulted account for the user.
type AccountDetails struct {
	// RequestNeeded: the user needs an approved request (DualControlStatus).
	RequestNeeded bool
	// SkipByPSM: PSM connections need none (a setting of the account's
	// platform: the same for all its accounts).
	SkipByPSM bool
	// Components the user can connect with (ActionsToDisplay.ConnectionDisplay:
	// what the vault offers, which may differ from the portal's list), the
	// default first, the others by name; PSMP-* left out. Nil: none given.
	Components []PSMComponent
	// LogonDomain of a domain account (Details.OptionalProperties.LogonDomain).
	LogonDomain string
	// RemoteMachines the account is meant to log on to (Details.AccessDomainList,
	// ";"-separated in the vault), in the vault's order.
	RemoteMachines []string
	// RemoteMachinesOnly: logging on is restricted to RemoteMachines
	// (Details.LimitDomainAccess other than "DoNotRestrictToList").
	RemoteMachinesOnly bool
}

// ChoosesMachine tells whether the user picks the machine to log on to: a
// domain account (its address is the domain), or one with remote machines.
func (w AccountDetails) ChoosesMachine() bool {
	return w.LogonDomain != "" || len(w.RemoteMachines) > 0
}

// AllowsMachine tells whether the account may log on to host: any host,
// unless restricted to its remote machines.
func (w AccountDetails) AllowsMachine(host string) bool {
	if !w.RemoteMachinesOnly || len(w.RemoteMachines) == 0 {
		return true
	}
	for _, m := range w.RemoteMachines {
		if strings.EqualFold(m, host) {
			return true
		}
	}
	return false
}

// ValidMachine tells whether s can be the machine of a connection: a host
// name or an IP address. It goes into connection strings split on spaces
// (SIA): no spaces, slashes nor other separators.
func ValidMachine(s string) bool {
	if s == "" || len(s) > 253 {
		return false
	}
	if net.ParseIP(strings.Trim(s, "[]")) != nil {
		return !strings.ContainsAny(s, " \t/%")
	}
	return machinePattern.MatchString(s)
}

var machinePattern = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9_-]*[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9_-]*[A-Za-z0-9])?)*\.?$`)

// remoteMachines splits the vault's list ("a;b", also "," or spaces), without
// empty values nor duplicates.
func remoteMachines(list string) []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range strings.FieldsFunc(list, func(r rune) bool { return r == ';' || r == ',' || r == ' ' || r == '\t' || r == '\n' || r == '\r' }) {
		if k := strings.ToLower(m); !seen[k] {
			seen[k] = true
			out = append(out, m)
		}
	}
	return out
}

// restrictedToList reads LimitDomainAccess: "DoNotRestrictToList" (seen), "No",
// "false" or nothing say no restriction.
func restrictedToList(v string) bool {
	n := strings.ToLower(strings.NewReplacer("_", "", "-", "", " ", "").Replace(v))
	return n != "" && !strings.HasPrefix(n, "donot") && !strings.HasPrefix(n, "no") && n != "false" && n != "0"
}

// Scope is what the approval is for: one of the ApprovalScope* values.
func (w AccountDetails) Scope() string {
	switch {
	case !w.RequestNeeded:
		return ApprovalScopeNone
	case w.SkipByPSM:
		return ApprovalScopePassword
	}
	return ApprovalScopeConnect
}

// AccountDetails reads a vaulted account's details from the vault.
func (c *Client) AccountDetails(accountID string) (AccountDetails, error) {
	// The ID goes into the route as one segment.
	if accountID == "" || accountID == "." || accountID == ".." || strings.ContainsAny(accountID, "/\\?#%") {
		return AccountDetails{}, i18n.Errorf("pam.invalid_account_id", accountID)
	}
	if _, err := c.currentToken(); err != nil {
		return AccountDetails{}, err
	}
	vault, err := accounts.NewIdsecPCloudAccountsService(c.isp)
	if err != nil {
		return AccountDetails{}, err
	}
	cl := vault.ISPClient()
	resp, err := cl.Get(context.Background(), extendedAccountRoute+accountID, nil)
	if err != nil {
		return AccountDetails{}, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return AccountDetails{}, err
	}
	if resp.StatusCode != http.StatusOK {
		return AccountDetails{}, fmt.Errorf("%s", vaultError(resp.StatusCode, data))
	}
	return parseAccountDetails(data)
}

// parseAccountDetails reads the account details.
func parseAccountDetails(data []byte) (AccountDetails, error) {
	var v struct {
		Actions *struct {
			Connection *struct {
				Components map[string]string `json:"ConnectionComponents"`
				Default    string            `json:"DefaultConnectionComponent"`
			} `json:"ConnectionDisplay"`
		} `json:"ActionsToDisplay"`
		Details struct {
			DualControlStatus    string         `json:"DualControlStatus"`
			SkipDualControlByPSM bool           `json:"SkipDualControlByPSM"`
			AccessDomainList     string         `json:"AccessDomainList"`
			LimitDomainAccess    string         `json:"LimitDomainAccess"`
			OptionalProperties   map[string]any `json:"OptionalProperties"`
		} `json:"Details"`
	}
	if err := json.Unmarshal(data, &v); err != nil {
		return AccountDetails{}, err
	}
	status := strings.ToLower(strings.NewReplacer("_", "", "-", "", " ", "").Replace(v.Details.DualControlStatus))
	if status == "" {
		return AccountDetails{}, fmt.Errorf("no dual control status")
	}
	d := AccountDetails{
		RequestNeeded: !strings.Contains(status, "notneeded") && !strings.Contains(status, "notrequired"),
		SkipByPSM:     v.Details.SkipDualControlByPSM,
	}
	for k, val := range v.Details.OptionalProperties {
		if strings.EqualFold(k, "LogonDomain") {
			d.LogonDomain, _ = val.(string)
			d.LogonDomain = strings.TrimSpace(d.LogonDomain)
		}
	}
	d.RemoteMachines = remoteMachines(v.Details.AccessDomainList)
	d.RemoteMachinesOnly = len(d.RemoteMachines) > 0 && restrictedToList(v.Details.LimitDomainAccess)
	if v.Actions != nil && v.Actions.Connection != nil {
		cd := v.Actions.Connection
		ids := make([]string, 0, len(cd.Components))
		for id := range cd.Components {
			ids = append(ids, id)
		}
		ids = SessionComponents(ids)
		name := func(id string) string {
			if n := strings.TrimSpace(cd.Components[id]); n != "" {
				return n
			}
			return id
		}
		sort.Slice(ids, func(i, j int) bool {
			a, b := ids[i], ids[j]
			if da, db := strings.EqualFold(a, cd.Default), strings.EqualFold(b, cd.Default); da != db {
				return da
			}
			if na, nb := strings.ToLower(name(a)), strings.ToLower(name(b)); na != nb {
				return na < nb
			}
			return a < b
		})
		d.Components = make([]PSMComponent, len(ids))
		for i, id := range ids {
			d.Components[i] = PSMComponent{ID: id, Name: name(id)}
		}
	}
	return d, nil
}
