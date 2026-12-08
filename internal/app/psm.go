package app

import (
	"runtime"
	"strings"
	"time"

	"privsock/internal/i18n"
	"privsock/internal/launch"
	"privsock/internal/pam"
)

// PSM connections (vaulted accounts) open in a tab of the application: the
// vault's HTML5 gateway in a sandboxed iframe, which posts the one-time
// request token once. There is no direct PSM connection (the RDP file of a
// platform without gateway is refused). See AGENTS.md, "PSM connections".

// psmConnector opens PSM connections: a *pam.Client, a fake in the tests.
type psmConnector interface {
	PSMConnect(req pam.PSMRequest) (*pam.PSMConnection, error)
	// PSMComponents lists the connection components enabled on a target
	// platform of the vault (error: unknown, the configured one is used).
	PSMComponents(platform string) ([]string, error)
}

var (
	// psmSource returns the PSM connector of a tenant's client.
	psmSource = func(c *pam.Client) psmConnector { return c }
	// probeFraming asks the gateway whether the application may frame it.
	probeFraming = pam.ProbeFraming
	// openWithSystem opens the browser fallback page (replaced in the tests).
	openWithSystem = launch.OpenWithSystem
)

// psmTicketTTL is how long the token of a gateway that refuses frames is
// kept for "Open in browser" (the vault's tokens are short-lived anyway).
const psmTicketTTL = 5 * time.Minute

// psmTicket is a gateway request kept in memory for the browser fallback.
type psmTicket struct {
	name, url, request string
	expires            time.Time
}

// appOrigin is the origin of the application's pages in its webview (Wails'
// asset server): the ancestor a gateway page must accept to be framed.
func appOrigin() string {
	if runtime.GOOS == "windows" {
		return "http://wails.localhost"
	}
	return "wails://localhost"
}

// ConnectPSM opens a vaulted account through PSM in the tab tabID: the
// vault's HTML5 gateway, shown in the tab (action "psm-tab"). reason is the
// justification asked when the asset requires one.
func (a *App) ConnectPSM(tabID, id, reason string) (ConnectResult, error) {
	return a.ConnectPSMTicket(tabID, id, reason, "", "")
}

// ConnectPSMTicket is ConnectPSM with a ticket of one of the asset's
// ticketing systems (Connection.TicketingSystems), when the platform asks for one.
//
// The gateway URL must be https, under the tenant's platform domain or the
// vault host's domain. The gateway is then asked (without the token) whether
// it lets the application frame its pages: if so the token goes to the tab,
// once, and is not kept here; otherwise it stays in memory for
// PSMOpenInBrowser (Framed false). Stages: credentials around PSMConnect,
// gateway once the gateway data is checked; the tab reports done when the
// gateway page has loaded.
func (a *App) ConnectPSMTicket(tabID, id, reason, ticketingSystem, ticketID string) (res ConnectResult, err error) {
	c, err := a.findConnection(id)
	if err != nil {
		return ConnectResult{}, err
	}
	st := a.stages(tabID, c.ID)
	defer func() { st.fail(err) }()
	accountID := vaultedAccountID(c)
	if accountID == "" {
		return ConnectResult{}, i18n.Error("pam.psm_vaulted_only")
	}
	client, claims, err := a.session(c)
	if err != nil {
		return ConnectResult{}, err
	}
	s := a.store.Settings()
	configured := s.PSMComponentRDP
	if c.Protocol == protoSSH {
		configured = s.PSMComponentSSH
	}
	a.psmPending.Delete(tabID)
	st.stage(stageCredentials)
	// The component must be one the account's platform enables (otherwise
	// "EPVWA093E Failed to get the relevant connection component"): the
	// configured one if enabled there, else one of the protocol.
	src := psmSource(client)
	enabled, _ := src.PSMComponents(c.PlatformID)
	component := pam.ChoosePSMComponent(c.Protocol, configured, enabled)
	conn, err := src.PSMConnect(pam.PSMRequest{AccountID: accountID, ConnectionComponent: component, Reason: strings.TrimSpace(reason),
		TicketingSystem: strings.TrimSpace(ticketingSystem), TicketID: strings.TrimSpace(ticketID)})
	if err != nil {
		if strings.Contains(err.Error(), "EPVWA093E") {
			list := strings.Join(enabled, ", ")
			if list == "" {
				list = "—"
			}
			return ConnectResult{}, i18n.Errorf("pam.psm_component_unavailable", component, c.PlatformID, list)
		}
		return ConnectResult{}, err
	}
	if err := pam.CheckGatewayURL(conn.GatewayURL, claims.PlatformDomain, conn.VaultHost); err != nil {
		return ConnectResult{}, i18n.Errorf("pam.psm_failed", err)
	}
	_ = a.store.Touch(id)
	st.stage(stageGateway)
	res = ConnectResult{Action: "psm-tab", URL: conn.GatewayURL, SessionID: tabID, Name: c.Name}
	if framed, _ := probeFraming(conn.GatewayURL, appOrigin()); framed {
		res.Framed, res.GatewayRequest = true, conn.GatewayRequest
		return res, nil
	}
	a.prunePSMTickets()
	a.psmPending.Store(tabID, psmTicket{name: c.Name, url: conn.GatewayURL, request: conn.GatewayRequest, expires: time.Now().Add(psmTicketTTL)})
	return res, nil
}

// PSMOpenInBrowser opens the PSM session of a tab whose gateway refuses to be
// framed in the default browser, from a private temporary page that posts the
// one-time request (0600, removed after 2 minutes). The request is used once.
func (a *App) PSMOpenInBrowser(tabID string) error {
	v, ok := a.psmPending.LoadAndDelete(tabID)
	t, _ := v.(psmTicket)
	if !ok || time.Now().After(t.expires) {
		return i18n.Error("app.psm_request_expired")
	}
	page, err := launch.PSMGatewayPage(t.name, t.url, t.request)
	if err != nil {
		return err
	}
	path, err := launch.WriteSecretFile("privsock-psm-*.html", page, 2*time.Minute)
	if err != nil {
		return err
	}
	return openWithSystem(path)
}

// PSMClose forgets the gateway request kept for a PSM tab (the tab closed).
func (a *App) PSMClose(tabID string) { a.psmPending.Delete(tabID) }

// prunePSMTickets drops the expired gateway requests.
func (a *App) prunePSMTickets() {
	now := time.Now()
	a.psmPending.Range(func(k, v any) bool {
		if t, ok := v.(psmTicket); !ok || now.After(t.expires) {
			a.psmPending.Delete(k)
		}
		return true
	})
}
