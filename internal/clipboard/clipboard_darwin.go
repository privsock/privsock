//go:build darwin

package clipboard

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework AppKit
#import <AppKit/AppKit.h>
#include <stdlib.h>

// utf16Of returns a malloc'd copy of the UTF-16 characters of s and their
// count in *len (decoded in Go). UTF8String is NULL for a string with an
// unpaired surrogate, which strdup crashed on. NULL when s is nil or empty.
static unichar* utf16Of(NSString* s, int* len) {
	if (s == nil || s.length == 0)
		return NULL;
	unichar* out = malloc(s.length * sizeof(unichar));
	if (out == NULL)
		return NULL;
	[s getCharacters:out range:NSMakeRange(0, s.length)];
	*len = (int)s.length;
	return out;
}

// Round trip of UTF-16 characters through an NSString (tests).
static unichar* utf16OfChars(const unichar* chars, int n, int* len) {
	@autoreleasepool {
		return utf16Of([NSString stringWithCharacters:chars length:n], len);
	}
}

// Plain text of the general pasteboard; rich text only (some applications
// copy RTF without a plain text flavour) is converted. NULL when no text.
static unichar* clipText(int* len) {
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
		return utf16Of(s, len);
	}
}

static int clipSetText(const char* text) {
	@autoreleasepool {
		NSString* s = [NSString stringWithUTF8String:text]; // nil for invalid UTF-8
		if (s == nil)
			return 0;
		NSPasteboard* pb = [NSPasteboard generalPasteboard];
		[pb clearContents];
		return [pb setString:s forType:NSPasteboardTypeString] ? 1 : 0;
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
	"strings"
	"unicode/utf16"
	"unsafe"
)

// goText decodes (and frees) characters returned by utf16Of: an unpaired
// surrogate becomes U+FFFD.
func goText(p *C.unichar, n C.int) string {
	if p == nil {
		return ""
	}
	defer C.free(unsafe.Pointer(p))
	return string(utf16.Decode(unsafe.Slice((*uint16)(unsafe.Pointer(p)), int(n))))
}

// Text returns the clipboard's text ("" when it holds none).
func Text() (string, error) {
	var n C.int
	return goText(C.clipText(&n), n), nil
}

// SetText replaces the clipboard's content with text. Invalid UTF-8 is
// replaced (the system refuses it); the text ends at a NUL character.
func SetText(text string) error {
	p := C.CString(strings.ToValidUTF8(text, "\uFFFD"))
	defer C.free(unsafe.Pointer(p))
	if C.clipSetText(p) == 0 {
		return errors.New("clipboard: write refused")
	}
	return nil
}

// ChangeCount returns a counter incremented by the system at each copy.
func ChangeCount() (uint64, bool) { return uint64(C.clipChangeCount()), true }

// textOfUTF16 converts UTF-16 through the same path as Text (tests).
func textOfUTF16(u []uint16) string {
	var n C.int
	return goText(C.utf16OfChars((*C.unichar)(unsafe.Pointer(&u[0])), C.int(len(u)), &n), n)
}

// setRTF puts rich text only on the clipboard (tests).
func setRTF(rtf string) {
	p := C.CString(rtf)
	defer C.free(unsafe.Pointer(p))
	C.clipSetRTF(unsafe.Pointer(p), C.int(len(rtf)))
}
