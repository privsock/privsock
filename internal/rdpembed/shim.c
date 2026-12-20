//go:build freerdp

#include "shim.h"

#include <string.h>
#include <stdarg.h>
#include <stdatomic.h>
#include <stdio.h>
#if defined(__APPLE__)
#include <pthread/qos.h>
#endif

#include <winpr/crt.h>
#include <winpr/synch.h>
#include <winpr/string.h>
#include <winpr/sysinfo.h>

#include <freerdp/freerdp.h>
#include <freerdp/constants.h>
#include <freerdp/gdi/gdi.h>
#include <freerdp/gdi/gfx.h>
#include <freerdp/graphics.h>
#include <freerdp/codec/color.h>
#include <freerdp/client.h>
#include <freerdp/client/cmdline.h>
#include <freerdp/client/channels.h>
#include <freerdp/client/disp.h>
#include <freerdp/client/cliprdr.h>
#include <freerdp/channels/channels.h>
#include <freerdp/channels/disp.h>
#include <freerdp/channels/cliprdr.h>
#include <freerdp/channels/rdpgfx.h>
#include <freerdp/error.h>
#include <freerdp/utils/helpers.h>

// Implemented in Go (engine_freerdp.go).
extern void goDirty(uintptr_t h, int32_t* rects, int count);
extern void goDesktopBuffer(uintptr_t h, int w, int height, int stride, uint8_t* buffer);
extern void goPointer(uintptr_t h, int kind, int w, int height, int hx, int hy, uint8_t* data);
extern void goEvent(uintptr_t h, int kind, char* msg);
extern void goTrace(char* msg);
extern void goClipEvent(uintptr_t h, int kind);
extern void goClipText(uintptr_t h, char* utf8);
extern void goCertRejected(uintptr_t h, int changed, char* host, int port, char* fingerprint);

// Diagnostic trace (written only when the Go side enabled it).
static void srdp_trace(const char* fmt, ...)
{
	char buf[256];
	va_list ap;
	va_start(ap, fmt);
	(void)vsnprintf(buf, sizeof(buf), fmt, ap);
	va_end(ap);
	goTrace(buf);
}

typedef struct
{
	rdpClientContext common;
	uintptr_t handle;
	// Set by the channel (dis)connection events, on FreeRDP's channel
	// threads; read by the session thread and by srdp_resize (Go thread).
	_Atomic(DispClientContext*) disp;
	_Atomic(CliprdrClientContext*) cliprdr; // shared clipboard channel (text only)
	atomic_bool gfx; // graphics pipeline channel opened by the server
	uint8_t* buffer;  // framebuffer FreeRDP renders into (shared with Go)
	int32_t* rects;   // dirty rectangles of the current frame (x, y, w, h)
	size_t rectsCap;  // capacity in rectangles

	// Input queue: events are sent by the session thread itself (see srdp_run).
	CRITICAL_SECTION inputLock;
	HANDLE inputEvent;
	struct srdpInput* inputs;
	size_t inputCount, inputCap;
} srdpContext;

enum { SRDP_IN_MOUSE, SRDP_IN_KEY, SRDP_IN_UNICODE, SRDP_IN_RESIZE, SRDP_IN_CLIP_ANNOUNCE, SRDP_IN_CLIP_DATA };

struct srdpInput
{
	int kind;
	uint16_t flags;
	uint16_t x, y;
	uint32_t code; // scancode / unicode / width
	uint32_t extra; // key: down | repeat << 1 ; resize: height (scale in flags)
	uint8_t* data;  // clipboard: UTF-16LE text (malloc'd, freed once sent), NULL = none
};

static void srdp_flush_input(srdpContext* c);
static void srdp_clip_attach(srdpContext* c, CliprdrClientContext* cliprdr);

typedef struct
{
	rdpPointer pointer;
	uint8_t* data; // RGBA image of the cursor
} srdpPointer;

static uintptr_t handle_of(rdpContext* context)
{
	return ((srdpContext*)context)->handle;
}

// ------------------------------------------------------------------ painting

static BOOL srdp_begin_paint(rdpContext* context)
{
	rdpGdi* gdi = context->gdi;
	gdi->primary->hdc->hwnd->invalid->null = TRUE;
	gdi->primary->hdc->hwnd->ninvalid = 0;
	return TRUE;
}

