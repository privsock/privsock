package i18n

import (
	"os/exec"
	"strings"
)

// systemLanguages returns the preferred languages of the user, the macOS
// setting first (applications started from the Finder have no LANG).
func systemLanguages() []string {
	var out []string
	if b, err := exec.Command("defaults", "read", "-g", "AppleLanguages").Output(); err == nil {
		// ( "fr-FR", "en-US" )
		out = strings.FieldsFunc(string(b), func(r rune) bool { return strings.ContainsRune("(),\"\n\t ", r) })
	}
	return append(out, envLanguages()...)
}
