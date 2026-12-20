package launch

import (
	"fmt"
	"strconv"
)

// SSHGatewayPort is the port of the PAM SSH proxy.
const SSHGatewayPort = 22

// SSHGatewayFallbackPort: the PAM SSH proxy also answers on 443, for networks
// and proxies that only let HTTPS out (tried when 22 does not answer).
const SSHGatewayFallbackPort = 443

// SSHConnectionUser builds the PAM SSH connection user-part, following the
// public gateway syntax (same as the SDK ssh service):
//
//	<user>#<subdomain>@[<target_user>@]<target_address>[:port][#<network>]
func SSHConnectionUser(user, subdomain, targetUser, address string, port int, network string) string {
	target := address
	if port > 0 && port != 22 {
		target += ":" + strconv.Itoa(port)
	}
	if network != "" {
		target += "#" + network
	}
	if targetUser != "" {
		return fmt.Sprintf("%s#%s@%s@%s", user, subdomain, targetUser, target)
	}
	return fmt.Sprintf("%s#%s@%s", user, subdomain, target)
}

// SSHGateway is the PAM SSH proxy host for the tenant.
func SSHGateway(subdomain, platformDomain string) string {
	return fmt.Sprintf("%s.ssh.%s", subdomain, platformDomain)
}
