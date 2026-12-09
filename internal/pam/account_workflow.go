package pam

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"github.com/cyberark/idsec-sdk-golang/pkg/services/pcloud/accounts"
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
	if _, err := c.currentToken(); err != nil {
		return AccountDetails{}, err
	}
	vault, err := accounts.NewIdsecPCloudAccountsService(c.isp)
	if err != nil {
		return AccountDetails{}, err
	}
	cl := vault.ISPClient()
	resp, err := cl.Get(context.Background(), extendedAccountRoute+url.PathEscape(accountID), nil)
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
			DualControlStatus    string `json:"DualControlStatus"`
			SkipDualControlByPSM bool   `json:"SkipDualControlByPSM"`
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
