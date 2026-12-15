//go:build darwin

// Session windows (psmwindow_darwin.go).

#import <Cocoa/Cocoa.h>
#import <WebKit/WebKit.h>
#import <Network/Network.h>
#include <stdlib.h>

extern void psmWindowClosed(char* id);

@interface PSMWindowDelegate : NSObject <NSWindowDelegate, WKUIDelegate, WKNavigationDelegate, WKDownloadDelegate>
@property (copy) NSString* sessionID;
@property (strong) WKWebView* webView;
@property BOOL silent; // closed by the application: no callback
@end

// Session windows and their delegates by session ID (main thread only).
static NSMutableDictionary<NSString*, NSWindow*>* psmWindows;
static NSMutableDictionary<NSString*, PSMWindowDelegate*>* psmDelegates;

@implementation PSMWindowDelegate
- (void)windowWillClose:(NSNotification*)note {
	// An empty page ends the gateway's connection right away.
	[self.webView stopLoading];
	[self.webView loadHTMLString:@"" baseURL:nil];
	NSString* sid = self.sessionID;
	if (psmWindows[sid] == note.object)
		[psmWindows removeObjectForKey:sid];
	PSMWindowDelegate* me = self;
	dispatch_async(dispatch_get_main_queue(), ^{
		if (psmDelegates[sid] == me)
			[psmDelegates removeObjectForKey:sid];
	});
	if (!self.silent)
		psmWindowClosed((char*)[sid UTF8String]);
}
// Pages the gateway opens in a new window (help…): in the default browser.
- (WKWebView*)webView:(WKWebView*)webView createWebViewWithConfiguration:(WKWebViewConfiguration*)configuration
	forNavigationAction:(WKNavigationAction*)action windowFeatures:(WKWindowFeatures*)features {
	NSURL* u = action.request.URL;
	if (u && ([u.scheme isEqualToString:@"https"] || [u.scheme isEqualToString:@"http"]))
		[[NSWorkspace sharedWorkspace] openURL:u];
	return nil;
}
// File inputs of the gateway (file transfer, when the platform allows it).
- (void)webView:(WKWebView*)webView runOpenPanelWithParameters:(WKOpenPanelParameters*)parameters
	initiatedByFrame:(WKFrameInfo*)frame completionHandler:(void (^)(NSArray<NSURL*>*))completionHandler {
	NSOpenPanel* panel = [NSOpenPanel openPanel];
	panel.allowsMultipleSelection = parameters.allowsMultipleSelection;
	panel.canChooseDirectories = parameters.allowsDirectories;
	panel.canChooseFiles = YES;
	[panel beginSheetModalForWindow:webView.window completionHandler:^(NSModalResponse r) {
		completionHandler(r == NSModalResponseOK ? panel.URLs : nil);
	}];
}
// alert(), confirm() and prompt() of the gateway.
- (void)webView:(WKWebView*)webView runJavaScriptAlertPanelWithMessage:(NSString*)message
	initiatedByFrame:(WKFrameInfo*)frame completionHandler:(void (^)(void))completionHandler {
	NSAlert* a = [NSAlert new];
	a.messageText = message;
	[a beginSheetModalForWindow:webView.window completionHandler:^(NSModalResponse r) { completionHandler(); }];
}
- (void)webView:(WKWebView*)webView runJavaScriptConfirmPanelWithMessage:(NSString*)message
	initiatedByFrame:(WKFrameInfo*)frame completionHandler:(void (^)(BOOL))completionHandler {
	NSAlert* a = [NSAlert new];
	a.messageText = message;
	[a addButtonWithTitle:@"OK"];
	[a addButtonWithTitle:@"Cancel"];
	[a beginSheetModalForWindow:webView.window completionHandler:^(NSModalResponse r) {
		completionHandler(r == NSAlertFirstButtonReturn);
	}];
}
- (void)webView:(WKWebView*)webView runJavaScriptTextInputPanelWithPrompt:(NSString*)prompt
	defaultText:(NSString*)defaultText initiatedByFrame:(WKFrameInfo*)frame completionHandler:(void (^)(NSString*))completionHandler {
	NSAlert* a = [NSAlert new];
	a.messageText = prompt;
	[a addButtonWithTitle:@"OK"];
	[a addButtonWithTitle:@"Cancel"];
	NSTextField* field = [[NSTextField alloc] initWithFrame:NSMakeRect(0, 0, 280, 24)];
	field.stringValue = defaultText ?: @"";
	a.accessoryView = field;
	[a beginSheetModalForWindow:webView.window completionHandler:^(NSModalResponse r) {
		completionHandler(r == NSAlertFirstButtonReturn ? field.stringValue : nil);
	}];
}
// Downloads of the gateway (file transfer): saved where the user chooses.
- (void)webView:(WKWebView*)webView decidePolicyForNavigationAction:(WKNavigationAction*)action
	decisionHandler:(void (^)(WKNavigationActionPolicy))decisionHandler {
	if (@available(macOS 11.3, *)) {
		if (action.shouldPerformDownload) {
			decisionHandler(WKNavigationActionPolicyDownload);
			return;
		}
	}
	decisionHandler(WKNavigationActionPolicyAllow);
}
- (void)webView:(WKWebView*)webView decidePolicyForNavigationResponse:(WKNavigationResponse*)response
	decisionHandler:(void (^)(WKNavigationResponsePolicy))decisionHandler {
	if (@available(macOS 11.3, *)) {
		NSString* disposition = nil;
		if ([response.response isKindOfClass:[NSHTTPURLResponse class]])
			disposition = [(NSHTTPURLResponse*)response.response valueForHTTPHeaderField:@"Content-Disposition"];
		if (!response.canShowMIMEType || [disposition.lowercaseString hasPrefix:@"attachment"]) {
			decisionHandler(WKNavigationResponsePolicyDownload);
			return;
		}
	}
	decisionHandler(WKNavigationResponsePolicyAllow);
}
- (void)webView:(WKWebView*)webView navigationAction:(WKNavigationAction*)action didBecomeDownload:(WKDownload*)download API_AVAILABLE(macos(11.3)) {
	download.delegate = self;
}
- (void)webView:(WKWebView*)webView navigationResponse:(WKNavigationResponse*)response didBecomeDownload:(WKDownload*)download API_AVAILABLE(macos(11.3)) {
	download.delegate = self;
}
- (void)download:(WKDownload*)download decideDestinationUsingResponse:(NSURLResponse*)response
	suggestedFilename:(NSString*)suggestedFilename completionHandler:(void (^)(NSURL*))completionHandler API_AVAILABLE(macos(11.3)) {
	NSSavePanel* panel = [NSSavePanel savePanel];
	panel.nameFieldStringValue = suggestedFilename.lastPathComponent ?: @"download";
	panel.directoryURL = [[NSFileManager defaultManager] URLsForDirectory:NSDownloadsDirectory inDomains:NSUserDomainMask].firstObject;
	NSWindow* w = self.webView.window;
	void (^done)(NSModalResponse) = ^(NSModalResponse r) {
		if (r != NSModalResponseOK || panel.URL == nil) {
			completionHandler(nil);
			return;
		}
		// The save panel already asked before replacing a file.
		[[NSFileManager defaultManager] removeItemAtURL:panel.URL error:nil];
		completionHandler(panel.URL);
	};
	if (w != nil)
		[panel beginSheetModalForWindow:w completionHandler:done];
	else
		done([panel runModal]);
}
// window.close() by the gateway (end of the session).
- (void)webViewDidClose:(WKWebView*)webView {
	[webView.window close];
}
@end

