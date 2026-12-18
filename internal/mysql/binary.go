package mysql

import (
	"encoding/hex"
	"strings"
)

// Binary columns (BINARY, VARBINARY, BLOB…) hold bytes that are not text:
// sent to the interface as such, invalid UTF-8 became U+FFFD in JSON and an
// edited cell wrote the damaged bytes back. They travel as MySQL hex literals
// instead ("0x48690A", as PostgreSQL shows bytea as "\x…"), decoded back to
// bytes when the data editor writes them.

// binaryTypes are the binary type names, as the driver reports them
// (DatabaseTypeName) and as information_schema writes them (without size).
var binaryTypes = map[string]bool{
	"binary": true, "varbinary": true,
	"tinyblob": true, "blob": true, "mediumblob": true, "longblob": true,
}

// isBinaryType tells whether a column type ("varbinary(16)", "BLOB") is binary.
func isBinaryType(t string) bool {
	t = strings.ToLower(strings.TrimSpace(t))
	if i := strings.IndexByte(t, '('); i >= 0 {
		t = t[:i]
	}
	return binaryTypes[strings.TrimSpace(t)]
}

// hexLiteral is the text of a binary value: 0x and its bytes in hexadecimal.
func hexLiteral(b []byte) string {
	return "0x" + strings.ToUpper(hex.EncodeToString(b))
}

// parseHexLiteral reads a value written as a hex literal ("0x…", even number
// of digits); ok is false for any other text, stored as typed.
func parseHexLiteral(s string) (b []byte, ok bool) {
	if len(s) < 2 || s[0] != '0' || (s[1] != 'x' && s[1] != 'X') {
		return nil, false
	}
	b, err := hex.DecodeString(s[2:])
	if err != nil {
		return nil, false
	}
	return b, true
}

// decodeBinary returns values with the hex literals of binary columns turned
// into bytes (the other values unchanged; values itself is not modified).
func decodeBinary(values map[string]interface{}, binary map[string]bool) map[string]interface{} {
	if len(binary) == 0 || len(values) == 0 {
		return values
	}
	out := make(map[string]interface{}, len(values))
	for k, v := range values {
		if s, ok := v.(string); ok && binary[k] {
			if b, ok := parseHexLiteral(s); ok {
				v = b
			}
		}
		out[k] = v
	}
	return out
}
