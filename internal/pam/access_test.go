package pam

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cyberark/idsec-sdk-golang/pkg/common"
	"github.com/cyberark/idsec-sdk-golang/pkg/services/ars/requests"
)

// fakeREST answers the platform REST calls from canned replies by "METHOD route".
type fakeREST struct {
	restStub
	replies map[string]fakeReply
	calls   []fakeCall
}

type fakeReply struct {
	status int
	body   string
}

type fakeCall struct {
	method, route string
	params        map[string]string
	body          map[string]any
}

func (f *fakeREST) do(method, route string, params interface{}, body interface{}) (*http.Response, error) {
	c := fakeCall{method: method, route: route}
	if p, ok := params.(map[string]string); ok {
		c.params = p
	}
	if body != nil {
		b, _ := json.Marshal(body)
		_ = json.Unmarshal(b, &c.body)
	}
	f.calls = append(f.calls, c)
	r, ok := f.replies[method+" "+route]
	if !ok {
		r = fakeReply{status: 404, body: `{"message":"not found"}`}
	}
	if r.status == 0 {
		r.status = 200
	}
	return &http.Response{StatusCode: r.status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(r.body))}, nil
}

func (f *fakeREST) Get(_ context.Context, route string, params interface{}) (*http.Response, error) {
	return f.do("GET", route, params, nil)
}
func (f *fakeREST) Post(_ context.Context, route string, body interface{}) (*http.Response, error) {
	return f.do("POST", route, nil, body)
}
func (f *fakeREST) Delete(_ context.Context, route string, body interface{}, params interface{}) (*http.Response, error) {
	return f.do("DELETE", route, params, body)
}

func fakeAccess(vault *fakeREST) *Access {
	return &Access{vault: func() (restClient, error) { return vault, nil }}
}

func TestListVaultRequests(t *testing.T) {
	future := time.Now().Add(2 * time.Hour).Unix()
	past := time.Now().Add(-time.Hour).Unix()
	body := `{"MyRequests":[
		{"RequestID":"12_3","AccountDetails":{"AccountID":"173_5","Properties":{"Address":"srv01.corp","UserName":"admin","PolicyID":"WinServer"}},
		 "StatusTitle":"Waiting for approval","Status":1,"UserReason":"ticket 42","AccessFrom":1765180800,"AccessTo":` + jsonInt(future) + `,
		 "CreationDate":1765177200,"Confirmers":[{"Name":"Approvers","Type":"Group","Members":[{"Name":"bob"}]},{"Name":"carol"}],
		 "SafeName":"Win","ConfirmationsLeft":1},
		{"requestId":"12_4","accountDetails":{"accountId":"173_6"},"statusTitle":"Confirmed","accessTo":` + jsonInt(past) + `},
		{"RequestID":"12_5","StatusTitle":"Rejected"},
		{"RequestID":"12_6","Status":"Confirmed","AccessTo":"` + time.Now().Add(time.Hour).UTC().Format(time.RFC3339) + `"}
	],"Total":4}`
	v := &fakeREST{replies: map[string]fakeReply{"GET /PasswordVault/API/MyRequests": {body: body}}}
	list, err := fakeAccess(v).ListVault()
	if err != nil {
		t.Fatal(err)
	}
	if v.calls[0].params["onlywaiting"] != "false" || v.calls[0].params["expired"] != "false" {
		t.Fatalf("params: %v", v.calls[0].params)
	}
	if len(list) != 4 {
		t.Fatalf("%d requests", len(list))
	}
	r := list[0]
	if r.ID != "12_3" || r.Source != SourceVault || r.AccountID != "173_5" || r.Target != "srv01.corp" || r.Account != "admin" ||
		r.Status != StatusPending || r.State != "Waiting for approval" || r.Reason != "ticket 42" || r.From.Unix() != 1765180800 ||
		r.To.Unix() != future || r.Created.Unix() != 1765177200 {
		t.Fatalf("first: %+v", r)
	}
	if strings.Join(r.Approvers, ",") != "Approvers,carol" {
		t.Fatalf("approvers: %v", r.Approvers)
	}
	if r.Details["SafeName"] != "Win" || r.Details["ConfirmationsLeft"] != "1" || r.Details["PlatformID"] != "WinServer" {
		t.Fatalf("details: %v", r.Details)
	}
	if _, ok := r.Details["Status"]; ok {
		t.Fatal("read value kept as detail")
	}
	// camelCase keys; an approval whose period is over is expired.
	if list[1].ID != "12_4" || list[1].AccountID != "173_6" || list[1].Status != StatusExpired {
		t.Fatalf("second: %+v", list[1])
	}
	if list[2].Status != StatusRejected || list[3].Status != StatusApproved {
		t.Fatalf("statuses: %+v %+v", list[2], list[3])
	}

	// Empty list (as seen on a tenant), vault error.
	v = &fakeREST{replies: map[string]fakeReply{"GET /PasswordVault/API/MyRequests": {body: `{"MyRequests":[],"Total":0}`}}}
	if list, err := fakeAccess(v).ListVault(); err != nil || list == nil || len(list) != 0 {
		t.Fatalf("empty: %v %v", list, err)
	}
	v = &fakeREST{replies: map[string]fakeReply{"GET /PasswordVault/API/MyRequests": {status: 403, body: `{"ErrorCode":"PASWS013E","ErrorMessage":"You are not authorized"}`}}}
	if _, err := fakeAccess(v).ListVault(); err == nil || !strings.Contains(err.Error(), "PASWS013E: You are not authorized") {
		t.Fatalf("error: %v", err)
	}
	v = &fakeREST{replies: map[string]fakeReply{"GET /PasswordVault/API/MyRequests": {body: `<html>`}}}
	if _, err := fakeAccess(v).ListVault(); err == nil {
		t.Fatal("invalid JSON accepted")
	}
}

