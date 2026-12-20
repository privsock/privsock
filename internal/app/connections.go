package app

import (
	"privsock/internal/i18n"
	"privsock/internal/pam"
	"privsock/internal/store"
	"slices"
	"strings"
	"sync"
	"time"
)

// InventoryProgress (event "inventory:progress") follows the fetch of a
// tenant's portal, page after page (the pages are chained: the total is not
// known before the end).
type InventoryProgress struct {
	Tenant string `json:"tenant"`
	Read   int    `json:"read"` // portal assets read so far
	Done   bool   `json:"done"`
}

// inventoryPublishEvery: during a first fetch, how often the assets read so
// far are published ("connections:updated": the interface shows them while
// the rest comes; the first page at once).
var inventoryPublishEvery = 3 * time.Second

// listAssets reads a tenant's portal (replaced in the tests).
var listAssets = func(c *pam.Client, progress func(read int, snapshot func() []pam.Asset)) ([]pam.Asset, error) {
	return c.ListAssetsProgress(progress)
}

// ListConnections returns the machines of every signed-in tenant's portal
// and the local entries. The portals are read page after page (at most 50
// assets each, chained), with "inventory:progress" events; a first fetch
// publishes its assets as they come. A tenant already being fetched is not
// fetched twice (its current assets are returned).
func (a *App) ListConnections(refresh bool) ([]Connection, error) {
	a.mu.Lock()
	list := append([]*tenant(nil), a.tenants...)
	a.mu.Unlock()

	// The portals are queried in parallel.
	errs := make([]error, len(list))
	var wg sync.WaitGroup
	for i, t := range list {
		a.mu.Lock()
		cached, loading := t.assets, t.loading
		fetch := !loading && (refresh || cached == nil)
		if fetch {
			t.loading = true
		}
		a.mu.Unlock()
		if !fetch {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			first, published := cached == nil, false
			var last time.Time
			assets, err := listAssets(t.client, func(read int, snapshot func() []pam.Asset) {
				a.emit("inventory:progress", InventoryProgress{Tenant: t.key, Read: read})
				if first && time.Since(last) >= inventoryPublishEvery {
					last = time.Now()
					partial := snapshot()
					a.mu.Lock()
					t.assets = partial
					a.mu.Unlock()
					published = true
					a.emit("connections:updated")
				}
			})
			defer func() {
				a.emit("inventory:progress", InventoryProgress{Tenant: t.key, Read: len(assets), Done: true})
				if published {
					// The last word: the interface may have asked for a partial list since.
					a.emit("connections:updated")
				}
			}()
			a.mu.Lock()
			defer a.mu.Unlock()
			t.loading = false
			if err != nil {
				errs[i] = err
				if t.assets == nil {
					// Remember the failure so the UI's follow-up call (without
					// refresh) returns the rest instead of retrying the fetch.
					t.assets = []pam.Asset{}
				}
				return
			}
			t.assets = assets
			t.fetch++
			go a.loadApprovals(t, t.fetch, assets)
		}()
	}
	wg.Wait()

	// A tenant signed out (or signed in again) during its fetch is left out.
	a.mu.Lock()
	for i, t := range list {
		if !slices.Contains(a.tenants, t) {
			list[i] = nil
		}
	}
	a.mu.Unlock()

	var fetchErr error
	var out []Connection
	for i, t := range list {
		if t == nil {
			continue
		}
		if errs[i] != nil && fetchErr == nil {
			if len(list) > 1 {
				fetchErr = i18n.Errorf("app.unable_to_retrieve_pam_tenant", t.key, errs[i])
			} else {
				fetchErr = i18n.Errorf("app.unable_to_retrieve_pam", errs[i])
			}
		}
		a.mu.Lock()
		assets := t.assets
		a.mu.Unlock()
		a.mu.Lock()
		approvals, details := t.approvals, t.details
		a.mu.Unlock()
		for _, as := range assets {
			c := assetConnection(t.key, as)
			c.ApprovalScope = approvals[as.ID]
			if d, ok := details[as.ID]; ok {
				d.apply(&c)
			}
			if !c.psmFromVault && len(c.PSMComponents) > 1 {
				c.PSMComponents = pam.OrderPSMComponents(c.Protocol, a.psmConfigured(c.Protocol), c.PSMComponents)
			}
			out = append(out, a.decorate(c, as.ID))
		}
	}
	for _, e := range a.store.Entries() {
		c := entryToConnection(e)
		out = append(out, a.decorate(c, c.ID))
	}
	if out == nil {
		out = []Connection{}
	}
	return out, fetchErr
}

