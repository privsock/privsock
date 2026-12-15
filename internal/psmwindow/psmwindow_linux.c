//go:build linux && gtk3

// Session windows of Linux (psmwindow_linux.go): a GtkWindow with its own
// WebKitWebView in an ephemeral context (cookies in memory only). Called on
// the GTK main thread only.

#include <gtk/gtk.h>
#include <webkit2/webkit2.h>
#include <libsoup/soup.h>
#include <string.h>

extern void psmWindowClosed(char* id);

typedef struct {
	char* id;
	GtkWidget* window;
	gboolean silent; // closed by the application: no callback
} PSMWindow;

// Session windows by session ID.
static GHashTable* psmWindows;

// The cookies are stored one after the other, then the page that posts the
// request is loaded.
typedef struct {
	WebKitWebView* view; // referenced until loaded
	WebKitCookieManager* cookies;
	GList* pending;      // SoupCookie*
	char* html;
} PSMLoad;

static void psmLoadNext(PSMLoad* l);

static void psmCookieAdded(GObject* src, GAsyncResult* res, gpointer data) {
	webkit_cookie_manager_add_cookie_finish(WEBKIT_COOKIE_MANAGER(src), res, NULL);
	psmLoadNext((PSMLoad*)data);
}

static void psmLoadNext(PSMLoad* l) {
	if (l->pending != NULL) {
		SoupCookie* c = l->pending->data;
		l->pending = g_list_delete_link(l->pending, l->pending);
		webkit_cookie_manager_add_cookie(l->cookies, c, NULL, psmCookieAdded, l);
		soup_cookie_free(c);
		return;
	}
	webkit_web_view_load_html(l->view, l->html, NULL);
	// The page holds the request: gone from memory once handed over.
	memset(l->html, 0, strlen(l->html));
	g_free(l->html);
	g_object_unref(l->view);
	g_free(l);
}

static void psmDestroyed(GtkWidget* w, gpointer data) {
	PSMWindow* p = data;
	if (psmWindows != NULL && g_hash_table_lookup(psmWindows, p->id) == p)
		g_hash_table_remove(psmWindows, p->id);
	if (!p->silent)
		psmWindowClosed(p->id);
	g_free(p->id);
	g_free(p);
}

// window.close() by the gateway (end of the session).
static void psmViewClosed(WebKitWebView* v, gpointer data) {
	gtk_widget_destroy(((PSMWindow*)data)->window);
}

// Pages the gateway opens in a new window (help…): in the default browser.
static GtkWidget* psmCreate(WebKitWebView* v, WebKitNavigationAction* a, gpointer data) {
	const char* uri = webkit_uri_request_get_uri(webkit_navigation_action_get_request(a));
	if (uri != NULL && (g_str_has_prefix(uri, "https://") || g_str_has_prefix(uri, "http://")))
		g_app_info_launch_default_for_uri(uri, NULL, NULL);
	return NULL;
}

static void psmCloseNow(const char* sid) {
	if (psmWindows == NULL)
		return;
	PSMWindow* p = g_hash_table_lookup(psmWindows, sid);
	if (p == NULL)
		return;
	p->silent = TRUE;
	gtk_widget_destroy(p->window);
}

// Opens the window of a session: cookies = "name\tvalue\n" lines for host,
// html = the page that posts the request, proxy = the local relay
// ("host:port", "" = none). 0 done.
int psmOpen(const char* sid, const char* title, const char* host, const char* cookies, const char* html, const char* proxy, int inspect) {
	if (psmWindows == NULL)
		psmWindows = g_hash_table_new_full(g_str_hash, g_str_equal, g_free, NULL);
	psmCloseNow(sid); // a new connection in the same tab

	PSMWindow* p = g_new0(PSMWindow, 1);
	p->id = g_strdup(sid);
	p->window = gtk_window_new(GTK_WINDOW_TOPLEVEL);
	gtk_window_set_title(GTK_WINDOW(p->window), title);
	gtk_window_set_default_size(GTK_WINDOW(p->window), 1280, 800);
	gtk_window_set_position(GTK_WINDOW(p->window), GTK_WIN_POS_CENTER);

	WebKitWebContext* ctx = webkit_web_context_new_ephemeral();
	if (proxy[0] != 0) {
		// Every connection of the window through the relay, which routes it
		// like the application's (the proxy variables of the environment are
		// removed at start).
		char* uri = g_strdup_printf("http://%s", proxy);
		WebKitNetworkProxySettings* ps = webkit_network_proxy_settings_new(uri, NULL);
		webkit_website_data_manager_set_network_proxy_settings(webkit_web_context_get_website_data_manager(ctx),
			WEBKIT_NETWORK_PROXY_MODE_CUSTOM, ps);
		webkit_network_proxy_settings_free(ps);
		g_free(uri);
	}
	WebKitWebView* view = WEBKIT_WEB_VIEW(webkit_web_view_new_with_context(ctx));
	if (inspect)
		webkit_settings_set_enable_developer_extras(webkit_web_view_get_settings(view), TRUE);
	gtk_container_add(GTK_CONTAINER(p->window), GTK_WIDGET(view));
	g_signal_connect(p->window, "destroy", G_CALLBACK(psmDestroyed), p);
	g_signal_connect(view, "close", G_CALLBACK(psmViewClosed), p);
	g_signal_connect(view, "create", G_CALLBACK(psmCreate), p);
	g_hash_table_insert(psmWindows, g_strdup(sid), p);

	PSMLoad* l = g_new0(PSMLoad, 1);
	l->view = g_object_ref(view);
	l->cookies = webkit_web_context_get_cookie_manager(ctx);
	l->html = g_strdup(html);
	char** lines = g_strsplit(cookies, "\n", -1);
	for (char** line = lines; *line != NULL; line++) {
		char** kv = g_strsplit(*line, "\t", 2);
		if (kv[0] != NULL && kv[1] != NULL && kv[0][0] != 0) {
			SoupCookie* c = soup_cookie_new(kv[0], kv[1], host, "/", -1);
			soup_cookie_set_secure(c, TRUE);
			soup_cookie_set_http_only(c, TRUE);
			soup_cookie_set_same_site_policy(c, SOUP_SAME_SITE_POLICY_NONE);
			l->pending = g_list_append(l->pending, c);
		}
		g_strfreev(kv);
	}
	g_strfreev(lines);
	g_object_unref(ctx); // kept by the view

	gtk_widget_show_all(p->window);
	gtk_window_present(GTK_WINDOW(p->window));
	psmLoadNext(l);
	return 0;
}

int psmFocus(const char* sid) {
	PSMWindow* p = psmWindows != NULL ? g_hash_table_lookup(psmWindows, sid) : NULL;
	if (p == NULL)
		return 0;
	gtk_window_present(GTK_WINDOW(p->window));
	return 1;
}

void psmClose(const char* sid) {
	psmCloseNow(sid);
}
