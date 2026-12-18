package pamtest

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// The services of a tenant behind the platform token: the access portal,
// SSO (MFA caching secrets), the vault, the access requests service and the
// connector management service. Defaults behave like the platform; the
// tests change the data (Tenant fields) or override routes (On).

// ---------------------------------------------------------------- portal

// servePortal: GET /api/assets by pages of at most 50 ("limit"), the next
// page asked with the "token" of the previous answer's "nextToken".
func (t *Tenant) servePortal(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet || !strings.EqualFold(r.URL.Path, "/api/assets") {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "not found"})
		return
	}
	q := r.URL.Query()
	limit := 1000
	if l := q.Get("limit"); l != "" {
		limit, _ = strconv.Atoi(l)
	}
	if limit > 50 || limit <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": "400", "description": "The provided input doesn't match the expected schema"})
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.PageSize > 0 && t.PageSize < limit {
		limit = t.PageSize
	}
	offset := 0
	if tok := q.Get("token"); tok != "" {
		n, err := strconv.Atoi(strings.TrimPrefix(tok, "p"))
		if err != nil || !strings.HasPrefix(tok, "p") {
			writeJSON(w, http.StatusBadRequest, map[string]any{"description": "invalid token"})
			return
		}
		offset = n
	}
	end := min(offset+limit, len(t.Assets))
	page := []map[string]any{}
	if offset < end {
		page = t.Assets[offset:end]
	}
	out := map[string]any{"diagnostics": map[string]any{"status": "success"}, "assets": page}
	if end < len(t.Assets) {
		out["nextToken"] = sprintf("p%d", end)
	}
	writeJSON(w, http.StatusOK, out)
}

// AssetPage is the page number (1 for the first) a portal request asks for,
// with the tenant's page size (for overrides failing at a page).
func (t *Tenant) AssetPage(r *http.Request) int {
	tok := r.URL.Query().Get("token")
	if tok == "" {
		return 1
	}
	n, _ := strconv.Atoi(strings.TrimPrefix(tok, "p"))
	t.mu.Lock()
	size := t.PageSize
	t.mu.Unlock()
	if size <= 0 || size > 50 {
		size = 50
	}
	return n/size + 1
}

// ---------------------------------------------------------------- SSO

func (t *Tenant) serveSSO(w http.ResponseWriter, r *http.Request, body []byte) {
	t.mu.Lock()
	sec := t.Secrets
	t.mu.Unlock()
	switch {
	case r.Method == http.MethodGet && strings.EqualFold(r.URL.Path, "/api/ssh/sso/key"):
		w.Header().Set("Content-Type", "text/plain")
		_, _ = io.WriteString(w, sec.SSHKey)
	case r.Method == http.MethodPost && strings.EqualFold(r.URL.Path, "/api/adb/sso/acquire"):
		var req struct {
			TokenType  string         `json:"token_type"`
			Service    string         `json:"service"`
			Parameters map[string]any `json:"token_parameters"`
		}
		_ = json.Unmarshal(body, &req)
		token := map[string]any{}
		switch req.TokenType {
		case "password":
			switch req.Service {
			case "DPA-RDP":
				token["key"] = sec.RDPPassword
			case "DPA-DB":
				token["key"] = sec.DBPassword
			default:
				writeJSON(w, http.StatusBadRequest, map[string]any{"message": "unknown service " + req.Service})
				return
			}
		case "rdp_file":
			token["text"] = sec.RDPFile
		case "oracle_wallet":
			if wt, _ := req.Parameters["walletType"].(string); wt == "PEM" {
				token["pem_wallet"] = base64.StdEncoding.EncodeToString(sec.WalletPEM)
			} else {
				token["wallet"] = base64.StdEncoding.EncodeToString(sec.WalletZip)
			}
		default:
			writeJSON(w, http.StatusBadRequest, map[string]any{"message": "unknown token type"})
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{"token": token, "metadata": map[string]any{}})
	default:
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "not found"})
	}
}

// ---------------------------------------------------------------- vault