// Called once per frame on FreeRDP's thread: only reports the changed
// rectangles (the pixels are already in the shared buffer), so the frame
// acknowledgement goes back to the server without delay.
static BOOL srdp_end_paint(rdpContext* context)
{
	srdpContext* c = (srdpContext*)context;
	HGDI_WND hwnd = context->gdi->primary->hdc->hwnd;
	if (!hwnd || hwnd->invalid->null)
		return TRUE;

	size_t n = hwnd->ninvalid > 0 ? (size_t)hwnd->ninvalid : 1;
	if (n > c->rectsCap)
	{
		int32_t* r = realloc(c->rects, n * 4 * sizeof(int32_t));
		if (!r)
			return FALSE;
		c->rects = r;
		c->rectsCap = n;
	}
	if (hwnd->ninvalid > 0)
	{
		for (size_t i = 0; i < n; i++)
		{
			const GDI_RGN* rgn = &hwnd->cinvalid[i];
			c->rects[4 * i] = rgn->x;
			c->rects[4 * i + 1] = rgn->y;
			c->rects[4 * i + 2] = rgn->w;
			c->rects[4 * i + 3] = rgn->h;
		}
	}
	else
	{
		c->rects[0] = hwnd->invalid->x;
		c->rects[1] = hwnd->invalid->y;
		c->rects[2] = hwnd->invalid->w;
		c->rects[3] = hwnd->invalid->h;
	}
	goDirty(c->handle, c->rects, (int)n);
	hwnd->ninvalid = 0;
	return TRUE;
}

static uint8_t* srdp_alloc_buffer(UINT32 w, UINT32 h)
{
	return winpr_aligned_calloc(1, (size_t)w * h * 4, 16);
}

static BOOL srdp_desktop_resize(rdpContext* context)
{
	srdpContext* c = (srdpContext*)context;
	rdpSettings* settings = context->settings;
	UINT32 w = freerdp_settings_get_uint32(settings, FreeRDP_DesktopWidth);
	UINT32 h = freerdp_settings_get_uint32(settings, FreeRDP_DesktopHeight);
	uint8_t* buffer = srdp_alloc_buffer(w, h);
	if (!buffer)
		return FALSE;
	if (!gdi_resize_ex(context->gdi, w, h, w * 4, PIXEL_FORMAT_BGRA32, buffer, NULL))
	{
		winpr_aligned_free(buffer);
		return FALSE;
	}
	// Go swaps the buffer under its lock; the old one is unused afterwards.
	goDesktopBuffer(c->handle, (int)w, (int)h, (int)(w * 4), buffer);
	winpr_aligned_free(c->buffer);
	c->buffer = buffer;
	return TRUE;
}

// ------------------------------------------------------------------ pointer

static BOOL srdp_pointer_new(rdpContext* context, rdpPointer* pointer)
{
	srdpPointer* p = (srdpPointer*)pointer;
	size_t size = 4ull * pointer->width * pointer->height;
	p->data = NULL;
	if (size == 0)
		return TRUE;
	p->data = winpr_aligned_calloc(1, size, 16);
	if (!p->data)
		return FALSE;
	if (!freerdp_image_copy_from_pointer_data(p->data, PIXEL_FORMAT_RGBA32, 0, 0, 0, pointer->width,
	                                          pointer->height, pointer->xorMaskData,
	                                          pointer->lengthXorMask, pointer->andMaskData,
	                                          pointer->lengthAndMask, pointer->xorBpp,
	                                          &context->gdi->palette))
	{
		winpr_aligned_free(p->data);
		p->data = NULL;
		return FALSE;
	}
	return TRUE;
}

static void srdp_pointer_free(rdpContext* context, rdpPointer* pointer)
{
	WINPR_UNUSED(context);
	srdpPointer* p = (srdpPointer*)pointer;
	winpr_aligned_free(p->data);
	p->data = NULL;
}

static BOOL srdp_pointer_set(rdpContext* context, rdpPointer* pointer)
{
	srdpPointer* p = (srdpPointer*)pointer;
	if (!p->data)
		goPointer(handle_of(context), SRDP_POINTER_HIDDEN, 0, 0, 0, 0, NULL);
	else
		goPointer(handle_of(context), SRDP_POINTER_IMAGE, (int)pointer->width, (int)pointer->height,
		          (int)pointer->xPos, (int)pointer->yPos, p->data);
	return TRUE;
}

static BOOL srdp_pointer_set_null(rdpContext* context)
{
	goPointer(handle_of(context), SRDP_POINTER_HIDDEN, 0, 0, 0, 0, NULL);
	return TRUE;
}

static BOOL srdp_pointer_set_default(rdpContext* context)
{
	goPointer(handle_of(context), SRDP_POINTER_DEFAULT, 0, 0, 0, 0, NULL);
	return TRUE;
}

static BOOL srdp_pointer_set_position(rdpContext* context, UINT32 x, UINT32 y)
{
	WINPR_UNUSED(context);
	WINPR_UNUSED(x);
	WINPR_UNUSED(y);
	return TRUE;
}

// ------------------------------------------------------------------ channels

