// Package pam talks to the PAM platform, through the vendor SDK where it
// has a service: identity authentication (the MFA dialog of the interface),
// access portal assets, MFA caching secrets (short-lived password, SSH key,
// RDP file, database token, Oracle wallet), PSM connections and their
// components, vault account details, access requests (vault and ARS) and PAM
// networks.
package pam

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	jwt "github.com/golang-jwt/jwt/v5"

	"github.com/cyberark/idsec-sdk-golang/pkg/auth"
	"github.com/cyberark/idsec-sdk-golang/pkg/models"
	authmodels "github.com/cyberark/idsec-sdk-golang/pkg/models/auth"
	commonmodels "github.com/cyberark/idsec-sdk-golang/pkg/models/common"
	"github.com/cyberark/idsec-sdk-golang/pkg/services/access/assets"
	assetsmodels "github.com/cyberark/idsec-sdk-golang/pkg/services/access/assets/models"
	"github.com/cyberark/idsec-sdk-golang/pkg/services/sia/sso"
	ssomodels "github.com/cyberark/idsec-sdk-golang/pkg/services/sia/sso/models"

	"privsock/internal/i18n"
)

// defaultTokenLifetime (seconds) is the platform token's lifetime when the
// identity service does not give it.
const defaultTokenLifetime = 3600

// Claims are the tenant details extracted from the platform token.
type Claims struct {
	UniqueName     string `json:"uniqueName"`
	Subdomain      string `json:"subdomain"`
	PlatformDomain string `json:"platformDomain"`
	TenantID       string `json:"tenantId"`
}

// defaultPlatformDomain is the platform's DNS domain (gateway host names),
// used when the token does not carry it.
const defaultPlatformDomain = "cyberark.cloud"

// Client is an authenticated session on the PAM platform.
type Client struct {
	isp      *auth.IdsecISPAuth
	assets   *assets.IdsecAccessAssetsService
	sso      *sso.IdsecSIASSOService
	username string
	psmCache psmComponentCache // PSM connection components of the vault's platforms
}

// NewClient builds the SDK services from a token obtained by Flow.
func NewClient(res *Result) (*Client, error) {
	lifetime := res.TokenLifetime
	if lifetime == 0 {
		lifetime = defaultTokenLifetime
	}
	metadata := map[string]interface{}{
		"env":     commonmodels.GetDeployEnv(),
		"cookies": base64.StdEncoding.EncodeToString(res.Cookies),
	}
	if c, err := parseClaims(res.Token); err == nil {
		metadata["tenant_id"] = c.TenantID
		metadata["subdomain"] = c.Subdomain
	}

	authProfile := &authmodels.IdsecAuthProfile{
		Username:   res.Username,
		AuthMethod: authmodels.Identity,
		AuthMethodSettings: &authmodels.IdentityIdsecAuthMethodSettings{
			IdentityURL: res.IdentityURL,
		},
	}
	ispAuth := auth.NewIdsecISPAuth(false).(*auth.IdsecISPAuth)
	// The token was obtained interactively by our own GUI flow; publish it in the
	// authenticator exactly like IdsecISPAuth.Authenticate would. Token refreshes
	// (refresh token) are then handled by the SDK itself.
	ispAuth.Token = &authmodels.IdsecToken{
		Token:        res.Token,
		TokenType:    authmodels.JWT,
		Username:     res.Username,
		Endpoint:     res.IdentityURL,
		AuthMethod:   authmodels.Identity,
		ExpiresIn:    commonmodels.IdsecRFC3339Time(time.Now().Add(time.Duration(lifetime) * time.Second)),
		RefreshToken: res.RefreshToken,
		Metadata:     metadata,
	}
	ispAuth.ActiveAuthProfile = authProfile
	ispAuth.ActiveProfile = &models.IdsecProfile{
		ProfileName:  "privsock",
		AuthProfiles: map[string]*authmodels.IdsecAuthProfile{"isp": authProfile},
	}

	assetsService, err := assets.NewIdsecAccessAssetsService(ispAuth)
	if err != nil {
		return nil, i18n.Errorf("pam.access_service", err)
	}
	siaBase, err := ispService(ispAuth, "dpa")
	if err != nil {
		return nil, i18n.Errorf("pam.pam_service", err)
	}
	ssoService, err := sso.NewIdsecSIASSOService(siaBase)
	if err != nil {
		return nil, i18n.Errorf("pam.pam_sso_service", err)
	}
	return &Client{isp: ispAuth, assets: assetsService, sso: ssoService, username: res.Username}, nil
}

