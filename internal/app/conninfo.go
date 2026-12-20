package app

import (
	"fmt"
	"os"
	"privsock/internal/i18n"
	"privsock/internal/launch"
	"privsock/internal/osutil"
	"privsock/internal/pam"
	"privsock/internal/sshterm"
	"privsock/internal/store"
	"slices"
	"strings"
)

// sshEndpoint returns the PAM SSH gateway and the connection user of a target.
func sshEndpoint(claims *pam.Claims, c Connection) (gateway, user string) {
	return sshGatewayHost(claims),
		launch.SSHConnectionUser(claims.UniqueName, claims.Subdomain, c.TargetUser, c.Address, c.Port, c.NetworkName)
}

// dbUser is the user of a target on the PAM database proxies (PostgreSQL, MySQL).
func dbUser(claims *pam.Claims, c Connection) string {
	return launch.DBConnectionUser(claims.UniqueName, claims.Subdomain, c.TargetUser, c.Address, c.NetworkName)
}

// pamConnectionID is the ID of a portal machine: the asset IDs of two
// tenants are unrelated.
func pamConnectionID(tenant, assetID string) string { return "pam:" + tenant + ":" + assetID }

func assetConnection(t string, as pam.Asset) Connection {
	return Connection{
		ID: pamConnectionID(t, as.ID), AssetID: as.ID, Source: "pam", Tenant: t, Name: as.Name, Protocol: as.Protocol, Address: as.Address,
		TargetUser: as.TargetUser, Domain: as.Domain, NetworkName: as.NetworkName,
		AccessMethod: as.AccessMethod, PlatformID: as.PlatformID, PlatformType: as.PlatformType,
		OsType: as.OsType, Favorite: as.Favorite, RequireReason: as.RequireReason, ApprovalStatus: as.ApprovalStatus,
		TicketingSystems: as.TicketingSystems, PSMComponents: pam.SessionComponents(as.ConnectionComponents),
	}
}

// vaultedAccountID is the vaulted account ID of a connection ("" when it is
// not a vaulted account of the portal).
func vaultedAccountID(c Connection) string {
	if c.AccessMethod == "vaulted" && vaultedAccountIDPattern.MatchString(c.AssetID) {
		return c.AssetID
	}
	return ""
}

// GetConnectionInfo returns the PAM connection strings of a connection, to
// use them with another client.
func (a *App) GetConnectionInfo(id string) (ConnectionInfo, error) {
	c, _, claims, err := a.resolveTarget(id)
	if err != nil {
		return ConnectionInfo{}, err
	}
	s := a.store.Settings()
	switch c.Protocol {
	case protoRDP:
		return a.rdpInfo(claims, s, c)
	case protoSSH:
		return sshInfo(claims, c), nil
	case protoPostgres:
		return postgresInfo(claims, s, c), nil
	case protoMySQL:
		return mysqlInfo(claims, s, c), nil
	case protoOracle:
		return a.oracleInfo(claims, c), nil
	}
	return ConnectionInfo{}, i18n.Errorf("common.unsupported_protocol", c.Protocol)
}

// rdpInfo is the FreeRDP command line of an RDP target (the MFA caching
// token left to fill in).
func (a *App) rdpInfo(claims *pam.Claims, s store.Settings, c Connection) (ConnectionInfo, error) {
	gateway, user, err := a.rdpGatewayAndUser(claims, s, c)
	if err != nil {
		return ConnectionInfo{}, err
	}
	cmd := fmt.Sprintf("sdl-freerdp3 /v:%s /u:%s /p:%s %s",
		gateway, osutil.ShellQuote(user), i18n.T("app.mfa_caching_token"), launch.GatewayOption(gateway))
	return ConnectionInfo{Protocol: protoRDP, Host: gateway, Gateway: gateway, Username: user, Command: cmd}, nil
}

// sshInfo is the ssh command line of an SSH target (MFA caching key).
func sshInfo(claims *pam.Claims, c Connection) ConnectionInfo {
	gateway, user := sshEndpoint(claims, c)
	// The port the sessions use lately (443 when 22 did not answer).
	port := sshterm.KnownGatewayPort(gateway, sshGatewayPorts...)
	cmd := fmt.Sprintf("ssh %s@%s", osutil.ShellQuote(user), gateway)
	if port != launch.SSHGatewayPort {
		cmd = fmt.Sprintf("ssh -p %d %s@%s", port, osutil.ShellQuote(user), gateway)
	}
	return ConnectionInfo{Protocol: protoSSH, Host: gateway, Port: port, Username: user, Command: cmd}
}

