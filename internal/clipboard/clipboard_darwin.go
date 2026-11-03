//go:build darwin

package clipboard

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework AppKit
#import <AppKit/AppKit.h>
#include <stdlib.h>

// Plain text of the general pasteboard; rich text only (some applications
// copy RTF without a plain text flavour) is converted. NULL when no text.
static char* clipText(void) {
	@autoreleasepool {
		NSPasteboard* pb = [NSPasteboard generalPasteboard];
		NSString* s = [pb stringForType:NSPasteboardTypeString];
		if (s == nil) {
			NSArray* types = @[ NSPasteboardTypeRTF, NSPasteboardTypeRTFD ];
			NSPasteboardType type = [pb availableTypeFromArray:types];
			NSData* data = type ? [pb dataForType:type] : nil;
			if (data != nil) {
				NSAttributedString* a = [[NSAttributedString alloc] initWithData:data options:@{} documentAttributes:nil error:nil];
				s = a.string;
			}
		}
		if (s == nil)
			return NULL;
		return strdup(s.UTF8String);
	}
}

static int clipSetText(const char* text) {
	@autoreleasepool {
		NSPasteboard* pb = [NSPasteboard generalPasteboard];
		[pb clearContents];
		return [pb setString:[NSString stringWithUTF8String:text] forType:NSPasteboardTypeString] ? 1 : 0;
	}
}

// Rich text only, as some applications copy it (tests).
static void clipSetRTF(const void* data, int len) {
	@autoreleasepool {
		NSPasteboard* pb = [NSPasteboard generalPasteboard];
		[pb clearContents];
		[pb setData:[NSData dataWithBytes:data length:len] forType:NSPasteboardTypeRTF];
	}
}

static long clipChangeCount(void) {
	return (long)[[NSPasteboard generalPasteboard] changeCount];
}
*/
import "C"

import (
	"errors"
	"unsafe"
)

// Text returns the clipboard's text ("" when it holds none).
func Text() (string, error) {
	p := C.clipText()
	if p == nil {
		return "", nil
	}
	defer C.free(unsafe.Pointer(p))
	return C.GoString(p), nil
}

// SetText replaces the clipboard's content with text.
func SetText(text string) error {
	p := C.CString(text)
	defer C.free(unsafe.Pointer(p))
	if C.clipSetText(p) == 0 {
		return errors.New("clipboard: write refused")
	}
	return nil
}

// ChangeCount returns a counter incremented by the system at each copy.
func ChangeCount() (uint64, bool) { return uint64(C.clipChangeCount()), true }

// setRTF puts rich text only on the clipboard (tests).
func setRTF(rtf string) {
	p := C.CString(rtf)
	defer C.free(unsafe.Pointer(p))
	C.clipSetRTF(unsafe.Pointer(p), C.int(len(rtf)))
}
