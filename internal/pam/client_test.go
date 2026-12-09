package pam

import (
	"reflect"
	"testing"
	"time"

	assetsmodels "github.com/cyberark/idsec-sdk-golang/pkg/services/access/assets/models"
)

func TestInferProtocol(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		asset assetsmodels.IdsecAccessAssetsAsset
		want  string
	}{
		{"protocol rdp", assetsmodels.IdsecAccessAssetsAsset{Protocol: "RDP"}, "rdp"},
		{"protocol ssh", assetsmodels.IdsecAccessAssetsAsset{Protocol: "ssh"}, "ssh"},
		{"protocol postgres", assetsmodels.IdsecAccessAssetsAsset{Protocol: "PostgreSQL"}, "postgres"},
		{"protocol pg", assetsmodels.IdsecAccessAssetsAsset{Protocol: "pg"}, "postgres"},
		{"protocol psql", assetsmodels.IdsecAccessAssetsAsset{Protocol: "PSQL"}, "postgres"},
		{"protocol map", assetsmodels.IdsecAccessAssetsAsset{Protocols: map[string]string{"ssh": "22"}}, "ssh"},
		{"connection component", assetsmodels.IdsecAccessAssetsAsset{ConnectionComponents: []string{"PSM-RDP"}}, "rdp"},
		{"connection component postgres", assetsmodels.IdsecAccessAssetsAsset{ConnectionComponents: []string{"PSM-PostgreSQL"}}, "postgres"},
		{"explicit protocol wins over hints", assetsmodels.IdsecAccessAssetsAsset{Protocol: "ssh", PlatformType: "Windows"}, "ssh"},
		{"windows platform", assetsmodels.IdsecAccessAssetsAsset{PlatformType: "WinDomain"}, "rdp"},
		{"windows os", assetsmodels.IdsecAccessAssetsAsset{OsType: "windows"}, "rdp"},
		{"unix platform", assetsmodels.IdsecAccessAssetsAsset{PlatformID: "UnixSSH"}, "ssh"},
		{"linux os", assetsmodels.IdsecAccessAssetsAsset{OsType: "Linux"}, "ssh"},
		{"postgres asset type", assetsmodels.IdsecAccessAssetsAsset{AssetType: "PostgreSQL database"}, "postgres"},
		{"protocol mysql", assetsmodels.IdsecAccessAssetsAsset{Protocol: "MySQL"}, "mysql"},
		{"protocol mariadb", assetsmodels.IdsecAccessAssetsAsset{Protocol: "MariaDB"}, "mysql"},
		{"connection component mysql", assetsmodels.IdsecAccessAssetsAsset{ConnectionComponents: []string{"PSM-MySQL"}}, "mysql"},
		{"mariadb platform", assetsmodels.IdsecAccessAssetsAsset{PlatformType: "MariaDB"}, "mysql"},
		{"unsupported protocol", assetsmodels.IdsecAccessAssetsAsset{Protocol: "https", PlatformType: "website"}, ""},
		{"nothing known", assetsmodels.IdsecAccessAssetsAsset{}, ""},
		{"pg must match exactly", assetsmodels.IdsecAccessAssetsAsset{Protocol: "pgp"}, ""},
	}
	for _, c := range cases {
		a := c.asset
		if got := inferProtocol(&a); got != c.want {
			t.Errorf("%s: inferProtocol = %q, want %q", c.name, got, c.want)
		}
	}
}

// An asset offering several protocols in its map must always resolve to the
// same one (map iteration order is random).
func TestInferProtocolDeterministic(t *testing.T) {
	t.Parallel()
	a := &assetsmodels.IdsecAccessAssetsAsset{Protocols: map[string]string{"ssh": "22", "rdp": "3389", "x1": "", "x2": "", "x3": ""}}
	first := inferProtocol(a)
	for i := 0; i < 200; i++ {
		if got := inferProtocol(a); got != first {
			t.Fatalf("inferProtocol not deterministic: %q then %q", first, got)
		}
	}
}