func entryToConnection(e store.Entry) Connection {
	return Connection{
		ID: e.ID, Source: "local", Tenant: e.Tenant, Service: e.Service, Name: e.Name, Protocol: e.Protocol, Address: e.Address, Port: e.Port,
		TargetUser: e.TargetUser, Domain: e.Domain, NetworkName: e.NetworkName, Folder: e.Folder,
		Description: e.Description, AccessMethod: "local",
	}
}

// decorate adds the favorite flag and the last use; legacyID is the ID
// favorites and recents were saved under before tenants (the asset ID alone).
func (a *App) decorate(c Connection, legacyID string) Connection {
	if a.store.IsFavorite(c.ID) || a.store.IsFavorite(legacyID) {
		c.Favorite = true
	}
	if t, ok := a.store.LastUsed(c.ID); ok {
		c.LastUsed = t.Format(time.RFC3339)
	} else if t, ok := a.store.LastUsed(legacyID); ok {
		c.LastUsed = t.Format(time.RFC3339)
	}
	return a.withNetwork(c)
}

// findConnection returns a connection with its effective network (withNetwork).
func (a *App) findConnection(id string) (Connection, error) {
	c, err := a.findTarget(id)
	if err != nil {
		return c, err
	}
	return a.withNetwork(c), nil
}

// findTarget returns a connection as the portal or the local entry gives it.
func (a *App) findTarget(id string) (Connection, error) {
	if e, ok := a.store.Entry(id); ok {
		return entryToConnection(e), nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, t := range a.tenants {
		for _, as := range t.assets {
			if pamConnectionID(t.key, as.ID) == id {
				c := assetConnection(t.key, as)
				c.ApprovalScope = t.approvals[as.ID]
				if d, ok := t.details[as.ID]; ok {
					d.apply(&c)
				}
				return c, nil
			}
		}
	}
	return Connection{}, i18n.Error("app.connection_not_found")
}

// SaveEntry creates or updates a local entry.
func (a *App) SaveEntry(e store.Entry) (store.Entry, error) {
	e.Name = strings.TrimSpace(e.Name)
	e.Address = strings.TrimSpace(e.Address)
	if e.Address == "" {
		return e, i18n.Error("app.address_required")
	}
	if e.Protocol != protoRDP && e.Protocol != protoSSH && !isDBProtocol(e.Protocol) {
		return e, i18n.Error("app.invalid_protocol")
	}
	if e.Name == "" {
		e.Name = e.Address
	}
	if e.ID == "" {
		e.ID = newID("local-")
	}
	return e, a.store.SaveEntry(e)
}

// DeleteEntry removes a local entry.
func (a *App) DeleteEntry(id string) error { return a.store.DeleteEntry(id) }

// ToggleFavorite flips the favorite flag of a connection.
func (a *App) ToggleFavorite(id string) (bool, error) {
	// A favorite saved before tenants (asset ID alone): removing it.
	if c, err := a.findConnection(id); err == nil && c.Source == "pam" {
		if legacy := strings.TrimPrefix(id, "pam:"+c.Tenant+":"); a.store.IsFavorite(legacy) {
			if _, err := a.store.ToggleFavorite(legacy); err != nil {
				return true, err
			}
			if !a.store.IsFavorite(id) {
				return false, nil
			}
		}
	}
	return a.store.ToggleFavorite(id)
}
