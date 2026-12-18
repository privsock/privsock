package mysql

import (
	"bytes"
	"testing"
)

func TestBinaryValues(t *testing.T) {
	for typ, want := range map[string]bool{
		"varbinary(16)": true, "BLOB": true, "longblob": true, "binary": true, " TinyBlob ": true,
		"varchar(16)": false, "text": false, "bit(1)": false, "": false,
	} {
		if got := isBinaryType(typ); got != want {
			t.Errorf("isBinaryType(%q) = %v", typ, got)
		}
	}
	raw := []byte{0x00, 0xFF, 'a', 0x80}
	lit := hexLiteral(raw)
	if lit != "0x00FF6180" {
		t.Fatalf("hexLiteral = %q", lit)
	}
	if b, ok := parseHexLiteral(lit); !ok || !bytes.Equal(b, raw) {
		t.Fatalf("parseHexLiteral(%q) = %x, %v", lit, b, ok)
	}
	if b, ok := parseHexLiteral("0x"); !ok || len(b) != 0 {
		t.Fatalf("empty literal = %x, %v", b, ok)
	}
	for _, s := range []string{"0x0", "0xZZ", "hello", "x00", ""} {
		if _, ok := parseHexLiteral(s); ok {
			t.Errorf("%q read as a hex literal", s)
		}
	}
	values := map[string]any{"b": "0x0102", "t": "0x0102", "txt": "plain", "n": nil}
	got := decodeBinary(values, map[string]bool{"b": true, "txt": true, "n": true})
	if b, ok := got["b"].([]byte); !ok || !bytes.Equal(b, []byte{1, 2}) {
		t.Fatalf("binary column not decoded: %#v", got["b"])
	}
	if got["t"] != "0x0102" || got["txt"] != "plain" || got["n"] != nil {
		t.Fatalf("other values changed: %#v", got)
	}
	if values["b"] != "0x0102" {
		t.Fatal("decodeBinary modified its argument")
	}
	if literal([]byte{0xAB}, false) != "0xAB" || arg([]byte{0xAB}).([]byte)[0] != 0xAB {
		t.Fatal("bytes not written as a hex literal / argument")
	}
}
