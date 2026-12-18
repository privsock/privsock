package pam

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/cyberark/idsec-sdk-golang/pkg/services/ars/requests"
	arsmodels "github.com/cyberark/idsec-sdk-golang/pkg/services/ars/requests/models"
	"github.com/cyberark/idsec-sdk-golang/pkg/services/pcloud/accounts"

	"privsock/internal/i18n"
)

// Access requests (dual control): a target may require an approval before it
// can be opened. Two services hold them:
//
//   - the vault, for vaulted accounts ("My requests"): GET / POST
//     /PasswordVault/API/MyRequests, DELETE /PasswordVault/API/MyRequests/{id};
//   - the access requests service (ARS), for zero standing privileges
//     targets: the SDK's ars/requests service (list, submit, cancel, request
//     forms; it picks the host, "uar" in production).
//
// Only empty lists were seen on a real tenant: the vault's request objects
// and the ARS request details are read defensively (keys compared without
// case nor underscores, unknown scalar values kept as details).

const (
	vaultMyRequestsRoute = "/PasswordVault/API/MyRequests"

	// arsPageSize is the page size of the ARS list (the SDK reads every page).
	arsPageSize = 100
)

// Access request sources.
const (
	SourceVault = "vault"
	SourceZSP   = "zsp"
)

// Normalized statuses of an access request.
const (
	StatusPending  = "pending"
	StatusApproved = "approved"
	StatusRejected = "rejected"
	StatusExpired  = "expired"
	StatusCanceled = "canceled"
	StatusFailed   = "failed"
	StatusUnknown  = "unknown"
)

// AccessRequest is an access request of the user, from the vault or ARS.
type AccessRequest struct {
	ID         string
	Source     string // SourceVault or SourceZSP
	AccountID  string // vault: the vaulted account ID
	Target     string // address of the target
	TargetType string
	Account    string // target account (user name)
	Status     string // normalized status (Status* constants)
	State      string // status as sent by the platform (vault StatusTitle, ARS request_state)
	Result     string // ARS request_result
	From       time.Time
	To         time.Time
	Reason     string
	Created    time.Time
	Approvers  []string
	Details    map[string]string // other values sent by the platform
}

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

// ZSPAccessInput is a new access request for a zero standing privileges target.
type ZSPAccessInput struct {
	TargetType    string // "Windows", "Linux"
	TargetAddress string
	Reason        string
	From, To      time.Time
	Fields        map[string]any // other answers to the request form
}

