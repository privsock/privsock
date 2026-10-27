package rdpembed

import (
	"fmt"
	"os"
	"sync"
	"time"
)

// Diagnostic trace of the embedded RDP pipeline (settings → Diagnostic):
// lines "<unix µs> <event> <details>" appended to the given file.
var (
	traceMu   sync.Mutex
	traceFile *os.File
)

// SetTrace enables the trace into path ("" disables it).
func SetTrace(path string) error {
	traceMu.Lock()
	defer traceMu.Unlock()
	if traceFile != nil {
		traceFile.Close()
		traceFile = nil
	}
	if path == "" {
		return nil
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	traceFile = f
	return nil
}

func tracef(format string, args ...interface{}) {
	traceMu.Lock()
	defer traceMu.Unlock()
	if traceFile == nil {
		return
	}
	fmt.Fprintf(traceFile, "%d "+format+"\n", append([]interface{}{time.Now().UnixMicro()}, args...)...)
}
