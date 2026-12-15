//go:build !windows && !(darwin && cgo)

package netproxy

// systemProxies: no system setting read here (Linux: the environment
// variables are the system's proxy, see envProxy).
func systemProxies(string, int) ([]string, string, error) {
	return nil, SourceSystem, nil
}