// FormField is a question of an access request form.
type FormField struct {
	Key         string   `json:"key"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Type        string   `json:"type"` // STRING, TEXT, CHOICE, DATETIME, DATE, TIME, TIMEZONE, INTEGER, BOOL, LIST, ANY
	Required    bool     `json:"required"`
	Choices     []string `json:"choices"`
	Default     string   `json:"default"`
	// Managed: answered from the fixed fields of the dialog (target, reason,
	// period), not shown as a question.
	Managed bool `json:"managed"`
}

// arsManagedKeys are the request details filled from the fixed fields.
var arsManagedKeys = map[string]bool{
	"targettype": true, "targetaddress": true, "reason": true, "requestdate": true,
	"requestenddate": true, "timefrom": true, "timeto": true, "timezone": true,
}

// restClient is the REST part of the SDK's platform clients (faked in tests).
type restClient interface {
	Get(ctx context.Context, route string, params interface{}) (*http.Response, error)
	Post(ctx context.Context, route string, body interface{}) (*http.Response, error)
	Delete(ctx context.Context, route string, body interface{}, params interface{}) (*http.Response, error)
}

// arsService is the part of the SDK's access requests service used here
// (*requests.IdsecARSRequestsService).
type arsService interface {
	ListBy(*arsmodels.IdsecARSFilter) (<-chan *requests.IdsecARSAccessRequestsPage, error)
	Submit(*arsmodels.IdsecARSSubmitAccessRequest) (*arsmodels.IdsecARSAccessRequest, error)
	Cancel(*arsmodels.IdsecARSCancelAccessRequest) (*arsmodels.IdsecARSAccessRequest, error)
	ListRequestForms(*arsmodels.IdsecARSListAccessRequestForms) (*arsmodels.IdsecARSAccessRequestForms, error)
}

// Access gives the access requests of a session.
type Access struct {
	vault func() (restClient, error)
	ars   func() (arsService, error)
}

// Access returns the access requests API of the session.
func (c *Client) Access() *Access {
	return &Access{
		vault: func() (restClient, error) {
			if _, err := c.currentToken(); err != nil {
				return nil, err
			}
			s, err := accounts.NewIdsecPCloudAccountsService(c.isp)
			if err != nil {
				return nil, err
			}
			return s.ISPClient(), nil
		},
		ars: func() (arsService, error) {
			if _, err := c.currentToken(); err != nil {
				return nil, err
			}
			return requests.NewIdsecARSRequestsService(c.isp)
		},
	}
}

// ---------------------------------------------------------------- vault

// ListVault returns the user's access requests to vaulted accounts.
func (x *Access) ListVault() ([]AccessRequest, error) {
	cl, err := x.vault()
	if err != nil {
		return nil, i18n.Errorf("pam.access_list_failed", err)
	}
	resp, err := cl.Get(context.Background(), vaultMyRequestsRoute, map[string]string{"onlywaiting": "false", "expired": "false"})
	data, err := readResponse(resp, err)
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
	data, err := readResponse(resp, err)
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
	if _, err := readResponse(resp, err); err != nil {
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

// ---------------------------------------------------------------- ARS (zero standing privileges)

// ListZSP returns the user's access requests to zero standing privileges targets.
func (x *Access) ListZSP() ([]AccessRequest, error) {
	svc, err := x.ars()
	if err != nil {
		return nil, i18n.Errorf("pam.access_list_failed", err)
	}
	pages, err := svc.ListBy(&arsmodels.IdsecARSFilter{Limit: arsPageSize})
	if err != nil {
		return nil, i18n.Errorf("pam.access_list_failed", sdkError(err))
	}
	out := []AccessRequest{}
	for page := range pages {
		for _, it := range page.Items {
			if it != nil {
				out = append(out, zspRequest(it))
			}
		}
	}
	return out, nil
}

// CreateZSP submits a dual control request for a zero standing privileges target.
func (x *Access) CreateZSP(in ZSPAccessInput) (AccessRequest, error) {
	if in.TargetAddress == "" {
		return AccessRequest{}, i18n.Error("pam.access_unsupported_target")
	}
	if err := checkPeriod(in.From, in.To); err != nil {
		return AccessRequest{}, err
	}
	svc, err := x.ars()
	if err != nil {
		return AccessRequest{}, i18n.Errorf("pam.access_request_failed", err)
	}
	details := map[string]any{}
	for k, v := range in.Fields {
		if !arsManagedKeys[normKey(k)] {
			details[k] = v
		}
	}
	// The period in UTC (the time zone format of the platform's own client).
	from, to := in.From.UTC(), in.To.UTC()
	details["target_type"] = in.TargetType
	details["target_address"] = in.TargetAddress
	details["reason"] = in.Reason
	details["request_date"] = from.Format("2006-01-02")
	details["request_end_date"] = to.Format("2006-01-02")
	details["time_from"] = from.Format("15:04")
	details["time_to"] = to.Format("15:04")
	details["timezone"] = "GMT"
	// Submitted without polling: the request is followed through the list.
	sent, err := svc.Submit(&arsmodels.IdsecARSSubmitAccessRequest{
		TargetCategory: arsmodels.TargetCategoryVM,
		RequestType:    arsmodels.RequestTypeDualControl,
		RequestDetails: details,
	})
	if err != nil {
		return AccessRequest{}, i18n.Errorf("pam.access_request_failed", sdkError(err))
	}
	r := zspRequest(sent)
	if r.Target == "" {
		r.Target, r.TargetType = in.TargetAddress, in.TargetType
	}
	if r.Reason == "" {
		r.Reason = in.Reason
	}
	if r.From.IsZero() {
		r.From, r.To = in.From, in.To
	}
	if r.State == "" && (r.Result == "" || strings.EqualFold(r.Result, string(arsmodels.RequestResultUnknown))) {
		r.Status = StatusPending
	}
	return r, nil
}

// CancelZSP cancels an access request of ARS.
func (x *Access) CancelZSP(id, reason string) error {
	if !validPathID(id) {
		return i18n.Error("pam.access_request_not_found")
	}
	if strings.TrimSpace(reason) == "" {
		reason = i18n.T("pam.access_default_cancel_reason")
	}
	svc, err := x.ars()
	if err != nil {
		return i18n.Errorf("pam.access_cancel_failed", err)
	}
	if _, err := svc.Cancel(&arsmodels.IdsecARSCancelAccessRequest{RequestID: id, CancelReason: reason}); err != nil {
		return i18n.Errorf("pam.access_cancel_failed", sdkError(err))
	}
	return nil
}

// ZSPForm returns the questions of a dual control request for a machine.
func (x *Access) ZSPForm() ([]FormField, error) {
	svc, err := x.ars()
	if err != nil {
		return nil, i18n.Errorf("pam.access_form_failed", err)
	}
	forms, err := svc.ListRequestForms(&arsmodels.IdsecARSListAccessRequestForms{
		TargetCategory: arsmodels.TargetCategoryVM,
		RequestType:    arsmodels.RequestTypeDualControl,
	})
	if err != nil {
		return nil, i18n.Errorf("pam.access_form_failed", sdkError(err))
	}
	return formFields(forms.RequestForms, arsmodels.RequestTypeDualControl), nil
}

// zspRequest converts an access request of ARS. The request details are the
// answers to the request form (free keys, snake_case once read by the SDK):
// read defensively.
func zspRequest(in *arsmodels.IdsecARSAccessRequest) AccessRequest {
	r := AccessRequest{Source: SourceZSP, Details: map[string]string{}}
	r.ID = in.RequestID
	r.State = string(in.RequestState)
	r.Result = string(in.RequestResult)
	r.Status = zspStatus(r.State, r.Result)
	details := in.RequestDetails
	dused := map[string]bool{}
	dget := func(names ...string) any {
		for _, n := range names {
			dused[normKey(n)] = true
		}
		return field(details, names...)
	}
	r.Target = str(dget("target_address", "address", "target"))
	r.TargetType = str(dget("target_type"))
	r.Account = str(dget("target_user", "username", "account", "target_account"))
	r.Reason = str(dget("reason", "justification"))
	tz := str(dget("timezone"))
	date, endDate := str(dget("request_date")), str(dget("request_end_date"))
	if endDate == "" {
		endDate = date
	}
	r.From = zspTime(date, str(dget("time_from")), tz, "00:00")
	r.To = zspTime(endDate, str(dget("time_to")), tz, "23:59")
	if r.From.IsZero() {
		r.From = parseTime(dget("from", "start_time", "access_from"))
	}
	if r.To.IsZero() {
		r.To = parseTime(dget("to", "end_time", "access_to"))
	}
	r.Created = parseTime(firstNonEmpty(in.CreatedAt, in.CreationTime))
	for _, a := range in.RequestApprovers {
		r.Approvers = appendName(r.Approvers, a)
	}
	r.Status = afterPeriod(r.Status, r.To)
	keepScalars(r.Details, details, dused)
	// The values of the request worth showing; the rest is platform
	// bookkeeping (link, requester, steps, outcomes, update times).
	for k, v := range map[string]string{
		"target_category":     in.TargetCategory,
		"finalization_reason": in.FinalizationReason,
		"last_executed_step":  in.LastExecutedStep,
	} {
		if v = strings.TrimSpace(v); v != "" {
			r.Details[k] = v
		}
	}
	return r
}

// zspStatus normalizes the state and result of an ARS request.
func zspStatus(state, result string) string {
	switch strings.ToUpper(state) {
	case "STARTING", "RUNNING", "PENDING":
		return StatusPending
	case "EXPIRED":
		return StatusExpired
	case "FINISHED":
		switch strings.ToUpper(result) {
		case "APPROVED":
			return StatusApproved
		case "REJECTED":
			return StatusRejected
		case "CANCELED", "CANCELLED":
			return StatusCanceled
		case "FAILED":
			return StatusFailed
		}
		return StatusUnknown
	case "":
		if result != "" && !strings.EqualFold(result, "UNKNOWN") {
			return normalizeStatus(result)
		}
	}
	return normalizeStatus(state)
}

// zspTime reads a date and time of ARS request details ("2026-12-08", "08:00", "GMT").
func zspTime(date, hm, tz, defaultTime string) time.Time {
	if date == "" {
		return time.Time{}
	}
	if t := parseTime(date); !t.IsZero() && strings.Contains(date, "T") {
		return t
	}
	loc := time.UTC
	if tz != "" {
		// The zone database is embedded (tzdata.go): only a zone name
		// unknown to it falls back to UTC.
		if l, err := time.LoadLocation(tz); err == nil {
			loc = l
		}
	}
	if hm == "" {
		hm = defaultTime
	}
	for _, layout := range []string{"2006-01-02 15:04", "2006-01-02 15:04:05"} {
		if t, err := time.ParseInLocation(layout, date+" "+hm, loc); err == nil {
			return t
		}
	}
	if t, err := time.ParseInLocation("2006-01-02", date, loc); err == nil {
		return t
	}
	return time.Time{}
}

// formFields reads the questions of the request form of a request type (the
// first form when none is of that type).
func formFields(forms []arsmodels.IdsecARSAccessRequestForm, requestType string) []FormField {
	out := []FormField{}
	if len(forms) == 0 {
		return out
	}
	form := forms[0]
	for _, f := range forms {
		if strings.EqualFold(f.RequestType, requestType) {
			form = f
			break
		}
	}
	for _, q := range form.RequestForm.Questions {
		key := strings.TrimSpace(q.Key)
		if key == "" {
			continue
		}
		f := FormField{
			Key:         key,
			Title:       strings.TrimSpace(q.Title),
			Description: strings.TrimSpace(q.Description),
			Type:        strings.ToUpper(string(q.ValueType)),
			Default:     str(q.Default),
			Managed:     arsManagedKeys[normKey(key)],
		}
		if f.Type == "" {
			f.Type = string(arsmodels.QueryValueTypeString)
		}
		// required: a boolean, or a condition on other answers (not enforced here).
		if b, ok := q.Required.(bool); ok {
			f.Required = b
		}
		for _, c := range q.ValueChoices {
			if s := str(c); s != "" {
				f.Choices = append(f.Choices, s)
			} else if cm := asMap(c); cm != nil {
				if s := str(field(cm, "value", "key", "name", "label")); s != "" {
					f.Choices = append(f.Choices, s)
				}
			}
		}
		out = append(out, f)
	}
	return out
}

// CoerceFormValue converts the text answer to a question into the type the
// form expects (booleans, integers, lists); text otherwise.
func CoerceFormValue(f FormField, v string) any {
	switch f.Type {
	case "BOOL":
		b, err := strconv.ParseBool(strings.TrimSpace(v))
		if err == nil {
			return b
		}
	case "INTEGER":
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
			return n
		}
	case "LIST":
		var list []string
		for _, s := range strings.Split(v, ",") {
			if s = strings.TrimSpace(s); s != "" {
				list = append(list, s)
			}
		}
		return list
	}
	return v
}

// ---------------------------------------------------------------- helpers

// readResponse reads a platform answer: its body when 2xx, the platform's
// error message otherwise.
func readResponse(resp *http.Response, err error) ([]byte, error) {
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		msg := platformError(resp.StatusCode, data)
		// A bare status says nothing of what was asked: the request (path
		// only, no query) tells a wrong route from a wrong ID.
		if msg == i18n.Tf("pam.http_status", resp.StatusCode) && resp.Request != nil && resp.Request.URL != nil {
			msg += " (" + resp.Request.Method + " " + resp.Request.URL.EscapedPath() + ")"
		}
		return nil, fmt.Errorf("%s", msg)
	}
	return data, nil
}

// platformError extracts the message of an error answer: the vault's
// {"ErrorCode","ErrorMessage"}, or the usual {"message"}, {"detail"}…
func platformError(status int, data []byte) string {
	var doc any
	if json.Unmarshal(data, &doc) == nil {
		m := asMap(doc)
		if msg := str(field(m, "ErrorMessage")); msg != "" {
			if code := str(field(m, "ErrorCode")); code != "" {
				return code + ": " + msg
			}
			return msg
		}
		if msg := errorText(doc, 0); msg != "" {
			return msg
		}
	}
	return i18n.Tf("pam.http_status", status)
}

// sdkStatusError is the end of the SDK services' error for an answer that is
// not a success: "failed to <operation> - [<status>] - [<body>]".
var sdkStatusError = regexp.MustCompile(`(?s) - \[(\d{3})\] - \[(.*)\]$`)

// sdkError gives an error of an SDK service the platform's message (see
// platformError) when it carries the answer, unchanged otherwise.
func sdkError(err error) error {
	m := sdkStatusError.FindStringSubmatch(err.Error())
	if m == nil {
		return err
	}
	status, _ := strconv.Atoi(m[1])
	return fmt.Errorf("%s", platformError(status, []byte(m[2])))
}

func errorText(v any, depth int) string {
	if depth > 3 {
		return ""
	}
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case []any:
		var parts []string
		for _, it := range x {
			if s := errorText(it, depth+1); s != "" {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, "; ")
	case map[string]any:
		for _, k := range []string{"message", "detail", "details", "description", "error_description", "msg", "error", "title"} {
			if s := errorText(field(x, k), depth+1); s != "" {
				return s
			}
		}
	}
	return ""
}

func checkPeriod(from, to time.Time) error {
	if from.IsZero() || to.IsZero() || !to.After(from) {
		return i18n.Error("pam.access_invalid_period")
	}
	return nil
}

// validPathID tells whether an ID can go into a route.
//
// Routes carry IDs as they are: the SDK's client escapes each path segment
// itself (IdsecClient.doRequest): escaping here too sent an ID with a space
// or another reserved character escaped twice (" " → %2520), and the vault
// answered 404 to the cancellation.
func validPathID(id string) bool {
	return id != "" && id != "." && id != ".." && !strings.ContainsAny(id, "/?#\\")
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

// afterPeriod turns an approval whose period is over into "expired".
func afterPeriod(status string, to time.Time) string {
	if status == StatusApproved && !to.IsZero() && to.Before(time.Now()) {
		return StatusExpired
	}
	return status
}

// normalizeStatus maps a status text of the platform to a normalized status.
func normalizeStatus(s string) string {
	l := strings.ToLower(s)
	has := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(l, w) {
				return true
			}
		}
		return false
	}
	switch {
	case l == "":
		return StatusUnknown
	case has("partial", "wait", "pend", "running", "start", "new", "open", "progress"):
		return StatusPending
	case has("reject", "denied", "deny", "declin", "disapprov"):
		return StatusRejected
	case has("expir"):
		return StatusExpired
	case has("cancel", "delet", "withdraw", "revok"):
		return StatusCanceled
	case has("fail", "invalid", "error"):
		return StatusFailed
	case negatedApproval(l):
		return StatusUnknown // "Not approved", "Unconfirmed", "Inactive": never approved
	case has("confirm", "approv", "grant", "active"):
		return StatusApproved
	}
	return StatusUnknown
}

// negatedApproval tells whether a lower-case status negates an approval word:
// preceded by "not" / "no" / "non" ("Not approved", "non-granted") or with a
// negative prefix ("unconfirmed", "inactive").
func negatedApproval(l string) bool {
	words := strings.FieldsFunc(l, func(r rune) bool { return !unicode.IsLetter(r) })
	for i, w := range words {
		for _, stem := range []string{"confirm", "approv", "grant", "active"} {
			at := strings.Index(w, stem)
			if at < 0 {
				continue
			}
			switch w[:at] {
			case "un", "in", "non", "not":
				return true
			case "":
				if i > 0 && (words[i-1] == "not" || words[i-1] == "no" || words[i-1] == "non") {
					return true
				}
			}
		}
	}
	return false
}

// normKey compares keys without case, underscores nor dashes
// ("request_id" = "requestId" = "RequestID").
func normKey(k string) string {
	return strings.NewReplacer("_", "", "-", "").Replace(strings.ToLower(k))
}

// field returns the first value of m found under one of names (see normKey).
func field(m map[string]any, names ...string) any {
	if m == nil {
		return nil
	}
	for _, n := range names {
		if v, ok := m[n]; ok && v != nil {
			return v
		}
	}
	for _, n := range names {
		want := normKey(n)
		for k, v := range m {
			if v != nil && normKey(k) == want {
				return v
			}
		}
	}
	return nil
}

func asMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func asList(v any) []any {
	l, _ := v.([]any)
	return l
}

// str returns a scalar as text ("" for objects, lists and null).
func str(v any) string {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case float64:
		if x == math.Trunc(x) && math.Abs(x) < 1e15 {
			return strconv.FormatInt(int64(x), 10)
		}
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	case json.Number:
		return x.String()
	}
	return ""
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// parseTime reads a date: epoch seconds (or milliseconds), RFC 3339, ISO
// without zone (UTC), /Date(ms)/.
func parseTime(v any) time.Time {
	if f, ok := v.(float64); ok {
		return epoch(f)
	}
	s := str(v)
	if s == "" {
		return time.Time{}
	}
	if strings.HasPrefix(s, "/Date(") {
		s = strings.TrimSuffix(strings.TrimPrefix(s, "/Date("), ")/")
		if i := strings.IndexAny(s[1:], "+-"); i >= 0 {
			s = s[:i+1]
		}
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		return epoch(f)
	}
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999999", "2006-01-02T15:04", "2006-01-02 15:04:05", "2006-01-02"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t
		}
	}
	return time.Time{}
}

func epoch(f float64) time.Time {
	if f <= 0 {
		return time.Time{}
	}
	if f > 1e12 { // milliseconds
		return time.UnixMilli(int64(f))
	}
	return time.Unix(int64(f), 0)
}

// appendName adds the name of an approver (a name, a user or a group with
// members) to names, once.
func appendName(names []string, v any) []string {
	name := str(v)
	if m := asMap(v); m != nil {
		name = firstNonEmpty(
			str(field(m, "display_name", "DisplayName", "name", "entity_name", "user_name", "username", "email")),
			str(field(asMap(field(m, "entity", "approver", "user", "principal")), "display_name", "name", "user_name", "username", "email", "id")),
			str(field(m, "id", "entity_id")),
		)
		if action := str(field(m, "action", "result", "status")); name != "" && action != "" {
			name += " (" + strings.ToLower(action) + ")"
		}
		if name == "" {
			for _, mem := range asList(field(m, "Members")) {
				names = appendName(names, mem)
			}
			return names
		}
	}
	if name == "" {
		return names
	}
	for _, n := range names {
		if n == name {
			return names
		}
	}
	return append(names, name)
}

// keepScalars copies the scalar values of m not already read into details.
func keepScalars(details map[string]string, m map[string]any, used map[string]bool) {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if used[normKey(k)] {
			continue
		}
		if s := str(m[k]); s != "" {
			details[k] = s
		}
	}
}

// ticketingSystems reads workflowStatus.ticketing_systems: names, or objects
// with a name (format not seen on a tenant yet).
func ticketingSystems(v any) []string {
	var out []string
	add := func(s string) {
		if s == "" {
			return
		}
		for _, x := range out {
			if x == s {
				return
			}
		}
		out = append(out, s)
	}
	switch x := v.(type) {
	case string:
		for _, s := range strings.Split(x, ",") {
			add(strings.TrimSpace(s))
		}
	case []any:
		for _, it := range x {
			if s := str(it); s != "" {
				add(s)
			} else if m := asMap(it); m != nil {
				add(str(field(m, "name", "ticketing_system_name", "display_name", "id")))
			}
		}
	case map[string]any:
		if l := asList(field(x, "items", "systems", "names")); l != nil {
			return ticketingSystems(l)
		}
		add(str(field(x, "name", "ticketing_system_name", "id")))
	}
	return out
}