func jsonInt(n int64) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func TestCreateAndCancelVaultRequest(t *testing.T) {
	from := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	to := from.Add(2 * time.Hour)
	v := &fakeREST{replies: map[string]fakeReply{
		"POST /PasswordVault/API/MyRequests":        {status: 201, body: `{"RequestID":"20_1","StatusTitle":"Waiting"}`},
		"DELETE /PasswordVault/API/MyRequests/20_1": {status: 204},
	}}
	a := fakeAccess(v)
	r, err := a.CreateVault(VaultAccessInput{AccountID: "173_5", Reason: "maintenance", From: from, To: to, Multiple: true,
		TicketingSystem: "ServiceNow", TicketID: "INC001", AdditionalInfo: map[string]string{"k": "v"}})
	if err != nil {
		t.Fatal(err)
	}
	if r.ID != "20_1" || r.Status != StatusPending || r.AccountID != "173_5" || !r.From.Equal(from) || r.Reason != "maintenance" {
		t.Fatalf("created: %+v", r)
	}
	b := v.calls[0].body
	if b["accountId"] != "173_5" || b["reason"] != "maintenance" || b["multipleAccessRequired"] != true ||
		b["fromDate"] != float64(from.Unix()) || b["toDate"] != float64(to.Unix()) ||
		b["TicketingSystemName"] != "ServiceNow" || b["TicketId"] != "INC001" || asMap(b["additionalInfo"])["k"] != "v" {
		t.Fatalf("body: %v", b)
	}
	// No ticket fields without a ticket.
	if _, err := a.CreateVault(VaultAccessInput{AccountID: "173_5", From: from, To: to}); err != nil {
		t.Fatal(err)
	}
	if _, ok := v.calls[1].body["TicketId"]; ok {
		t.Fatal("empty ticket sent")
	}
	if err := a.CancelVault("20_1"); err != nil {
		t.Fatal(err)
	}
	if c := v.calls[2]; c.method != "DELETE" || c.route != "/PasswordVault/API/MyRequests/20_1" {
		t.Fatalf("cancel: %+v", c)
	}

	// Invalid input never reaches the platform.
	n := len(v.calls)
	for _, in := range []VaultAccessInput{{AccountID: "", From: from, To: to}, {AccountID: "1_2/../x", From: from, To: to}, {AccountID: "1_2", From: to, To: from}, {AccountID: "1_2"}} {
		if _, err := a.CreateVault(in); err == nil {
			t.Fatalf("accepted: %+v", in)
		}
	}
	if err := a.CancelVault("../x"); err == nil {
		t.Fatal("bad ID accepted")
	}
	if len(v.calls) != n {
		t.Fatal("invalid request sent")
	}

	// Vault refusal.
	v.replies["POST /PasswordVault/API/MyRequests"] = fakeReply{status: 400, body: `{"ErrorCode":"PASWS167E","ErrorMessage":"Request already exists"}`}
	if _, err := a.CreateVault(VaultAccessInput{AccountID: "173_5", From: from, To: to}); err == nil || !strings.Contains(err.Error(), "Request already exists") {
		t.Fatalf("refusal: %v", err)
	}
}

