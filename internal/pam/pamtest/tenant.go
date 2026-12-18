package pamtest

import (
	"net/http"
	"strings"
	"sync"
	"time"

	jwt "github.com/golang-jwt/jwt/v5"
)

// Handler overrides a route of a tenant's service: it answers and returns
// true, or returns false to let the default answer (after looking at the
// request, or waiting on the test).
type Handler func(w http.ResponseWriter, r *http.Request) bool

// Mechanism is an MFA mechanism of the identity service.
type Mechanism struct {
	Name       string // UP, OTP, OATH, SMS, EMAIL, PF, SQ, U2F, QR…
	ID         string // MechanismId
	AnswerType string // Text, StartOob, StartTextOob
	Prompt     string // PromptMechChosen
}

// Common mechanisms.
var (
	MechPush = Mechanism{Name: "OTP", ID: "m-push", AnswerType: "StartTextOob", Prompt: "Approve on your phone"}
	MechOATH = Mechanism{Name: "OATH", ID: "m-oath", AnswerType: "Text", Prompt: "Code"}
	MechSMS  = Mechanism{Name: "SMS", ID: "m-sms", AnswerType: "StartTextOob", Prompt: "Code sent by SMS"}
	MechU2F  = Mechanism{Name: "U2F", ID: "m-u2f", AnswerType: "StartOob", Prompt: "Security key"}
	MechFIDO = Mechanism{Name: "FIDO2", ID: "m-fido", AnswerType: "StartOob", Prompt: "Passkey"}
	MechQR   = Mechanism{Name: "QR", ID: "m-qr", AnswerType: "StartOob", Prompt: "Scan"}
)

// Identity is the behaviour of a tenant's identity service.
type Identity struct {
	Password string      // answer of the password mechanism (UP)
	MFA      []Mechanism // mechanisms of the challenge after the password (none: password only)
	// PushPolls is how many polls of an out-of-band mechanism answer
	// "pending" before it is approved.
	PushPolls int
	Code      string // code accepted by the Text and StartTextOob mechanisms
	// ExpiredPassword: a RESET challenge follows the right password until a
	// new one is chosen; ExpiredTwice asks for a second change too.
	ExpiredPassword bool
	ExpiredTwice    bool
	PasswordHint    string
	// IdP: the sign-in starts with a redirection to an external IdP, whose
	// session completes after IdPPolls polls; with IdPPin the user types the
	// PIN shown by the IdP instead.
	IdP      bool
	IdPPin   string
	IdPPolls int
	// RefuseRefresh: OAuth2/RefreshPlatformToken fails (the PAM session is over).
	RefuseRefresh bool
}

// Secrets are the MFA caching secrets of the SSO service.
type Secrets struct {
	RDPPassword string // DPA-RDP
	DBPassword  string // DPA-DB
	SSHKey      string // OpenSSH private key
	RDPFile     string // text of the generated .rdp file
	WalletPEM   []byte // Oracle PEM wallet (ewallet.pem)
	WalletZip   []byte // Oracle SSO wallet (ZIP)
}

// Tenant is the state of one tenant of the platform; change its fields with
// Update (or before the first request).
type Tenant struct {
	p         *Platform
	Subdomain string
	TenantID  string
	User      string // unique_name of the tokens

	mu sync.Mutex
	// Identity
	Identity      Identity
	TokenLifetime time.Duration // lifetime of the platform tokens (default 15 minutes)
	sessions      map[string]*authSession
	nextSession   int
	tokens        map[string]bool // platform tokens accepted (not revoked)
	refreshToken  string
	issued        int
	refreshes     int
	newPasswords  []string
	// Portal: the assets as the portal sends them (camelCase JSON objects).
	Assets   []map[string]any
	PageSize int // assets per page (default and maximum 50)
	// SSO
	Secrets Secrets
	// Vault
	Accounts         map[string]string // ExtendedAccounts/{id} → JSON answer
	TargetPlatforms  []map[string]any  // the vault's target platforms
	PlatformSessions map[int]string    // platform numeric ID → PrivilegedSessionManagement JSON
	GatewayURL       string            // PSMGWURL of the PSMConnect answers
	VaultRequests    []map[string]any  // MyRequests
	nextVaultRequest int
	// ARS
	ZSPRequests  []map[string]any // access requests (snake_case JSON objects)
	RequestForms string           // request-forms JSON answer
	nextZSP      int
	// Connector management
	Networks        []map[string]any
	Pools           []map[string]any
	NetworkPageSize int // resources per page (default 2: pages followed)

	overrides map[string]Handler // "service METHOD /path" (path lower case)
	prefixes  map[string]Handler // "service METHOD /prefix" overrides of every path under it
}

type authSession struct {
	stage     string // "password", "reset", "mfa"
	polls     int
	resets    int
	restarted bool
}

