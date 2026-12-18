package app

import (
	"net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"privsock/internal/i18n"
	"privsock/internal/netproxy"
	"privsock/internal/pam"
	"privsock/internal/store"
)

// Command-line clients and the Oracle service name through the bindings,
// with fake MFA caching credentials (withFakeDBCreds) and no server.

// privateTemp points the temporary folder of the process at a fresh one
// (the Oracle wallet folders go there) and returns it.
func privateTemp(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	t.Setenv("TMP", dir)
	t.Setenv("TEMP", dir)
	return dir
}

// walletCreds is the fake of withFakeDBCreds with the files of the wallet
// chosen by the test.
type walletCreds struct {
	*fakeDBCreds
	files map[string][]byte
}

func (w walletCreds) MFACachingOracleWalletFiles() (map[string][]byte, error) {
	w.count("sso")
	return w.files, nil
}

// The auto-login wallet of sqlplus: a private folder (0700, files 0600)
// holding the wallet's files, our sqlnet.ora and tnsnames.ora; entries that
// are not plain file names are skipped; the folder goes with the session
// (Cleanup, twice is harmless).
func TestOracleCLIWalletFolder(t *testing.T) {
	a, fake := withFakeDBCreds(t)
	tmp := privateTemp(t)
	creds := walletCreds{fakeDBCreds: fake, files: map[string][]byte{
		"cwallet.sso":  {1, 2, 3},
		"ewallet.p12":  {4},
		"sqlnet.ora":   []byte("WALLET_LOCATION=/elsewhere"),
		"tnsnames.ora": []byte("EVIL = (DESCRIPTION=(ADDRESS=(HOST=evil)))"),
		"..":           {5},
		".":            {6},
		"":             {7},
		"a/b":          {8},
		`a\b`:          {9},
		"../escape":    {10},
	}}
	dbCredentials = func(*pam.Client) dbCredentialSource { return creds }
	setAssets(a, "acme", pamAssetOracle())
	id := pamConnectionID("acme", "ora-1")
	if err := a.SetDBService(id, "ORCLPDB1"); err != nil {
		t.Fatal(err)
	}
	cmd, err := a.dbCLICommand(id, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(cmd.Env) != 1 || !strings.HasPrefix(cmd.Env[0], "TNS_ADMIN=") || cmd.Cleanup == nil {
		t.Fatalf("command %+v", cmd)
	}
	dir := strings.TrimPrefix(cmd.Env[0], "TNS_ADMIN=")
	if filepath.Dir(dir) != tmp {
		t.Fatalf("wallet folder %s outside the temporary folder %s", dir, tmp)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
		if runtime.GOOS != "windows" {
			if st, _ := os.Stat(filepath.Join(dir, e.Name())); st.Mode().Perm() != 0o600 {
				t.Errorf("%s: mode %v", e.Name(), st.Mode().Perm())
			}
		}
	}
	if want := []string{"cwallet.sso", "ewallet.p12", "sqlnet.ora", "tnsnames.ora"}; !slices.Equal(names, want) {
		t.Fatalf("wallet files %q, want %q", names, want)
	}
	if runtime.GOOS != "windows" {
		if st, _ := os.Stat(dir); st.Mode().Perm() != 0o700 {
			t.Fatalf("folder mode %v", st.Mode().Perm())
		}
	}
	tns, _ := os.ReadFile(filepath.Join(dir, "tnsnames.ora"))
	if strings.Contains(string(tns), "evil") || !strings.HasPrefix(string(tns), "PRIVSOCK = (DESCRIPTION=") {
		t.Fatalf("tnsnames.ora %q", tns)
	}
	if top, _ := os.ReadDir(tmp); len(top) != 1 {
		t.Fatalf("files written beside the wallet folder: %v", top)
	}
	cmd.Cleanup()
	cmd.Cleanup()
	if top, _ := os.ReadDir(tmp); len(top) != 0 {
		t.Fatalf("left behind: %v", top)
	}
}

// A client that cannot start leaves nothing behind: no wallet folder, no
// forwarder listening.
func TestDBPsqlStartBadClient(t *testing.T) {
	a, _ := withFakeDBCreds(t)
	tmp := privateTemp(t)
	withProxy(t, netproxy.Config{Mode: netproxy.ModeManual, URL: "http://proxy.invalid:3128"})
	var ports []int
	orig := cliForwarder
	cliForwarder = func(host string, port int) (*cliForward, error) {
		f, err := orig(host, port)
		if f != nil {
			ports = append(ports, f.Port())
		}
		return f, err
	}
	t.Cleanup(func() { cliForwarder = orig })
	missing := filepath.Join(t.TempDir(), "no-such-client")
	s := a.GetSettings()
	s.PsqlPath, s.MySQLPath, s.OraclePath = missing, missing, missing
	if err := a.SaveSettings(s); err != nil {
		t.Fatal(err)
	}

	pgEntry, err := a.SaveEntry(store.Entry{Protocol: "postgres", Address: "db.corp.test"})
	if err != nil {
		t.Fatal(err)
	}
	myEntry, err := a.SaveEntry(store.Entry{Protocol: "mysql", Address: "db.corp.test"})
	if err != nil {
		t.Fatal(err)
	}
	setAssets(a, "acme", pamAssetOracle())
	oraID := pamConnectionID("acme", "ora-1")
	if err := a.SetDBService(oraID, "ORCLPDB1"); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{pgEntry.ID, myEntry.ID, oraID} {
		err := a.DBPsqlStart("cli", id, "", 80, 24)
		wantErr(t, err, i18n.Tf("ssh.program_not_found_install", missing))
	}
	if len(ports) != 2 {
		t.Fatalf("forwarders started: %v", ports)
	}
	for _, p := range ports {
		if c, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(p)), time.Second); err == nil {
			c.Close()
			t.Fatalf("forwarder %d still listening", p)
		}
	}
	if left, _ := os.ReadDir(tmp); len(left) != 0 {
		t.Fatalf("left behind: %v", left)
	}
}

