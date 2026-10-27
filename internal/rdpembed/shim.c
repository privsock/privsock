//go:build freerdp

#include "shim.h"

#include <string.h>

#include <winpr/crt.h>
#include <winpr/synch.h>
#include <winpr/string.h>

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
#include <freerdp/channels/channels.h>
#include <freerdp/channels/disp.h>
#include <freerdp/error.h>
#include <freerdp/utils/helpers.h>

// Implemented in Go (engine_freerdp.go).
extern void goFrame(uintptr_t h, int x, int y, int w, int height, uint8_t* data, int stride);
extern void goDesktopSize(uintptr_t h, int w, int height);
extern void goPointer(uintptr_t h, int kind, int w, int height, int hx, int hy, uint8_t* data);
extern void goEvent(uintptr_t h, int kind, char* msg);

typedef struct
{
	rdpClientContext common;
	uintptr_t handle;
	DispClientContext* disp;
} srdpContext;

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

static BOOL srdp_end_paint(rdpContext* context)
{
	rdpGdi* gdi = context->gdi;
	HGDI_WND hwnd = gdi->primary->hdc->hwnd;
	if (!hwnd || hwnd->invalid->null)
		return TRUE;

	int32_t x = hwnd->invalid->x;
	int32_t y = hwnd->invalid->y;
	int32_t w = hwnd->invalid->w;
	int32_t h = hwnd->invalid->h;
	if (x < 0) { w += x; x = 0; }
	if (y < 0) { h += y; y = 0; }
	if (x + w > (int32_t)gdi->width) w = (int32_t)gdi->width - x;
	if (y + h > (int32_t)gdi->height) h = (int32_t)gdi->height - y;
	if (w <= 0 || h <= 0)
		return TRUE;

	uint8_t* origin = gdi->primary_buffer + (size_t)y * gdi->stride + (size_t)x * 4;
	goFrame(handle_of(context), x, y, w, h, origin, (int)gdi->stride);
	return TRUE;
}

static BOOL srdp_desktop_resize(rdpContext* context)
{
	rdpSettings* settings = context->settings;
	UINT32 w = freerdp_settings_get_uint32(settings, FreeRDP_DesktopWidth);
	UINT32 h = freerdp_settings_get_uint32(settings, FreeRDP_DesktopHeight);
	if (!gdi_resize(context->gdi, w, h))
		return FALSE;
	goDesktopSize(handle_of(context), (int)w, (int)h);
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
	if (strcmp(e->name, DISP_DVC_CHANNEL_NAME) == 0)
		c->disp = (DispClientContext*)e->pInterface;
	else
		freerdp_client_OnChannelConnectedEventHandler(&c->common, e);
}

static void srdp_on_channel_disconnected(void* context, const ChannelDisconnectedEventArgs* e)
{
	srdpContext* c = (srdpContext*)context;
	if (strcmp(e->name, DISP_DVC_CHANNEL_NAME) == 0)
		c->disp = NULL;
	else
		freerdp_client_OnChannelDisconnectedEventHandler(&c->common, e);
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
	// BGRA is the format FreeRDP's SIMD decoders are optimised for; the
	// conversion to the canvas' RGBA happens while copying (session.go).
	if (!gdi_init(instance, PIXEL_FORMAT_BGRA32))
		return FALSE;

	rdpContext* context = instance->context;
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

	rdpGdi* gdi = context->gdi;
	goDesktopSize(handle_of(context), (int)gdi->width, (int)gdi->height);
	goEvent(handle_of(context), SRDP_EVENT_CONNECTED, NULL);
	return TRUE;
}