var (
	psmConnectPath  = regexp.MustCompile(`(?i)^/passwordvault/api/accounts/([^/]+)/psmconnect$`)
	extendedPath    = regexp.MustCompile(`(?i)^/passwordvault/api/extendedaccounts/([^/]+)$`)
	platformPSMPath = regexp.MustCompile(`(?i)^/passwordvault/api/platforms/targets/([0-9]+)/privilegedsessionmanagement$`)
	myRequestPath   = regexp.MustCompile(`(?i)^/passwordvault/api/myrequests/([^/]+)$`)
)

func vaultError(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]any{"ErrorCode": code, "ErrorMessage": msg})
}

func (t *Tenant) serveVault(w http.ResponseWriter, r *http.Request, body []byte) {
	path := r.URL.Path
	t.mu.Lock()
	defer t.mu.Unlock()
	switch {
	case r.Method == http.MethodPost && psmConnectPath.MatchString(path):
		id := psmConnectPath.FindStringSubmatch(path)[1]
		if _, ok := t.Accounts[id]; !ok && len(t.Accounts) > 0 {
			vaultError(w, http.StatusNotFound, "PASWS013E", "Account "+id+" was not found")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"PSMGWURL": t.GatewayURL, "PSMGWRequest": "psm-request-" + id})
	case r.Method == http.MethodGet && extendedPath.MatchString(path):
		id, _ := url.PathUnescape(extendedPath.FindStringSubmatch(path)[1])
		js, ok := t.Accounts[id]
		if !ok {
			vaultError(w, http.StatusNotFound, "PASWS013E", "Account "+id+" was not found")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, js)
	case r.Method == http.MethodGet && strings.EqualFold(path, "/passwordvault/api/platforms/targets"):
		list := t.TargetPlatforms
		if list == nil {
			list = []map[string]any{}
		}
		writeJSON(w, http.StatusOK, map[string]any{"Platforms": list, "Total": len(list)})
	case r.Method == http.MethodGet && platformPSMPath.MatchString(path):
		n, _ := strconv.Atoi(platformPSMPath.FindStringSubmatch(path)[1])
		js, ok := t.PlatformSessions[n]
		if !ok {
			vaultError(w, http.StatusNotFound, "PLTWS0002", sprintf("Platform id %d was not found.", n))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, js)
	case strings.EqualFold(path, "/passwordvault/api/myrequests") && r.Method == http.MethodGet:
		list := t.VaultRequests
		if list == nil {
			list = []map[string]any{}
		}
		writeJSON(w, http.StatusOK, map[string]any{"MyRequests": list})
	case strings.EqualFold(path, "/passwordvault/api/myrequests") && r.Method == http.MethodPost:
		var in map[string]any
		_ = json.Unmarshal(body, &in)
		acc, _ := in["accountId"].(string)
		if acc == "" {
			vaultError(w, http.StatusBadRequest, "PASWS167E", "Account is missing")
			return
		}
		t.nextVaultRequest++
		safe, _, _ := strings.Cut(acc, "_")
		// The vault escapes the IDs it returns (safe names with spaces).
		req := map[string]any{
			"RequestID":   url.PathEscape("Safe "+safe) + sprintf("_%d", t.nextVaultRequest),
			"AccountID":   acc,
			"Reason":      in["reason"],
			"Status":      2,
			"StatusTitle": "Waiting",
			"AccessFrom":  in["fromDate"],
			"AccessTo":    in["toDate"],
		}
		t.VaultRequests = append(t.VaultRequests, req)
		writeJSON(w, http.StatusCreated, req)
	case r.Method == http.MethodDelete && myRequestPath.MatchString(path):
		id := myRequestPath.FindStringSubmatch(path)[1]
		for i, req := range t.VaultRequests {
			rid, _ := req["RequestID"].(string)
			if un, err := url.PathUnescape(rid); err == nil && un == id {
				t.VaultRequests = append(t.VaultRequests[:i:i], t.VaultRequests[i+1:]...)
				w.WriteHeader(http.StatusOK)
				return
			}
		}
		vaultError(w, http.StatusNotFound, "PASWS178E", "Request "+id+" was not found")
	default:
		vaultError(w, http.StatusNotFound, "PASWS001E", "not found: "+r.Method+" "+path)
	}
}

