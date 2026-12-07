//go:build freerdp

// Thin C layer over libfreerdp used by the embedded RDP engine. It owns the
// FreeRDP client context and forwards frames, pointer shapes and events to Go.
#ifndef PRIVSOCK_RDP_SHIM_H
#define PRIVSOCK_RDP_SHIM_H

#include <stdint.h>

enum {
	SRDP_EVENT_CONNECTED = 1,
	SRDP_EVENT_MESSAGE = 2, // logon error / gateway message, informative
	// 3: formerly the certificate rejection, now goCertRejected.
	SRDP_EVENT_NO_UNICODE = 4, // the server (or the gateway) does not accept Unicode keyboard events
	SRDP_EVENT_GRAPHICS = 5,   // msg "gfx" (graphics pipeline) or "legacy" (bitmap updates)
	SRDP_EVENT_DISPLAY = 6,    // msg "on" / "off": display control channel (dynamic resolution)
};

// Clipboard events reported to Go (goClipEvent).
enum {
	SRDP_CLIP_READY = 1,        // channel ready: send the initial format list
	SRDP_CLIP_REMOTE_OWNER = 2, // the server announced new content
	SRDP_CLIP_DATA_REQUEST = 3, // the server pastes: answer with srdp_clip_respond
};

enum {
	SRDP_POINTER_IMAGE = 0,
	SRDP_POINTER_HIDDEN = 1,
	SRDP_POINTER_DEFAULT = 2,
};

void srdp_global_init(void);
// Creates a client context from FreeRDP command line arguments; returns NULL
// and sets *status on parse failure.
void* srdp_new(uintptr_t handle, int argc, char** argv, int* status);
// Connects and runs the session until it ends; returns the FreeRDP last error.
uint32_t srdp_run(void* ctx);
void srdp_stop(void* ctx);
void srdp_free(void* ctx);
const char* srdp_error_string(uint32_t code);
// Connection progress, read from another thread while srdp_run connects:
// 0 = connecting to the gateway (up to the negotiation with the target
// through it), 1 = opening the session, 2 = active.
int srdp_connect_stage(void* ctx);
// Effective session profile (tests): bit 0 GFX, 1 H.264, 2 AVC444, 3 NLA,
// 4 full window drag, 5 menu animations, 6 font smoothing, 7 desktop composition.
int srdp_profile(void* ctx);
uint32_t srdp_keyboard_layout(void* ctx);
uint32_t srdp_cache_flags(void* ctx);

void srdp_key(void* ctx, int down, int repeat, uint32_t rdpScancode);
void srdp_unicode(void* ctx, int down, uint16_t code);
void srdp_mouse(void* ctx, uint16_t flags, uint16_t x, uint16_t y);
// Asks the server for a new resolution (display control channel); returns 0 on success.
int srdp_resize(void* ctx, uint32_t width, uint32_t height, uint16_t scale);
// Shared clipboard: announces whether local text is available, answers a
// server data request with UTF-16LE text (data NULL: failure).
void srdp_clip_announce(void* ctx, int text);
void srdp_clip_respond(void* ctx, const uint8_t* data, uint32_t len);

#endif