func parseClaims(token string) (*Claims, error) {
	parsed, _, err := new(jwt.Parser).ParseUnverified(token, jwt.MapClaims{})
	if err != nil {
		return nil, err
	}
	mc, ok := parsed.Claims.(jwt.MapClaims)
	if !ok {
		return nil, i18n.Error("pam.invalid_token")
	}
	str := func(k string) string {
		v, _ := mc[k].(string)
		return v
	}
	return &Claims{
		UniqueName:     str("unique_name"),
		Subdomain:      str("subdomain"),
		PlatformDomain: str("platform_domain"),
		TenantID:       str("tenant_id"),
	}, nil
}

// currentToken returns a valid token, refreshing it through the SDK when needed.
func (c *Client) currentToken() (string, error) {
	tok, err := c.isp.LoadAuthentication(nil, true)
	if err != nil {
		return "", i18n.Errorf("pam.session_expired_please_sign_in", err)
	}
	if tok == nil {
		return "", i18n.Error("pam.session_expired_please_sign")
	}
	return tok.Token, nil
}

// PlatformToken is the current platform token (the PSM gateway asks for it).
func (c *Client) PlatformToken() (string, error) { return c.currentToken() }

// Renew renews the platform token when it is about to expire (the SDK
// refreshes it with the refresh token within a minute of its expiry; it does
// nothing otherwise). The identity service gives the token's lifetime (about
// 15 minutes seen; defaultTokenLifetime when it gives none); an error means
// the PAM session itself is over (refresh token expired or revoked).
func (c *Client) Renew() error {
	_, err := c.currentToken()
	return err
}

// Claims returns the tenant details of the current session.
func (c *Client) Claims() (*Claims, error) {
	tok, err := c.currentToken()
	if err != nil {
		return nil, err
	}
	claims, err := parseClaims(tok)
	if err != nil {
		return nil, err
	}
	if claims.PlatformDomain == "" {
		claims.PlatformDomain = defaultPlatformDomain
	}
	if claims.UniqueName == "" {
		claims.UniqueName = c.username
	}
	return claims, nil
}

// Username is the identity used to log in.
func (c *Client) Username() string { return c.username }

// ExpiresAt is the expiry of the current platform token.
func (c *Client) ExpiresAt() time.Time {
	if t := c.isp.GetToken(); t != nil {
		return time.Time(t.ExpiresIn)
	}
	return time.Time{}
}

// Asset is a machine returned by the access portal.
type Asset struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Protocol     string `json:"protocol"`
	Address      string `json:"address"`
	TargetUser   string `json:"targetUser"`
	Domain       string `json:"domain"`
	NetworkName  string `json:"networkName"`
	AccessMethod string `json:"accessMethod"`
	PlatformID   string `json:"platformId"`
	PlatformType string `json:"platformType"`
	OsType       string `json:"osType"`
	Favorite     bool   `json:"favorite"`
	LastAccessed string `json:"lastAccessed"`
	Location     string `json:"location"`
	// Access workflow of the asset (from the portal's workflowStatus).
	RequireReason  bool   `json:"requireReason"`  // a justification is required
	ApprovalStatus string `json:"approvalStatus"` // dual control: Not_Required, Pending, Approved…
	// Ticketing systems a ticket ID can be given for (workflowStatus.ticketing_systems).
	TicketingSystems []string `json:"ticketingSystems"`
	// PSM connection components of a vaulted account (the portal's
	// connectionComponents: those its platform enables), in the portal's order.
	ConnectionComponents []string `json:"connectionComponents"`
}

// ProtocolPSM is the protocol of a vaulted account without a protocol of the
// application (website, AS400, cloud console…): it opens through PSM only.
const ProtocolPSM = "psm"

// ListAssetsProgress returns the targets of the access portal the user can
// access (RDP, SSH, PostgreSQL, MySQL / MariaDB and Oracle; other vaulted
// accounts with PSM connection components as ProtocolPSM). progress, when
// set, gets after each page of the portal the number of portal assets read,
// and snapshot, which converts those read so far (call it only when needed:
// it costs the conversion).
func (c *Client) ListAssetsProgress(progress func(read int, snapshot func() []Asset)) ([]Asset, error) {
	if _, err := c.currentToken(); err != nil {
		return nil, err
	}
	var onPage func([]*assetsmodels.IdsecAccessAssetsAsset)
	if progress != nil {
		onPage = func(all []*assetsmodels.IdsecAccessAssetsAsset) {
			progress(len(all), func() []Asset { return portalAssets(all) })
		}
	}
	list, err := listAllAssets(c.assets.ISPClient(), onPage)
	if err != nil {
		return nil, err
	}
	return portalAssets(list), nil
}

