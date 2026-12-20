package app

import (
	"strings"
	"time"

	"privsock/internal/i18n"
	"privsock/internal/osutil"
	"privsock/internal/pam"
	"privsock/internal/psmwindow"
)

// PSM connections (vaulted accounts) open in a session window of their own
// (internal/psmwindow: a native webview whose main document is the vault's
// HTML5 gateway, separate from the application's), followed by a tab of the
// application. Where there are no session windows, the tab offers the
// browser. There is no direct PSM connection (the RDP file of a platform
// without gateway is refused). See AGENTS.md, "PSM connections".

// psmConnector opens PSM connections: a *pam.Client, a fake in the tests.
type psmConnector interface {
	PSMConnect(req pam.PSMRequest) (*pam.PSMConnection, error)
	// PSMComponents lists the connection components enabled on a target
	// platform of the vault (error: unknown, the configured one is used).
	PSMComponents(platform string) ([]string, error)
	// PlatformToken is the user's current platform token: the gateway
	// refuses (403) a request that does not come with it.
	PlatformToken() (string, error)
}

var (
	// psmSource returns the PSM connector of a tenant's client.
	psmSource = func(c *pam.Client) psmConnector { return c }
	// Session windows (replaced in the tests).
	psmWindowSupported = psmwindow.Supported
	openPSMWindow      = psmwindow.Open
	focusPSMWindow     = psmwindow.Focus
	closePSMWindow     = psmwindow.Close
	// openWithSystem opens the browser fallback page, and the .rdp files
	// when there is no FreeRDP client (replaced in the tests).
	openWithSystem = osutil.OpenWithSystem
)

// psmTicketTTL is how long the request of a tab without session window is
// kept for "Open in browser" (the vault's tokens are short-lived anyway).
const psmTicketTTL = 5 * time.Minute

// psmPageTTL is how long the browser fallback page stays on disk (a variable
// for the tests).
var psmPageTTL = 2 * time.Minute

// psmTicket is a gateway request kept in memory for the browser fallback.
type psmTicket struct {
	name, url, request string
	expires            time.Time
}

// ConnectPSM opens a vaulted account through PSM for the tab tabID: the
// vault's HTML5 gateway, in its session window (action "psm-tab"). reason is the
// justification asked when the asset requires one; component the connection
// component chosen among Connection.PSMComponents ("" = the default).
func (a *App) ConnectPSM(tabID, id, reason, component string) (ConnectResult, error) {
	return a.ConnectPSMTicket(tabID, id, reason, component, "", "", "")
}

// ConnectPSMTicket is ConnectPSM with the machine a domain account logs on
// to (ConnectionDetails.ChooseMachine; "" = its address) and a ticket of one
// of the asset's ticketing systems (Connection.TicketingSystems), when the
// platform asks for one.
//
// The gateway URL must be https, under the tenant's platform domain or the
// vault host's domain. The session window then posts the request with the
// user's platform token (Window true): the request is not kept here. Without
// session windows, it stays in memory for PSMOpenInBrowser (Window false).
// Stages: credentials around PSMConnect, gateway once the gateway data is
// checked, done once the window shows the gateway (without session windows:
// once the request is kept for the browser).
//
// A tab closed meanwhile (PSMClose) gets no window nor kept request.
func (a *App) ConnectPSMTicket(tabID, id, reason, component, machine, ticketingSystem, ticketID string) (res ConnectResult, err error) {
	op := a.beginOpen(tabID)
	defer a.endOpen(op)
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
	if machine, err = a.checkMachine(c, machine); err != nil {
		return ConnectResult{}, err
	}
	a.psmPending.Delete(tabID)
	st.stage(stageCredentials)
	// The component must be one the account enables (otherwise "EPVWA093E
	// Failed to get the relevant connection component"): the vault's list for
	// the user (ConnectionDetails, its default first), else the portal's, else
	// the platform's (looked up).
	src := psmSource(client)
	enabled := c.PSMComponents
	if len(enabled) == 0 {
		list, _ := src.PSMComponents(c.PlatformID)
		enabled = pam.SessionComponents(list)
	}
	configured := a.psmConfigured(c.Protocol)
	if c.psmFromVault && len(enabled) > 0 {
		configured = enabled[0] // the vault's default for the account
	}
	component = pickPSMComponent(strings.TrimSpace(component), c.Protocol, configured, enabled)
	conn, err := src.PSMConnect(pam.PSMRequest{AccountID: accountID, ConnectionComponent: component, Reason: strings.TrimSpace(reason),
		TicketingSystem: strings.TrimSpace(ticketingSystem), TicketID: strings.TrimSpace(ticketID), RemoteMachine: machine})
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
	st.stage(stageGateway)
	res = ConnectResult{Action: "psm-tab", URL: conn.GatewayURL, SessionID: tabID, Name: c.Name}
	title := c.Name + " (PSM)"
	if machine != "" {
		title = machine + " (" + c.Name + ", PSM)"
	}
	if psmWindowSupported {
		token, err := src.PlatformToken()
		if err != nil {
			return ConnectResult{}, err
		}
		if a.openClosed(op) {
			return ConnectResult{}, errTabClosed()
		}
		if err := openPSMWindow(psmwindow.Session{ID: tabID, Title: title, URL: conn.GatewayURL,
			Request: conn.GatewayRequest, Bearer: token, Cookies: portalCookies(claims, token), Proxy: relayAddr()}); err != nil {
			return ConnectResult{}, i18n.Errorf("pam.psm_failed", err)
		}
		if !a.keepOpened(op, func() { a.psmOpen.Store(tabID, struct{}{}) }) {
			// Closed while the window opened: PSMClose found none yet.
			closePSMWindow(tabID)
			return ConnectResult{}, errTabClosed()
		}
		_ = a.store.Touch(id)
		st.stage(stageDone)
		res.Window = true
		return res, nil
	}
	a.prunePSMTickets()
	ticket := psmTicket{name: c.Name, url: conn.GatewayURL, request: conn.GatewayRequest, expires: time.Now().Add(psmTicketTTL)}
	if !a.keepOpened(op, func() { a.psmPending.Store(tabID, ticket) }) {
		return ConnectResult{}, errTabClosed()
	}
	_ = a.store.Touch(id)
	st.stage(stageDone)
	return res, nil
}