// The Oracle service name: asked before any credential, remembered, used in
// the target of the proxy, cleared again; a retry after setting it goes on
// to the wallet and the connection.
func TestOracleServiceNameRetry(t *testing.T) {
	a, fake := withFakeDBCreds(t)
	// The proxy route fails at once, without DNS: no network.
	withProxy(t, netproxy.Config{Mode: netproxy.ModeManual, URL: refusingProxy(t)})
	setAssets(a, "acme", pamAssetOracle())
	id := pamConnectionID("acme", "ora-1")

	_, err := a.DBOpen("ora", id)
	wantErr(t, err, i18n.T("oracle.service_required"))
	if got := fake.asked(); len(got) != 0 {
		t.Fatalf("credentials asked without a service name: %v", got)
	}
	if _, err := a.dbCLICommand(id, ""); err == nil || err.Error() != i18n.T("oracle.service_required") {
		t.Fatalf("CLI without a service name: %v", err)
	}

	if err := a.SetDBService(id, "  ORCLPDB1\t"); err != nil {
		t.Fatal(err)
	}
	if target, err := a.DBTarget(id); err != nil || target.Protocol != "oracle" || target.Service != "ORCLPDB1" {
		t.Fatalf("target %+v %v", target, err)
	}
	_, p, err := a.dbParams(id, "")
	if err != nil || p.Database != "ORCLPDB1" || p.Target != "app@db.corp.test" || p.Host != "acme.oracle.example.test" || p.Port != 2484 || p.User != "" || p.Password != "" {
		t.Fatalf("params %+v %v", p, err)
	}
	_, err = a.DBOpen("ora", id)
	if err == nil || err.Error() == i18n.T("oracle.service_required") {
		t.Fatalf("retry: %v", err)
	}
	if !strings.Contains(err.Error(), "403") {
		t.Fatalf("retry error does not give the proxy's refusal: %v", err)
	}
	if got := fake.asked(); got["pem"] != 2 || got["token"] != 0 || got["sso"] != 0 {
		t.Fatalf("credentials asked %v", got)
	}
	if a.dbOpen("ora") {
		t.Fatal("tab connected after a failure")
	}

	// Cleared: asked again, nothing fetched.
	if err := a.SetDBService(id, " "); err != nil {
		t.Fatal(err)
	}
	if target, _ := a.DBTarget(id); target.Service != "" {
		t.Fatalf("service kept: %+v", target)
	}
	_, err = a.DBOpen("ora", id)
	wantErr(t, err, i18n.T("oracle.service_required"))
	if got := fake.asked(); got["pem"] != 2 {
		t.Fatalf("credentials asked %v", got)
	}

	// Not an Oracle target: no service.
	e, err := a.SaveEntry(store.Entry{Protocol: "postgres", Address: "db.corp.test", Service: "ignored"})
	if err != nil {
		t.Fatal(err)
	}
	if target, err := a.DBTarget(e.ID); err != nil || target.Protocol != "postgres" || target.Service != "" {
		t.Fatalf("PostgreSQL target %+v %v", target, err)
	}
}
