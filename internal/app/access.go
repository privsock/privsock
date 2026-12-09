package app

import (
	"sort"
	"strings"
	"sync"
	"time"

	"privsock/internal/i18n"
	"privsock/internal/pam"
)

// Access requests (dual control): the user asks for access to a target that
// requires an approval, follows the requests and cancels them. Vaulted
// accounts go through the vault ("My requests"), zero standing privileges
// targets through the access requests service (see internal/pam/access.go).

// AccessRequest is an access request of the user, from one tenant.
type AccessRequest struct {
	ID           string            `json:"id"`
	Source       string            `json:"source"` // "vault" or "zsp"
	Tenant       string            `json:"tenant"`
	ConnectionID string            `json:"connectionId"` // the matching connection, "" when unknown
	Target       string            `json:"target"`       // address of the target (or the connection's name)
	Account      string            `json:"account"`
	Status       string            `json:"status"` // pending, approved, rejected, expired, canceled, failed, unknown
	State        string            `json:"state"`  // status as sent by the platform
	Result       string            `json:"result"`
	From         string            `json:"from"` // RFC 3339, "" when unknown
	To           string            `json:"to"`
	Reason       string            `json:"reason"`
	Created      string            `json:"created"`
	Approvers    []string          `json:"approvers"`
	Details      map[string]string `json:"details"` // other values sent by the platform
}

// AccessRequestList is the user's requests of every signed-in tenant, and
// the sources that could not be read (one message each).
type AccessRequestList struct {
	Requests []AccessRequest `json:"requests"`
	Errors   []string        `json:"errors"`
}

// AccessRequestInput is a new access request.
type AccessRequestInput struct {
	Reason          string            `json:"reason"`
	From            string            `json:"from"` // RFC 3339
	To              string            `json:"to"`
	Multiple        bool              `json:"multiple"` // vaulted accounts: several connections during the period
	TicketingSystem string            `json:"ticketingSystem"`
	TicketID        string            `json:"ticketId"`
	Fields          map[string]string `json:"fields"` // answers to the other questions of the form
}

// AccessForm describes the request dialog of a connection.
type AccessForm struct {
	Kind             string          `json:"kind"` // "vault" or "zsp"
	RequireReason    bool            `json:"requireReason"`
	TicketingSystems []string        `json:"ticketingSystems"`
	Multiple         bool            `json:"multiple"` // the "multiple access" option applies
	Fields           []pam.FormField `json:"fields"`   // other questions (ZSP request form)
}

// accessAPI is the access requests API of a tenant (pam.Access; faked in tests).
type accessAPI interface {
	ListVault() ([]pam.AccessRequest, error)
	CreateVault(pam.VaultAccessInput) (pam.AccessRequest, error)
	CancelVault(id string) error
	ListZSP() ([]pam.AccessRequest, error)
	CreateZSP(pam.ZSPAccessInput) (pam.AccessRequest, error)
	CancelZSP(id, reason string) error
	ZSPForm() ([]pam.FormField, error)
}

var accessOf = func(c *pam.Client) accessAPI { return c.Access() }

// accessKind is the access request service of a connection: "vault",
// "zsp", or "" when none applies.
func accessKind(c Connection) string {
	switch {
	case c.Source != "pam":
		return ""
	case vaultedAccountID(c) != "":
		return pam.SourceVault
	case c.AccessMethod == "zsp" && zspTargetType(c) != "":
		return pam.SourceZSP
	}
	return ""
}

// zspTargetType is the target type of a ZSP machine in an access request.
func zspTargetType(c Connection) string {
	switch c.Protocol {
	case protoRDP:
		return "Windows"
	case protoSSH:
		return "Linux"
	}
	return ""
}

