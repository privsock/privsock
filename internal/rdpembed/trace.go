package rdpembed

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Diagnostic trace of the embedded RDP pipeline, enabled when the file
// "rdp-trace.on" exists in the application data directory. Lines are written
// to "rdp-trace.log" next to it: "<unix µs> <event> <details>".
var (
	traceOnce sync.Once
	traceMu   sync.Mutex
	traceFile *os.File
)

// TraceDir is set by the application to its data directory.
var TraceDir string

func tracef(format string, args ...interface{}) {
	traceOnce.Do(func() {
		if TraceDir == "" {
			return
		}
		if _, err := os.Stat(filepath.Join(TraceDir, "rdp-trace.on")); err != nil {
			return
		}
		traceFile, _ = os.OpenFile(filepath.Join(TraceDir, "rdp-trace.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	})
	if traceFile == nil {
		return
	}
	traceMu.Lock()
	defer traceMu.Unlock()
	fmt.Fprintf(traceFile, "%d "+format+"\n", append([]interface{}{time.Now().UnixMicro()}, args...)...)
}
