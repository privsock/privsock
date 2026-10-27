package main

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"pam-desktop-manager/internal/i18n"
	"pam-desktop-manager/internal/launch"
	"pam-desktop-manager/internal/pg"
	"pam-desktop-manager/internal/rdpembed"
	"pam-desktop-manager/internal/sshterm"
	"pam-desktop-manager/internal/store"
)

// Diagnostic logs, enabled on demand (settings → Diagnostic) to investigate a
// problem or share it: the RDP pipeline trace and the SFTP starts. They never
// contain passwords or keys, but user, machine and gateway names.

const (
	rdpTraceName = "rdp-trace.log"
	dbTraceName  = "db-trace.log"
)

func (a *App) logFiles() []string {
	return []string{filepath.Join(a.dataDir, rdpTraceName), filepath.Join(a.dataDir, sshterm.SFTPLogName), filepath.Join(a.dataDir, dbTraceName)}
}

var dbTraceMu sync.Mutex

// dbTrace appends a line to the database diagnostic log.
func (a *App) dbTrace(format string, args ...any) {
	dbTraceMu.Lock()
	defer dbTraceMu.Unlock()
	f, err := os.OpenFile(filepath.Join(a.dataDir, dbTraceName), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%s "+format+"\n", append([]any{time.Now().Format("15:04:05.000")}, args...)...)
}

// applyDiagnostics starts or stops the logs according to the settings.
func (a *App) applyDiagnostics(s store.Settings) {
	path := ""
	if s.Diagnostics {
		path = filepath.Join(a.dataDir, rdpTraceName)
	}
	_ = rdpembed.SetTrace(path)
	a.ssh.SetDiagnostics(s.Diagnostics)
	if s.Diagnostics {
		pg.Trace = a.dbTrace
	} else {
		pg.Trace = nil
	}
}

// OpenLogsFolder shows the folder of the diagnostic logs.
func (a *App) OpenLogsFolder() error { return launch.OpenWithSystem(a.dataDir) }

// ClearLogs deletes the diagnostic logs (the trace restarts empty if enabled).
func (a *App) ClearLogs() error {
	_ = rdpembed.SetTrace("")
	for _, f := range a.logFiles() {
		if err := os.Remove(f); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	a.applyDiagnostics(a.store.Settings())
	return nil
}

// CreateDiagnosticReport writes a .zip with the logs, the version, the system
// and the settings, where the user chooses. Returns its path ("" if canceled).
func (a *App) CreateDiagnosticReport() (string, error) {
	home, _ := os.UserHomeDir()
	path, err := wruntime.SaveFileDialog(a.ctx, wruntime.SaveDialogOptions{
		Title:            i18n.T("Enregistrer le rapport de diagnostic"),
		DefaultDirectory: filepath.Join(home, "Downloads"),
		DefaultFilename:  "pam-desktop-manager-diagnostic-" + time.Now().Format("20060102-150405") + ".zip",
		Filters:          []wruntime.FileFilter{{DisplayName: "Zip", Pattern: "*.zip"}},
	})
	if err != nil || path == "" {
		return "", err
	}
	if err := a.writeReport(path); err != nil {
		os.Remove(path)
		return "", err
	}
	return path, nil
}

func (a *App) writeReport(path string) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	z := zip.NewWriter(f)

	st := a.GetState()
	settings, _ := json.MarshalIndent(a.store.Settings(), "", "  ")
	info := fmt.Sprintf("PAM Desktop Manager %s\nSystème : %s/%s\nLangue : %s\nFreeRDP : %s%s\nRDP intégré : %v\nDate : %s\n\nParamètres :\n%s\n",
		Version, runtime.GOOS, runtime.GOARCH, st.Language, st.FreeRDP, st.FreeRDPError, st.RDPEmbedded,
		time.Now().Format(time.RFC3339), settings)
	if err := addZip(z, "info.txt", []byte(info)); err != nil {
		return err
	}
	for _, log := range a.logFiles() {
		src, err := os.Open(log)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		w, err := z.Create(filepath.Base(log))
		if err == nil {
			_, err = io.Copy(w, src)
		}
		src.Close()
		if err != nil {
			return err
		}
	}
	return z.Close()
}

func addZip(z *zip.Writer, name string, data []byte) error {
	w, err := z.Create(name)
	if err != nil {
		return err
	}
	_, err = w.Write(data)
	return err
}
