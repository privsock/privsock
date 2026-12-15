//go:build darwin && cgo

package netproxy

/*
#cgo LDFLAGS: -framework CoreFoundation -framework CFNetwork
#include <CoreFoundation/CoreFoundation.h>
#include <CFNetwork/CFNetwork.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

// The proxies macOS gives for a URL (network settings: proxies per scheme,
// exceptions, automatic configuration script run by CFNetwork), as a list
// "DIRECT; PROXY host:port; ..." (malloc'd), or NULL with *err set.

typedef struct {
	CFArrayRef proxies;
	CFErrorRef error;
	int done;
} psPAC;

static void psPACDone(void* client, CFArrayRef proxies, CFErrorRef error) {
	psPAC* r = (psPAC*)client;
	if (error)
		r->error = (CFErrorRef)CFRetain(error);
	else if (proxies)
		r->proxies = (CFArrayRef)CFRetain(proxies);
	r->done = 1;
	CFRunLoopStop(CFRunLoopGetCurrent());
}

static void psAppend(char** out, const char* s) {
	size_t n = *out ? strlen(*out) : 0;
	char* p = realloc(*out, n + strlen(s) + 3);
	if (!p)
		return;
	if (n) {
		memcpy(p + n, "; ", 2);
		n += 2;
	}
	strcpy(p + n, s);
	*out = p;
}

static void psAppendProxies(char** out, CFArrayRef list, CFURLRef url, int depth, int* pac);

// psRunPAC runs an automatic configuration script (URL or text) for url.
static CFArrayRef psRunPAC(CFDictionaryRef proxy, CFURLRef url) {
	psPAC r = {0};
	CFStreamClientContext ctx = {0, &r, NULL, NULL, NULL};
	CFRunLoopSourceRef src = NULL;
	CFURLRef script = CFDictionaryGetValue(proxy, kCFProxyAutoConfigurationURLKey);
	CFStringRef js = CFDictionaryGetValue(proxy, kCFProxyAutoConfigurationJavaScriptKey);
	if (script)
		src = CFNetworkExecuteProxyAutoConfigurationURL(script, url, psPACDone, &ctx);
	else if (js)
		src = CFNetworkExecuteProxyAutoConfigurationScript(js, url, psPACDone, &ctx);
	if (!src)
		return NULL;
	CFStringRef mode = CFSTR("privsock.proxy");
	CFRunLoopAddSource(CFRunLoopGetCurrent(), src, mode);
	CFAbsoluteTime until = CFAbsoluteTimeGetCurrent() + 10.0;
	while (!r.done && CFAbsoluteTimeGetCurrent() < until)
		CFRunLoopRunInMode(mode, until - CFAbsoluteTimeGetCurrent(), false);
	CFRunLoopRemoveSource(CFRunLoopGetCurrent(), src, mode);
	CFRunLoopSourceInvalidate(src);
	CFRelease(src);
	if (r.error)
		CFRelease(r.error);
	return r.proxies;
}

static void psAppendProxies(char** out, CFArrayRef list, CFURLRef url, int depth, int* pac) {
	CFIndex n = list ? CFArrayGetCount(list) : 0;
	for (CFIndex i = 0; i < n; i++) {
		CFDictionaryRef p = CFArrayGetValueAtIndex(list, i);
		CFStringRef type = CFDictionaryGetValue(p, kCFProxyTypeKey);
		if (!type)
			continue;
		if (CFEqual(type, kCFProxyTypeNone)) {
			psAppend(out, "DIRECT");
		} else if (CFEqual(type, kCFProxyTypeHTTP) || CFEqual(type, kCFProxyTypeHTTPS)) {
			// Both are reached in clear: "HTTPS" is the proxy of the https URLs.
			CFStringRef host = CFDictionaryGetValue(p, kCFProxyHostNameKey);
			CFNumberRef port = CFDictionaryGetValue(p, kCFProxyPortNumberKey);
			char h[256] = {0};
			int portNum = 0;
			if (!host || !CFStringGetCString(host, h, sizeof h, kCFStringEncodingUTF8))
				continue;
			if (port)
				CFNumberGetValue(port, kCFNumberIntType, &portNum);
			char entry[300];
			if (portNum > 0)
				snprintf(entry, sizeof entry, "PROXY %s:%d", h, portNum);
			else
				snprintf(entry, sizeof entry, "PROXY %s", h);
			psAppend(out, entry);
		} else if (depth == 0 && (CFEqual(type, kCFProxyTypeAutoConfigurationURL) || CFEqual(type, kCFProxyTypeAutoConfigurationJavaScript))) {
			*pac = 1;
			CFArrayRef got = psRunPAC(p, url);
			if (got) {
				psAppendProxies(out, got, url, depth + 1, pac);
				CFRelease(got);
			}
		}
		// SOCKS and FTP proxies: not used.
	}
}

// psConfigured: whether the network settings set a proxy (HTTP, HTTPS or
// automatic configuration); without one, the environment's applies.
static int psEnabled(CFDictionaryRef settings, CFStringRef key) {
	CFNumberRef n = CFDictionaryGetValue(settings, key);
	int v = 0;
	if (n && CFGetTypeID(n) == CFNumberGetTypeID())
		CFNumberGetValue(n, kCFNumberIntType, &v);
	return v;
}

static int psConfigured(CFDictionaryRef settings) {
	return psEnabled(settings, kCFNetworkProxiesHTTPEnable) || psEnabled(settings, kCFNetworkProxiesHTTPSEnable) ||
		psEnabled(settings, kCFNetworkProxiesProxyAutoConfigEnable) || psEnabled(settings, CFSTR("ProxyAutoDiscoveryEnable"));
}

static char* psSystemProxies(const char* target, int* pac, int* configured) {
	char* out = NULL;
	*pac = 0;
	CFDictionaryRef settings = CFNetworkCopySystemProxySettings();
	if (!settings)
		return NULL;
	*configured = psConfigured(settings);
	CFURLRef url = CFURLCreateWithBytes(NULL, (const UInt8*)target, strlen(target), kCFStringEncodingUTF8, NULL);
	if (url) {
		CFArrayRef list = CFNetworkCopyProxiesForURL(url, settings);
		if (list) {
			psAppendProxies(&out, list, url, 0, pac);
			CFRelease(list);
		}
		CFRelease(url);
	}
	CFRelease(settings);
	if (!out)
		out = strdup("DIRECT");
	return out;
}
*/
import "C"

import (
	"errors"
	"net"
	"runtime"
	"strconv"
	"unsafe"
)

// systemProxies asks macOS which proxies serve a connection to host:port
// (evaluated as an https URL: the proxy of secure connections, which the
// tunnels are). The run loop of the automatic configuration script belongs
// to the calling thread: locked for the call.
func systemProxies(host string, port int) ([]string, string, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	target := C.CString("https://" + net.JoinHostPort(host, strconv.Itoa(port)) + "/")
	defer C.free(unsafe.Pointer(target))
	var pac, configured C.int
	res := C.psSystemProxies(target, &pac, &configured)
	if res == nil {
		return nil, "", errors.New("no system proxy settings")
	}
	defer C.free(unsafe.Pointer(res))
	if configured == 0 {
		return nil, SourceSystem, nil // no proxy set: the environment's, if any
	}
	// CFNetwork applies the exceptions (and the simple host names option).
	list := ParseProxyList(C.GoString(res))
	if pac == 0 && (len(list) == 0 || list[0] == "DIRECT") {
		return []string{"DIRECT"}, SourceBypass, nil
	}
	source := SourceSystem
	if pac != 0 {
		source = SourcePAC
	}
	return list, source, nil
}
