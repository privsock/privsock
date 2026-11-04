package launch

import "fmt"

// DBProxyPort is the port of the PAM PostgreSQL proxy.
const DBProxyPort = 5432

// MySQLProxyPort is the port of the PAM MySQL / MariaDB proxy.
const MySQLProxyPort = 3306

// DBProxy is the PostgreSQL proxy host of the tenant.
func DBProxy(subdomain, platformDomain string) string {
	return fmt.Sprintf("%s.postgres.%s", subdomain, platformDomain)
}

// MySQLProxy is the MySQL / MariaDB proxy host of the tenant.
func MySQLProxy(subdomain, platformDomain string) string {
	return fmt.Sprintf("%s.mysql.%s", subdomain, platformDomain)
}

// MySQLCommand is the mysql client command line to the proxy (the token is
// typed at the password prompt, or MYSQL_PWD): the proxy needs the password
// in clear text (over TLS), and its certificate is verified.
func MySQLCommand(client, host, user, db string) []string {
	args := []string{client, "--host=" + host, fmt.Sprintf("--port=%d", MySQLProxyPort), "--user=" + user,
		"--enable-cleartext-plugin", "--ssl-mode=VERIFY_IDENTITY"}
	if db != "" {
		args = append(args, "--database="+db)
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