static void srdp_on_channel_connected(void* context, const ChannelConnectedEventArgs* e)
{
	srdpContext* c = (srdpContext*)context;
	srdp_trace("channel %s", e->name);
	if (strcmp(e->name, DISP_DVC_CHANNEL_NAME) == 0)
	{
		atomic_store(&c->disp, (DispClientContext*)e->pInterface);
		goEvent(c->handle, SRDP_EVENT_DISPLAY, "on");
		// Dynamic channels are being opened: without the graphics pipeline
		// by now, the server sends legacy bitmap updates (e.g. no graphics
		// acceleration), whose cost grows with the number of pixels.
		goEvent(c->handle, SRDP_EVENT_GRAPHICS, atomic_load(&c->gfx) ? "gfx" : "legacy");
	}
	else
	{
		if (strcmp(e->name, RDPGFX_DVC_CHANNEL_NAME) == 0)
		{
			atomic_store(&c->gfx, true);
			if (atomic_load(&c->disp))
				goEvent(c->handle, SRDP_EVENT_GRAPHICS, "gfx");
		}
		else if (strcmp(e->name, CLIPRDR_SVC_CHANNEL_NAME) == 0)
			srdp_clip_attach(c, (CliprdrClientContext*)e->pInterface);
		freerdp_client_OnChannelConnectedEventHandler(&c->common, e);
	}
}

static void srdp_on_channel_disconnected(void* context, const ChannelDisconnectedEventArgs* e)
{
	srdpContext* c = (srdpContext*)context;
	if (strcmp(e->name, DISP_DVC_CHANNEL_NAME) == 0)
	{
		atomic_store(&c->disp, NULL);
		goEvent(c->handle, SRDP_EVENT_DISPLAY, "off");
	}
	else
	{
		if (strcmp(e->name, CLIPRDR_SVC_CHANNEL_NAME) == 0)
			atomic_store(&c->cliprdr, NULL);
		freerdp_client_OnChannelDisconnectedEventHandler(&c->common, e);
	}
}

// ------------------------------------------------------------------ clipboard
//
// Text only (CF_UNICODETEXT), in both directions:
//  - local → remote: Go announces the local text (srdp_clip_announce) when the
//    channel is ready, when something is copied locally (clipboard change
//    counter) and when a viewer gets the focus; the server asks for the data when it pastes and Go
//    answers with the current local clipboard (srdp_clip_respond);
//  - remote → local: when the server announces new content, its text is
//    fetched right away and handed to Go, which writes the local clipboard.
// Callbacks run on the channel's thread; what we send is queued by FreeRDP.

static srdpContext* clip_owner(CliprdrClientContext* cliprdr)
{
	return (srdpContext*)cliprdr->custom;
}

static UINT srdp_clip_monitor_ready(CliprdrClientContext* cliprdr, const CLIPRDR_MONITOR_READY* ready)
{
	WINPR_UNUSED(ready);
	CLIPRDR_GENERAL_CAPABILITY_SET general = { CB_CAPSTYPE_GENERAL, 12, CB_CAPS_VERSION_2,
		                                       CB_USE_LONG_FORMAT_NAMES };
	const CLIPRDR_CAPABILITIES caps = { { CB_TYPE_NONE, 0, 0 }, 1, (CLIPRDR_CAPABILITY_SET*)&general };
	const UINT rc = cliprdr->ClientCapabilities(cliprdr, &caps);
	if (rc != CHANNEL_RC_OK)
		return rc;
	srdp_trace("clipboard ready");
	// The initial format list is sent by Go (local text or nothing).
	goClipEvent(clip_owner(cliprdr)->handle, SRDP_CLIP_READY);
	return CHANNEL_RC_OK;
}

static UINT srdp_clip_server_caps(CliprdrClientContext* cliprdr, const CLIPRDR_CAPABILITIES* caps)
{
	WINPR_UNUSED(cliprdr);
	WINPR_UNUSED(caps);
	return CHANNEL_RC_OK;
}

static UINT srdp_clip_server_format_list(CliprdrClientContext* cliprdr, const CLIPRDR_FORMAT_LIST* list)
{
	BOOL text = FALSE;
	for (UINT32 i = 0; i < list->numFormats; i++)
		if (list->formats[i].formatId == CF_UNICODETEXT)
			text = TRUE;
	srdp_trace("clipboard server formats=%u text=%d", list->numFormats, text);
	const CLIPRDR_FORMAT_LIST_RESPONSE response = { { CB_FORMAT_LIST_RESPONSE, CB_RESPONSE_OK, 0 } };
	UINT rc = cliprdr->ClientFormatListResponse(cliprdr, &response);
	if (rc != CHANNEL_RC_OK)
		return rc;
	goClipEvent(clip_owner(cliprdr)->handle, SRDP_CLIP_REMOTE_OWNER);
	if (!text)
		return CHANNEL_RC_OK;
	const CLIPRDR_FORMAT_DATA_REQUEST request = { { CB_TYPE_NONE, 0, 0 }, CF_UNICODETEXT };
	return cliprdr->ClientFormatDataRequest(cliprdr, &request);
}

