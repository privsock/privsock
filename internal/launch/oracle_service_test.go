package launch

import (
	"strings"
	"testing"
)

func TestOracleServiceName(t *testing.T) {
	for _, c := range []struct{ user, addr, svc, want string }{
		{"dbadmin", "db.rds.example", "ORACLE", "dbadmin@db.rds.example@ORACLE"}, // vaulted account
		{"", "db.rds.example", "ORCL", "db.rds.example@ORCL"},                    // zero standing privileges
	} {
		if got := OracleService(OracleTarget(c.user, c.addr), c.svc); got != c.want {
			t.Errorf("got %q, want %q", got, c.want)
		}
	}
	d := OracleDescriptor("t.oracle.example", 2484, "a@b@S", "")
	if d != "(DESCRIPTION=(ADDRESS=(PROTOCOL=TCPS)(HOST=t.oracle.example)(PORT=2484))(CONNECT_DATA=(SERVER=DEDICATED)(SERVICE_NAME=a@b@S)))" {
		t.Errorf("descriptor %s", d)
	}
	d = OracleDescriptor("t.oracle.example", 2484, "S", "127.0.0.1:40000")
	if d != "(DESCRIPTION=(ADDRESS=(HTTPS_PROXY=127.0.0.1)(HTTPS_PROXY_PORT=40000)(PROTOCOL=TCPS)(HOST=t.oracle.example)(PORT=2484))(CONNECT_DATA=(SERVER=DEDICATED)(SERVICE_NAME=S)))" {
		t.Errorf("descriptor through a proxy %s", d)
	}
	if d := OracleDescriptor("h)(x=", 1, "s)(y", ""); strings.Contains(d, ")(x") || strings.Contains(d, ")(y") {
		t.Errorf("descriptor injection: %s", d)
	}
}
