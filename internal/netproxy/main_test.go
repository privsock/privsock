package netproxy

import (
	"os"
	"testing"
)

// TestMain makes the tests hermetic (neither the proxy of the computer nor
// its environment variables) and lets the test binary stand for the
// application's executable as OpenSSH's ProxyCommand (ConnectFlag), as
// main does.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == ConnectFlag {
		os.Exit(RunConnect(os.Args[2:]))
	}
	lookupSystem = func(string, int) ([]string, string, error) { return nil, "", nil }
	envCfg = envConfig{}
	_ = Configure(Config{Mode: ModeNone})
	os.Exit(m.Run())
}
