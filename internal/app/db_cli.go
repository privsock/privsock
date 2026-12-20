package app

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"privsock/internal/launch"
	"privsock/internal/netproxy"
	"privsock/internal/sqldb"
	"privsock/internal/sshterm"
	"strconv"
	"strings"
	"sync"
)

// DBPsqlStart opens the command-line client of the target in a terminal tab:
// psql (PostgreSQL), mysql (MySQL / MariaDB) or sqlplus / SQLcl (Oracle), on
// a database. The token goes through the environment (PGPASSWORD,
// MYSQL_PWD), never on the command line; Oracle uses the auto-login wallet.
// Output and input use the terminal API (SSHWrite, SSHResize, SSHClose).
func (a *App) DBPsqlStart(tabID, connectionID, db string, cols, rows int) error {
	op := a.beginOpen(tabID)
	defer a.endOpen(op)
	cmd, err := a.dbCLICommand(connectionID, db)
	if err != nil {
		return err
	}
	if a.openClosed(op) {
		// The tab closed while the credentials came.
		if cmd.Cleanup != nil {
			cmd.Cleanup()
		}
		return errTabClosed()
	}
	err = a.ssh.Open(tabID, sshterm.Params{Cols: cols, Rows: rows, Command: cmd})
	if err != nil {
		if cmd.Cleanup != nil {
			cmd.Cleanup()
		}
		return err
	}
	if a.openClosed(op) {
		a.ssh.Close(tabID) // runs cmd.Cleanup
		return errTabClosed()
	}
	a.emit("sessions:changed")
	return nil
}

// dbCLICommand builds the command-line client of a database target, asking
// only for the credentials it needs.
func (a *App) dbCLICommand(connectionID, db string) (*sshterm.Command, error) {
	t, err := a.resolveDBTarget(connectionID, db)
	if err != nil {
		return nil, err
	}
	s := a.store.Settings()
	switch t.dialect {
	case sqldb.DialectOracle:
		return oracleCLICommand(s.OraclePath, t)
	case sqldb.DialectMySQL:
		client := s.MySQLPath
		if client == "" {
			client = "mysql"
		}
		password, err := t.password()
		if err != nil {
			return nil, err
		}
		p := t.params
		if p.Port == 0 {
			p.Port = launch.MySQLProxyPort
		}
		o := launch.MySQLOptions{Port: p.Port, SSLMode: p.SSLMode, Database: p.Database}
		host := p.Host
		fwd, err := cliForwarder(p.Host, p.Port)
		if err != nil {
			return nil, err
		}
		if fwd != nil {
			// The client cannot go through a proxy: to a local forwarder,
			// whose address cannot match the proxy's certificate (verified
			// against the authorities only).
			host, o.Port, o.Forwarded = "127.0.0.1", fwd.Port(), true
		}
		args := launch.MySQLCommand(client, host, p.User, o)
		return &sshterm.Command{Path: client, Args: args[1:], Env: []string{"MYSQL_PWD=" + password}, Cleanup: fwd.cleanup()}, nil
	}
	psql := s.PsqlPath
	if psql == "" {
		psql = "psql"
	}
	password, err := t.password()
	if err != nil {
		return nil, err
	}
	p := t.params
	if p.Port == 0 {
		p.Port = launch.DBProxyPort
	}
	sslmode, env := psqlTLS(p.SSLMode)
	hostaddr := ""
	fwd, err := cliForwarder(p.Host, p.Port)
	if err != nil {
		return nil, err
	}
	if fwd != nil {
		// psql cannot go through a proxy: to a local forwarder (hostaddr),
		// the certificate still checked against the proxy's name (host).
		hostaddr, p.Port = " hostaddr=127.0.0.1", fwd.Port()
	}
	conninfo := fmt.Sprintf("host=%s%s port=%s user=%s dbname=%s sslmode=%s application_name=privsock",
		p.Host, hostaddr, strconv.Itoa(p.Port), pgQuote(p.User), pgQuote(p.Database), sslmode)
	return &sshterm.Command{Path: psql, Args: []string{conninfo}, Env: append([]string{"PGPASSWORD=" + password}, env...),
		Cleanup: fwd.cleanup()}, nil
}

// cliForward is the local forwarder of a command-line client to a proxied
// target, for its session.
type cliForward struct{ f *netproxy.Forwarder }

// cliForwarder starts a local forwarder to host:port when the connection
// goes through a network proxy (nil when it goes directly). A variable for
// the tests.
var cliForwarder = func(host string, port int) (*cliForward, error) {
	if netproxy.RouteFor(host, port).Direct() {
		return nil, nil
	}
	f, err := netproxy.Forward(net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		return nil, err
	}
	return &cliForward{f}, nil
}

// Port is the forwarder's local port.
func (c *cliForward) Port() int { return c.f.Port() }

// cleanup stops the forwarder when the session ends (nil without one).
func (c *cliForward) cleanup() func() {
	if c == nil {
		return nil
	}
	return c.f.Close
}

