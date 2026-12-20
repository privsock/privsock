package app

// Functional tests of the Wails bindings: the App methods are driven the way
// the React UI calls them, with an isolated configuration folder (HOME and
// XDG_CONFIG_HOME point to a temporary directory for each test). Paths that
// need the Wails runtime (dialogs, events) are not exercised: without a
// runtime context, emit is a no-op.

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	embeddedpostgres "github.com/fergusstrange/embedded-postgres"
	"github.com/golang-jwt/jwt/v5"

	"privsock/internal/i18n"
	"privsock/internal/netproxy"
	"privsock/internal/pam"
	"privsock/internal/pg"
	"privsock/internal/rdpembed"
	"privsock/internal/store"
)

// realHome is the user's home before the tests redirect HOME (cache of the
// embedded PostgreSQL binaries).
var realHome string

func TestMain(m *testing.M) {
	realHome, _ = os.UserHomeDir()
	testProxy = &netproxy.Config{Mode: netproxy.ModeNone}
	_ = netproxy.Configure(*testProxy)
	// The SDK must never phone home from the tests.
	os.Setenv("IDSEC_DISABLE_TELEMETRY_COLLECTION", "true")
	// A process-wide HOME as a safety net: nothing may touch the real
	// configuration, even code running outside a test function.
	tmp, err := os.MkdirTemp("", "privsock-main-test-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	isolateHome(tmp)
	// A private temporary folder too: sshterm.NewManager deletes leftover
	// MFA caching key files of the temporary folder, which must not be the
	// developer's.
	if dir := filepath.Join(tmp, "tmp"); os.Mkdir(dir, 0o700) == nil {
		os.Setenv("TMPDIR", dir)
		os.Setenv("TMP", dir)
		os.Setenv("TEMP", dir)
	}
	stopPlatform := startFakePlatform()
	code := m.Run()
	stopPlatform()
	stopPG()
	os.RemoveAll(tmp)
	os.Exit(code)
}

// isolateHome points every config location at dir (process environment).
func isolateHome(dir string) {
	os.Setenv("HOME", dir)
	os.Setenv("USERPROFILE", dir)
	os.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, ".config"))
	os.Setenv("APPDATA", filepath.Join(dir, "AppData"))
}

// testHome gives the test its own HOME / config folder and returns it.
func testHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("APPDATA", filepath.Join(home, "AppData"))
	t.Setenv("PRIVSOCK_DB_DEV", "")
	t.Setenv("PRIVSOCK_DB_DEV_AUTOPILOT", "")
	return home
}

// openApp builds an App the way main() does, on the current HOME.
func openApp(t *testing.T) *App {
	t.Helper()
	st, err := store.Open()
	if err != nil {
		t.Fatal(err)
	}
	dir, err := store.Dir()
	if err != nil {
		t.Fatal(err)
	}
	a := NewApp(st, dir)
	t.Cleanup(func() {
		a.shutdown()
		// Global state shared by every App of the process.
		pg.SetTrace(nil)
		_ = rdpembed.SetTrace("")
		i18n.Set("fr")
	})
	return a
}

// newTestApp creates an App in a fresh config folder, with the messages in
// French (the source language) so that errors can be compared with the keys.
func newTestApp(t *testing.T) *App {
	t.Helper()
	testHome(t)
	st, err := store.Open()
	if err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateSettings(func(s *store.Settings) { s.Language = "fr" }); err != nil {
		t.Fatal(err)
	}
	return openApp(t)
}

// fakeToken is an unsigned-for-real platform token with the claims the
// application reads.
func fakeToken(t *testing.T) string { return fakeTenantToken(t, "acme") }

// fakeTenantToken is fakeToken for another tenant (subdomain).
func fakeTenantToken(t *testing.T, subdomain string) string {
	t.Helper()
	tok, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"unique_name":     "alice@corp.test",
		"subdomain":       subdomain,
		"platform_domain": "example.test",
		"tenant_id":       "T1",
	}).SignedString([]byte("test-signing-key"))
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

// fakeLogin installs a PAM session as the authentication flow would, without
// any platform: only the token claims are used (no network call happens as
// long as the test avoids the SDK services: assets, MFA caching secrets).
func fakeLogin(t *testing.T, a *App) string {
	t.Helper()
	tok := fakeToken(t)
	client, err := pam.NewClient(&pam.Result{
		Username: "alice@corp.test", IdentityURL: "https://id.example.test", Token: tok, Cookies: []byte("[]"),
	})
	if err != nil {
		t.Fatal(err)
	}
	a.addTenant(client)
	return tok
}

// wantErr fails unless err is non-nil and contains want.
func wantErr(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected an error containing %q, got nil", want)
	}
	if !strings.Contains(err.Error(), want) {
		t.Fatalf("expected an error containing %q, got %q", want, err)
	}
}

func freePort(t testing.TB) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

// ---------------------------------------------------------------- embedded PostgreSQL

const pgPassword = "pg-test-secret"

var (
	pgOnce    sync.Once
	pgServer  *embeddedpostgres.EmbeddedPostgres
	pgDir     string
	pgPort    int
	pgSkipped string
)

// startPG starts the embedded PostgreSQL on first use (binaries cached in
// ~/.embedded-postgres-go, shared with internal/pg) on a free port, so that
// it never clashes with the internal/pg tests running in parallel.
func startPG(t *testing.T) {
	pgOnce.Do(func() {
		if os.Getenv("PG_TESTS_SKIP") != "" {
			pgSkipped = "PG_TESTS_SKIP set"
			return
		}
		dir, err := os.MkdirTemp("", "privsock-main-pg-")
		if err != nil {
			pgSkipped = err.Error()
			return
		}
		pgDir = dir
		pgPort = freePort(t)
		cfg := embeddedpostgres.DefaultConfig().
			// UTF-8 whatever the locale of the machine (C in CI containers).
			Encoding("UTF8").
			Port(uint32(pgPort)).
			Username("postgres").Password(pgPassword).Database("postgres").
			RuntimePath(filepath.Join(dir, "runtime")).
			DataPath(filepath.Join(dir, "data")).
			StartTimeout(60 * time.Second).
			Logger(nil)
		if realHome != "" {
			cfg = cfg.CachePath(filepath.Join(realHome, ".embedded-postgres-go"))
		}
		db := embeddedpostgres.NewDatabase(cfg)
		if err := db.Start(); err != nil {
			pgSkipped = fmt.Sprintf("embedded PostgreSQL unavailable: %v", err)
			return
		}
		pgServer = db
	})
	if pgSkipped != "" {
		// See internal/pg: PG_TESTS_REQUIRED turns the skip into a failure.
		if os.Getenv("PG_TESTS_REQUIRED") != "" {
			t.Fatal(pgSkipped)
		}
		t.Skip(pgSkipped)
	}
}

func stopPG() {
	if pgServer != nil {
		_ = pgServer.Stop()
	}
	if pgDir != "" {
		os.RemoveAll(pgDir)
	}
}

// devDB sets PRIVSOCK_DB_DEV to the embedded server (database db).
func devDB(t *testing.T, db string) {
	t.Helper()
	startPG(t)
	t.Setenv("PRIVSOCK_DB_DEV", fmt.Sprintf("host=127.0.0.1 port=%d user=postgres password=%s dbname=%s sslmode=disable", pgPort, pgPassword, db))
}

// addTenant registers a signed-in tenant; signing in again to the same
// tenant replaces its session.
func (a *App) addTenant(client *pam.Client) {
	t := newTenant(client)
	a.mu.Lock()
	defer a.mu.Unlock()
	a.addTenantLocked(t)
}
