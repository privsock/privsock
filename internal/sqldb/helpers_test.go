package sqldb

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"strings"
	"testing"
)

func TestRequireAll(t *testing.T) {
	if err := RequireAll("a", "name", "b", "schema"); err != nil {
		t.Fatal(err)
	}
	err := RequireAll("a", "name", "  ", "schema", "", "table")
	if err == nil || !strings.Contains(err.Error(), "schema") || strings.Contains(err.Error(), "table") {
		t.Fatalf("first missing field not reported: %v", err)
	}
}

func TestNoChangesIsAComment(t *testing.T) {
	s := NoChanges()
	if !strings.HasPrefix(s, "-- ") || !strings.HasSuffix(s, "\n") || strings.Count(s, "\n") != 1 {
		t.Fatalf("%q", s)
	}
}

func TestFormatValue(t *testing.T) {
	str := "x"
	for _, c := range []struct {
		v       any
		numeric bool
		want    string
		ok      bool
	}{
		{nil, false, "", false},
		{"it's", false, "it's", true},
		{&str, false, "x", true},
		{(*string)(nil), false, "", false},
		{float64(42), false, "42", true},
		{1.5, false, "1.5", true},
		{1e21, false, "1000000000000000000000", true},
		{true, false, "true", true},
		{false, true, "0", true},
		{true, true, "1", true},
		{int64(7), false, "7", true},
	} {
		got, ok := FormatValue(c.v, c.numeric)
		if got != c.want || ok != c.ok {
			t.Errorf("FormatValue(%#v, %v) = %q, %v; want %q, %v", c.v, c.numeric, got, ok, c.want, c.ok)
		}
	}
}

func TestOrderedKeys(t *testing.T) {
	m := map[string]any{"z": 1, "b": 2, "a": 3, "ROWID": "x", "y": 4}
	got := OrderedKeys(m, []string{"a", "b", "c"}, "ROWID")
	if !slices.Equal(got, []string{"a", "b", "y", "z"}) {
		t.Fatal(got)
	}
}

type timeoutErr struct{}

func (timeoutErr) Error() string   { return "i/o timeout" }
func (timeoutErr) Timeout() bool   { return true }
func (timeoutErr) Temporary() bool { return true }

func TestIsConnError(t *testing.T) {
	for _, err := range []error{driver.ErrBadConn, io.EOF, fmt.Errorf("read: %w", io.ErrUnexpectedEOF), &net.OpError{Op: "read", Err: errors.New("reset")}, timeoutErr{}} {
		if !IsConnError(err) {
			t.Errorf("%v: not a connection error", err)
		}
	}
	for _, err := range []error{nil, context.Canceled, context.DeadlineExceeded, fmt.Errorf("x: %w", context.DeadlineExceeded), errors.New("sql: expected 0 arguments, got 1")} {
		if IsConnError(err) {
			t.Errorf("%v: taken for a connection error", err)
		}
	}
}

func TestPrivilege(t *testing.T) {
	for in, want := range map[string]string{
		"select": "SELECT", " create  temporary tables ": "CREATE TEMPORARY TABLES", "BACKUP_ADMIN": "BACKUP_ADMIN",
		"READ_ONLY ADMIN": "READ_ONLY ADMIN", "ON COMMIT REFRESH": "ON COMMIT REFRESH",
	} {
		if got, err := Privilege(in); err != nil || got != want {
			t.Errorf("Privilege(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"", "SELECT, DROP", "SELECT ON *.* TO x", "ALL; DROP USER root", "DBA TO SCOTT WITH ADMIN OPTION",
		"CREATE SESSION IDENTIFIED BY x", "SELECT'", "A B C D E F", "1SELECT"} {
		if got, err := Privilege(in); err == nil {
			t.Errorf("Privilege(%q) accepted: %q", in, got)
		}
	}
}

// Index columns that are columns of the table are quoted as names, whatever
// their characters; expressions and unknown entries are kept.
func TestQuoteColumns(t *testing.T) {
	q := func(s string) string { return "[" + s + "]" }
	got := QuoteColumns([]string{"a b", `x"y`, "lower(a b)", "id DESC", "id", "b(10)"}, []string{"id", "a b", `x"y`}, q)
	want := []string{"[a b]", `[x"y]`, "lower(a b)", "id DESC", "[id]", "b(10)"}
	if !slices.Equal(got, want) {
		t.Fatalf("%q, want %q", got, want)
	}
	if got := QuoteColumns(nil, nil, q); len(got) != 0 {
		t.Fatalf("%q", got)
	}
}
