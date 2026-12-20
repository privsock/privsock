package pam

import (
	"strconv"
	"strings"
	"time"

	"github.com/cyberark/idsec-sdk-golang/pkg/services/ars/requests"
	arsmodels "github.com/cyberark/idsec-sdk-golang/pkg/services/ars/requests/models"

	"privsock/internal/i18n"
)

// arsPageSize is the page size of the ARS list (the SDK reads every page).
const arsPageSize = 100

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

// arsService is the part of the SDK's access requests service used here
// (*requests.IdsecARSRequestsService).
type arsService interface {
	ListBy(*arsmodels.IdsecARSFilter) (<-chan *requests.IdsecARSAccessRequestsPage, error)
	Submit(*arsmodels.IdsecARSSubmitAccessRequest) (*arsmodels.IdsecARSAccessRequest, error)
	Cancel(*arsmodels.IdsecARSCancelAccessRequest) (*arsmodels.IdsecARSAccessRequest, error)
	ListRequestForms(*arsmodels.IdsecARSListAccessRequestForms) (*arsmodels.IdsecARSAccessRequestForms, error)
}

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