static void closeOnMain(NSString* sid) {
	NSWindow* w = psmWindows[sid];
	if (w == nil)
		return;
	psmDelegates[sid].silent = YES;
	[w close];
}

// Opens the window of a session and posts the request to the gateway as its
// first navigation: 0 done, 1 invalid URL, 2 called from the main thread.
int psmOpen(const char* sid, const char* title, const char* url, const char* body, const char* bearer, const char* cookies, const char* proxy, int inspect) {
	if ([NSThread isMainThread])
		return 2;
	NSString* s = [NSString stringWithUTF8String:sid];
	NSString* t = [NSString stringWithUTF8String:title];
	NSURL* u = [NSURL URLWithString:[NSString stringWithUTF8String:url]];
	if (u == nil)
		return 1;
	NSData* data = [NSData dataWithBytes:body length:strlen(body)];
	NSString* auth = [@"Bearer " stringByAppendingString:[NSString stringWithUTF8String:bearer]];
	// The portal's session cookies, as in a browser signed in to it: host-only,
	// Secure, HttpOnly, SameSite=None, in this window's own (memory) store.
	// The local relay ("host:port"), split here (C strings outlive no block).
	NSString* proxyHost = nil;
	NSString* proxyPort = nil;
	NSString* px = [NSString stringWithUTF8String:proxy];
	NSRange colon = [px rangeOfString:@":" options:NSBackwardsSearch];
	if (colon.location != NSNotFound) {
		proxyHost = [px substringToIndex:colon.location];
		proxyPort = [px substringFromIndex:colon.location + 1];
	}
	NSMutableArray<NSHTTPCookie*>* jar = [NSMutableArray new];
	for (NSString* line in [[NSString stringWithUTF8String:cookies] componentsSeparatedByString:@"\n"]) {
		NSArray<NSString*>* kv = [line componentsSeparatedByString:@"\t"];
		if (kv.count != 2)
			continue;
		NSHTTPCookie* c = [NSHTTPCookie cookieWithProperties:@{
			NSHTTPCookieDomain : u.host,
			NSHTTPCookiePath : @"/",
			NSHTTPCookieName : kv[0],
			NSHTTPCookieValue : kv[1],
			NSHTTPCookieSecure : @"TRUE",
			@"HttpOnly" : @"TRUE",
		}];
		if (c != nil)
			[jar addObject:c];
	}
	dispatch_sync(dispatch_get_main_queue(), ^{
		if (psmWindows == nil) {
			psmWindows = [NSMutableDictionary new];
			psmDelegates = [NSMutableDictionary new];
		}
		closeOnMain(s); // a new connection in the same tab
		NSRect frame = NSMakeRect(0, 0, 1280, 800);
		NSWindow* w = [[NSWindow alloc] initWithContentRect:frame
			styleMask:NSWindowStyleMaskTitled | NSWindowStyleMaskClosable | NSWindowStyleMaskMiniaturizable | NSWindowStyleMaskResizable
			backing:NSBackingStoreBuffered defer:NO];
		w.releasedWhenClosed = NO;
		w.title = t;
		WKWebViewConfiguration* cfg = [WKWebViewConfiguration new];
		cfg.websiteDataStore = [WKWebsiteDataStore nonPersistentDataStore];
		if (proxyHost != nil) {
			// Every connection of the window through the relay (HTTP CONNECT),
			// which routes it like the application's.
			if (@available(macOS 14.0, *)) {
				nw_endpoint_t ep = nw_endpoint_create_host(proxyHost.UTF8String, proxyPort.UTF8String);
				cfg.websiteDataStore.proxyConfigurations = @[ nw_proxy_config_create_http_connect(ep, nil) ];
			}
		}
		WKWebView* wv = [[WKWebView alloc] initWithFrame:frame configuration:cfg];
		if (inspect) {
			if (@available(macOS 13.3, *))
				wv.inspectable = YES;
		}
		wv.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
		PSMWindowDelegate* d = [PSMWindowDelegate new];
		d.sessionID = s;
		d.webView = wv;
		wv.UIDelegate = d;
		wv.navigationDelegate = d;
		w.delegate = d;
		w.contentView = wv;
		[w center];
		psmWindows[s] = w;
		psmDelegates[s] = d;
		NSMutableURLRequest* r = [NSMutableURLRequest requestWithURL:u];
		r.HTTPMethod = @"POST";
		r.HTTPBody = data;
		[r setValue:@"application/x-www-form-urlencoded" forHTTPHeaderField:@"Content-Type"];
		[r setValue:auth forHTTPHeaderField:@"Authorization"];
		// The cookies one after the other, then the request.
		WKHTTPCookieStore* store = cfg.websiteDataStore.httpCookieStore;
		__block void (^next)(NSUInteger);
		__block __weak void (^weakNext)(NSUInteger);
		weakNext = next = ^(NSUInteger i) {
			if (i >= jar.count) {
				[wv loadRequest:r];
				return;
			}
			void (^again)(NSUInteger) = weakNext;
			[store setCookie:jar[i] completionHandler:^{ again(i + 1); }];
		};
		next(0);
		[w makeKeyAndOrderFront:nil];
		[NSApp activateIgnoringOtherApps:YES];
	});
	return 0;
}

int psmFocus(const char* sid) {
	NSString* s = [NSString stringWithUTF8String:sid];
	__block int found = 0;
	dispatch_block_t b = ^{
		NSWindow* w = psmWindows[s];
		if (w == nil)
			return;
		found = 1;
		if (w.miniaturized)
			[w deminiaturize:nil];
		[w makeKeyAndOrderFront:nil];
		[NSApp activateIgnoringOtherApps:YES];
	};
	if ([NSThread isMainThread]) b(); else dispatch_sync(dispatch_get_main_queue(), b);
	return found;
}

void psmClose(const char* sid) {
	NSString* s = [NSString stringWithUTF8String:sid];
	dispatch_async(dispatch_get_main_queue(), ^{ closeOnMain(s); });
}
