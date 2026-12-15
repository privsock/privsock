package netproxy

import (
	"net/url"
	"os"
	"strings"
	"sync"
)

// The proxy environment variables (HTTPS_PROXY, HTTP_PROXY, ALL_PROXY,
// NO_PROXY, upper or lower case) are the system's proxy on Linux and a
// fallback elsewhere. They are read once, at start; ClearEnvironment then
// removes them from the process, so that the libraries and programs started
// by the application (FreeRDP reads HTTPS_PROXY by itself) follow the
// routing of this package only.

var proxyEnvVars = []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "ALL_PROXY", "all_proxy", "NO_PROXY", "no_proxy"}

type envConfig struct {
	https, http, all, noProxy string
}

var (
	envMu  sync.RWMutex
	envCfg = readEnv(os.Getenv)
)

func readEnv(get func(string) string) envConfig {
	pick := func(names ...string) string {
		for _, n := range names {
			if v := strings.TrimSpace(get(n)); v != "" {
				return v
			}
		}
		return ""
	}
	return envConfig{
		https:   pick("HTTPS_PROXY", "https_proxy"),
		http:    pick("HTTP_PROXY", "http_proxy"),
		all:     pick("ALL_PROXY", "all_proxy"),
		noProxy: pick("NO_PROXY", "no_proxy"),
	}
}

// ClearEnvironment removes the proxy variables from the process (read
// before).
func ClearEnvironment() {
	for _, n := range proxyEnvVars {
		_ = os.Unsetenv(n)
	}
}

// envProxy is the proxy the environment gives for host (nil: none, or an
// exception of NO_PROXY).
func envProxy(host string) *url.URL {
	envMu.RLock()
	e := envCfg
	envMu.RUnlock()
	if bypassed(e.noProxy, host) {
		return nil
	}
	for _, v := range []string{e.https, e.http, e.all} {
		if v == "" {
			continue
		}
		if u, err := ParseProxyURL(v); err == nil {
			return u
		}
	}
	return nil
}