// ListAccessRequests returns the user's access requests of every signed-in
// tenant (vault and zero standing privileges), matched to the known
// connections; pending ones first, then the most recent.
func (a *App) ListAccessRequests() AccessRequestList {
	type tenantSnap struct {
		key    string
		client *pam.Client
		conns  []Connection
		known  bool // the portal was fetched
	}
	a.mu.Lock()
	snaps := make([]tenantSnap, 0, len(a.tenants))
	for _, t := range a.tenants {
		s := tenantSnap{key: t.key, client: t.client, known: t.assets != nil}
		for _, as := range t.assets {
			s.conns = append(s.conns, assetConnection(t.key, as))
		}
		snaps = append(snaps, s)
	}
	several := len(a.tenants) > 1
	a.mu.Unlock()

	var (
		mu   sync.Mutex
		wg   sync.WaitGroup
		out  = AccessRequestList{Requests: []AccessRequest{}, Errors: []string{}}
		fail = func(tenant string, err error) {
			msg := err.Error()
			if several {
				msg = tenant + " — " + msg
			}
			mu.Lock()
			out.Errors = append(out.Errors, msg)
			mu.Unlock()
		}
	)
	for _, s := range snaps {
		api := accessOf(s.client)
		// Each service only for tenants with machines of its kind (it may
		// not be provisioned otherwise), both while the portal is unknown.
		hasVault, hasZSP := !s.known, !s.known
		for _, c := range s.conns {
			switch c.AccessMethod {
			case "vaulted":
				hasVault = true
			case "zsp":
				hasZSP = true
			}
		}
		var sources []func() ([]pam.AccessRequest, error)
		if hasVault {
			sources = append(sources, api.ListVault)
		}
		if hasZSP {
			sources = append(sources, api.ListZSP)
		}
		for _, list := range sources {
			wg.Add(1)
			go func() {
				defer wg.Done()
				reqs, err := list()
				if err != nil {
					fail(s.key, err)
					return
				}
				conv := make([]AccessRequest, 0, len(reqs))
				for _, r := range reqs {
					conv = append(conv, toAccessRequest(s.key, r, s.conns))
				}
				mu.Lock()
				out.Requests = append(out.Requests, conv...)
				mu.Unlock()
			}()
		}
	}
	wg.Wait()
	sortAccessRequests(out.Requests)
	sort.Strings(out.Errors)
	return out
}

func sortAccessRequests(list []AccessRequest) {
	sort.SliceStable(list, func(i, j int) bool {
		pi, pj := list[i].Status == pam.StatusPending, list[j].Status == pam.StatusPending
		if pi != pj {
			return pi
		}
		if list[i].Created != list[j].Created {
			return list[i].Created > list[j].Created // RFC 3339 UTC: text order = time order
		}
		return list[i].ID > list[j].ID
	})
}

// toAccessRequest converts a request of a tenant and matches it to one of
// its connections: the vaulted account ID, or the address of a ZSP machine
// (the one of the requested target type when several protocols exist).
func toAccessRequest(tenant string, r pam.AccessRequest, conns []Connection) AccessRequest {
	out := AccessRequest{
		ID: r.ID, Source: r.Source, Tenant: tenant, Target: r.Target, Account: r.Account,
		Status: r.Status, State: r.State, Result: r.Result, Reason: r.Reason,
		From: rfc3339(r.From), To: rfc3339(r.To), Created: rfc3339(r.Created),
		Approvers: r.Approvers, Details: r.Details,
	}
	if out.Approvers == nil {
		out.Approvers = []string{}
	}
	if out.Details == nil {
		out.Details = map[string]string{}
	}
	var match *Connection
	for i := range conns {
		c := &conns[i]
		switch r.Source {
		case pam.SourceVault:
			if r.AccountID != "" && vaultedAccountID(*c) == r.AccountID {
				match = c
			}
		case pam.SourceZSP:
			if c.AccessMethod == "zsp" && r.Target != "" && strings.EqualFold(c.Address, r.Target) &&
				(match == nil || strings.EqualFold(zspTargetType(*c), r.TargetType)) {
				match = c
			}
		}
		if match != nil && r.Source == pam.SourceVault {
			break
		}
	}
	if match != nil {
		out.ConnectionID = match.ID
		if out.Target == "" {
			out.Target = match.Address
		}
		if out.Account == "" {
			out.Account = match.TargetUser
		}
	}
	if out.Target == "" && r.AccountID != "" {
		out.Target = r.AccountID
	}
	return out
}