static UINT srdp_clip_server_format_list_response(CliprdrClientContext* cliprdr,
                                                  const CLIPRDR_FORMAT_LIST_RESPONSE* response)
{
	WINPR_UNUSED(cliprdr);
	WINPR_UNUSED(response);
	return CHANNEL_RC_OK;
}

static UINT srdp_clip_server_data_response(CliprdrClientContext* cliprdr,
                                           const CLIPRDR_FORMAT_DATA_RESPONSE* response)
{
	if ((response->common.msgFlags & CB_RESPONSE_FAIL) || !response->requestedFormatData)
		return CHANNEL_RC_OK;
	const size_t chars = response->common.dataLen / sizeof(WCHAR);
	char* text = ConvertWCharNToUtf8Alloc((const WCHAR*)response->requestedFormatData, chars, NULL);
	if (text)
	{
		goClipText(clip_owner(cliprdr)->handle, text);
		free(text);
	}
	return CHANNEL_RC_OK;
}

static UINT srdp_clip_server_data_request(CliprdrClientContext* cliprdr,
                                          const CLIPRDR_FORMAT_DATA_REQUEST* request)
{
	srdpContext* c = clip_owner(cliprdr);
	if (request->requestedFormatId != CF_UNICODETEXT)
	{
		const CLIPRDR_FORMAT_DATA_RESPONSE fail = { { CB_FORMAT_DATA_RESPONSE, CB_RESPONSE_FAIL, 0 }, NULL };
		return cliprdr->ClientFormatDataResponse(cliprdr, &fail);
	}
	// Go reads the local clipboard and answers with srdp_clip_respond.
	goClipEvent(c->handle, SRDP_CLIP_DATA_REQUEST);
	return CHANNEL_RC_OK;
}

static void srdp_clip_attach(srdpContext* c, CliprdrClientContext* cliprdr)
{
	cliprdr->custom = c;
	cliprdr->MonitorReady = srdp_clip_monitor_ready;
	cliprdr->ServerCapabilities = srdp_clip_server_caps;
	cliprdr->ServerFormatList = srdp_clip_server_format_list;
	cliprdr->ServerFormatListResponse = srdp_clip_server_format_list_response;
	cliprdr->ServerFormatDataRequest = srdp_clip_server_data_request;
	cliprdr->ServerFormatDataResponse = srdp_clip_server_data_response;
	atomic_store(&c->cliprdr, cliprdr); // published once set up
}

// Called on the session thread (input queue).
static void srdp_send_clip_announce(srdpContext* c, BOOL text)
{
	CliprdrClientContext* cliprdr = atomic_load(&c->cliprdr);
	if (!cliprdr)
		return;
	CLIPRDR_FORMAT format = { CF_UNICODETEXT, NULL };
	const CLIPRDR_FORMAT_LIST list = { { CB_FORMAT_LIST, 0, 0 }, text ? 1 : 0, text ? &format : NULL };
	(void)cliprdr->ClientFormatList(cliprdr, &list);
}

static void srdp_send_clip_data(srdpContext* c, const uint8_t* data, uint32_t len)
{
	CliprdrClientContext* cliprdr = atomic_load(&c->cliprdr);
	if (!cliprdr)
		return;
	const CLIPRDR_FORMAT_DATA_RESPONSE response = {
		{ CB_FORMAT_DATA_RESPONSE, (UINT16)(data ? CB_RESPONSE_OK : CB_RESPONSE_FAIL), data ? len : 0 }, data
	};
	(void)cliprdr->ClientFormatDataResponse(cliprdr, &response);
}

// ------------------------------------------------------------------ instance callbacks

static BOOL srdp_pre_connect(freerdp* instance)
{
	rdpSettings* settings = instance->context->settings;
	if (!freerdp_settings_set_uint32(settings, FreeRDP_OsMajorType, OSMAJORTYPE_UNSPECIFIED))
		return FALSE;
	if (PubSub_SubscribeChannelConnected(instance->context->pubSub, srdp_on_channel_connected) < 0)
		return FALSE;
	if (PubSub_SubscribeChannelDisconnected(instance->context->pubSub,
	                                        srdp_on_channel_disconnected) < 0)
		return FALSE;
	return TRUE;
}

