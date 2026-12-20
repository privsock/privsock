package app

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"privsock/internal/i18n"
	"privsock/internal/pam"
	"privsock/internal/store"
)

// Oracle targets: the service name is asked once and remembered per
// connection (the portal does not give it), or comes from the local entry.
func TestOracleConnection(t *testing.T) {
	a := newTestApp(t)
	token := fakeLogin(t, a)
	setAssets(a, "acme", pamAssetOracle())

	id := pamConnectionID("acme", "ora-1")
	res, err := a.ConnectTo(id, "", 0, 0, 100)
	if err != nil || res.Action != "db" {
		t.Fatalf("connect %+v %v", res, err)
	}
	target, err := a.DBTarget(id)
	if err != nil || target.Protocol != "oracle" || target.Service != "" {
		t.Fatalf("target %+v %v", target, err)
	}
	// Without service name, the tab cannot open (the interface asks for it).
	_, err = a.DBOpen("ora", id)
	wantErr(t, err, i18n.T("oracle.service_required"))

	if err := a.SetDBService(id, " ORCLPDB1 "); err != nil {
		t.Fatal(err)
	}
	if target, _ := a.DBTarget(id); target.Service != "ORCLPDB1" {
		t.Fatalf("service not remembered: %+v", target)
	}
	info, err := a.GetConnectionInfo(id)
	if err != nil {
		t.Fatal(err)
	}
	if info.Protocol != "oracle" || info.Host != "acme.oracle.example.test" || info.Port != 2484 ||
		info.Username != "/" ||
		info.Command != `sqlplus '/@(DESCRIPTION=(ADDRESS=(PROTOCOL=TCPS)(HOST=acme.oracle.example.test)(PORT=2484))(CONNECT_DATA=(SERVER=DEDICATED)(SERVICE_NAME=app@db.corp.test@ORCLPDB1)))'` ||
		strings.Contains(info.Command, token) {
		t.Fatalf("connection info %+v", info)
	}

	// A local entry carries its service name.
	e, err := a.SaveEntry(store.Entry{Protocol: "oracle", Name: "Finance", Address: "fin.corp.test", Service: "FINPDB"})
	if err != nil {
		t.Fatal(err)
	}
	if target, _ := a.DBTarget(e.ID); target.Service != "FINPDB" {
		t.Fatalf("entry service %+v", target)
	}
}

// pamAssetOracle is an Oracle database of the portal.
func pamAssetOracle() pam.Asset {
	return pam.Asset{ID: "ora-1", Name: "ERP", Protocol: "oracle", Address: "db.corp.test", TargetUser: "app"}
}

func TestWriteOracleWallet(t *testing.T) {
	dir, err := writeOracleWallet(map[string][]byte{"cwallet.sso": {1, 2}, "sqlnet.ora": []byte("WALLET_LOCATION=elsewhere"), "../evil": {3}}, "(DESCRIPTION=x)", true)
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	if b, _ := os.ReadFile(filepath.Join(dir, "cwallet.sso")); string(b) != "\x01\x02" {
		t.Fatalf("wallet: %v", b)
	}
	sqlnet, _ := os.ReadFile(filepath.Join(dir, "sqlnet.ora"))
	if !strings.Contains(string(sqlnet), `(DIRECTORY = "`+dir+`")`) || !strings.Contains(string(sqlnet), "SSL_SERVER_DN_MATCH = TRUE") || strings.Contains(string(sqlnet), "elsewhere") {
		t.Fatalf("sqlnet.ora: %s", sqlnet)
	}
	if tns, _ := os.ReadFile(filepath.Join(dir, "tnsnames.ora")); string(tns) != "PRIVSOCK = (DESCRIPTION=x)\n" {
		t.Fatalf("tnsnames.ora: %s", tns)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "evil")); err == nil {
		t.Fatal("file written outside the wallet folder")
	}
	if runtime.GOOS != "windows" {
		if st, _ := os.Stat(dir); st.Mode().Perm() != 0o700 {
			t.Fatalf("folder mode %v", st.Mode().Perm())
		}
		if st, _ := os.Stat(filepath.Join(dir, "cwallet.sso")); st.Mode().Perm() != 0o600 {
			t.Fatalf("file mode %v", st.Mode().Perm())
		}
	}
}
