package sshterm

import (
	"os"
	"testing"
)

// TestMain makes the tests hermetic: OpenSSH reads no configuration file
// (neither ~/.ssh/config nor the system's), and NewManager sweeps a private
// folder instead of the real temporary folder (the developer's own key
// files stay where they are).
func TestMain(m *testing.M) {
	if os.Getenv("PRIVSOCK_SFTP_HELPER") == "1" {
		serveSFTPHelper()
	}
	opensshConfigFile = "none"
	dir, err := os.MkdirTemp("", "sshterm-sweep-")
	if err != nil {
		panic(err)
	}
	keySweepDir = func() string { return dir }
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}
