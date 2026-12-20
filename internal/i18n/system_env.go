//go:build !windows

package i18n

import "os"

// envLanguages returns the locale of the environment (LC_ALL, LC_MESSAGES,
// LANG), without the C locale.
func envLanguages() []string {
	var out []string
	for _, k := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := os.Getenv(k); v != "" && v != "C" && v != "POSIX" {
			out = append(out, v)
		}
	}
	return out
}
