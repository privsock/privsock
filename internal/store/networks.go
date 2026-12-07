package store

// PAM networks chosen on this computer: the platform's network of a target
// cannot be changed by an end user, so a network chosen here only goes into
// the connection strings built by the application.

// Sources of the effective network of a connection (EffectiveNetwork).
const (
	NetworkFromTarget   = "portal"   // the portal asset's (or the local entry's own field)
	NetworkFromOverride = "override" // chosen on this computer for the connection
	NetworkFromDefault  = "default"  // default network of the tenant
)

// NetworkOverride returns the network chosen for a connection ("" = none).
func (s *Store) NetworkOverride(id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.data.NetworkOverrides[id]
}

// SetNetworkOverride remembers the network of a connection ("" forgets it).
func (s *Store) SetNetworkOverride(id, network string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.update(func(d *Data) {
		if network == "" {
			delete(d.NetworkOverrides, id)
			return
		}
		if d.NetworkOverrides == nil {
			d.NetworkOverrides = map[string]string{}
		}
		d.NetworkOverrides[id] = network
	})
}

// DefaultNetwork returns the default network of a tenant ("" = none).
func (s *Store) DefaultNetwork(tenant string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.data.Settings.DefaultNetworks[tenant]
}

// SetDefaultNetwork sets the default network of a tenant ("" removes it).
func (s *Store) SetDefaultNetwork(tenant, network string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.update(func(d *Data) {
		if network == "" {
			delete(d.Settings.DefaultNetworks, tenant)
			return
		}
		if d.Settings.DefaultNetworks == nil {
			d.Settings.DefaultNetworks = map[string]string{}
		}
		d.Settings.DefaultNetworks[tenant] = network
	})
}

// EffectiveNetwork returns the network a connection uses and where it comes
// from: the target's own network (own) first, then the one chosen on this
// computer for the connection, then the tenant's default; "", "" without any.
func (s *Store) EffectiveNetwork(id, tenant, own string) (network, source string) {
	if own != "" {
		return own, NetworkFromTarget
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if n := s.data.NetworkOverrides[id]; n != "" {
		return n, NetworkFromOverride
	}
	if n := s.data.Settings.DefaultNetworks[tenant]; tenant != "" && n != "" {
		return n, NetworkFromDefault
	}
	return "", ""
}