// ---------------------------------------------------------------- ARS

var arsCancelPath = regexp.MustCompile(`^/api/workflows/requests/([^/]+)/cancel$`)

func (t *Tenant) serveARS(w http.ResponseWriter, r *http.Request, body []byte) {
	path := r.URL.Path
	t.mu.Lock()
	defer t.mu.Unlock()
	switch {
	case r.Method == http.MethodGet && path == "/api/workflows/requests":
		q := r.URL.Query()
		offset, _ := strconv.Atoi(q.Get("offset"))
		limit, _ := strconv.Atoi(q.Get("limit"))
		if limit <= 0 {
			limit = 100
		}
		end := min(offset+limit, len(t.ZSPRequests))
		items := []map[string]any{}
		if offset < end {
			items = t.ZSPRequests[offset:end]
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": items, "count": len(items), "total_count": len(t.ZSPRequests)})
	case r.Method == http.MethodPost && path == "/api/workflows/requests":
		var in map[string]any
		_ = json.Unmarshal(body, &in)
		t.nextZSP++
		req := map[string]any{
			"request_id":      sprintf("zsp-%d", t.nextZSP),
			"target_category": in["target_category"],
			"request_state":   "PENDING",
			"request_result":  "UNKNOWN",
			"request_details": in["request_details"],
			"created_at":      "2026-12-18T10:00:00Z",
		}
		t.ZSPRequests = append(t.ZSPRequests, req)
		writeJSON(w, http.StatusOK, req)
	case r.Method == http.MethodPost && arsCancelPath.MatchString(path):
		id := arsCancelPath.FindStringSubmatch(path)[1]
		for _, req := range t.ZSPRequests {
			if req["request_id"] == id {
				req["request_state"], req["request_result"] = "FINISHED", "CANCELED"
				writeJSON(w, http.StatusOK, req)
				return
			}
		}
		writeJSON(w, http.StatusNotFound, map[string]any{"detail": "Request not found"})
	case r.Method == http.MethodGet && path == "/api/workflows/request-forms":
		forms := t.RequestForms
		if forms == "" {
			forms = `{"request_forms":[{"target_category":"VM","request_type":"DUAL_CONTROL","request_form":{"questions":[` +
				`{"key":"target_address","required":true,"value_type":"STRING"},{"key":"reason","required":true,"value_type":"TEXT"},` +
				`{"key":"priority","required":false,"value_type":"CHOICE","value_choices":["Low","High"],"default":"Low"},` +
				`{"key":"remote","value_type":"BOOL"}]}}]}`
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, forms)
	default:
		writeJSON(w, http.StatusNotFound, map[string]any{"detail": "Not Found"})
	}
}

// ---------------------------------------------------------------- connector management

// serveConnectors: GET api/pool-service/networks and pools, by pages
// followed with "continuationToken".
func (t *Tenant) serveConnectors(w http.ResponseWriter, r *http.Request) {
	var list []map[string]any
	t.mu.Lock()
	switch strings.ToLower(r.URL.Path) {
	case "/api/pool-service/networks":
		list = t.Networks
	case "/api/pool-service/pools":
		list = t.Pools
	default:
		t.mu.Unlock()
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "not found"})
		return
	}
	size := t.NetworkPageSize
	t.mu.Unlock()
	if size <= 0 {
		size = 2
	}
	offset := 0
	if tok := r.URL.Query().Get("continuationToken"); tok != "" {
		offset, _ = strconv.Atoi(strings.TrimPrefix(tok, "c"))
	}
	end := min(offset+size, len(list))
	page := []map[string]any{}
	if offset < end {
		page = list[offset:end]
	}
	var next any
	if end < len(list) {
		next = sprintf("c%d", end)
	}
	writeJSON(w, http.StatusOK, map[string]any{"resources": page, "page": map[string]any{"pageSize": size, "continuationToken": next}})
}