static BOOL srdp_post_connect(freerdp* instance)
{
	// FreeRDP renders into our buffer. BGRA is
	// the format its SIMD decoders are optimised for; the conversion to the
	// canvas' RGBA happens when a viewer encodes the tiles (session.go).
	rdpContext* context = instance->context;
	srdpContext* c = (srdpContext*)context;
	rdpSettings* settings = context->settings;
	UINT32 w = freerdp_settings_get_uint32(settings, FreeRDP_DesktopWidth);
	UINT32 h = freerdp_settings_get_uint32(settings, FreeRDP_DesktopHeight);
	c->buffer = srdp_alloc_buffer(w, h);
	if (!c->buffer)
		return FALSE;
	if (!gdi_init_ex(instance, PIXEL_FORMAT_BGRA32, w * 4, c->buffer, NULL))
		return FALSE;

	rdpPointer pointer = { 0 };
	pointer.size = sizeof(srdpPointer);
	pointer.New = srdp_pointer_new;
	pointer.Free = srdp_pointer_free;
	pointer.Set = srdp_pointer_set;
	pointer.SetNull = srdp_pointer_set_null;
	pointer.SetDefault = srdp_pointer_set_default;
	pointer.SetPosition = srdp_pointer_set_position;
	graphics_register_pointer(context->graphics, &pointer);

	context->update->BeginPaint = srdp_begin_paint;
	context->update->EndPaint = srdp_end_paint;
	context->update->DesktopResize = srdp_desktop_resize;

	goDesktopBuffer(c->handle, (int)w, (int)h, (int)(w * 4), c->buffer);
	goEvent(handle_of(context), SRDP_EVENT_CONNECTED, NULL);
	// Requested with /kbd:unicode:on, kept only if the server announced it
	// (input capability set).
	const BOOL unicode = freerdp_settings_get_bool(context->settings, FreeRDP_UnicodeInput);
	srdp_trace("caps gfx=%d bitmap-cache=%d offscreen=%d glyph=%d compression=%d",
	           freerdp_settings_get_bool(context->settings, FreeRDP_SupportGraphicsPipeline),
	           freerdp_settings_get_bool(context->settings, FreeRDP_BitmapCacheEnabled),
	           freerdp_settings_get_uint32(context->settings, FreeRDP_OffscreenSupportLevel),
	           freerdp_settings_get_uint32(context->settings, FreeRDP_GlyphSupportLevel),
	           freerdp_settings_get_bool(context->settings, FreeRDP_CompressionEnabled));
	srdp_trace("caps unicode=%d fastpath-input=%d keyboard-layout=0x%08x", unicode,
	           freerdp_settings_get_bool(context->settings, FreeRDP_FastPathInput),
	           freerdp_settings_get_uint32(context->settings, FreeRDP_KeyboardLayout));
	if (!unicode)
		goEvent(handle_of(context), SRDP_EVENT_NO_UNICODE, NULL);
	return TRUE;
}

static void srdp_post_disconnect(freerdp* instance)
{
	if (!instance || !instance->context)
		return;
	PubSub_UnsubscribeChannelConnected(instance->context->pubSub, srdp_on_channel_connected);
	PubSub_UnsubscribeChannelDisconnected(instance->context->pubSub, srdp_on_channel_disconnected);
	srdpContext* c = (srdpContext*)instance->context;
	goDesktopBuffer(c->handle, 0, 0, 0, NULL); // detach before freeing
	gdi_free(instance);
	winpr_aligned_free(c->buffer);
	c->buffer = NULL;
	free(c->rects);
	c->rects = NULL;
	c->rectsCap = 0;
}

// Credentials always come from the command line: never prompt on stdin.
static BOOL srdp_authenticate(freerdp* instance, char** username, char** password, char** domain,
                              rdp_auth_reason reason)
{
	WINPR_UNUSED(instance);
	WINPR_UNUSED(domain);
	WINPR_UNUSED(reason);
	return username && *username && password && *password;
}

// Only called for certificates FreeRDP could not validate and that /cert:tofu
// did not auto-accept (or that changed): refuse them. Go words the message
// (in the interface's language).
static DWORD srdp_verify_certificate(freerdp* instance, const char* host, UINT16 port,
                                     const char* common_name, const char* subject,
                                     const char* issuer, const char* fingerprint, DWORD flags)
{
	WINPR_UNUSED(common_name);
	WINPR_UNUSED(subject);
	WINPR_UNUSED(issuer);
	WINPR_UNUSED(flags);
	goCertRejected(handle_of(instance->context), 0, (char*)(host ? host : ""), port,
	               (char*)fingerprint);
	return 0;
}

static DWORD srdp_verify_changed_certificate(freerdp* instance, const char* host, UINT16 port,
                                             const char* common_name, const char* subject,
                                             const char* issuer, const char* new_fingerprint,
                                             const char* old_subject, const char* old_issuer,
                                             const char* old_fingerprint, DWORD flags)
{
	WINPR_UNUSED(common_name);
	WINPR_UNUSED(subject);
	WINPR_UNUSED(issuer);
	WINPR_UNUSED(new_fingerprint);
	WINPR_UNUSED(old_subject);
	WINPR_UNUSED(old_issuer);
	WINPR_UNUSED(old_fingerprint);
	WINPR_UNUSED(flags);
	goCertRejected(handle_of(instance->context), 1, (char*)(host ? host : ""), port, NULL);
	return 0;
}

