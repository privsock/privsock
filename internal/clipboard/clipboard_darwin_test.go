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
