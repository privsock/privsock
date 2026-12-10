package pam

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/cyberark/idsec-sdk-golang/pkg/services/pcloud/accounts"

	"privsock/internal/i18n"
)

// PSM connections: the vault opens the session on a PSM server and returns
// the data of the HTML5 gateway (a URL and a one-time request token, posted
// by a browser). The vault picks the connection method from the request's
// Accept header (the convention of its REST clients): "* / *" asks for the
// HTML5 gateway. Without a configured gateway it answers with an .rdp file to
// the PSM server whatever the header: the application does not use it (no
// direct PSM connection) and reports that the platform has no gateway.

const psmConnectRoute = "/PasswordVault/API/Accounts/%s/PSMConnect"

// PSMRequest is a PSM connection to a vaulted account.
type PSMRequest struct {
	AccountID           string // vaulted account ID ("<safe>_<account>")
	ConnectionComponent string // PSM-RDP, PSM-SSH…
	Reason              string // justification, when the platform asks for one
	TicketingSystem     string
	TicketID            string
	// RemoteMachine the session logs on to, for an account that can log on
	// to several (a domain account): the connection parameter PSMRemoteMachine,
	// the "address" field of the portal's connection dialog.
	RemoteMachine string
}

// PSMConnection is what the vault returned: the HTML5 gateway data.
type PSMConnection struct {
	GatewayURL     string // where the browser posts…
	GatewayRequest string // …this one-time token (form field PSMGWRequest): never logged
	VaultHost      string // host name of the vault that answered (gateway URL check)
}

// poster is the HTTP POST of the platform client (the SDK's ISP client).
type poster interface {
	Post(ctx context.Context, route string, body interface{}) (*http.Response, error)
	SetHeader(key, value string)
}

// PSMConnect opens a PSM connection to a vaulted account.
func (c *Client) PSMConnect(req PSMRequest) (*PSMConnection, error) {
	if _, err := c.currentToken(); err != nil {
		return nil, err
	}
	// A new vault client per call: the Accept header is set on it.
	vault, err := accounts.NewIdsecPCloudAccountsService(c.isp)
	if err != nil {
		return nil, i18n.Errorf("pam.psm_failed", err)
	}
	isp := vault.ISPClient()
	conn, err := psmConnect(isp, req)
	if err != nil {
		return nil, err
	}
	if u, err := url.Parse(isp.BaseURL); err == nil {
		conn.VaultHost = u.Hostname()
	}
	return conn, nil
}

func psmConnect(p poster, req PSMRequest) (*PSMConnection, error) {
	if req.AccountID == "" || strings.ContainsAny(req.AccountID, "/?#") {
		return nil, i18n.Error("pam.psm_vaulted_only")
	}
	p.SetHeader("Accept", "* / *")
	body := map[string]any{"ConnectionComponent": req.ConnectionComponent}
	if req.RemoteMachine != "" {
		if !ValidMachine(req.RemoteMachine) {
			return nil, i18n.Error("pam.invalid_machine")
		}
		body["ConnectionParams"] = map[string]any{"PSMRemoteMachine": map[string]any{"value": req.RemoteMachine, "ShouldSave": false}}
	}
	if req.Reason != "" {
		body["reason"] = req.Reason
	}
	if req.TicketID != "" {
		body["TicketingSystemName"], body["TicketId"] = req.TicketingSystem, req.TicketID
	}
	resp, err := p.Post(context.Background(), fmt.Sprintf(psmConnectRoute, req.AccountID), body)
	if err != nil {
		return nil, i18n.Errorf("pam.psm_failed", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, i18n.Errorf("pam.psm_failed", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, i18n.Errorf("pam.psm_failed", vaultError(resp.StatusCode, data))
	}
	if strings.Contains(resp.Header.Get("Content-Type"), "json") {
		var gw map[string]any
		if json.Unmarshal(data, &gw) == nil {
			out := &PSMConnection{}
			for k, v := range gw {
				s, _ := v.(string)
				switch strings.ToLower(k) {
				case "psmgwurl":
					out.GatewayURL = s
				case "psmgwrequest":
					out.GatewayRequest = s
				}
			}
			if out.GatewayURL != "" && out.GatewayRequest != "" {
				if u, err := url.Parse(out.GatewayURL); err != nil || u.Scheme != "https" || u.Host == "" {
					return nil, i18n.Errorf("pam.psm_failed", i18n.T("pam.psm_invalid_gateway_url"))
				}
				return out, nil
			}
		}
		// "null": the RDP file cannot be sent as JSON.
		return nil, i18n.Error("pam.psm_no_connection_data")
	}
	if strings.Contains(string(data), "full address:") {
		// The RDP file to the PSM server: no HTML5 gateway on the platform.
		return nil, i18n.Error("pam.psm_no_html5_gateway")
	}
	return nil, i18n.Error("pam.psm_no_connection_data")
}

// vaultError extracts the message of a vault error ({"ErrorCode","ErrorMessage"}).
func vaultError(status int, data []byte) string {
	var e struct {
		Code    string `json:"ErrorCode"`
		Message string `json:"ErrorMessage"`
		Details string `json:"Details"`
	}
	if json.Unmarshal(data, &e) == nil && e.Message != "" {
		if e.Code != "" {
			return e.Code + ": " + e.Message
		}
		return e.Message
	}
	return i18n.Tf("pam.http_status", status)
}