func rfc3339(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

// accessTarget finds a connection that access can be requested for, and the
// access requests API of its tenant.
func (a *App) accessTarget(connectionID string) (Connection, accessAPI, string, error) {
	c, err := a.findConnection(connectionID)
	if err != nil {
		return Connection{}, nil, "", err
	}
	kind := accessKind(c)
	if kind == "" {
		return Connection{}, nil, "", i18n.Error("pam.access_unsupported_target")
	}
	client, err := a.clientFor(c)
	if err != nil {
		return Connection{}, nil, "", err
	}
	return c, accessOf(client), kind, nil
}

// AccessRequestForm describes the request dialog of a connection: the fixed
// fields for a vaulted account, plus the questions of the platform's form
// for a zero standing privileges machine.
func (a *App) AccessRequestForm(connectionID string) (AccessForm, error) {
	c, api, kind, err := a.accessTarget(connectionID)
	if err != nil {
		return AccessForm{}, err
	}
	form := AccessForm{Kind: kind, RequireReason: c.RequireReason, TicketingSystems: c.TicketingSystems, Fields: []pam.FormField{}}
	if form.TicketingSystems == nil {
		form.TicketingSystems = []string{}
	}
	if kind == pam.SourceVault {
		form.Multiple = true
		return form, nil
	}
	// ZSP: no known field for a ticket outside the platform's form.
	form.TicketingSystems = []string{}
	fields, err := api.ZSPForm()
	if err != nil {
		return AccessForm{}, err
	}
	for _, f := range fields {
		if f.Managed && strings.EqualFold(f.Key, "reason") && f.Required {
			form.RequireReason = true
		}
	}
	form.Fields = fields
	return form, nil
}

// RequestAccess asks for access to a connection over a period.
func (a *App) RequestAccess(connectionID string, in AccessRequestInput) (AccessRequest, error) {
	c, api, kind, err := a.accessTarget(connectionID)
	if err != nil {
		return AccessRequest{}, err
	}
	reason := strings.TrimSpace(in.Reason)
	if c.RequireReason && reason == "" {
		return AccessRequest{}, i18n.Error("app.access_reason_required")
	}
	from, err1 := time.Parse(time.RFC3339, in.From)
	to, err2 := time.Parse(time.RFC3339, in.To)
	if err1 != nil || err2 != nil || !to.After(from) {
		return AccessRequest{}, i18n.Error("pam.access_invalid_period")
	}
	ticketID := strings.TrimSpace(in.TicketID)
	system := strings.TrimSpace(in.TicketingSystem)
	if ticketID != "" && system == "" && len(c.TicketingSystems) > 0 {
		system = c.TicketingSystems[0]
	}

	var r pam.AccessRequest
	if kind == pam.SourceVault {
		r, err = api.CreateVault(pam.VaultAccessInput{
			AccountID: vaultedAccountID(c), Reason: reason, From: from, To: to, Multiple: in.Multiple,
			TicketingSystem: system, TicketID: ticketID, AdditionalInfo: in.Fields,
		})
	} else {
		// The answers in the types of the form (when it can be read).
		form, _ := api.ZSPForm()
		types := map[string]pam.FormField{}
		for _, f := range form {
			types[f.Key] = f
		}
		fields := map[string]any{}
		for k, v := range in.Fields {
			if f, ok := types[k]; ok {
				fields[k] = pam.CoerceFormValue(f, v)
			} else {
				fields[k] = v
			}
		}
		r, err = api.CreateZSP(pam.ZSPAccessInput{
			TargetType: zspTargetType(c), TargetAddress: c.Address, Reason: reason, From: from, To: to, Fields: fields,
		})
	}
	if err != nil {
		return AccessRequest{}, err
	}
	out := toAccessRequest(c.Tenant, r, []Connection{c})
	out.ConnectionID = c.ID
	return out, nil
}

// CancelAccessRequest cancels one of the user's access requests (reason:
// optional, sent to the access requests service).
func (a *App) CancelAccessRequest(tenant, source, id, reason string) error {
	client, err := a.tenantClient(tenant)
	if err != nil {
		return err
	}
	api := accessOf(client)
	switch source {
	case pam.SourceVault:
		return api.CancelVault(id)
	case pam.SourceZSP:
		return api.CancelZSP(id, strings.TrimSpace(reason))
	}
	return i18n.Error("pam.access_request_not_found")
}

// approvalWorkers bounds the vault calls of loadApprovals.
const approvalWorkers = 6

// approvalSamples is how many accounts of a platform loadApprovals asks at
// most before giving up on the platform (an account the vault refuses to
// describe).
const approvalSamples = 3

// loadApprovals reads from the vault, in the background after a fetch of the
// portal, what the approval of the vaulted accounts the portal marks as
// requiring one is for (the portal does not say: password only, or
// connecting too), then tells the interface ("connections:updated"). Whether
// PSM connections skip the approval is a setting of the account's platform:
// one account per platform is asked (the next one if the vault refuses), so
// the cost follows the platforms, not the accounts; the account asked also
// gets its own status (no request needed at all). A later fetch (fetch
// number) wins; a platform the vault does not describe keeps the portal's
// status.
func (a *App) loadApprovals(t *tenant, fetch int, assets []pam.Asset) {
	type group struct {
		ids    []string
		scopes map[string]string
		asked  string // the account that answered, and its details
		d      pam.AccountDetails
	}
	groups := map[string]*group{}
	var order []string
	for _, as := range assets {
		if vaultedAccountID(assetConnection(t.key, as)) == "" || !approvalNeeded(as.ApprovalStatus) {
			continue
		}
		key := strings.ToLower(as.PlatformID)
		if key == "" {
			key = "\x00" + as.ID // no platform: on its own
		}
		g := groups[key]
		if g == nil {
			g = &group{}
			groups[key] = g
			order = append(order, key)
		}
		g.ids = append(g.ids, as.ID)
	}
	work := make(chan *group)
	var wg sync.WaitGroup
	for range min(approvalWorkers, len(order)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for g := range work {
				for _, id := range g.ids[:min(approvalSamples, len(g.ids))] {
					w, err := accountDetails(t.client, id)
					if err != nil {
						continue
					}
					g.asked, g.d = id, w
					platform := pam.AccountDetails{RequestNeeded: true, SkipByPSM: w.SkipByPSM}.Scope()
					g.scopes = make(map[string]string, len(g.ids))
					for _, other := range g.ids {
						g.scopes[other] = platform
					}
					g.scopes[id] = w.Scope()
					break
				}
			}
		}()
	}
	for _, key := range order {
		work <- groups[key]
	}
	close(work)
	wg.Wait()
	m := map[string]string{}
	asked := map[string]pam.AccountDetails{}
	for _, g := range groups {
		for id, scope := range g.scopes {
			m[id] = scope
		}
		if g.asked != "" {
			asked[g.asked] = g.d
		}
	}
	a.mu.Lock()
	current := t.fetch == fetch
	if current {
		t.approvals = m
		for id, d := range asked {
			t.setDetail(id, d)
		}
	}
	a.mu.Unlock()
	if current && len(m) > 0 {
		a.emit("connections:updated")
	}
}

// approvalNeeded: the portal's dual control status asks for an approval.
func approvalNeeded(status string) bool {
	s := strings.ToLower(strings.TrimSpace(status))
	return s != "" && s != "not_required" && s != "notrequired"
}