// platformServer stands in for a service of the platform: canned answers by
// "METHOD path", the requests received kept (path, query, JSON body).
type platformServer struct {
	*httptest.Server
	mu      sync.Mutex
	replies map[string]fakeReply
	calls   []fakeCall
}

func newPlatformServer(t *testing.T, replies map[string]fakeReply) *platformServer {
	t.Helper()
	p := &platformServer{replies: replies}
	p.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c := fakeCall{method: r.Method, route: r.URL.Path, params: map[string]string{}}
		for k := range r.URL.Query() {
			c.params[k] = r.URL.Query().Get(k)
		}
		if b, _ := io.ReadAll(r.Body); len(b) > 0 {
			_ = json.Unmarshal(b, &c.body)
		}
		p.mu.Lock()
		p.calls = append(p.calls, c)
		reply, ok := p.replies[r.Method+" "+r.URL.Path]
		p.mu.Unlock()
		if !ok {
			reply = fakeReply{status: 404, body: `{"message":"not found"}`}
		}
		if reply.status == 0 {
			reply.status = 200
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(reply.status)
		_, _ = io.WriteString(w, reply.body)
	}))
	t.Cleanup(p.Close)
	return p
}

func (p *platformServer) reply(key string, r fakeReply) {
	p.mu.Lock()
	p.replies[key] = r
	p.mu.Unlock()
}

func (p *platformServer) call(i int) fakeCall {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.calls[i]
}

func (p *platformServer) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.calls)
}