// AddTenant registers a tenant (user user@<subdomain>, password "secret",
// password only) and returns it; an existing tenant of that subdomain is
// replaced, and the calls recorded for it forgotten.
func (p *Platform) AddTenant(subdomain string) *Tenant {
	t := &Tenant{
		p:         p,
		Subdomain: subdomain,
		TenantID:  "T-" + subdomain,
		User:      "alice@" + subdomain + "." + p.Domain,
		Identity:  Identity{Password: "secret", Code: "123456"},
		sessions:  map[string]*authSession{},
		tokens:    map[string]bool{},
		Secrets: Secrets{
			RDPPassword: "rdp-secret-" + subdomain,
			DBPassword:  "db-secret-" + subdomain,
			SSHKey:      "-----BEGIN OPENSSH PRIVATE KEY-----\nfake-" + subdomain + "\n-----END OPENSSH PRIVATE KEY-----\n",
			RDPFile:     "full address:s:" + subdomain + ".rdp." + p.Domain + ":443\nusername:s:alice\n",
		},
		Accounts:         map[string]string{},
		PlatformSessions: map[int]string{},
		GatewayURL:       "https://" + subdomain + "." + ServiceGateway + "." + p.Domain + "/guac/direct",
		overrides:        map[string]Handler{},
		prefixes:         map[string]Handler{},
	}
	p.mu.Lock()
	p.tenants[subdomain] = t
	p.forgetCallsLocked(subdomain)
	p.mu.Unlock()
	return t
}

// Update changes the tenant's state under its lock.
func (t *Tenant) Update(fn func(t *Tenant)) {
	t.mu.Lock()
	defer t.mu.Unlock()
	fn(t)
}

// IdentityURL is the URL of the tenant's identity service.
func (t *Tenant) IdentityURL() string { return t.p.URL(t.Subdomain, ServiceIdentity) }

// On overrides a route of a service ("GET", "/api/assets"); nil removes it.
func (t *Tenant) On(service, method, path string, h Handler) {
	t.mu.Lock()
	defer t.mu.Unlock()
	key := service + " " + method + " " + strings.ToLower(path)
	if h == nil {
		delete(t.overrides, key)
		return
	}
	t.overrides[key] = h
}

// OnPrefix overrides every route of a service under a path prefix; nil removes it.
func (t *Tenant) OnPrefix(service, method, prefix string, h Handler) {
	t.mu.Lock()
	defer t.mu.Unlock()
	key := service + " " + method + " " + strings.ToLower(prefix)
	if h == nil {
		delete(t.prefixes, key)
		return
	}
	t.prefixes[key] = h
}

// Calls returns the requests received by one service of the tenant ("" = all).
func (t *Tenant) Calls(service string) []Call { return t.p.Calls(t.Subdomain, service) }

// Refreshes is the number of platform token refreshes served.
func (t *Tenant) Refreshes() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.refreshes
}

// NewPasswords are the passwords chosen through RESET, in order.
func (t *Tenant) NewPasswords() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]string(nil), t.newPasswords...)
}

// RevokeTokens makes the platform refuse (401) every token issued so far:
// the SDK then refreshes it.
func (t *Tenant) RevokeTokens() {
	t.mu.Lock()
	t.tokens = map[string]bool{}
	t.mu.Unlock()
}

// Token issues a platform token and a refresh token for the tenant's user,
// as a sign-in would (for tests that skip the identity dialog).
func (t *Tenant) Token() (token, refresh string, lifetime int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.issueLocked()
}

func (t *Tenant) lifetimeLocked() time.Duration {
	if t.TokenLifetime > 0 {
		return t.TokenLifetime
	}
	return 15 * time.Minute
}

// issueLocked signs a new platform token (claims of the real ones) and
// rotates the refresh token.
func (t *Tenant) issueLocked() (string, string, int) {
	t.issued++
	life := t.lifetimeLocked()
	now := time.Now()
	tok, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"unique_name":     t.User,
		"subdomain":       t.Subdomain,
		"platform_domain": t.p.Domain,
		"tenant_id":       t.TenantID,
		"iat":             now.Unix(),
		"exp":             now.Add(life).Unix(),
		"jti":             sprintf("%s-%d", t.Subdomain, t.issued),
	}).SignedString(t.p.signKey)
	if err != nil {
		panic(err)
	}
	t.tokens[tok] = true
	t.refreshToken = sprintf("refresh-%s-%d", t.Subdomain, t.issued)
	return tok, t.refreshToken, int(life / time.Second)
}

// authorized tells whether a request carries a valid, unrevoked platform token.
func (t *Tenant) authorized(r *http.Request) bool {
	raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		return false
	}
	parsed, err := jwt.Parse(raw, func(*jwt.Token) (any, error) { return t.p.signKey, nil }, jwt.WithValidMethods([]string{"HS256"}))
	if err != nil || !parsed.Valid {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.tokens[raw]
}

// serve answers a request of one of the tenant's services: an override,
// else the default service.
func (t *Tenant) serve(service string, w http.ResponseWriter, r *http.Request, body []byte) {
	key := service + " " + r.Method + " " + strings.ToLower(r.URL.Path)
	t.mu.Lock()
	h := t.overrides[key]
	if h == nil {
		best := ""
		for k, ph := range t.prefixes {
			if strings.HasPrefix(key, k) && len(k) > len(best) {
				best, h = k, ph
			}
		}
	}
	t.mu.Unlock()
	if h != nil && h(w, r) {
		return
	}
	if service == ServiceIdentity {
		t.serveIdentity(w, r, body)
		return
	}
	if !t.authorized(r) {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"message": "Unauthorized"})
		return
	}
	switch service {
	case ServicePortal:
		t.servePortal(w, r)
	case ServiceSSO:
		t.serveSSO(w, r, body)
	case ServiceVault:
		t.serveVault(w, r, body)
	case ServiceARS:
		t.serveARS(w, r, body)
	case ServiceConnectors:
		t.serveConnectors(w, r)
	default:
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "unknown service " + service})
	}
}