static BOOL srdp_present_gateway_message(freerdp* instance, UINT32 type, BOOL isDisplayMandatory,
                                         BOOL isConsentMandatory, size_t length,
                                         const WCHAR* message)
{
	WINPR_UNUSED(type);
	WINPR_UNUSED(isDisplayMandatory);
	WINPR_UNUSED(isConsentMandatory);
	char* text = ConvertWCharNToUtf8Alloc(message, length / sizeof(WCHAR), NULL);
	if (text)
	{
		goEvent(handle_of(instance->context), SRDP_EVENT_MESSAGE, text);
		free(text);
	}
	return TRUE;
}

static int srdp_logon_error_info(freerdp* instance, UINT32 data, UINT32 type)
{
	char msg[512];
	(void)_snprintf(msg, sizeof(msg), "%s [%s]", freerdp_get_logon_error_info_data(data),
	                freerdp_get_logon_error_info_type(type));
	/* "The logon process is continuing": Windows reports the first logon
	 * attempt (the PAM gateway's, before its connector opens the session)
	 * and goes on. Nothing for the user to do: diagnostic trace only. */
	if (type == LOGON_MSG_SESSION_CONTINUE)
	{
		srdp_trace("logon info %s", msg);
		return 1;
	}
	goEvent(handle_of(instance->context), SRDP_EVENT_MESSAGE, msg);
	return 1;
}

static BOOL srdp_client_new(freerdp* instance, rdpContext* context)
{
	WINPR_UNUSED(context);
	instance->PreConnect = srdp_pre_connect;
	instance->PostConnect = srdp_post_connect;
	instance->PostDisconnect = srdp_post_disconnect;
	instance->AuthenticateEx = srdp_authenticate;
	instance->VerifyCertificateEx = srdp_verify_certificate;
	instance->VerifyChangedCertificateEx = srdp_verify_changed_certificate;
	instance->PresentGatewayMessage = srdp_present_gateway_message;
	instance->LogonErrorInfo = srdp_logon_error_info;
	return TRUE;
}

static void srdp_client_free(freerdp* instance, rdpContext* context)
{
	WINPR_UNUSED(instance);
	WINPR_UNUSED(context);
}

static int srdp_client_start(rdpContext* context)
{
	WINPR_UNUSED(context);
	return 0;
}

static int srdp_client_stop(rdpContext* context)
{
	WINPR_UNUSED(context);
	return 0;
}

// ------------------------------------------------------------------ API

void srdp_global_init(void)
{
	// Separate FreeRDP configuration namespace (certificate store...).
	(void)freerdp_setApplicationDetails("privsock", "privsock", -1);
}

void* srdp_new(uintptr_t handle, int argc, char** argv, int* status)
{
	RDP_CLIENT_ENTRY_POINTS ep = { 0 };
	ep.Version = RDP_CLIENT_INTERFACE_VERSION;
	ep.Size = sizeof(RDP_CLIENT_ENTRY_POINTS_V1);
	ep.ContextSize = sizeof(srdpContext);
	ep.ClientNew = srdp_client_new;
	ep.ClientFree = srdp_client_free;
	ep.ClientStart = srdp_client_start;
	ep.ClientStop = srdp_client_stop;

	rdpContext* context = freerdp_client_context_new(&ep);
	if (!context)
	{
		*status = -1;
		return NULL;
	}
	srdpContext* c = (srdpContext*)context;
	c->handle = handle;
	InitializeCriticalSectionAndSpinCount(&c->inputLock, 4000);
	c->inputEvent = CreateEvent(NULL, TRUE, FALSE, NULL);
	*status = freerdp_client_settings_parse_command_line(context->settings, argc, argv, FALSE);
	if (*status != 0)
	{
		srdp_free(context);
		return NULL;
	}
	return context;
}

uint32_t srdp_run(void* ctx)
{
	rdpContext* context = (rdpContext*)ctx;
	freerdp* instance = context->instance;
	uint32_t result = 0;

#if defined(__APPLE__)
	// High-priority session thread: decoding and frame
	// acknowledgements are latency sensitive.
	pthread_set_qos_class_self_np(QOS_CLASS_USER_INTERACTIVE, 0);
#endif

	if (freerdp_client_start(context) != 0)
		return FREERDP_ERROR_CONNECT_FAILED;

	if (!freerdp_connect(instance))
	{
		result = freerdp_get_last_error(context);
		if (result == 0)
			result = FREERDP_ERROR_CONNECT_FAILED;
		goto out;
	}

	srdpContext* c = (srdpContext*)context;
	while (!freerdp_shall_disconnect_context(context))
	{
		HANDLE handles[MAXIMUM_WAIT_OBJECTS] = { 0 };
		handles[0] = c->inputEvent;
		DWORD count = freerdp_get_event_handles(context, &handles[1], ARRAYSIZE(handles) - 1);
		if (count == 0)
			break;
		const DWORD w = WaitForMultipleObjects(count + 1, handles, FALSE, 100);
		if (w == WAIT_FAILED)
			break;
		srdp_flush_input(c);
		const UINT64 t0 = winpr_GetTickCount64NS();
		if (!freerdp_check_event_handles(context))
		{
			result = freerdp_get_last_error(context);
			break;
		}
		const UINT64 dt = (winpr_GetTickCount64NS() - t0) / 1000000;
		if (dt >= 20)
			srdp_trace("c-check slow %llu ms", (unsigned long long)dt);
	}
	if (result == 0)
		result = freerdp_get_last_error(context);

out:
	freerdp_disconnect(instance);
	freerdp_client_stop(context);
	return result;
}

