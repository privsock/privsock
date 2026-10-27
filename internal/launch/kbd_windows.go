package launch

import (
	"syscall"
	"unsafe"
)

// DetectKeyboardLayout returns the active Windows keyboard layout (KLID).
func DetectKeyboardLayout() uint32 {
	proc := syscall.NewLazyDLL("user32.dll").NewProc("GetKeyboardLayoutNameW")
	buf := make([]uint16, 9) // KL_NAMELENGTH
	if r, _, _ := proc.Call(uintptr(unsafe.Pointer(&buf[0]))); r == 0 {
		return 0
	}
	return ParseKeyboardLayout(syscall.UTF16ToString(buf))
}
