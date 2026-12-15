package launch

import (
	"os"
	"testing"

	"privsock/internal/netproxy"
)

// The tests do not follow the network proxy of the computer running them.
func TestMain(m *testing.M) {
	_ = netproxy.Configure(netproxy.Config{Mode: netproxy.ModeNone})
	os.Exit(m.Run())
}
