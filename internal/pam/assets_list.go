package pam

import (
	"context"
	"io"
	"net/http"
	"strconv"

	"github.com/cyberark/idsec-sdk-golang/pkg/common"
	assetsmodels "github.com/cyberark/idsec-sdk-golang/pkg/services/access/assets/models"
	"github.com/mitchellh/mapstructure"

	"privsock/internal/i18n"
)

// The access portal returns the assets by pages: it refuses a limit above 50
// ("The provided input doesn't match the expected schema", HTTP 400, while
// the SDK sends 1000) and gives the next page with "nextToken", passed back
// as the "token" parameter. The SDK reads one page only, hence this loop.
const (
	assetsRoute    = "/api/assets"
	assetsPageSize = 50
)

// assetsMaxPages (500,000 assets) is a guard against a portal looping with
// ever new tokens (a variable for the tests).
var assetsMaxPages = 10000

// assetPage is one page of the portal's asset list.
type assetPage struct {
	assets []*assetsmodels.IdsecAccessAssetsAsset
	next   string
}

// getter is the HTTP GET of the platform client (the SDK's ISP client).
type getter interface {
	Get(ctx context.Context, route string, params interface{}) (*http.Response, error)
}

func fetchAssetPage(g getter, token string) (assetPage, error) {
	query := map[string]string{"limit": strconv.Itoa(assetsPageSize)}
	if token != "" {
		query["token"] = token
	}
	resp, err := g.Get(context.Background(), assetsRoute, query)
	if err != nil {
		return assetPage{}, i18n.Errorf("pam.assets_request_failed", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 2000))
		return assetPage{}, i18n.Errorf("pam.assets_http_error", resp.StatusCode, body)
	}
	decoded, err := common.DeserializeJSONSnake(resp.Body)
	if err != nil {
		return assetPage{}, i18n.Errorf("pam.assets_decode_failed", err)
	}
	m, ok := decoded.(map[string]interface{})
	if !ok {
		return assetPage{}, i18n.Error("pam.assets_unexpected_response")
	}
	var page assetPage
	if list, ok := m["assets"].([]interface{}); ok {
		if err := mapstructure.Decode(list, &page.assets); err != nil {
			return assetPage{}, i18n.Errorf("pam.assets_decode_failed", err)
		}
	}
	page.next, _ = m["next_token"].(string)
	return page, nil
}

// listAllAssets reads every page of the portal's asset list (the pages are
// chained by their token: one after the other). onPage, when set, gets the
// assets read so far after each page (not to be kept nor changed).
//
// The list is complete or it is an error: a failed page, a token given twice
// (the portal loops: reading on would repeat pages, stopping would truncate)
// or more than assetsMaxPages pages. The pages read before an error are not
// returned: the caller keeps the list it had (or the one onPage gave it).
func listAllAssets(g getter, onPage func(all []*assetsmodels.IdsecAccessAssetsAsset)) ([]*assetsmodels.IdsecAccessAssetsAsset, error) {
	var all []*assetsmodels.IdsecAccessAssetsAsset
	seen := map[string]bool{}
	token := ""
	for range assetsMaxPages {
		page, err := fetchAssetPage(g, token)
		if err != nil {
			return nil, err
		}
		all = append(all, page.assets...)
		if onPage != nil {
			onPage(all)
		}
		if page.next == "" {
			return all, nil
		}
		if seen[page.next] {
			return nil, i18n.Error("pam.assets_token_repeated")
		}
		seen[page.next] = true
		token = page.next
	}
	return nil, i18n.Errorf("pam.assets_too_many_pages", assetsMaxPages)
}