// testPAMClient is a signed-in session of tenant "acme" on the platform
// domain example.cloud (a token signed by nobody: nothing leaves the test).
func testPAMClient(t *testing.T) *Client {
	t.Helper()
	token := fakeJWT(map[string]interface{}{"subdomain": "acme", "platform_domain": "example.cloud", "unique_name": "jane@acme"})
	c, err := NewClient(&Result{Username: "jane@acme", IdentityURL: "https://id.invalid", Token: token, TokenLifetime: 3600, Cookies: []byte("[]")})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// arsAt is the SDK's access requests service of the session (Client.Access),
// sending to baseURL instead of the host it resolved from the token.
func arsAt(t *testing.T, baseURL string) *Access {
	t.Helper()
	real := testPAMClient(t).Access().ars
	return &Access{ars: func() (arsService, error) {
		s, err := real()
		if err != nil {
			return nil, err
		}
		s.(*requests.IdsecARSRequestsService).ISPClient().BaseURL = baseURL
		return s, nil
	}}
}

// The SDK picks the access requests host itself: "uar" in production.
func TestARSHost(t *testing.T) {
	s, err := testPAMClient(t).Access().ars()
	if err != nil {
		t.Fatal(err)
	}
	if got := s.(*requests.IdsecARSRequestsService).ISPClient().BaseURL; got != "https://acme.uar.example.cloud" {
		t.Fatalf("ARS host %q", got)
	}
}

func TestZSPRequests(t *testing.T) {
	tomorrow := time.Now().UTC().AddDate(0, 0, 1).Format("2006-01-02")
	page := `{"items":[
		{"request_id":"r1","target_category":"VM","request_state":"PENDING","request_result":"UNKNOWN",
		 "request_details":{"target_type":"Linux","target_address":"web01.corp","reason":"deploy","request_date":"` + tomorrow + `",
		   "request_end_date":"` + tomorrow + `","time_from":"08:00","time_to":"17:00","timezone":"GMT","priority":"High"},
		 "request_approvers":[{"display_name":"Bob","action":"APPROVED"}],"created_at":"2026-12-07T10:00:00Z","request_link":"https://x"},
		{"requestId":"r2","requestState":"FINISHED","requestResult":"APPROVED","requestDetails":{"targetAddress":"db01","requestDate":"` + tomorrow + `"},"creationTime":"2026-12-07T09:00:00Z"},
		{"request_id":"r3","request_state":"FINISHED","request_result":"REJECTED","finalization_reason":"no"},
		{"request_id":"r4","request_state":"FINISHED","request_result":"CANCELED"},
		{"request_id":"r5","request_state":"EXPIRED"},
		{"request_id":"r6","request_state":"FINISHED","request_result":"FAILED"},
		{"request_id":"r7","request_state":"PENDING","request_survey_input":{"target_address":"old01","timezone":"Europe/Paris","request_date":"2026-12-08","time_from":"08:00"}}
	],"count":7,"totalCount":7}`
	srv := newPlatformServer(t, map[string]fakeReply{"GET /api/workflows/requests": {body: page}})
	list, err := arsAt(t, srv.URL).ListZSP()
	if err != nil {
		t.Fatal(err)
	}
	if c := srv.call(0); c.params["limit"] != "100" || srv.count() != 1 {
		t.Fatalf("calls: %+v", srv.calls)
	}
	want := []string{StatusPending, StatusApproved, StatusRejected, StatusCanceled, StatusExpired, StatusFailed, StatusPending}
	if len(list) != len(want) {
		t.Fatalf("%d requests", len(list))
	}
	for i, r := range list {
		if r.Status != want[i] || r.Source != SourceZSP {
			t.Fatalf("%d: %+v", i, r)
		}
	}
	r := list[0]
	day := time.Now().UTC().AddDate(0, 0, 1)
	from := time.Date(day.Year(), day.Month(), day.Day(), 8, 0, 0, 0, time.UTC)
	if r.ID != "r1" || r.Target != "web01.corp" || r.TargetType != "Linux" || r.Reason != "deploy" || !r.From.Equal(from) ||
		!r.To.Equal(from.Add(9*time.Hour)) || r.Created.IsZero() || r.State != "PENDING" || r.Result != "UNKNOWN" {
		t.Fatalf("first: %+v", r)
	}
	if strings.Join(r.Approvers, ",") != "Bob (approved)" || r.Details["priority"] != "High" || r.Details["target_category"] != "VM" {
		t.Fatalf("approvers / details: %v %v", r.Approvers, r.Details)
	}
	if _, ok := r.Details["request_link"]; ok {
		t.Fatal("bookkeeping kept")
	}
	// camelCase keys (snake_case once read by the SDK), the creation time of
	// the short list.
	if list[1].ID != "r2" || list[1].Target != "db01" || list[1].To.IsZero() || list[1].Created.IsZero() {
		t.Fatalf("camelCase: %+v", list[1])
	}
	if list[2].Details["finalization_reason"] != "no" {
		t.Fatalf("details: %v", list[2].Details)
	}
	// The former name of the details, and a period in Europe/Paris.
	if r := list[6]; r.Target != "old01" || !r.From.Equal(time.Date(2026, 12, 8, 7, 0, 0, 0, time.UTC)) {
		t.Fatalf("survey input: %+v", r)
	}

	// Empty list, as seen on a tenant; error message of the service.
	srv = newPlatformServer(t, map[string]fakeReply{"GET /api/workflows/requests": {body: `{"items":[],"count":0,"totalCount":0}`}})
	if list, err := arsAt(t, srv.URL).ListZSP(); err != nil || len(list) != 0 || list == nil {
		t.Fatalf("empty: %v %v", list, err)
	}
	srv = newPlatformServer(t, map[string]fakeReply{"GET /api/workflows/requests": {status: 422, body: `{"detail":[{"loc":["query","x"],"msg":"field required"}]}`}})
	if _, err := arsAt(t, srv.URL).ListZSP(); err == nil || !strings.Contains(err.Error(), "field required") || strings.Contains(err.Error(), "failed to list") {
		t.Fatalf("error: %v", err)
	}
	srv = newPlatformServer(t, map[string]fakeReply{"GET /api/workflows/requests": {status: 500, body: `oops`}})
	if _, err := arsAt(t, srv.URL).ListZSP(); err == nil || !strings.Contains(err.Error(), "500") {
		t.Fatalf("error: %v", err)
	}
}

func TestZSPPagination(t *testing.T) {
	var items []string
	for i := 0; i < 100; i++ {
		items = append(items, `{"request_id":"p`+jsonInt(int64(i))+`","request_state":"PENDING"}`)
	}
	pages := map[string]string{
		"":    `{"items":[` + strings.Join(items, ",") + `],"count":100,"total_count":101}`,
		"100": `{"items":[{"request_id":"last","request_state":"PENDING"}],"count":1,"total_count":101}`,
	}
	var mu sync.Mutex
	var offsets []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		off := r.URL.Query().Get("offset")
		mu.Lock()
		offsets = append(offsets, off)
		mu.Unlock()
		_, _ = io.WriteString(w, pages[off])
	}))
	defer srv.Close()
	list, err := arsAt(t, srv.URL).ListZSP()
	if err != nil || len(list) != 101 || list[100].ID != "last" {
		t.Fatalf("%d %v", len(list), err)
	}
	if strings.Join(offsets, ",") != ",100" {
		t.Fatalf("offsets: %q", offsets)
	}
}