// psmConfigured is the component configured for a protocol (Settings →
// RDP → Advanced): the SSH one for SSH, the RDP one otherwise.
func (a *App) psmConfigured(protocol string) string {
	s := a.store.Settings()
	if protocol == protoSSH {
		return s.PSMComponentSSH
	}
	return s.PSMComponentRDP
}

// pickPSMComponent is the component asked when the account enables it (or
// when the enabled ones are unknown), else the default (ChoosePSMComponent):
// a remembered choice the administrator has since removed falls back.
func pickPSMComponent(asked, protocol, configured string, enabled []string) string {
	if asked != "" {
		if len(enabled) == 0 {
			return asked
		}
		for _, cc := range enabled {
			if strings.EqualFold(cc, asked) {
				return cc
			}
		}
	}
	return pam.ChoosePSMComponent(protocol, configured, enabled)
}

// portalCookies are the session cookies a browser signed in to the portal
// sends to the gateway (the gateway takes the request with them, checked on
// the demo tenant): the platform token, signed in, the tenant.
func portalCookies(claims *pam.Claims, token string) []psmwindow.Cookie {
	if claims == nil || claims.TenantID == "" {
		return nil
	}
	cs := []psmwindow.Cookie{{Name: "idToken-" + claims.TenantID, Value: token}, {Name: "loggedIn-" + claims.TenantID, Value: "true"}}
	if claims.Subdomain != "" {
		cs = append(cs, psmwindow.Cookie{Name: "tenantSubdomain", Value: claims.Subdomain})
	}
	return cs
}

// PSMOpenInBrowser opens the PSM session of a tab without session window in
// the default browser (the gateway takes it when the browser is signed in to
// the portal), from a private temporary page that posts the
// one-time request (0600, removed after 2 minutes). The request is used once.
func (a *App) PSMOpenInBrowser(tabID string) error {
	v, ok := a.psmPending.LoadAndDelete(tabID)
	t, _ := v.(psmTicket)
	if !ok || time.Now().After(t.expires) {
		return i18n.Error("app.psm_request_expired")
	}
	page, err := psmwindow.BrowserPage(t.name, t.url, t.request)
	if err != nil {
		return err
	}
	path, err := osutil.WriteSecretFile("privsock-psm-*.html", page, psmPageTTL)
	if err != nil {
		return err
	}
	return openWithSystem(path)
}

// PSMClose ends the PSM session of a tab (the tab closed): its window
// closes, the gateway request kept for the browser is forgotten; a tab still
// connecting gets neither (ConnectPSMTicket).
func (a *App) PSMClose(tabID string) {
	a.markClosed(tabID)
	a.psmPending.Delete(tabID)
	a.psmOpen.Delete(tabID)
	closePSMWindow(tabID)
}

// closeAllPSM closes every PSM session window and forgets the gateway
// requests kept for the browser.
func (a *App) closeAllPSM() {
	a.psmPending.Clear()
	a.psmOpen.Range(func(k, _ any) bool {
		a.psmOpen.Delete(k)
		closePSMWindow(k.(string))
		return true
	})
}

// PSMFocus brings the session window of a tab to the front: false when it is
// closed.
func (a *App) PSMFocus(tabID string) bool { return focusPSMWindow(tabID) }

// psmWindowClosed: the user (or the gateway) closed the session window of a
// tab: the tab shows it.
func (a *App) psmWindowClosed(tabID string) {
	a.psmOpen.Delete(tabID)
	a.emit("psm:closed", tabID)
}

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