// portalAssets converts the access portal assets into connections: a vaulted
// account without a supported protocol is a PSM-only target when it has a
// session component, other assets without a supported protocol or address
// are skipped; the list is sorted by name.
func portalAssets(list []*assetsmodels.IdsecAccessAssetsAsset) []Asset {
	out := make([]Asset, 0, len(list))
	seen := map[string]assetKey{}  // connection IDs given so far
	targets := map[assetKey]bool{} // targets listed so far
	for _, a := range list {
		if a == nil {
			continue
		}
		proto := inferProtocol(a)
		if proto == "" && strings.EqualFold(a.AccessMethod, "vaulted") && len(SessionComponents(a.ConnectionComponents)) > 0 {
			proto = ProtocolPSM
		}
		if proto == "" {
			continue
		}
		address := a.Address
		if address == "" && len(a.Ips) > 0 {
			address = a.Ips[0]
		}
		if address == "" {
			continue
		}
		name := a.Name
		if name == "" {
			name = address
		}
		id := a.AssetID
		if id == "" {
			id = proto + ":" + a.Username + "@" + address
		}
		key := assetKey{proto, strings.ToLower(address), a.Username, a.NetworkName}
		prev, taken := seen[id]
		switch {
		case taken && prev == key, a.AssetID == "" && targets[key]:
			continue // the same target listed twice
		case taken:
			id = uniqueID(id, key, prev, seen)
		}
		seen[id] = key
		targets[key] = true
		out = append(out, Asset{
			ID:           id,
			Name:         name,
			Protocol:     proto,
			Address:      address,
			TargetUser:   a.Username,
			Domain:       a.Domain,
			NetworkName:  a.NetworkName,
			AccessMethod: strings.ToLower(a.AccessMethod),
			PlatformID:   a.PlatformID,
			PlatformType: a.PlatformType,
			OsType:       a.OsType,
			Favorite:     a.IsFavorite,
			LastAccessed: a.LastAccessed,
			Location:     a.LocationType,
			// The portal sends no list for some assets: never nil (JSON []).
			ConnectionComponents: append([]string{}, a.ConnectionComponents...),
		}.withWorkflow(a.WorkflowStatus))
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out
}

// assetKey is what tells two targets of the portal apart.
type assetKey struct{ protocol, address, user, network string }

// uniqueID gives a target whose ID is already taken by another one (two ZSP
// entries of the same user and address without asset ID, through different
// networks or protocols) an ID of its own, stable across fetches: the ID
// followed by its network, else its protocol, else a number.
func uniqueID(id string, key, taken assetKey, seen map[string]assetKey) string {
	var candidates []string
	if key.network != "" && key.network != taken.network {
		candidates = append(candidates, id+"#"+key.network)
	}
	if key.protocol != taken.protocol {
		candidates = append(candidates, id+"~"+key.protocol)
	}
	for _, c := range candidates {
		if _, used := seen[c]; !used {
			return c
		}
	}
	for n := 2; ; n++ {
		c := fmt.Sprintf("%s~%d", id, n)
		if _, used := seen[c]; !used {
			return c
		}
	}
}

func inferProtocol(a *assetsmodels.IdsecAccessAssetsAsset) string {
	candidates := []string{a.Protocol}
	// Sorted: map iteration order is random and an asset offering several
	// protocols must always map to the same one.
	keys := make([]string, 0, len(a.Protocols))
	for k := range a.Protocols {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	candidates = append(candidates, keys...)
	candidates = append(candidates, a.ConnectionComponents...)
	for _, c := range candidates {
		c = strings.ToLower(c)
		switch {
		case strings.Contains(c, "rdp"):
			return "rdp"
		case strings.Contains(c, "ssh"):
			return "ssh"
		case strings.Contains(c, "postgres") || c == "pg" || c == "psql":
			return "postgres"
		case strings.Contains(c, "mysql") || strings.Contains(c, "mariadb"):
			return "mysql"
		case strings.Contains(c, "oracle"):
			return "oracle"
		}
	}
	hint := strings.ToLower(a.PlatformType + " " + a.OsType + " " + a.PlatformID + " " + a.AssetType)
	switch {
	case windowsHint(a.PlatformType, a.OsType, a.PlatformID, a.AssetType):
		return "rdp"
	case strings.Contains(hint, "unix") || strings.Contains(hint, "linux") || strings.Contains(hint, "ssh"):
		return "ssh"
	case strings.Contains(hint, "postgres"):
		return "postgres"
	case strings.Contains(hint, "mysql") || strings.Contains(hint, "mariadb"):
		return "mysql"
	case strings.Contains(hint, "oracle"):
		return "oracle"
	}
	return ""
}

// windowsHint tells whether a platform / OS name designates Windows: one of
// its words starts with "win" (Windows, WinServerLocal, WinDomain, Win2019,
// JCORP-WindowsDomainAccount), not merely contains it (Darwin, Twin).
// Words are split on non-alphanumerics and on lower-to-upper case changes.
func windowsHint(names ...string) bool {
	for _, name := range names {
		start := 0
		for i, r := range name {
			boundary := !unicode.IsLetter(r) && !unicode.IsDigit(r)
			if !boundary && i > 0 && unicode.IsUpper(r) {
				prev, _ := utf8.DecodeLastRuneInString(name[:i])
				boundary = unicode.IsLower(prev)
			}
			if boundary {
				if hasWinPrefix(name[start:i]) {
					return true
				}
				start = i
				if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
					start = i + utf8.RuneLen(r)
				}
			}
		}
		if hasWinPrefix(name[start:]) {
			return true
		}
	}
	return false
}

func hasWinPrefix(word string) bool { return len(word) >= 3 && strings.EqualFold(word[:3], "win") }

// MFACachingDBPassword returns an MFA caching (short-lived) password for the
// database proxy.
func (c *Client) MFACachingDBPassword() (string, error) {
	if _, err := c.currentToken(); err != nil {
		return "", err
	}
	return secret(c.sso.ShortLivedPassword(&ssomodels.IdsecSIASSOGetShortLivedPassword{Service: "DPA-DB"}))
}

// secret refuses an empty MFA caching secret: the SDK takes a blank answer
// of the platform for a password or a key, which would only fail later at
// the gateway with a misleading message.
func secret(s string, err error) (string, error) {
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(s) == "" {
		return "", i18n.Error("pam.mfa_caching_secret_empty")
	}
	return s, nil
}

// MFACachingPassword returns an MFA caching (short-lived) password for RDP.
func (c *Client) MFACachingPassword() (string, error) {
	if _, err := c.currentToken(); err != nil {
		return "", err
	}
	return secret(c.sso.ShortLivedPassword(&ssomodels.IdsecSIASSOGetShortLivedPassword{Service: "DPA-RDP"}))
}

// MFACachingSSHKey returns the MFA caching SSH private key (OpenSSH format).
func (c *Client) MFACachingSSHKey() (string, error) {
	if _, err := c.currentToken(); err != nil {
		return "", err
	}
	return secret(c.sso.ShortLivedSshKey(&ssomodels.IdsecSIASSOGetSSHKey{
		Format:       ssomodels.OpenSSH,
		OutputFormat: ssomodels.SSHKeyOutputFormatRaw,
	}))
}

// RDPFileRequest describes the target of a generated .rdp file.
type RDPFileRequest struct {
	Address          string
	Domain           string
	TargetUser       string
	VaultedAccountID string
	Elevated         bool
}

// RDPFile asks the platform for a ready-to-use .rdp file and returns its path.
func (c *Client) RDPFile(req RDPFileRequest) (string, error) {
	if _, err := c.currentToken(); err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp("", "pam-rdp-*")
	if err != nil {
		return "", err
	}
	err = c.sso.ShortLivedRdpFile(&ssomodels.IdsecSIASSOGetShortLivedRDPFile{
		Folder:             dir,
		TargetAddress:      req.Address,
		TargetDomain:       req.Domain,
		TargetUser:         req.TargetUser,
		VaultedAccountID:   req.VaultedAccountID,
		ElevatedPrivileges: req.Elevated,
	})
	if err != nil {
		_ = os.RemoveAll(dir)
		return "", err
	}
	matches, _ := filepath.Glob(filepath.Join(dir, "*.rdp"))
	if len(matches) == 0 || emptyFile(matches[0]) {
		_ = os.RemoveAll(dir)
		return "", i18n.Error("pam.pam_returned_no_rdp")
	}
	return matches[0], nil
}

// emptyFile tells whether a file holds nothing but blanks (or cannot be read).
func emptyFile(path string) bool {
	data, err := os.ReadFile(path)
	return err != nil || strings.TrimSpace(string(data)) == ""
}

// withWorkflow reads the access workflow of an asset: whether a reason is
// required and the dual control (approval) status.
func (a Asset) withWorkflow(w map[string]interface{}) Asset {
	if w == nil {
		return a
	}
	if r, ok := w["require_reason"].(bool); ok {
		a.RequireReason = r
	}
	if dc, ok := w["dual_control"].(map[string]interface{}); ok {
		a.ApprovalStatus, _ = dc["status"].(string)
	}
	a.TicketingSystems = ticketingSystems(w["ticketing_systems"])
	return a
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