func TestCreateCancelZSPRequest(t *testing.T) {
	from := time.Date(2026, 12, 8, 9, 30, 0, 0, time.FixedZone("CET", 3600))
	to := from.Add(26 * time.Hour)
	srv := newPlatformServer(t, map[string]fakeReply{
		"POST /api/workflows/requests":           {body: `{"request_id":"n1","request_state":"STARTING"}`},
		"POST /api/workflows/requests/n1/cancel": {body: `{"request_id":"n1","request_state":"FINISHED","request_result":"CANCELED"}`},
	})
	a := arsAt(t, srv.URL)
	r, err := a.CreateZSP(ZSPAccessInput{TargetType: "Linux", TargetAddress: "web01", Reason: "deploy", From: from, To: to,
		Fields: map[string]any{"priority": "High", "reason": "overridden?"}})
	if err != nil {
		t.Fatal(err)
	}
	if r.ID != "n1" || r.Status != StatusPending || r.Target != "web01" || r.Reason != "deploy" {
		t.Fatalf("created: %+v", r)
	}
	b := srv.call(0).body
	d := asMap(b["request_details"])
	if b["target_category"] != "VM" || b["request_type"] != "DUAL_CONTROL" || b["wait_until_finished"] != false ||
		d["target_type"] != "Linux" || d["target_address"] != "web01" || d["reason"] != "deploy" || d["priority"] != "High" ||
		d["request_date"] != "2026-12-08" || d["time_from"] != "08:30" || d["request_end_date"] != "2026-12-09" || d["time_to"] != "10:30" || d["timezone"] != "GMT" {
		t.Fatalf("body: %v", b)
	}
	if srv.count() != 1 {
		t.Fatal("submit polled")
	}
	if err := a.CancelZSP("n1", ""); err != nil {
		t.Fatal(err)
	}
	if c := srv.call(1); c.method != "POST" || c.route != "/api/workflows/requests/n1/cancel" || c.body["cancel_reason"] == "" {
		t.Fatalf("cancel: %+v", c)
	}
	if err := a.CancelZSP("n1", "done"); err != nil || srv.call(2).body["cancel_reason"] != "done" {
		t.Fatalf("cancel reason: %v %+v", err, srv.call(2))
	}
	n := srv.count()
	if _, err := a.CreateZSP(ZSPAccessInput{TargetAddress: "web01", From: to, To: from}); err == nil {
		t.Fatal("bad period accepted")
	}
	if err := a.CancelZSP("a/b", ""); err == nil {
		t.Fatal("bad ID accepted")
	}
	if srv.count() != n {
		t.Fatal("invalid request sent")
	}
	srv.reply("POST /api/workflows/requests", fakeReply{status: 422, body: `{"message":"The request must include a known category"}`})
	if _, err := a.CreateZSP(ZSPAccessInput{TargetAddress: "web01", From: from, To: to}); err == nil || !strings.Contains(err.Error(), "known category") {
		t.Fatalf("refusal: %v", err)
	}
	srv.reply("POST /api/workflows/requests/n2/cancel", fakeReply{status: 404, body: `{"detail":"Request not found"}`})
	if err := a.CancelZSP("n2", ""); err == nil || !strings.Contains(err.Error(), "Request not found") {
		t.Fatalf("cancel refusal: %v", err)
	}
}