static void srdp_post_disconnect(freerdp* instance)
{
	if (!instance || !instance->context)
		return;
	PubSub_UnsubscribeChannelConnected(instance->context->pubSub, srdp_on_channel_connected);
	PubSub_UnsubscribeChannelDisconnected(instance->context->pubSub, srdp_on_channel_disconnected);
	gdi_free(instance);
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
// did not auto-accept (or that changed): refuse them.
static DWORD srdp_verify_certificate(freerdp* instance, const char* host, UINT16 port,
                                     const char* common_name, const char* subject,
                                     const char* issuer, const char* fingerprint, DWORD flags)
{
	WINPR_UNUSED(common_name);
	WINPR_UNUSED(subject);
	WINPR_UNUSED(issuer);
	WINPR_UNUSED(flags);
	char msg[512];
	(void)_snprintf(msg, sizeof(msg), "Certificat refusé pour %s:%u (empreinte %s)", host, port,
	                fingerprint ? fingerprint : "?");
	goEvent(handle_of(instance->context), SRDP_EVENT_CERT_REJECTED, msg);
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
	char msg[512];
	(void)_snprintf(msg, sizeof(msg),
	                "Le certificat de %s:%u a changé depuis la dernière connexion : connexion refusée",
	                host, port);
	goEvent(handle_of(instance->context), SRDP_EVENT_CERT_REJECTED, msg);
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
	(void)freerdp_setApplicationDetails("SIADesktopManager", "SIADesktopManager", -1);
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
	((srdpContext*)context)->handle = handle;
	*status = freerdp_client_settings_parse_command_line(context->settings, argc, argv, FALSE);
	if (*status != 0)
	{
		freerdp_client_context_free(context);
		return NULL;
	}
	return context;
}

uint32_t srdp_run(void* ctx)
{
	rdpContext* context = (rdpContext*)ctx;
	freerdp* instance = context->instance;
	uint32_t result = 0;

	if (freerdp_client_start(context) != 0)
		return FREERDP_ERROR_CONNECT_FAILED;

	if (!freerdp_connect(instance))
	{
		result = freerdp_get_last_error(context);
		if (result == 0)
			result = FREERDP_ERROR_CONNECT_FAILED;
		goto out;
	}

	while (!freerdp_shall_disconnect_context(context))
	{
		HANDLE handles[MAXIMUM_WAIT_OBJECTS] = { 0 };
		DWORD count = freerdp_get_event_handles(context, handles, ARRAYSIZE(handles));
		if (count == 0)
			break;
		if (WaitForMultipleObjects(count, handles, FALSE, 100) == WAIT_FAILED)
			break;
		if (!freerdp_check_event_handles(context))
		{
			result = freerdp_get_last_error(context);
			break;
		}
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
	freerdp_client_context_free((rdpContext*)ctx);
}

const char* srdp_error_string(uint32_t code)
{
	return freerdp_get_last_error_string(code);
}

void srdp_key(void* ctx, int down, int repeat, uint32_t rdpScancode)
{
	rdpContext* context = (rdpContext*)ctx;
	(void)freerdp_input_send_keyboard_event_ex(context->input, down ? TRUE : FALSE,
	                                           repeat ? TRUE : FALSE, rdpScancode);
}

void srdp_unicode(void* ctx, int down, uint16_t code)
{
	rdpContext* context = (rdpContext*)ctx;
	(void)freerdp_input_send_unicode_keyboard_event(context->input, down ? 0 : KBD_FLAGS_RELEASE,
	                                                code);
}

void srdp_mouse(void* ctx, uint16_t flags, uint16_t x, uint16_t y)
{
	rdpContext* context = (rdpContext*)ctx;
	(void)freerdp_input_send_mouse_event(context->input, flags, x, y);
}

int srdp_resize(void* ctx, uint32_t width, uint32_t height)
{
	srdpContext* c = (srdpContext*)ctx;
	if (!c->disp || !c->disp->SendMonitorLayout)
		return -1;
	DISPLAY_CONTROL_MONITOR_LAYOUT layout = { 0 };
	layout.Flags = DISPLAY_CONTROL_MONITOR_PRIMARY;
	layout.Width = width & ~1u; // must be even
	layout.Height = height;
	layout.Orientation = ORIENTATION_LANDSCAPE;
	layout.DesktopScaleFactor = 100;
	layout.DeviceScaleFactor = 100;
	return c->disp->SendMonitorLayout(c->disp, 1, &layout) == CHANNEL_RC_OK ? 0 : -1;
}

int srdp_profile(void* ctx)
{
	rdpSettings* settings = ((rdpContext*)ctx)->settings;
	const FreeRDP_Settings_Keys_Bool keys[] = {
		FreeRDP_SupportGraphicsPipeline, FreeRDP_GfxH264,          FreeRDP_GfxAVC444,
		FreeRDP_NlaSecurity,             FreeRDP_DisableFullWindowDrag, FreeRDP_DisableMenuAnims,
		FreeRDP_AllowFontSmoothing,      FreeRDP_AllowDesktopComposition,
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
