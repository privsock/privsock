package pam

import (
	"context"
	"fmt"
	assetsmodels "github.com/cyberark/idsec-sdk-golang/pkg/services/access/assets/models"
	"io"
	"net/http"
	"strings"
	"testing"
)

// fakePortal serves the asset list by pages of at most 50, like the portal:
// a larger limit is refused (HTTP 400), the next page is asked with "token".
type fakePortal struct {
	total int
	calls []map[string]string
}

func (f *fakePortal) Get(_ context.Context, route string, params interface{}) (*http.Response, error) {
	q := params.(map[string]string)
	f.calls = append(f.calls, q)
	reply := func(code int, body string) *http.Response {
		return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body))}
	}
	if route != assetsRoute {
		return reply(404, "{}"), nil
	}
	limit := 50
	if l := q["limit"]; l != "" {
		fmt.Sscan(l, &limit)
	}
	if limit > 50 {
		return reply(400, `{"code":"400","description":"The provided input doesn't match the expected schema"}`), nil
	}
	offset := 0
	if tok := q["token"]; tok != "" {
		fmt.Sscanf(tok, "off-%d", &offset)
	}
	var items []string
	for i := offset; i < offset+limit && i < f.total; i++ {
		items = append(items, fmt.Sprintf(`{"assetId":"a%d","protocol":"SSH","address":"10.0.0.%d","accessMethod":"Vaulted"}`, i, i%250))
	}
	next := ""
	if offset+limit < f.total {
		next = fmt.Sprintf(`, "nextToken": "off-%d"`, offset+limit)
	}
	return reply(200, `{"diagnostics":{"status":"success"},"assets":[`+strings.Join(items, ",")+`]`+next+`}`), nil
}

func TestListAllAssetsPages(t *testing.T) {
	for _, total := range []int{0, 12, 50, 51, 137} {
		f := &fakePortal{total: total}
		list, err := listAllAssets(f, nil)
		if err != nil {
			t.Fatalf("%d assets: %v", total, err)
		}
		if len(list) != total {
			t.Fatalf("%d assets: got %d", total, len(list))
		}
		seen := map[string]bool{}
		for _, a := range list {
			if seen[a.AssetID] {
				t.Fatalf("%d assets: %s twice", total, a.AssetID)
			}
			seen[a.AssetID] = true
		}
		want := total/50 + 1
		if total > 0 && total%50 == 0 {
			want = total / 50
		}
		if len(f.calls) != want || f.calls[0]["limit"] != "50" {
			t.Fatalf("%d assets: %d calls %v", total, len(f.calls), f.calls)
		}
	}
}

// More than 10,000 assets are all read, the progress reported after each page.
func TestListAllAssetsLarge(t *testing.T) {
	f := &fakePortal{total: 12345}
	var reads []int
	list, err := listAllAssets(f, func(all []*assetsmodels.IdsecAccessAssetsAsset) { reads = append(reads, len(all)) })
	if err != nil || len(list) != 12345 {
		t.Fatalf("%d assets, %v", len(list), err)
	}
	if len(reads) != 247 || reads[0] != 50 || reads[len(reads)-1] != 12345 {
		t.Fatalf("progress %d reports, first %d, last %d", len(reads), reads[0], reads[len(reads)-1])
	}
}

// A portal that keeps returning the same token does not loop forever.
type stuckPortal struct{ calls int }

func (s *stuckPortal) Get(context.Context, string, interface{}) (*http.Response, error) {
	s.calls++
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"assets":[{"assetId":"x"}],"nextToken":"same"}`))}, nil
}

func TestListAllAssetsStuckToken(t *testing.T) {
	s := &stuckPortal{}
	if _, err := listAllAssets(s, nil); err != nil || s.calls != 2 {
		t.Fatalf("calls %d, err %v", s.calls, err)
	}
}

func TestListAllAssetsError(t *testing.T) {
	f := &fakePortal{total: 10}
	_, err := fetchAssetPage(&limitPortal{f}, "")
	if err == nil || !strings.Contains(err.Error(), "400") {
		t.Fatalf("expected the portal error, got %v", err)
	}
}

// limitPortal asks for too many assets, as the SDK does.
type limitPortal struct{ f *fakePortal }

func (l *limitPortal) Get(ctx context.Context, route string, _ interface{}) (*http.Response, error) {
	return l.f.Get(ctx, route, map[string]string{"limit": "1000"})
}
