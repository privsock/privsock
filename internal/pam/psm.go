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
// either the data of the HTML5 gateway (a URL and a one-time request token,
// posted by a browser) or an .rdp file to the PSM server. The vault picks one
// from the request's Accept header (the convention of its REST clients):
// "* / *" asks for the HTML5 gateway, "application/octet-stream" for the RDP
// file; without a configured gateway it answers with the RDP file anyway.

const psmConnectRoute = "/PasswordVault/API/Accounts/%s/PSMConnect"

// PSMRequest is a PSM connection to a vaulted account.
type PSMRequest struct {
	AccountID           string // vaulted account ID ("<safe>_<account>")
	ConnectionComponent string // PSM-RDP, PSM-SSH…
	Reason              string // justification, when the platform asks for one
	TicketingSystem     string
	TicketID            string
	HTML5               bool // prefer the HTML5 gateway
}

// PSMConnection is what the vault returned: the HTML5 gateway data or an RDP file.
type PSMConnection struct {
	GatewayURL     string // HTML5 gateway: where the browser posts…
	GatewayRequest string // …this one-time token (form field PSMGWRequest)
	RDPFile        []byte // otherwise: .rdp file to the PSM server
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
	return psmConnect(vault.ISPClient(), req)
}

func psmConnect(p poster, req PSMRequest) (*PSMConnection, error) {
	if req.AccountID == "" || strings.ContainsAny(req.AccountID, "/?#") {
		return nil, i18n.Error("pam.psm_vaulted_only")
	}
	accept := "application/octet-stream"
	if req.HTML5 {
		accept = "* / *"
	}
	p.SetHeader("Accept", accept)
	body := map[string]any{"ConnectionComponent": req.ConnectionComponent}
	if req.Reason != "" {
		body["reason"] = req.Reason
	}
	if req.TicketID != "" {
		body["TicketingSystemName"], body["TicketId"] = req.TicketingSystem, req.TicketID
	}
	resp, err := p.Post(context.Background(), fmt.Sprintf(psmConnectRoute, url.PathEscape(req.AccountID)), body)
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
	if !strings.Contains(string(data), "full address:") {
		return nil, i18n.Error("pam.psm_no_connection_data")
	}
	return &PSMConnection{RDPFile: data}, nil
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