void srdp_stop(void* ctx)
{
	freerdp_abort_connect_context((rdpContext*)ctx);
}

void srdp_free(void* ctx)
{
	srdpContext* c = (srdpContext*)ctx;
	DeleteCriticalSection(&c->inputLock);
	(void)CloseHandle(c->inputEvent);
	for (size_t i = 0; i < c->inputCount; i++)
		free(c->inputs[i].data);
	free(c->inputs);
	freerdp_client_context_free((rdpContext*)ctx);
}

const char* srdp_error_string(uint32_t code)
{
	return freerdp_get_last_error_string(code);
}

int srdp_connect_stage(void* ctx)
{
	// A plain read of the connection state (an enum written by the session
	// thread): a stale value only delays the stage reported.
	const CONNECTION_STATE state = freerdp_get_state((rdpContext*)ctx);
	if (state <= CONNECTION_STATE_NEGO)
		return 0;
	return state >= CONNECTION_STATE_ACTIVE ? 2 : 1;
}

// ------------------------------------------------------------------ input
//
// Input must not be written from another thread: through the RD Gateway the
// transport shares its TLS lock with the session thread's network reads, so a
// foreign write waits until the next packet arrives from the server (up to
// seconds when the session is idle). Events are therefore
// queued and sent by the session thread, woken up by inputEvent.

static void srdp_enqueue(srdpContext* c, const struct srdpInput* in)
{
	EnterCriticalSection(&c->inputLock);
	struct srdpInput* last = c->inputCount ? &c->inputs[c->inputCount - 1] : NULL;
	// Consecutive pointer moves: only the latest position matters.
	if (last && in->kind == SRDP_IN_MOUSE && last->kind == SRDP_IN_MOUSE &&
	    in->flags == PTR_FLAGS_MOVE && last->flags == PTR_FLAGS_MOVE)
	{
		*last = *in;
	}
	else
	{
		if (c->inputCount == c->inputCap)
		{
			size_t cap = c->inputCap ? c->inputCap * 2 : 64;
			struct srdpInput* q = realloc(c->inputs, cap * sizeof(*q));
			if (!q)
			{
				LeaveCriticalSection(&c->inputLock);
				free(in->data);
				return;
			}
			c->inputs = q;
			c->inputCap = cap;
		}
		c->inputs[c->inputCount++] = *in;
	}
	LeaveCriticalSection(&c->inputLock);
	(void)SetEvent(c->inputEvent);
}

static void srdp_send_resize(srdpContext* c, uint32_t width, uint32_t height, uint32_t scale)
{
	DispClientContext* disp = atomic_load(&c->disp);
	if (!disp || !disp->SendMonitorLayout)
	{
		srdp_trace("c-resize dropped: no display channel");
		return;
	}
	DISPLAY_CONTROL_MONITOR_LAYOUT layout = { 0 };
	layout.Flags = DISPLAY_CONTROL_MONITOR_PRIMARY;
	layout.Width = width & ~1u; // must be even
	layout.Height = height;
	layout.Orientation = ORIENTATION_LANDSCAPE;
	layout.DesktopScaleFactor = scale;
	layout.DeviceScaleFactor = scale >= 180 ? 180 : scale >= 140 ? 140 : 100;
	(void)disp->SendMonitorLayout(disp, 1, &layout);
}

