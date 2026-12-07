package clipboard

import "testing"

// Some applications copy rich text without a plain text flavour: pbpaste
// returned nothing, and nothing was offered to the RDP server.
func TestRichTextOnly(t *testing.T) {
	realClipboard(t)
	setRTF(`{\rtf1\ansi{\fonttbl\f0 Helvetica;}\f0\b Gras\b0  et \i italique\i0}`)
	if got, _ := Text(); got != "Gras et italique" {
		t.Fatalf("Text() = %q", got)
	}
}

// A string with an unpaired UTF-16 surrogate (possible on the pasteboard)
// has no UTF8String: strdup(NULL) crashed. It is replaced by U+FFFD.
func TestUnpairedSurrogate(t *testing.T) {
	if got := textOfUTF16([]uint16{'a', 0xD800, 'b'}); got != "a\uFFFDb" {
		t.Fatalf("converted %q", got)
	}
	if got := textOfUTF16([]uint16{'h', 0xE9, 0xD83D, 0xDE00}); got != "hé😀" {
		t.Fatalf("converted %q", got)
	}
}

// Invalid UTF-8 is replaced instead of being refused.
func TestSetInvalidUTF8(t *testing.T) {
	realClipboard(t)
	if err := SetText("a\xffb"); err != nil {
		t.Fatal(err)
	}
	if got, _ := Text(); got != "a�b" {
		t.Fatalf("Text() = %q", got)
	}
}
