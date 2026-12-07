package main

import (
	"strings"
	"unicode"

	"privsock/internal/i18n"
	"privsock/internal/pam"
	"privsock/internal/store"
)

// PAM networks: the "#<network>" part of the gateway user strings. Only the
// platform's administration can change the network of a target, so a network
// chosen here is local: per connection (Data.NetworkOverrides) or per tenant
// (Settings.DefaultNetworks), used when the target has none.

// withNetwork sets the effective network of a connection and its source
// (store.EffectiveNetwork): the target's own, the one chosen on this computer,
// then the tenant's default. A local entry without a tenant takes the default
// of the only tenant signed in. Never call it with a.mu held.
func (a *App) withNetwork(c Connection) Connection {
	tenant := c.Tenant
	if tenant == "" && c.NetworkName == "" {
		tenant = a.onlyTenant()
	}
	c.NetworkName, c.NetworkSource = a.store.EffectiveNetwork(c.ID, tenant, c.NetworkName)
	return c
}

// onlyTenant returns the key of the only tenant signed in, "" with none or several.
func (a *App) onlyTenant() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.tenants) == 1 {
		return a.tenants[0].key
	}
	return ""
}

// checkNetworkName trims a network name typed by the user and refuses what
// would break the gateway user strings (separators, spaces).
func checkNetworkName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if len(name) > 128 || strings.ContainsFunc(name, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r) || strings.ContainsRune(`@#/\:'"`, r)
	}) {
		return "", i18n.Error("app.invalid_network_name")
	}
	return name, nil
}

// ListNetworks returns the PAM networks of a signed-in tenant ("" = the only
// one). The platform may refuse them to end users: the interface then lets
// the user type the name.
func (a *App) ListNetworks(tenant string) ([]pam.Network, error) {
	client, err := a.tenantClient(tenant)
	if err != nil {
		return nil, err
	}
	return client.ListNetworks()
}

// SetNetworkOverride chooses the network of a connection on this computer
// ("" clears it). A portal target that has a network keeps it; a local entry
// gets it in its own network field.
func (a *App) SetNetworkOverride(connectionID, network string) error {
	network, err := checkNetworkName(network)
	if err != nil {
		return err
	}
	if e, ok := a.store.Entry(connectionID); ok {
		e.NetworkName = network
		return a.store.SaveEntry(e)
	}
	c, err := a.findTarget(connectionID)
	if err != nil {
		return err
	}
	if c.NetworkName != "" {
		return i18n.Error("app.network_set_by_portal")
	}
	return a.store.SetNetworkOverride(connectionID, network)
}

// SetDefaultNetwork sets the network of a tenant's targets without one ("" removes it).
func (a *App) SetDefaultNetwork(tenant, network string) error {
	if tenant = strings.TrimSpace(tenant); tenant == "" {
		return i18n.Error("app.choose_tenant")
	}
	network, err := checkNetworkName(network)
	if err != nil {
		return err
	}
	if err := a.store.SetDefaultNetwork(tenant, network); err != nil {
		return err
	}
	// The settings dialog and the interface reload the settings.
	a.emit("settings:changed")
	return nil
}

// checkDefaultNetworks checks the default networks of saved settings (empty
// ones are dropped).
func checkDefaultNetworks(s *store.Settings) error {
	out := map[string]string{}
	for tenant, network := range s.DefaultNetworks {
		network, err := checkNetworkName(network)
		if err != nil {
			return err
		}
		if tenant != "" && network != "" {
			out[tenant] = network
		}
	}
	s.DefaultNetworks = out
	if len(out) == 0 {
		s.DefaultNetworks = nil
	}
	return nil
}
