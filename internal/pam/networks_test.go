package pam

import (
	"context"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

// fakePoolService serves the networks (two pages) and the pools of the
// connector management service; poolsCode != 200 refuses the pools.
type fakePoolService struct {
	restStub
	networksCode int
	poolsCode    int
	calls        []string
}

func (f *fakePoolService) Get(_ context.Context, route string, params interface{}) (*http.Response, error) {
	q, _ := params.(map[string]string)
	f.calls = append(f.calls, route+"?"+q["continuationToken"])
	reply := func(code int, body string) *http.Response {
		return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body))}
	}
	switch route {
	case networksRoute:
		if f.networksCode != 0 && f.networksCode != 200 {
			return reply(f.networksCode, `{"error":"forbidden"}`), nil
		}
		if q["continuationToken"] == "" {
			return reply(200, `{"resources":[{"id":"n2","name":"tf-demo","createdAt":1700000000},{"id":"n0","name":""}],
				"page":{"pageSize":2,"continuationToken":"p2","totalResourcesCount":3}}`), nil
		}
		return reply(200, `{"resources":[{"id":"n1","name":"dmz"}],"page":{"pageSize":1,"continuationToken":null,"totalResourcesCount":3}}`), nil
	case poolsRoute:
		if f.poolsCode != 0 && f.poolsCode != 200 {
			return reply(f.poolsCode, `{}`), nil
		}
		return reply(200, `{"resources":[{"id":"p1","name":"pool-a","description":"","assignedNetworkIds":["n1","n2"]},
			{"id":"p2","name":"pool-b","assignedNetworkIds":["n2","unknown"]}],"page":{"continuationToken":null}}`), nil
	}
	return reply(404, `{}`), nil
}

func TestListNetworks(t *testing.T) {
	f := &fakePoolService{}
	list, err := listNetworks(f)
	if err != nil {
		t.Fatal(err)
	}
	want := []Network{
		{ID: "n1", Name: "dmz", Pools: []string{"pool-a"}},
		{ID: "n2", Name: "tf-demo", Pools: []string{"pool-a", "pool-b"}},
	}
	if !reflect.DeepEqual(list, want) {
		t.Fatalf("networks %+v, want %+v", list, want)
	}
	if want := []string{networksRoute + "?", networksRoute + "?p2", poolsRoute + "?"}; !reflect.DeepEqual(f.calls, want) {
		t.Fatalf("calls %v, want %v", f.calls, want)
	}
}

// The pools refused: the networks still come, without pool names.
func TestListNetworksWithoutPools(t *testing.T) {
	list, err := listNetworks(&fakePoolService{poolsCode: 403})
	if err != nil || len(list) != 2 || len(list[0].Pools) != 0 || list[0].Pools == nil {
		t.Fatalf("networks %+v %v", list, err)
	}
}

// The networks refused (end users without the right): an error, the
// interface falls back to free text.
func TestListNetworksRefused(t *testing.T) {
	_, err := listNetworks(&fakePoolService{networksCode: 403})
	if err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("expected the HTTP error, got %v", err)
	}
}

// A service that keeps returning the same token does not loop forever.
type stuckPoolService struct {
	restStub
	calls int
}

func (s *stuckPoolService) Get(context.Context, string, interface{}) (*http.Response, error) {
	s.calls++
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"resources":[{"id":"x","name":"x"}],"page":{"continuationToken":"same"}}`))}, nil
}

func TestListNetworksStuckToken(t *testing.T) {
	s := &stuckPoolService{}
	if _, err := listPoolService(s, networksRoute); err != nil || s.calls != 2 {
		t.Fatalf("calls %d, err %v", s.calls, err)
	}
}