func TestZSPForm(t *testing.T) {
	body := `{"request_forms":[
		{"target_category":"VM","request_type":"ON_DEMAND","request_form":{"questions":[{"key":"other"}]}},
		{"target_category":"VM","request_type":"DUAL_CONTROL","request_form":{"questions":[
			{"key":"target_address","required":true,"value_type":"STRING"},
			{"key":"reason","required":true,"value_type":"TEXT","title":"Reason"},
			{"key":"priority","required":true,"value_type":"CHOICE","value_choices":["Low","High",{"value":"Urgent"}],"default":"Low"},
			{"key":"ticket","required":{"if":"priority"},"value_type":"STRING"},
			{"key":"remote","value_type":"bool"},
			{"title":"no key"}
		]}}]}`
	srv := newPlatformServer(t, map[string]fakeReply{"GET /api/workflows/request-forms": {body: body}})
	fields, err := arsAt(t, srv.URL).ZSPForm()
	if err != nil {
		t.Fatal(err)
	}
	if p := srv.call(0).params; p["targetCategory"] != "VM" || p["requestType"] != "DUAL_CONTROL" {
		t.Fatalf("params: %v", p)
	}
	if len(fields) != 5 {
		t.Fatalf("fields: %+v", fields)
	}
	if !fields[0].Managed || !fields[1].Managed || fields[2].Managed || fields[1].Title != "Reason" {
		t.Fatalf("managed: %+v", fields)
	}
	p := fields[2]
	if p.Type != "CHOICE" || !p.Required || p.Default != "Low" || strings.Join(p.Choices, ",") != "Low,High,Urgent" {
		t.Fatalf("priority: %+v", p)
	}
	if fields[3].Required || fields[4].Type != "BOOL" {
		t.Fatalf("conditional / type: %+v %+v", fields[3], fields[4])
	}
	if CoerceFormValue(fields[4], "true") != true || CoerceFormValue(FormField{Type: "INTEGER"}, " 3") != 3 ||
		len(CoerceFormValue(FormField{Type: "LIST"}, "a, b,").([]string)) != 2 || CoerceFormValue(FormField{Type: "INTEGER"}, "x") != "x" {
		t.Fatal("coerce")
	}

	// No form: no question.
	srv = newPlatformServer(t, map[string]fakeReply{"GET /api/workflows/request-forms": {body: `{"request_forms":[]}`}})
	if fields, err := arsAt(t, srv.URL).ZSPForm(); err != nil || fields == nil || len(fields) != 0 {
		t.Fatalf("no form: %v %v", fields, err)
	}
	srv = newPlatformServer(t, map[string]fakeReply{"GET /api/workflows/request-forms": {status: 422, body: `{"detail":"The request must include a known category"}`}})
	if _, err := arsAt(t, srv.URL).ZSPForm(); err == nil || !strings.Contains(err.Error(), "known category") {
		t.Fatalf("error: %v", err)
	}
}

func TestNormalizeStatus(t *testing.T) {
	for in, want := range map[string]string{
		"Waiting": StatusPending, "Pending": StatusPending, "Partially confirmed": StatusPending, "Confirmed": StatusApproved,
		"Approved": StatusApproved, "Rejected": StatusRejected, "Expired": StatusExpired, "Deleted": StatusCanceled,
		"Canceled": StatusCanceled, "Invalid": StatusFailed, "": StatusUnknown, "42": StatusUnknown,
		// A negated approval word is no approval.
		"Not approved": StatusUnknown, "NOT_APPROVED": StatusUnknown, "Unconfirmed": StatusUnknown,
		"Unapproved": StatusUnknown, "Inactive": StatusUnknown, "Non-granted": StatusUnknown,
		"No approval": StatusUnknown, "Disapproved": StatusRejected, "Granted": StatusApproved, "Active": StatusApproved,
	} {
		if got := normalizeStatus(in); got != want {
			t.Errorf("%q: %s, want %s", in, got, want)
		}
	}
}

// Request IDs come escaped; one that is not a valid escape is kept as is.
func TestVaultRouteID(t *testing.T) {
	for in, want := range map[string]string{
		"Safe_1": "Safe_1", "Windows%20Domain%20Admins_112": "Windows Domain Admins_112",
		"100%_1": "100%_1", "50%2_3": "50%2_3", "%": "%",
	} {
		if got := vaultRouteID(in); got != want {
			t.Errorf("vaultRouteID(%q) = %q, want %q", in, got, want)
		}
	}
}

