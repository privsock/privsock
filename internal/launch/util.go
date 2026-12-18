// Package launch starts external clients (FreeRDP, OpenSSH in a terminal)
// and builds the PAM connection strings.
package launch

import (
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"privsock/internal/i18n"
)

// Expand replaces {name} placeholders in tpl.
func Expand(tpl string, vars map[string]string) string {
	out := tpl
	for k, v := range vars {
		out = strings.ReplaceAll(out, "{"+k+"}", v)
	}
	return out
}

// SplitArgs splits a command line honouring single and double quotes.
func SplitArgs(s string) ([]string, error) {
	var args []string
	var cur strings.Builder
	inArg := false
	var quote rune
	for _, r := range s {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote = r
			inArg = true
		case r == ' ' || r == '\t' || r == '\n':
			if inArg {
				args = append(args, cur.String())
				cur.Reset()
				inArg = false
			}
		default:
			cur.WriteRune(r)
			inArg = true
		}
	}
	if quote != 0 {
		return nil, i18n.Error("launch.unclosed_quote_in_arguments")
	}
	if inArg {
		args = append(args, cur.String())
	}
	return args, nil
}

// startDetached starts a program the application does not follow (a
// terminal, a file opener) and reaps it when it exits, so that it does not
// stay a zombie process.
func startDetached(cmd *exec.Cmd) error {
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// ShellQuote quotes s for a POSIX shell.
func ShellQuote(s string) string {
	if s == "" {
		return "''"
	}
	if !strings.ContainsAny(s, " \t\n'\"\\$`!#&|;()<>*?[]{}~@") {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

var (
	tempMu    sync.Mutex
	tempFiles = map[string]struct{}{}
)

// WriteSecretFile writes content to a private temp file that is removed after
// ttl (or by CleanupTempFiles on exit).
func WriteSecretFile(pattern, content string, ttl time.Duration) (string, error) {
	f, err := os.CreateTemp("", pattern)
	if err != nil {
		return "", err
	}
	path := f.Name()
	if _, err := f.WriteString(content); err != nil {
		f.Close()
		os.Remove(path)
		return "", err
	}
	if err := f.Close(); err != nil {
		os.Remove(path)
		return "", err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		os.Remove(path)
		return "", err
	}
	RemoveLater(path, ttl)
	return path, nil
}

// RemoveLater schedules the deletion of a temp file or directory.
func RemoveLater(path string, ttl time.Duration) {
	tempMu.Lock()
	tempFiles[path] = struct{}{}
	tempMu.Unlock()
	time.AfterFunc(ttl, func() {
		tempMu.Lock()
		delete(tempFiles, path)
		tempMu.Unlock()
		os.RemoveAll(path)
	})
}

// CleanupTempFiles removes every pending secret file immediately.
func CleanupTempFiles() {
	tempMu.Lock()
	defer tempMu.Unlock()
	for p := range tempFiles {
		os.RemoveAll(p)
	}
	tempFiles = map[string]struct{}{}
}
