package launch

import (
	"fmt"
	"net"
	"strings"
)

// DBProxyPort is the port of the PAM PostgreSQL proxy.
const DBProxyPort = 5432

// MySQLProxyPort is the port of the PAM MySQL / MariaDB proxy.
const MySQLProxyPort = 3306

// DBProxy is the PostgreSQL proxy host of the tenant.
func DBProxy(subdomain, platformDomain string) string {
	return fmt.Sprintf("%s.postgres.%s", subdomain, platformDomain)
}

// OracleProxyPort is the port of the PAM Oracle proxy (TCPS).
const OracleProxyPort = 2484

// OracleProxy is the Oracle proxy host of the tenant.
func OracleProxy(subdomain, platformDomain string) string {
	return fmt.Sprintf("%s.oracle.%s", subdomain, platformDomain)
}

// OracleTarget is the target part of the Oracle service name: the address,
// preceded by the vaulted account when there is one ("<account>@<address>";
// the address alone for zero standing privileges), as in the tnsnames.ora
// the platform generates.
func OracleTarget(targetUser, address string) string {
	if targetUser == "" {
		return address
	}
	return targetUser + "@" + address
}

// OracleService is the service name asked of the proxy: the target (from
// OracleTarget), then the service of the target database
// ("[<account>@]<address>@<service>").
func OracleService(target, service string) string {
	if target == "" {
		return service
	}
	return target + "@" + service
}

// OracleDescriptor is the connect descriptor of the proxy (TCPS) for a
// service name (from OracleService), as in the platform's tnsnames.ora. The
// user is authenticated by the MFA caching wallet: "/@<descriptor>". proxy
// ("host:port", "" = none) is an HTTP proxy the client tunnels TCPS through
// (HTTPS_PROXY / HTTPS_PROXY_PORT of the address, Oracle clients 18c and later).
func OracleDescriptor(host string, port int, service, proxy string) string {
	clean := strings.NewReplacer("(", "", ")", "", "=", "", " ", "").Replace
	via := ""
	if h, p, err := net.SplitHostPort(proxy); err == nil {
		via = fmt.Sprintf("(HTTPS_PROXY=%s)(HTTPS_PROXY_PORT=%s)", clean(h), clean(p))
	}
	return fmt.Sprintf("(DESCRIPTION=(ADDRESS=%s(PROTOCOL=TCPS)(HOST=%s)(PORT=%d))(CONNECT_DATA=(SERVER=DEDICATED)(SERVICE_NAME=%s)))",
		via, clean(host), port, clean(service))
}

// OracleConnect is the EZConnect string of a server and a service, with the
// user name quoted (the PAM user names hold @ and #), for sqlplus and SQLcl:
// "user"@<scheme>://host:port/service. scheme is "tcps" (the proxy, or a
// development server with TLS) or "tcp".
func OracleConnect(scheme, host string, port int, user, service string) string {
	return fmt.Sprintf(`"%s"@%s://%s:%d/%s`, strings.ReplaceAll(user, `"`, ""), scheme, host, port, service)
}

// MySQLProxy is the MySQL / MariaDB proxy host of the tenant.
func MySQLProxy(subdomain, platformDomain string) string {
	return fmt.Sprintf("%s.mysql.%s", subdomain, platformDomain)
}

// MySQLOptions are the options of the mysql client command line.
type MySQLOptions struct {
	Port     int    // 0 = MySQLProxyPort
	SSLMode  string // "verify-full" ("" too), "require" (no verification) or "disable" (development)
	Database string // "" = none
	// Forwarded: host is a local forwarder to the proxy (network proxy), so
	// the certificate cannot match it: verified against the authorities only.
	Forwarded bool
}

// MySQLCommand is the mysql client command line to the proxy (the token is
// typed at the password prompt, or MYSQL_PWD): the proxy needs the password
// in clear text, over TLS, and its certificate is verified unless SSLMode is
// "require". Without TLS ("disable", development servers) the clear text
// password is not enabled either.
func MySQLCommand(client, host, user string, o MySQLOptions) []string {
	port := o.Port
	if port == 0 {
		port = MySQLProxyPort
	}
	args := []string{client, "--host=" + host, fmt.Sprintf("--port=%d", port), "--user=" + user}
	switch o.SSLMode {
	case "disable":
	case "require":
		args = append(args, "--enable-cleartext-plugin", "--ssl-mode=REQUIRED")
	default:
		mode := "VERIFY_IDENTITY"
		if o.Forwarded {
			mode = "VERIFY_CA"
		}
		args = append(args, "--enable-cleartext-plugin", "--ssl-mode="+mode)
	}
	if o.Database != "" {
		args = append(args, "--database="+o.Database)
	}
	return args
}

// DBConnectionUser builds the database user of the PAM proxy, as the vendor
// SDK: <identity>#<subdomain>@[<target user>@]<address>[#<network>].
func DBConnectionUser(identity, subdomain, targetUser, address, network string) string {
	target := address
	if network != "" {
		target += "#" + network
	}
	if targetUser != "" {
		return fmt.Sprintf("%s#%s@%s@%s", identity, subdomain, targetUser, target)
	}
	return fmt.Sprintf("%s#%s@%s", identity, subdomain, target)
}
