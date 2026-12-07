package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"privsock/internal/pam"
	"privsock/internal/store"
)

// fakeDBCreds stands for the MFA caching credentials of the platform and
// counts what is asked.
type fakeDBCreds struct {
	mu    sync.Mutex
	calls map[string]int
}

func (f *fakeDBCreds) count(what string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls[what]++
}

func (f *fakeDBCreds) asked() map[string]int {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string]int{}
	for k, v := range f.calls {
		out[k] = v
	}
	return out
}

func (f *fakeDBCreds) MFACachingDBPassword() (string, error) {
	f.count("token")
	return "tok-secret", nil
}
func (f *fakeDBCreds) MFACachingOracleWallet() (*pam.OracleWallet, error) {
	f.count("pem")
	return &pam.OracleWallet{}, nil
}
func (f *fakeDBCreds) MFACachingOracleWalletFiles() (map[string][]byte, error) {
	f.count("sso")
	return map[string][]byte{"cwallet.sso": {1, 2}}, nil
}
func (f *fakeDBCreds) OracleTNSAssets() (map[string]string, error) { f.count("tns"); return nil, nil }

// withFakeDBCreds signs in and replaces the platform credentials by a fake.
func withFakeDBCreds(t *testing.T) (*App, *fakeDBCreds) {
	a := newTestApp(t)
	fakeLogin(t, a)
	fake := &fakeDBCreds{calls: map[string]int{}}
	old := dbCredentials
	dbCredentials = func(*pam.Client) dbCredentialSource { return fake }
	t.Cleanup(func() { dbCredentials = old })
	return a, fake
}

func setDBSSLMode(t *testing.T, a *App, mode string) {
	t.Helper()
	s := a.GetSettings()
	s.DBSSLMode = mode
	if err := a.SaveSettings(s); err != nil {
		t.Fatal(err)
	}
}

// The Oracle command-line client asks for the auto-login wallet only (not
// the PEM wallet of the database tab too), and resolves the target once.
func TestOracleCLISingleWallet(t *testing.T) {
	a, fake := withFakeDBCreds(t)
	setAssets(a, "acme", pamAssetOracle())
	id := pamConnectionID("acme", "ora-1")
	if err := a.SetDBService(id, "ORCLPDB1"); err != nil {
		t.Fatal(err)
	}
	cmd, err := a.dbCLICommand(id, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := fake.asked(); len(got) != 1 || got["sso"] != 1 {
		t.Fatalf("credentials asked %v, want the SSO wallet once", got)
	}
	if cmd.Path != "sqlplus" || !slices.Equal(cmd.Args, []string{"-L", "/@PRIVSOCK"}) || len(cmd.Env) != 1 || !strings.HasPrefix(cmd.Env[0], "TNS_ADMIN=") {
		t.Fatalf("command %+v", cmd)
	}
	dir := strings.TrimPrefix(cmd.Env[0], "TNS_ADMIN=")
	tns, err := os.ReadFile(filepath.Join(dir, "tnsnames.ora"))
	if err != nil || !strings.Contains(string(tns), "(HOST=acme.oracle.example.test)(PORT=2484)") || !strings.Contains(string(tns), "SERVICE_NAME=app@db.corp.test@ORCLPDB1") {
		t.Fatalf("tnsnames.ora %q %v", tns, err)
	}
	cmd.Cleanup()
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("wallet folder left behind")
	}

	// The database tab asks for the PEM wallet only.
	if _, p, err := a.dbParams(id, ""); err != nil || p.ClientCert == nil || p.Password != "" {
		t.Fatalf("tab params %+v %v", p, err)
	}
	if got := fake.asked(); len(got) != 2 || got["sso"] != 1 || got["pem"] != 1 {
		t.Fatalf("credentials asked %v", got)
	}

	// SQLcl takes no -L.
	s := a.GetSettings()
	s.OraclePath = "/opt/sqlcl/bin/sql"
	if err := a.SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	cmd, err = a.dbCLICommand(id, "")
	if err != nil || !slices.Equal(cmd.Args, []string{"/@PRIVSOCK"}) {
		t.Fatalf("SQLcl command %+v %v", cmd, err)
	}
	cmd.Cleanup()
}

