package pam

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"sort"

	"github.com/cyberark/idsec-sdk-golang/pkg/common"
	"github.com/cyberark/idsec-sdk-golang/pkg/common/isp"
	"github.com/cyberark/idsec-sdk-golang/pkg/services"

	"privsock/internal/i18n"
)

// PAM networks (the "#<network>" part of the gateway user strings) come from
// the connector management service (host <subdomain>.connectormanagement.
// <domain>): GET api/pool-service/networks and api/pool-service/pools, by
// pages followed with "continuationToken". End users may be refused (403):
// the interface then lets them type the name.
const (
	networksRoute = "api/pool-service/networks"
	poolsRoute    = "api/pool-service/pools"
	poolsMaxPages = 100
)

// Network is a PAM network, with the names of the connector pools it is
// assigned to (when the pools could be read).
type Network struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Pools []string `json:"pools"`
}

// poolResource is a network or a pool of the pool service.
type poolResource struct {
	ID                 string   `json:"id"`
	Name               string   `json:"name"`
	AssignedNetworkIDs []string `json:"assignedNetworkIds"` // pools only
}

// poolServicePage is one page of the pool service ({"resources": […], "page": {…}}).
type poolServicePage struct {
	Resources []poolResource `json:"resources"`
	Page      struct {
		ContinuationToken *string `json:"continuationToken"`
	} `json:"page"`
}

// ListNetworks returns the PAM networks of the tenant, sorted by name.
func (c *Client) ListNetworks() ([]Network, error) {
	if _, err := c.currentToken(); err != nil {
		return nil, err
	}
	svc, err := services.NewIdsecISPBaseService(c.isp, "connectormanagement", ".", "", func(cl *common.IdsecClient) error {
		return isp.RefreshClient(cl, c.isp)
	})
	if err != nil {
		return nil, i18n.Errorf("pam.networks_request_failed", err)
	}
	return listNetworks(svc.ISPClient())
}

// listNetworks reads the networks, then the pools (optional: their failure
// only leaves the pool names out).
func listNetworks(g getter) ([]Network, error) {
	nets, err := listPoolService(g, networksRoute)
	if err != nil {
		return nil, err
	}
	out := make([]Network, 0, len(nets))
	index := map[string]int{}
	for _, n := range nets {
		if n.Name == "" {
			continue
		}
		index[n.ID] = len(out)
		out = append(out, Network{ID: n.ID, Name: n.Name, Pools: []string{}})
	}
	if pools, err := listPoolService(g, poolsRoute); err == nil {
		for _, p := range pools {
			for _, id := range p.AssignedNetworkIDs {
				if i, ok := index[id]; ok && p.Name != "" {
					out[i].Pools = append(out[i].Pools, p.Name)
				}
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// listPoolService reads every page of a pool service list.
func listPoolService(g getter, route string) ([]poolResource, error) {
	var all []poolResource
	seen := map[string]bool{}
	var query map[string]string
	for range poolsMaxPages {
		resp, err := g.Get(context.Background(), route, query)
		if err != nil {
			return nil, i18n.Errorf("pam.networks_request_failed", err)
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		resp.Body.Close()
		if err != nil {
			return nil, i18n.Errorf("pam.networks_request_failed", err)
		}
		if resp.StatusCode != http.StatusOK {
			if len(body) > 2000 {
				body = body[:2000]
			}
			return nil, i18n.Errorf("pam.networks_http_error", resp.StatusCode, body)
		}
		var page poolServicePage
		if err := json.Unmarshal(body, &page); err != nil {
			return nil, i18n.Errorf("pam.networks_decode_failed", err)
		}
		all = append(all, page.Resources...)
		next := page.Page.ContinuationToken
		if next == nil || *next == "" || seen[*next] {
			break
		}
		seen[*next] = true
		query = map[string]string{"continuationToken": *next}
	}
	return all, nil
}
