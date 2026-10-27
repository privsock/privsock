package launch

import "fmt"

// DBProxyPort is the port of the PAM PostgreSQL proxy.
const DBProxyPort = 5432

// DBProxy is the PostgreSQL proxy host of the tenant.
func DBProxy(subdomain, platformDomain string) string {
	return fmt.Sprintf("%s.postgres.%s", subdomain, platformDomain)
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
