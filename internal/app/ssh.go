package app

import (
	"privsock/internal/i18n"
	"privsock/internal/launch"
	"privsock/internal/pam"
	"privsock/internal/sshterm"
)

// SSHStart opens an embedded SSH session for the given tab.
// Stages: credentials (the MFA caching key), gateway (dial), session (the
// gateway authenticated the key: native engine only), done (the shell runs;
// with OpenSSH, at its first output).
func (a *App) SSHStart(tabID, connectionID string, cols, rows int) (err error) {
	st := a.stages(tabID, connectionID)
	defer func() { st.fail(err) }()
	op := a.beginOpen(tabID)
	defer a.endOpen(op)
	c, client, claims, err := a.resolveTarget(connectionID)
	if err != nil {
		return err
	}
	p, err := a.sshParams(client, claims, c, st)
	if err != nil {
		return err
	}
	if a.openClosed(op) {
		return errTabClosed()
	}
	gateway := p.Host
	// Known before the session can end (OpenSSH reports its failures as the
	// end of the session, possibly before Open returns): see sshEvents.Closed.
	a.sshGateways.Store(tabID, gateway)
	p.Cols, p.Rows = cols, rows
	err = a.ssh.Open(tabID, p)
	if err != nil {
		a.sshGateways.CompareAndDelete(tabID, gateway)
		forgetSSHGatewayPort(gateway) // the next attempt tries the ports again
		return err
	}
	if a.openClosed(op) {
		// Closed while the session opened (its close found nothing yet).
		a.sshGateways.CompareAndDelete(tabID, gateway)
		a.ssh.Close(tabID)
		return errTabClosed()
	}
	a.emit("sessions:changed")
	return nil
}

// sshGatewayPort is the port of the PAM SSH gateway: 22, or 443 when 22
// does not answer (blocked by the network or the proxy), remembered a while.
// Replaced in the tests.
var sshGatewayPort = func(gateway string) (int, error) {
	return sshterm.GatewayPort(gateway, sshGatewayPorts...)
}

// forgetSSHGatewayPort makes the next session probe the gateway's ports
// again (replaced in the tests).
var forgetSSHGatewayPort = func(gateway string) {
	sshterm.ForgetGatewayPort(gateway, sshGatewayPorts...)
}

// SSHWrite forwards keyboard input.
func (a *App) SSHWrite(tabID, data string) error { return a.ssh.Write(tabID, []byte(data)) }

// SSHResize propagates the terminal size.
func (a *App) SSHResize(tabID string, cols, rows int) error { return a.ssh.Resize(tabID, cols, rows) }

// SSHClose closes an embedded session (and its detached window).
func (a *App) SSHClose(tabID string) {
	a.markClosed(tabID)
	a.sshGateways.Delete(tabID) // closed by the user: not a failure of the gateway
	a.attach(tabID)
	a.ssh.Close(tabID)
}

// ListSessions returns the running external RDP clients.
func (a *App) ListSessions() []launch.Session { return a.procs.List() }

// KillSession terminates an external RDP client.
func (a *App) KillSession(id string) error { return a.procs.Kill(id) }

// sshParams is what an SSH or SFTP session of c needs: the MFA caching key
// (stage credentials), the gateway, its port and the connection user (stage
// gateway), with the engine of the settings.
func (a *App) sshParams(client *pam.Client, claims *pam.Claims, c Connection, st *stageReporter) (sshterm.Params, error) {
	st.stage(stageCredentials)
	key, err := pamSecrets(client).MFACachingSSHKey()
	if err != nil {
		return sshterm.Params{}, i18n.Errorf("common.mfa_caching_ssh_key", err)
	}
	s := a.store.Settings()
	gateway, user := sshEndpoint(claims, c)
	st.stage(stageGateway)
	port, err := sshGatewayPort(gateway)
	if err != nil {
		return sshterm.Params{}, err
	}
	return sshterm.Params{
		Engine:     s.SSHEngine,
		SSHPath:    s.SSHPath,
		Host:       gateway,
		Port:       port,
		User:       user,
		PrivateKey: []byte(key),
		OnStage:    st.sshStage,
	}, nil
}