// The Oracle client of a development server: user and password at the
// prompt, TCP without TLS.
func TestOracleCLIDevServer(t *testing.T) {
	a := newTestApp(t)
	t.Setenv("PRIVSOCK_DB_DEV", "dialect=oracle host=127.0.0.1 port=1521 user=shop password=pw service=FREEPDB1")
	cmd, err := a.dbCLICommand(DevDBConnection, "")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(cmd.Args, []string{"-L", `"shop"@tcp://127.0.0.1:1521/FREEPDB1`}) || cmd.Answer != "pw" || cmd.Prompt == "" || cmd.Cleanup != nil {
		t.Fatalf("command %+v", cmd)
	}
	t.Setenv("PRIVSOCK_DB_DEV", "dialect=oracle host=db port=2484 user=shop password=pw service=S sslmode=verify-full")
	if cmd, err := a.dbCLICommand(DevDBConnection, ""); err != nil || cmd.Args[1] != `"shop"@tcps://db:2484/S` {
		t.Fatalf("TLS command %+v %v", cmd, err)
	}
}

// The mysql client for each TLS setting; the token goes through MYSQL_PWD.
func TestMySQLCLIArgs(t *testing.T) {
	a, fake := withFakeDBCreds(t)
	e, err := a.SaveEntry(store.Entry{Protocol: "mysql", Address: "db.corp.test", TargetUser: "app"})
	if err != nil {
		t.Fatal(err)
	}
	base := []string{"--host=acme.mysql.example.test", "--port=3306", "--user=alice@corp.test#acme@app@db.corp.test"}
	for mode, tls := range map[string][]string{
		"verify-full": {"--enable-cleartext-plugin", "--ssl-mode=VERIFY_IDENTITY"},
		"":            {"--enable-cleartext-plugin", "--ssl-mode=VERIFY_IDENTITY"},
		"require":     {"--enable-cleartext-plugin", "--ssl-mode=REQUIRED"},
	} {
		setDBSSLMode(t, a, mode)
		cmd, err := a.dbCLICommand(e.ID, "orders")
		if err != nil {
			t.Fatal(err)
		}
		want := append(append(slices.Clone(base), tls...), "--database=orders")
		if cmd.Path != "mysql" || !slices.Equal(cmd.Args, want) || !slices.Equal(cmd.Env, []string{"MYSQL_PWD=tok-secret"}) {
			t.Fatalf("sslmode %q: command %+v, want args %q", mode, cmd, want)
		}
		if strings.Contains(strings.Join(cmd.Args, " "), "tok-secret") {
			t.Fatal("token on the command line")
		}
	}
	if got := fake.asked(); len(got) != 1 || got["token"] != 3 {
		t.Fatalf("credentials asked %v", got)
	}

	// Development server without TLS: no clear text password either.
	t.Setenv("PRIVSOCK_DB_DEV", "dialect=mysql host=127.0.0.1 port=33306 user=root password=pw")
	cmd, err := a.dbCLICommand(DevDBConnection, "")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(cmd.Args, []string{"--host=127.0.0.1", "--port=33306", "--user=root"}) || !slices.Equal(cmd.Env, []string{"MYSQL_PWD=pw"}) {
		t.Fatalf("development command %+v", cmd)
	}
}

// psql: verified TLS against the system authorities unless "no verification".
func TestPsqlCLICommand(t *testing.T) {
	a, _ := withFakeDBCreds(t)
	e, err := a.SaveEntry(store.Entry{Protocol: "postgres", Address: "db.corp.test"})
	if err != nil {
		t.Fatal(err)
	}
	cmd, err := a.dbCLICommand(e.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if want := "host=acme.postgres.example.test port=5432 user='alice@corp.test#acme@db.corp.test' dbname='postgres' sslmode=verify-full application_name=privsock"; !slices.Equal(cmd.Args, []string{want}) ||
		!slices.Equal(cmd.Env, []string{"PGPASSWORD=tok-secret", "PGSSLROOTCERT=system"}) {
		t.Fatalf("command %+v", cmd)
	}
	setDBSSLMode(t, a, "require")
	cmd, err = a.dbCLICommand(e.ID, "shop")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(cmd.Args[0], "dbname='shop' sslmode=require") || !slices.Equal(cmd.Env, []string{"PGPASSWORD=tok-secret"}) {
		t.Fatalf("command without verification %+v", cmd)
	}
}
