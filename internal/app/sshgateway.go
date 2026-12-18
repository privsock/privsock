package app

import (
	"privsock/internal/launch"
	"privsock/internal/pam"
)

// sshGatewayHost is the PAM SSH gateway of a tenant (replaced in the tests:
// an SSH server of the test process).
var sshGatewayHost = func(claims *pam.Claims) string {
	return launch.SSHGateway(claims.Subdomain, claims.PlatformDomain)
}

// sshGatewayPorts are the ports of the PAM SSH gateway, in the order they
// are tried: 22, then 443 when 22 does not answer (replaced in the tests).
var sshGatewayPorts = []int{launch.SSHGatewayPort, launch.SSHGatewayFallbackPort}
