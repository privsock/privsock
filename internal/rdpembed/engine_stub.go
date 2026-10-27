//go:build !freerdp

package rdpembed

import "pam-desktop-manager/internal/i18n"

// Available reports whether the embedded FreeRDP engine is compiled in
// (build with -tags freerdp).
func Available() bool { return false }

func startEngine(*Session, []string) error {
	return i18n.Error("moteur RDP intégré non compilé (option -tags freerdp)")
}