func TestPortalAssets(t *testing.T) {
	t.Parallel()
	list := []*assetsmodels.IdsecAccessAssetsAsset{
		nil,
		{AssetID: "a1", Name: "zeta", Protocol: "rdp", Address: "10.0.0.1", Username: "Administrator", Domain: "corp",
			NetworkName: "net", AccessMethod: "Vaulted", PlatformID: "WinServer", PlatformType: "Windows", OsType: "windows",
			IsFavorite: true, LastAccessed: "2026-01-01T00:00:00Z", LocationType: "on-premise"},
		{Name: "Alpha", Protocol: "ssh", Ips: []string{"10.0.0.2", "10.0.0.3"}, AccessMethod: "ZSP"}, // address from IPs, synthetic ID
		{AssetID: "a3", Protocol: "postgres", Address: "db.corp"},                                    // name defaults to the address
		{AssetID: "a4", Protocol: "https", Address: "web"},                                           // unsupported
		{AssetID: "a5", Protocol: "ssh"},                                                             // no address
		// A vaulted website: PSM only (its session components, PSMP-* aside).
		{AssetID: "153_3", Protocol: "Other", Address: "fedex.example", Username: "web", AccessMethod: "Vaulted", PlatformType: "Website",
			ConnectionComponents: []string{"PSM-WebAppSample", "PSM-PVWA-v10"}},
		{AssetID: "153_4", Protocol: "Kubernetes", Address: "k8s", AccessMethod: "Vaulted"}, // no component
	}
	got := portalAssets(list)
	none := []string{}
	want := []Asset{
		{ID: "ssh:@10.0.0.2", Name: "Alpha", Protocol: "ssh", Address: "10.0.0.2", AccessMethod: "zsp", ConnectionComponents: none},
		{ID: "a3", Name: "db.corp", Protocol: "postgres", Address: "db.corp", ConnectionComponents: none},
		{ID: "153_3", Name: "fedex.example", Protocol: ProtocolPSM, Address: "fedex.example", TargetUser: "web", AccessMethod: "vaulted", PlatformType: "Website",
			ConnectionComponents: []string{"PSM-WebAppSample", "PSM-PVWA-v10"}},
		{ID: "a1", Name: "zeta", Protocol: "rdp", Address: "10.0.0.1", TargetUser: "Administrator", Domain: "corp",
			NetworkName: "net", AccessMethod: "vaulted", PlatformID: "WinServer", PlatformType: "Windows", OsType: "windows",
			Favorite: true, LastAccessed: "2026-01-01T00:00:00Z", Location: "on-premise", ConnectionComponents: none},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("portalAssets:\n got %+v\nwant %+v", got, want)
	}
	if out := portalAssets(nil); out == nil || len(out) != 0 {
		t.Fatalf("empty portal must give an empty, non-nil list (JSON []): %#v", out)
	}
}

func TestParseClaims(t *testing.T) {
	t.Parallel()
	c, err := parseClaims(fakeJWT(map[string]interface{}{
		"unique_name": "john@example.cloud.1", "subdomain": "acme", "platform_domain": "example.cloud", "tenant_id": "t1", "other": 3,
	}))
	if err != nil {
		t.Fatal(err)
	}
	if *c != (Claims{UniqueName: "john@example.cloud.1", Subdomain: "acme", PlatformDomain: "example.cloud", TenantID: "t1"}) {
		t.Fatalf("claims = %+v", c)
	}
	// Claims of an unexpected type are ignored rather than failing.
	c, err = parseClaims(fakeJWT(map[string]interface{}{"subdomain": 42}))
	if err != nil || c.Subdomain != "" {
		t.Fatalf("non-string claim: %+v, %v", c, err)
	}
	for _, bad := range []string{"", "not-a-jwt", "a.b.c"} {
		if _, err := parseClaims(bad); err == nil {
			t.Errorf("parseClaims(%q) must fail", bad)
		}
	}
}

func TestClientClaimsDefaults(t *testing.T) {
	t.Parallel()
	// No platform_domain nor unique_name in the token: the defaults apply.
	token := fakeJWT(map[string]interface{}{"subdomain": "acme", "tenant_id": "t1"})
	before := time.Now()
	client, err := NewClient(&Result{Username: "jane@acme.example.1", IdentityURL: "https://id.invalid", Token: token, RefreshToken: "rt", Cookies: []byte("[]")})
	if err != nil {
		t.Fatal(err)
	}
	claims, err := client.Claims()
	if err != nil {
		t.Fatal(err)
	}
	if claims.PlatformDomain != defaultPlatformDomain {
		t.Errorf("PlatformDomain = %q, want default %q", claims.PlatformDomain, defaultPlatformDomain)
	}
	if claims.UniqueName != "jane@acme.example.1" {
		t.Errorf("UniqueName must fall back to the login: %q", claims.UniqueName)
	}
	if claims.Subdomain != "acme" || claims.TenantID != "t1" {
		t.Errorf("claims = %+v", claims)
	}
	if client.Username() != "jane@acme.example.1" {
		t.Errorf("Username = %q", client.Username())
	}
	// TokenLifetime 0 means the default lifetime (one hour).
	exp := client.ExpiresAt()
	if exp.Before(before.Add(defaultTokenLifetime*time.Second-time.Minute)) || exp.After(time.Now().Add(defaultTokenLifetime*time.Second)) {
		t.Errorf("ExpiresAt = %v", exp)
	}
}

func TestClientClaimsFromToken(t *testing.T) {
	t.Parallel()
	token := fakeJWT(map[string]interface{}{"subdomain": "acme", "platform_domain": "example.cloud", "unique_name": "john@x.1"})
	client, err := NewClient(&Result{Username: "other", IdentityURL: "https://id.invalid", Token: token, TokenLifetime: 120, Cookies: []byte("[]")})
	if err != nil {
		t.Fatal(err)
	}
	claims, err := client.Claims()
	if err != nil {
		t.Fatal(err)
	}
	if claims.PlatformDomain != "example.cloud" || claims.UniqueName != "john@x.1" {
		t.Fatalf("token claims must win over the defaults: %+v", claims)
	}
	if d := time.Until(client.ExpiresAt()); d <= 0 || d > 120*time.Second {
		t.Fatalf("token lifetime not applied: expires in %v", d)
	}
}