// psqlTLS returns the psql sslmode of a TLS setting ("" = verify-full) and
// its environment: with verify-full the proxy's public certificate is
// checked against the system authorities (psql 16 or later).
func psqlTLS(mode string) (string, []string) {
	if mode == "" {
		mode = "verify-full"
	}
	if mode == "verify-full" {
		return mode, []string{"PGSSLROOTCERT=system"}
	}
	return mode, nil
}

// oracleCLICommand builds the sqlplus (or SQLcl, a client path ending with
// "sql") command line of an Oracle target. Through the proxy: the auto-login
// wallet in a private temporary folder (TNS_ADMIN, removed with the
// session), with a tnsnames.ora alias of the proxy; the wallet authenticates
// the user ("/"). On a development server: user and password, the password
// typed at the prompt (sqlplus reads no password variable), TCP or TCPS.
func oracleCLICommand(client string, t dbTarget) (*sshterm.Command, error) {
	if client == "" {
		client = "sqlplus"
	}
	login := func(connect string) []string {
		if strings.HasSuffix(client, "sql") { // SQLcl has no -L
			return []string{connect}
		}
		return []string{"-L", connect}
	}
	p := t.params
	if t.creds == nil {
		scheme := "tcps"
		if p.SSLMode == "disable" {
			scheme = "tcp"
		}
		connect := launch.OracleConnect(scheme, p.Host, p.Port, p.User, p.Database)
		return &sshterm.Command{Path: client, Args: login(connect), Prompt: "assword:", Answer: p.Password}, nil
	}
	files, err := t.creds.MFACachingOracleWalletFiles()
	if err != nil {
		return nil, err
	}
	descriptor := launch.OracleDescriptor(p.Host, p.Port, launch.OracleService(p.Target, p.Database), oracleProxy(p.Host, p.Port))
	dir, err := writeOracleWallet(files, descriptor, p.SSLMode != "require")
	if err != nil {
		return nil, err
	}
	var once sync.Once
	return &sshterm.Command{Path: client, Args: login("/@" + oracleAlias), Env: []string{"TNS_ADMIN=" + dir},
		Cleanup: func() { once.Do(func() { _ = os.RemoveAll(dir) }) }}, nil
}

// oracleProxy is the HTTP proxy of an Oracle client's connection to the
// proxy (the local relay, which routes it; "" when it goes directly): the
// Oracle clients tunnel TCPS through an HTTP proxy themselves (HTTPS_PROXY of
// the descriptor's address).
func oracleProxy(host string, port int) string {
	if netproxy.RouteFor(host, port).Direct() {
		return ""
	}
	return relayAddr()
}

// oracleAlias is the tnsnames.ora alias of the proxy for the Oracle clients.
const oracleAlias = "PRIVSOCK"

// writeOracleWallet writes the auto-login wallet of the Oracle clients to a
// private temporary folder, with the sqlnet.ora that uses it (client
// certificate, and the proxy's certificate name checked when verify) and a
// tnsnames.ora with the descriptor of the proxy (oracleAlias).
func writeOracleWallet(files map[string][]byte, descriptor string, verify bool) (string, error) {
	dir, err := os.MkdirTemp("", "privsock-oracle-*")
	if err != nil {
		return "", err
	}
	_ = os.Chmod(dir, 0o700)
	for name, data := range files {
		// Plain file names only: ours replace sqlnet.ora / tnsnames.ora, and
		// "", ".", "..", a path or a reserved Windows name would name the
		// folder, leave it or a device.
		if name == "sqlnet.ora" || name == "tnsnames.ora" || name == "." || !filepath.IsLocal(name) || strings.ContainsAny(name, `/\`) {
			continue
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			_ = os.RemoveAll(dir)
			return "", err
		}
	}
	match := "FALSE"
	if verify {
		match = "TRUE"
	}
	sqlnet := fmt.Sprintf("WALLET_LOCATION = (SOURCE = (METHOD = FILE) (METHOD_DATA = (DIRECTORY = \"%s\")))\n"+
		"SSL_CLIENT_AUTHENTICATION = TRUE\nSSL_SERVER_DN_MATCH = %s\n", dir, match)
	if err := os.WriteFile(filepath.Join(dir, "sqlnet.ora"), []byte(sqlnet), 0o600); err != nil {
		_ = os.RemoveAll(dir)
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, "tnsnames.ora"), []byte(oracleAlias+" = "+descriptor+"\n"), 0o600); err != nil {
		_ = os.RemoveAll(dir)
		return "", err
	}
	return dir, nil
}

// pgQuote quotes a libpq connection string value.
func pgQuote(v string) string {
	out := []byte{'\''}
	for i := 0; i < len(v); i++ {
		if v[i] == '\'' || v[i] == '\\' {
			out = append(out, '\\')
		}
		out = append(out, v[i])
	}
	return string(append(out, '\''))
}
