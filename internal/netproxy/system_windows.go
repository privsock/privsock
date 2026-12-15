//go:build windows

package netproxy

import (
	"net"
	"strconv"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The proxy of Windows: the user's settings (Settings → Network → Proxy,
// read through WinHTTP like Edge does): an automatic configuration script or
// automatic detection, run by WinHTTP for the URL, else the manual proxy and
// its exceptions.

var (
	winhttp                   = windows.NewLazySystemDLL("winhttp.dll")
	procGetIEProxyConfig      = winhttp.NewProc("WinHttpGetIEProxyConfigForCurrentUser")
	procWinHttpOpen           = winhttp.NewProc("WinHttpOpen")
	procWinHttpGetProxyForUrl = winhttp.NewProc("WinHttpGetProxyForUrl")
	procWinHttpSetTimeouts    = winhttp.NewProc("WinHttpSetTimeouts")
	procWinHttpCloseHandle    = winhttp.NewProc("WinHttpCloseHandle")
	procGlobalFree            = windows.NewLazySystemDLL("kernel32.dll").NewProc("GlobalFree")
)

const (
	winhttpAccessTypeNoProxy = 1
	winhttpAutoProxyDetect   = 0x1
	winhttpAutoProxyURL      = 0x2
	winhttpDetectDHCP        = 0x1
	winhttpDetectDNS         = 0x2
)

type ieProxyConfig struct {
	autoDetect    int32
	autoConfigURL *uint16
	proxy         *uint16
	proxyBypass   *uint16
}

type autoProxyOptions struct {
	flags            uint32
	autoDetectFlags  uint32
	autoConfigURL    *uint16
	reserved         uintptr
	reserved2        uint32
	autoLogonIfChall int32
}

type proxyInfo struct {
	accessType  uint32
	proxy       *uint16
	proxyBypass *uint16
}

func takeString(p *uint16) string {
	if p == nil {
		return ""
	}
	s := windows.UTF16PtrToString(p)
	procGlobalFree.Call(uintptr(unsafe.Pointer(p)))
	return s
}

func systemProxies(host string, port int) ([]string, string, error) {
	var ie ieProxyConfig
	if r, _, err := procGetIEProxyConfig.Call(uintptr(unsafe.Pointer(&ie))); r == 0 {
		return nil, "", err
	}
	autoURL := takeString(ie.autoConfigURL)
	static := takeString(ie.proxy)
	bypass := takeString(ie.proxyBypass)
	target := "https://" + net.JoinHostPort(host, strconv.Itoa(port)) + "/"
	if ie.autoDetect != 0 || autoURL != "" {
		if list, err := winAutoProxy(target, autoURL, ie.autoDetect != 0); err == nil {
			return list, SourcePAC, nil
		}
		// No script found or it failed: the manual proxy, if any.
	}
	if static == "" {
		return nil, SourceSystem, nil
	}
	if winBypassed(bypass, host) {
		return []string{"DIRECT"}, SourceBypass, nil
	}
	return []string{winProxyFor(static)}, SourceSystem, nil
}

// winAutoProxy runs the automatic configuration (script URL and / or
// detection) for target through WinHTTP.
func winAutoProxy(target, scriptURL string, detect bool) ([]string, error) {
	agent, _ := syscall.UTF16PtrFromString("privsock")
	h, _, err := procWinHttpOpen.Call(uintptr(unsafe.Pointer(agent)), winhttpAccessTypeNoProxy, 0, 0, 0)
	if h == 0 {
		return nil, err
	}
	defer procWinHttpCloseHandle.Call(h)
	// Resolve, connect, send, receive (ms): a detection without answer must not hang.
	procWinHttpSetTimeouts.Call(h, 5000, 5000, 5000, 5000)
	opts := autoProxyOptions{autoLogonIfChall: 1}
	if detect {
		opts.flags |= winhttpAutoProxyDetect
		opts.autoDetectFlags = winhttpDetectDHCP | winhttpDetectDNS
	}
	if scriptURL != "" {
		opts.flags |= winhttpAutoProxyURL
		opts.autoConfigURL, _ = syscall.UTF16PtrFromString(scriptURL)
	}
	u, _ := syscall.UTF16PtrFromString(target)
	var info proxyInfo
	if r, _, err := procWinHttpGetProxyForUrl.Call(h, uintptr(unsafe.Pointer(u)), uintptr(unsafe.Pointer(&opts)), uintptr(unsafe.Pointer(&info))); r == 0 {
		return nil, err
	}
	list := takeString(info.proxy)
	takeString(info.proxyBypass)
	if info.accessType == winhttpAccessTypeNoProxy || list == "" {
		return []string{"DIRECT"}, nil
	}
	return winProxyList(list), nil
}