// The time zone of a ZSP request applies (the zone database is embedded, so
// this holds on Windows machines without one too).
func TestZSPTimeZone(t *testing.T) {
	got := zspTime("2026-12-08", "08:00", "Europe/Paris", "00:00")
	if want := time.Date(2026, 12, 8, 7, 0, 0, 0, time.UTC); !got.Equal(want) {
		t.Fatalf("Europe/Paris: %v, want %v", got, want)
	}
	if got.Location().String() != "Europe/Paris" {
		t.Fatalf("location %v", got.Location())
	}
	summer := zspTime("2026-07-01", "", "Europe/Paris", "23:59")
	if want := time.Date(2026, 7, 1, 21, 59, 0, 0, time.UTC); !summer.Equal(want) {
		t.Fatalf("summer time: %v, want %v", summer, want)
	}
	if gmt := zspTime("2026-12-08", "08:00", "GMT", ""); !gmt.Equal(time.Date(2026, 12, 8, 8, 0, 0, 0, time.UTC)) {
		t.Fatalf("GMT: %v", gmt)
	}
	if unknown := zspTime("2026-12-08", "08:00", "Nowhere/Land", ""); !unknown.Equal(time.Date(2026, 12, 8, 8, 0, 0, 0, time.UTC)) {
		t.Fatalf("unknown zone: %v", unknown)
	}
}

func TestParseTime(t *testing.T) {
	ref := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	for _, v := range []any{float64(ref.Unix()), float64(ref.UnixMilli()), "1796720400", "2026-12-08T09:00:00Z", "2026-12-08T10:00:00+01:00", "2026-12-08T09:00:00", "/Date(1796720400000)/"} {
		if got := parseTime(v); !got.Equal(ref) {
			t.Errorf("%v: %v", v, got)
		}
	}
	for _, v := range []any{nil, "", "soon", float64(0), map[string]any{}} {
		if got := parseTime(v); !got.IsZero() {
			t.Errorf("%v: %v", v, got)
		}
	}
}

func TestTicketingSystems(t *testing.T) {
	a := Asset{}.withWorkflow(map[string]interface{}{
		"ticketing_systems": []interface{}{"ServiceNow", map[string]interface{}{"name": "Jira"}, "ServiceNow", nil},
	})
	if strings.Join(a.TicketingSystems, ",") != "ServiceNow,Jira" {
		t.Fatalf("%v", a.TicketingSystems)
	}
	if got := ticketingSystems(nil); got != nil {
		t.Fatalf("%v", got)
	}
	if got := ticketingSystems("A, B"); strings.Join(got, ",") != "A,B" {
		t.Fatalf("%v", got)
	}
}

// A request ID with a space reaches the vault escaped once: the SDK's client
// escapes the route's segments itself (it was escaped twice: 404).
func TestCancelVaultEscapesOnce(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Method + " " + r.URL.EscapedPath()
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	cl := common.NewSimpleIdsecClient(srv.URL)
	a := &Access{vault: func() (restClient, error) { return cl, nil }}
	if err := a.CancelVault("Windows Domain Admins_12"); err != nil {
		t.Fatal(err)
	}
	if want := "DELETE /PasswordVault/API/MyRequests/Windows%20Domain%20Admins_12"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	// The vault's IDs come escaped already: not escaped a second time.
	if err := a.CancelVault("Windows%20Domain%20Admins_112"); err != nil {
		t.Fatal(err)
	}
	if want := "DELETE /PasswordVault/API/MyRequests/Windows%20Domain%20Admins_112"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	// An escaped "/" stays refused.
	if err := a.CancelVault("a%2Fb_1"); err == nil {
		t.Fatal("escaped slash accepted")
	}
}

func TestBareStatusNamesTheRequest(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()
	cl := common.NewSimpleIdsecClient(srv.URL)
	a := &Access{vault: func() (restClient, error) { return cl, nil }}
	err := a.CancelVault("Safe A_3")
	if err == nil || !strings.Contains(err.Error(), "HTTP 404 (DELETE /PasswordVault/API/MyRequests/Safe%20A_3)") {
		t.Fatalf("got %v", err)
	}
}