// postgresInfo is the psql command line of a PostgreSQL target, with the TLS
// setting of the database tabs (as DBPsqlStart).
func postgresInfo(claims *pam.Claims, s store.Settings, c Connection) ConnectionInfo {
	host, user := launch.DBProxy(claims.Subdomain, claims.PlatformDomain), dbUser(claims, c)
	db := s.DBDefaultDatabase
	if db == "" {
		db = "postgres"
	}
	sslmode, env := psqlTLS(s.DBSSLMode)
	cmd := "psql " + osutil.ShellQuote(fmt.Sprintf("host=%s port=%d user=%s dbname=%s sslmode=%s", host, launch.DBProxyPort, user, db, sslmode))
	if len(env) > 0 {
		cmd = strings.Join(env, " ") + " " + cmd
	}
	return ConnectionInfo{Protocol: protoPostgres, Host: host, Port: launch.DBProxyPort, Username: user, Command: cmd}
}

// mysqlInfo is the mysql command line of a MySQL target (the token typed at
// the password prompt), with the TLS setting of the database tabs.
func mysqlInfo(claims *pam.Claims, s store.Settings, c Connection) ConnectionInfo {
	host, user := launch.MySQLProxy(claims.Subdomain, claims.PlatformDomain), dbUser(claims, c)
	args := launch.MySQLCommand("mysql", host, user, launch.MySQLOptions{SSLMode: s.DBSSLMode})
	quoted := make([]string, len(args))
	for i, arg := range args {
		quoted[i] = osutil.ShellQuote(arg)
	}
	return ConnectionInfo{
		Protocol: protoMySQL, Host: host, Port: launch.MySQLProxyPort, Username: user,
		Command: strings.Join(quoted, " ") + " -p",
	}
}

// oracleInfo is the sqlplus command line of an Oracle target: the MFA
// caching wallet authenticates the user ("/"); the target is in the service
// name.
func (a *App) oracleInfo(claims *pam.Claims, c Connection) ConnectionInfo {
	host := launch.OracleProxy(claims.Subdomain, claims.PlatformDomain)
	service := a.dbService(c)
	if service == "" {
		service = "<service>"
	}
	descriptor := launch.OracleDescriptor(host, launch.OracleProxyPort, launch.OracleService(launch.OracleTarget(c.TargetUser, c.Address), service), "")
	return ConnectionInfo{
		Protocol: protoOracle, Host: host, Port: launch.OracleProxyPort, Username: "/",
		Command: "sqlplus " + osutil.ShellQuote("/@"+descriptor),
	}
}

// MFA caching secrets of a connection, shown in its "PAM connection string"
// dialog to use with another client. Fetched only on an explicit request,
// never logged nor kept.

// mfaTarget resolves a connection of one of the given protocols and its
// tenant's client.
func (a *App) mfaTarget(connectionID string, protocols ...string) (*pam.Client, error) {
	c, err := a.findConnection(connectionID)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(protocols, c.Protocol) {
		return nil, i18n.Errorf("common.unsupported_protocol", c.Protocol)
	}
	client, err := a.clientFor(c)
	if err != nil {
		return nil, err
	}
	return client, nil
}

// ConnectionMFAPassword returns a fresh MFA caching password (DPA-RDP) for
// an RDP connection, through its tenant.
func (a *App) ConnectionMFAPassword(connectionID string) (string, error) {
	client, err := a.mfaTarget(connectionID, protoRDP)
	if err != nil {
		return "", err
	}
	return pamSecrets(client).MFACachingPassword()
}

// ConnectionMFADBToken returns a fresh database MFA caching token (DPA-DB)
// for a PostgreSQL or MySQL connection, through its tenant (Oracle uses the
// wallet, handled by the application).
func (a *App) ConnectionMFADBToken(connectionID string) (string, error) {
	client, err := a.mfaTarget(connectionID, protoPostgres, protoMySQL)
	if err != nil {
		return "", err
	}
	token, err := dbCredentials(client).MFACachingDBPassword()
	if err != nil {
		return "", i18n.Errorf("db.database_mfa_caching_token", err)
	}
	return token, nil
}

// SaveConnectionMFASSHKey writes the MFA caching SSH key of an SSH
// connection's tenant where the user chooses (0600); "" when canceled.
func (a *App) SaveConnectionMFASSHKey(connectionID string) (string, error) {
	client, err := a.mfaTarget(connectionID, protoSSH)
	if err != nil {
		return "", err
	}
	if a.ui == nil {
		return "", errNoUI
	}
	path, err := a.ui.SaveFile(saveOptions{Title: i18n.T("app.save_mfa_caching_ssh"), Filename: "pam_mfa_caching_key"})
	if err != nil || path == "" {
		return "", err
	}
	key, err := pamSecrets(client).MFACachingSSHKey()
	if err != nil {
		return "", i18n.Errorf("common.mfa_caching_ssh_key", err)
	}
	return path, writePrivateFile(path, []byte(key))
}

// writePrivateFile writes a secret to path, readable by the user only: an
// existing file keeps its mode with os.WriteFile (a 0644 one would expose
// the secret), so its mode is set before the secret goes in.
func writePrivateFile(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if err := f.Chmod(0o600); err != nil {
		f.Close()
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
