package app

import (
	"privsock/internal/i18n"
	"strconv"
)

func targetWithPort(address string, port, defaultPort int) string {
	if port > 0 && port != defaultPort {
		return address + ":" + strconv.Itoa(port)
	}
	return address
}

// ConnectTo opens the connection: an RDP session in the application (or a
// FreeRDP window), an external terminal, or tells the UI to open an embedded
// SSH tab (then SSHStart is called). machine is the machine a domain account
// logs on to (ConnectionDetails.ChooseMachine): the RDP session's target
// instead of the account's address (its domain); "" = the address.
// width/height is the size available for an embedded RDP tab in physical
// pixels, scale the display scaling in percent.
//
// The stages of the RDP and external SSH paths are reported ("connect:stage",
// for the connection: the tab of an embedded RDP session does not exist yet).
func (a *App) ConnectTo(id, machine string, width, height, scale int) (res ConnectResult, err error) {
	c, client, claims, err := a.resolveTarget(id)
	if err != nil {
		return ConnectResult{}, err
	}
	if machine != "" {
		if c.Protocol != protoRDP {
			return ConnectResult{}, i18n.Error("app.machine_rdp_only")
		}
		if machine, err = a.checkMachine(c, machine); err != nil {
			return ConnectResult{}, err
		}
		c.Address, c.Port = machine, 0
		c.Name = machine + " (" + c.Name + ")"
	}
	// A recent connection is one that opened (as the interface shows it).
	defer func() {
		if err == nil {
			_ = a.store.Touch(id)
		}
	}()
	s := a.store.Settings()

	switch c.Protocol {
	case protoRDP:
		st := a.stages("", c.ID)
		defer func() { st.fail(err) }()
		width, height, scale = rdpEmbedding(s, width, height, scale)
		sessionID, err := a.connectRDP(client, claims, s, c, width, height, scale, st)
		if err != nil {
			return ConnectResult{}, err
		}
		return a.rdpResult(c, sessionID, width > 0)
	case protoSSH:
		if s.SSHMode == "external" {
			st := a.stages("", c.ID)
			defer func() { st.fail(err) }()
			st.stage(stageCredentials)
			key, err := pamSecrets(client).MFACachingSSHKey()
			if err != nil {
				return ConnectResult{}, i18n.Errorf("common.mfa_caching_ssh_key", err)
			}
			// The terminal connects to the gateway on its own.
			st.stage(stageGateway)
			gateway, user := sshEndpoint(claims, c)
			port, err := sshGatewayPort(gateway)
			if err != nil {
				return ConnectResult{}, err
			}
			if err := a.ssh.LaunchExternal(s.SSHPath, s.SSHTerminal, c.Name, key, user, gateway, port); err != nil {
				return ConnectResult{}, err
			}
			st.stage(stageDone)
			return ConnectResult{Action: "ssh-external", Name: c.Name}, nil
		}
		return ConnectResult{Action: "ssh-embedded", SessionID: newID("ssh-"), Name: c.Name}, nil
	case protoPostgres, protoMySQL, protoOracle:
		// The database tab connects itself (DBOpen).
		return ConnectResult{Action: "db", SessionID: newID("db-"), Name: c.Name}, nil
	}
	return ConnectResult{}, i18n.Errorf("common.unsupported_protocol", c.Protocol)
}
