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

	"privsock/internal/i18n"
	"privsock/internal/launch"
	"privsock/internal/oracle"
	"privsock/internal/pg"
	"privsock/internal/rdpembed"
	"privsock/internal/sshterm"
	"privsock/internal/store"
)

// Diagnostic logs, enabled on demand (settings → Diagnostic) to investigate a
// problem or share it: the RDP pipeline trace (rdp-trace.log), the SFTP
// starts (sftp.log) and the database connection stages (db-trace.log). They
// never contain passwords or keys, but user, machine and gateway names.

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
		pg.SetTrace(a.dbTrace)
		oracle.SetTrace(a.dbTrace)
	} else {
		pg.SetTrace(nil)
		oracle.SetTrace(nil)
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
	if a.ui == nil {
		return "", errNoUI
	}
	path, err := a.ui.SaveFile(saveOptions{
		Title:      i18n.T("diagnostics.save_diagnostic_report"),
		Directory:  filepath.Join(home, "Downloads"),
		Filename:   "privsock-diagnostic-" + time.Now().Format("20060102-150405") + ".zip",
		FilterName: "Zip", FilterPattern: "*.zip",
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
	// For the developers: in English, whatever the language of the interface.
	info := fmt.Sprintf("Privilege Socket %s\nSystem: %s/%s\nLanguage: %s\nFreeRDP: %s%s\nEmbedded RDP: %v\nDate: %s\n\nSettings:\n%s\n",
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
