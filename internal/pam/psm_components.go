package pam

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"

	"github.com/cyberark/idsec-sdk-golang/pkg/services/pcloud/accounts"
	"github.com/cyberark/idsec-sdk-golang/pkg/services/pcloud/targetplatforms"
	tpmodels "github.com/cyberark/idsec-sdk-golang/pkg/services/pcloud/targetplatforms/models"
)

// PSM connection components: each target platform of the vault enables its
// own (PSM-RDP, PSM-SSH, PSMP-SSH, custom ones…). PSMConnect with a component
// the account's platform does not enable fails with "EPVWA093E Failed to get
// the relevant connection component": the component is chosen among the
// enabled ones of the account's platform.
//
//	the SDK's target platforms list (pcloud/targetplatforms) → numeric ID of
//	    the platform name ("UnixSSHKeys" → 19)
//	GET /PasswordVault/API/Platforms/Targets/19/PrivilegedSessionManagement
//	    → {"PSMConnectors":[{"PSMConnectorID":"PSM-SSH","Enabled":true},…],…}
//	    (documented, no SDK equivalent)

const platformSessionRoute = "/PasswordVault/API/Platforms/Targets/%d/PrivilegedSessionManagement"

// getterFn is the HTTP GET of the vault client.
type getterFn func(ctx context.Context, route string, params interface{}) (*http.Response, error)

// platformsFn lists the vault's target platforms (the SDK's
// IdsecPCloudTargetPlatformsService.List).
type platformsFn func() ([]*tpmodels.IdsecPCloudTargetPlatform, error)

// psmComponentCache keeps, for a session, the target platform IDs and the
// enabled components of each platform (they change rarely).
type psmComponentCache struct {
	mu         sync.Mutex
	platformID map[string]int      // platform name (lower case) → numeric ID
	components map[string][]string // platform name (lower case) → enabled components
}

// PSMComponents returns the session components (SessionComponents: PSMP-*
// left out) enabled on a target platform of the vault (its name, e.g.
// "UnixSSHKeys", the asset's PlatformID). An error when the vault refuses to describe its platforms
// (the caller then keeps the configured component).
func (c *Client) PSMComponents(platform string) ([]string, error) {
	if _, err := c.currentToken(); err != nil {
		return nil, err
	}
	platforms, err := targetplatforms.NewIdsecPCloudTargetPlatformsService(c.isp)
	if err != nil {
		return nil, err
	}
	vault, err := accounts.NewIdsecPCloudAccountsService(c.isp)
	if err != nil {
		return nil, err
	}
	return c.psmCache.lookup(platforms.List, vault.ISPClient().Get, platform)
}

func (pc *psmComponentCache) lookup(listPlatforms platformsFn, get getterFn, platform string) ([]string, error) {
	key := strings.ToLower(strings.TrimSpace(platform))
	if key == "" {
		return nil, fmt.Errorf("no platform")
	}
	pc.mu.Lock()
	if list, ok := pc.components[key]; ok {
		pc.mu.Unlock()
		return list, nil
	}
	ids := pc.platformID
	pc.mu.Unlock()

	if ids == nil {
		platforms, err := listPlatforms()
		if err != nil {
			return nil, sdkError(err)
		}
		ids = map[string]int{}
		for _, p := range platforms {
			if p != nil && p.PlatformID != "" {
				ids[strings.ToLower(p.PlatformID)] = p.ID
			}
		}
		pc.mu.Lock()
		pc.platformID = ids
		pc.mu.Unlock()
	}
	id, ok := ids[key]
	if !ok {
		return nil, fmt.Errorf("unknown platform %s", platform)
	}
	var psm struct {
		Connectors []struct {
			ID      string `json:"PSMConnectorID"`
			Enabled bool   `json:"Enabled"`
		} `json:"PSMConnectors"`
	}
	if err := getJSON(get, fmt.Sprintf(platformSessionRoute, id), &psm); err != nil {
		return nil, err
	}
	var enabled []string
	for _, cc := range psm.Connectors {
		if cc.Enabled {
			enabled = append(enabled, cc.ID)
		}
	}
	list := SessionComponents(enabled)
	pc.mu.Lock()
	if pc.components == nil {
		pc.components = map[string][]string{}
	}
	pc.components[key] = list
	pc.mu.Unlock()
	return list, nil
}

func getJSON(get getterFn, route string, out any) error {
	resp, err := get(context.Background(), route, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s", vaultError(resp.StatusCode, data))
	}
	return json.Unmarshal(data, out)
}

// ChoosePSMComponent picks the connection component of a PSM connection to an
// RDP or SSH target: the configured one when the platform enables it (or when
// the enabled ones are unknown), otherwise an enabled one of the protocol
// (PSM-RDP / PSM-SSH first). PSMP-* components (the SSH proxy, used by SSH
// clients) have no HTML5 gateway: only as a last resort.
func ChoosePSMComponent(protocol, configured string, enabled []string) string {
	if len(enabled) == 0 {
		return configured
	}
	for _, cc := range enabled {
		if strings.EqualFold(cc, configured) {
			return cc
		}
	}
	want := strings.ToUpper(protocol)
	pick := func(match func(string) bool) string {
		for _, cc := range enabled {
			u := strings.ToUpper(cc)
			if !strings.HasPrefix(u, "PSMP-") && match(u) {
				return cc
			}
		}
		return ""
	}
	if cc := pick(func(u string) bool { return u == "PSM-"+want }); cc != "" {
		return cc
	}
	if cc := pick(func(u string) bool { return strings.Contains(u, want) }); cc != "" {
		return cc
	}
	if cc := pick(func(string) bool { return true }); cc != "" {
		return cc
	}
	return enabled[0]
}

// SessionComponents are the components that open a session through the HTML5
// gateway: all but PSMP-* (the SSH proxy, used by SSH clients).
func SessionComponents(list []string) []string {
	out := []string{}
	for _, cc := range list {
		if cc != "" && !strings.HasPrefix(strings.ToUpper(cc), "PSMP-") {
			out = append(out, cc)
		}
	}
	return out
}

// OrderPSMComponents is the session components of an account with the one
// ChoosePSMComponent would pick first (the default of a choice), the others
// in their order.
func OrderPSMComponents(protocol, configured string, list []string) []string {
	list = SessionComponents(list)
	if len(list) == 0 {
		return list
	}
	first := ChoosePSMComponent(protocol, configured, list)
	out := []string{first}
	for _, cc := range list {
		if cc != first {
			out = append(out, cc)
		}
	}
	return out
}