// Called on the session thread.
static void srdp_flush_input(srdpContext* c)
{
	EnterCriticalSection(&c->inputLock);
	struct srdpInput* batch = c->inputs;
	size_t n = c->inputCount;
	c->inputs = NULL;
	c->inputCount = c->inputCap = 0;
	(void)ResetEvent(c->inputEvent);
	LeaveCriticalSection(&c->inputLock);

	rdpInput* input = c->common.context.input;
	for (size_t i = 0; i < n; i++)
	{
		const struct srdpInput* in = &batch[i];
		switch (in->kind)
		{
			case SRDP_IN_MOUSE:
				// Traced on failure only (the Go side counts the events).
				if (!freerdp_input_send_mouse_event(input, in->flags, in->x, in->y))
					srdp_trace("c-mouse failed active=%d suspended=%d",
					           freerdp_is_active_state(c->common.context.instance->context),
					           freerdp_settings_get_bool(c->common.context.settings, FreeRDP_SuspendInput));
				break;
			case SRDP_IN_KEY:
				(void)freerdp_input_send_keyboard_event_ex(input, (in->extra & 1) ? TRUE : FALSE,
				                                           (in->extra & 2) ? TRUE : FALSE, in->code);
				break;
			case SRDP_IN_UNICODE:
				// Never trace the character: typed text can be a password.
				if (!freerdp_input_send_unicode_keyboard_event(input, in->flags, (UINT16)in->code))
					srdp_trace("c-unicode failed");
				break;
			case SRDP_IN_RESIZE:
				srdp_send_resize(c, in->code, in->extra, in->flags);
				break;
			case SRDP_IN_CLIP_ANNOUNCE:
				srdp_send_clip_announce(c, in->code != 0);
				break;
			case SRDP_IN_CLIP_DATA:
				srdp_send_clip_data(c, in->data, in->code);
				free(in->data);
				break;
			default:
				break;
		}
	}
	free(batch);
}

void srdp_key(void* ctx, int down, int repeat, uint32_t rdpScancode)
{
	struct srdpInput in = { .kind = SRDP_IN_KEY, .code = rdpScancode,
		                    .extra = (down ? 1u : 0u) | (repeat ? 2u : 0u) };
	srdp_enqueue((srdpContext*)ctx, &in);
}

void srdp_unicode(void* ctx, int down, uint16_t code)
{
	struct srdpInput in = { .kind = SRDP_IN_UNICODE, .flags = down ? 0 : KBD_FLAGS_RELEASE, .code = code };
	srdp_enqueue((srdpContext*)ctx, &in);
}

void srdp_mouse(void* ctx, uint16_t flags, uint16_t x, uint16_t y)
{
	struct srdpInput in = { .kind = SRDP_IN_MOUSE, .flags = flags, .x = x, .y = y };
	srdp_enqueue((srdpContext*)ctx, &in);
}

int srdp_resize(void* ctx, uint32_t width, uint32_t height, uint16_t scale)
{
	srdpContext* c = (srdpContext*)ctx;
	if (!atomic_load(&c->disp))
		return -1;
	struct srdpInput in = { .kind = SRDP_IN_RESIZE, .flags = scale, .code = width, .extra = height };
	srdp_enqueue(c, &in);
	return 0;
}

void srdp_clip_announce(void* ctx, int text)
{
	struct srdpInput in = { .kind = SRDP_IN_CLIP_ANNOUNCE, .code = text ? 1u : 0u };
	srdp_enqueue((srdpContext*)ctx, &in);
}

void srdp_clip_respond(void* ctx, const uint8_t* data, uint32_t len)
{
	struct srdpInput in = { .kind = SRDP_IN_CLIP_DATA, .code = len };
	if (data)
	{
		in.data = malloc(len ? len : 1);
		if (in.data)
			memcpy(in.data, data, len);
		else
			in.code = 0;
	}
	srdp_enqueue((srdpContext*)ctx, &in);
}

uint32_t srdp_keyboard_layout(void* ctx)
{
	return freerdp_settings_get_uint32(((rdpContext*)ctx)->settings, FreeRDP_KeyboardLayout);
}

uint32_t srdp_cache_flags(void* ctx)
{
	rdpSettings* s = ((rdpContext*)ctx)->settings;
	return (freerdp_settings_get_bool(s, FreeRDP_BitmapCacheEnabled) ? 1u : 0u) |
	       (freerdp_settings_get_uint32(s, FreeRDP_OffscreenSupportLevel) ? 2u : 0u);
}

int srdp_profile(void* ctx)
{
	rdpSettings* settings = ((rdpContext*)ctx)->settings;
	const FreeRDP_Settings_Keys_Bool keys[] = {
		FreeRDP_SupportGraphicsPipeline, FreeRDP_GfxH264,          FreeRDP_GfxAVC444,
		FreeRDP_NlaSecurity,             FreeRDP_DisableFullWindowDrag, FreeRDP_DisableMenuAnims,
		FreeRDP_AllowFontSmoothing,      FreeRDP_AllowDesktopComposition, FreeRDP_UnicodeInput,
	};
	int profile = 0;
	for (size_t i = 0; i < ARRAYSIZE(keys); i++)
	{
		BOOL v = freerdp_settings_get_bool(settings, keys[i]);
		// Bits 4 and 5 report the feature being enabled (settings are "Disable...").
		if (i == 4 || i == 5)
			v = !v;
		if (v)
			profile |= 1 << i;
	}
	return profile;
}
