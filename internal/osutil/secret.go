package osutil

import (
	"errors"
	"os"
	"sync"
	"time"
)

var (
	tempMu    sync.Mutex
	tempFiles = map[string]struct{}{}
)

// CreateSecretFile writes content to a new private (0600) temporary file
// named after pattern (os.CreateTemp) and returns its path; the caller
// removes it.
func CreateSecretFile(pattern string, content []byte) (string, error) {
	f, err := os.CreateTemp("", pattern)
	if err != nil {
		return "", err
	}
	path := f.Name()
	_, werr := f.Write(content)
	if err := errors.Join(werr, f.Close()); err != nil {
		os.Remove(path)
		return "", err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		os.Remove(path)
		return "", err
	}
	return path, nil
}

// WriteSecretFile writes content to a private temp file that is removed after
// ttl (or by CleanupTempFiles on exit).
func WriteSecretFile(pattern, content string, ttl time.Duration) (string, error) {
	path, err := CreateSecretFile(pattern, []byte(content))
	if err != nil {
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
