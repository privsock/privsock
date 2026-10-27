//go:build !freerdp

package rdpembed

import "errors"

// Available reports whether the embedded FreeRDP engine is compiled in
// (build with -tags freerdp).
func Available() bool { return false }

func startEngine(*Session, []string) error {
	return errors.New("moteur RDP intégré non compilé (option -tags freerdp)")
}
