package i18n

import (
	"os"
	"os/exec"
	"strings"
)

// systemLanguages returns the preferred languages of the user, the macOS
// setting first (applications started from the Finder have no LANG).
func systemLanguages() []string {
	var out []string
	if b, err := exec.Command("defaults", "read", "-g", "AppleLanguages").Output(); err == nil {
		// ( "fr-FR", "en-US" )
		for _, f := range strings.FieldsFunc(string(b), func(r rune) bool { return strings.ContainsRune("(),\"\n\t ", r) }) {
			out = append(out, f)
		}
	}
	return append(out, envLanguages()...)
}

func envLanguages() []string {
	var out []string
	for _, k := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := os.Getenv(k); v != "" && v != "C" && v != "POSIX" {
			out = append(out, v)
		}
	}
	return out
}
