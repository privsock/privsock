package launch

import (
	"os/exec"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// OpenWithSystem opens a file or a folder with its default application, as
// a double click in Explorer does (ShellExecute "open"): a folder in
// Explorer, an .rdp file in the Remote Desktop client, a page in the
// browser. An .rdp file without association still goes to mstsc.
func OpenWithSystem(path string) error {
	verb, _ := windows.UTF16PtrFromString("open")
	file, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	err = windows.ShellExecute(0, verb, file, nil, nil, windows.SW_SHOWNORMAL)
	if err != nil && strings.EqualFold(filepath.Ext(path), ".rdp") {
		return startDetached(exec.Command("mstsc.exe", path))
	}
	return err
}
