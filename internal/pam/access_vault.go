package pam

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"time"

	"privsock/internal/i18n"
)

const vaultMyRequestsRoute = "/PasswordVault/API/MyRequests"

// VaultAccessInput is a new access request for a vaulted account.
type VaultAccessInput struct {
	AccountID       string
	Reason          string
	From, To        time.Time
	Multiple        bool // several connections during the period
	TicketingSystem string
	TicketID        string
	AdditionalInfo  map[string]string
}

// ListVault returns the user's access requests to vaulted accounts.
func (x *Access) ListVault() ([]AccessRequest, error) {
	cl, err := x.vault()
	if err != nil {
		return nil, i18n.Errorf("pam.access_list_failed", err)
	}
	resp, err := cl.Get(context.Background(), vaultMyRequestsRoute, map[string]string{"onlywaiting": "false", "expired": "false"})
	data, err := readBody(resp, err)
	if err != nil {
		return nil, i18n.Errorf("pam.access_list_failed", err)
	}
	var doc any
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, i18n.Errorf("pam.access_list_failed", i18n.T("pam.access_unreadable_response"))
	}
	items := asList(doc)
	if items == nil {
		items = asList(field(asMap(doc), "MyRequests", "Requests", "items", "value"))
	}
	out := make([]AccessRequest, 0, len(items))
	for _, it := range items {
		if m := asMap(it); m != nil {
			out = append(out, parseVaultRequest(m))
		}
	}
	return out, nil
}

// CreateVault asks for access to a vaulted account.
func (x *Access) CreateVault(in VaultAccessInput) (AccessRequest, error) {
	if !validPathID(in.AccountID) {
		return AccessRequest{}, i18n.Error("pam.access_unsupported_target")
	}
	if err := checkPeriod(in.From, in.To); err != nil {
		return AccessRequest{}, err
	}
	cl, err := x.vault()
	if err != nil {
		return AccessRequest{}, i18n.Errorf("pam.access_request_failed", err)
	}
	info := map[string]string{}
	for k, v := range in.AdditionalInfo {
		info[k] = v
	}
	body := map[string]any{
		"accountId":              in.AccountID,
		"reason":                 in.Reason,
		"multipleAccessRequired": in.Multiple,
		"fromDate":               in.From.Unix(),
		"toDate":                 in.To.Unix(),
		"additionalInfo":         info,
	}
	if in.TicketID != "" {
		body["TicketingSystemName"], body["TicketId"] = in.TicketingSystem, in.TicketID
	}
	resp, err := cl.Post(context.Background(), vaultMyRequestsRoute, body)
	data, err := readBody(resp, err)
	if err != nil {
		return AccessRequest{}, i18n.Errorf("pam.access_request_failed", err)
	}
	var m map[string]any
	_ = json.Unmarshal(data, &m)
	r := parseVaultRequest(m)
	// The answer may be empty: what was asked is known.
	if r.AccountID == "" {
		r.AccountID = in.AccountID
	}
	if r.Reason == "" {
		r.Reason = in.Reason
	}
	if r.From.IsZero() {
		r.From, r.To = in.From, in.To
	}
	if r.State == "" {
		r.Status = StatusPending
	}
	return r, nil
}

// CancelVault deletes one of the user's requests to vaulted accounts.
func (x *Access) CancelVault(id string) error {
	id = vaultRouteID(id)
	if !validPathID(id) {
		return i18n.Error("pam.access_request_not_found")
	}
	cl, err := x.vault()
	if err != nil {
		return i18n.Errorf("pam.access_cancel_failed", err)
	}
	resp, err := cl.Delete(context.Background(), vaultMyRequestsRoute+"/"+id, nil, nil)
	if _, err := readBody(resp, err); err != nil {
		return i18n.Errorf("pam.access_cancel_failed", err)
	}
	return nil
}

func parseVaultRequest(m map[string]any) AccessRequest {
	r := AccessRequest{Source: SourceVault, Details: map[string]string{}}
	if m == nil {
		r.Status = StatusUnknown
		return r
	}
	used := map[string]bool{}
	get := func(names ...string) any {
		for _, n := range names {
			used[normKey(n)] = true
		}
		return field(m, names...)
	}
	r.ID = str(get("RequestID", "ID"))
	acc := asMap(get("AccountDetails", "Account"))
	props := asMap(field(acc, "Properties"))
	r.AccountID = firstNonEmpty(str(field(acc, "AccountID", "ID")), str(get("AccountID")))
	r.Target = firstNonEmpty(str(field(props, "Address")), str(field(acc, "Address")), str(get("Address")))
	r.Account = firstNonEmpty(str(field(props, "UserName")), str(field(acc, "UserName")), str(get("UserName")))
	if v := firstNonEmpty(str(field(props, "PlatformID", "PolicyID")), str(field(acc, "PlatformID"))); v != "" {
		r.Details["PlatformID"] = v
	}
	r.State = firstNonEmpty(str(get("StatusTitle")), str(get("Status")))
	r.Status = normalizeStatus(r.State)
	r.Reason = firstNonEmpty(str(get("Reason")), str(get("UserReason")), str(get("RequestorReason")))
	r.From = parseTime(get("AccessFrom", "FromDate"))
	r.To = parseTime(get("AccessTo", "ToDate"))
	r.Created = parseTime(get("CreationDate", "CreatedAt", "Created"))
	for _, c := range asList(get("Confirmers", "Approvers")) {
		r.Approvers = appendName(r.Approvers, c)
	}
	r.Status = afterPeriod(r.Status, r.To)
	keepScalars(r.Details, m, used)
	return r
}

// vaultRouteID is a vault request ID as a route takes it. The vault sends its
// IDs (safe name + "_" + number) already escaped for a URL: "Windows Domain
// Admins_112" comes as "Windows%20Domain%20Admins_112", and the SDK's own
// escaping then made a "%2520" the vault answered 404 to. A value that is not
// a valid escape is kept as is.
func vaultRouteID(id string) string {
	if !strings.Contains(id, "%") {
		return id
	}
	if u, err := url.PathUnescape(id); err == nil {
		return u
	}
	return id
}
