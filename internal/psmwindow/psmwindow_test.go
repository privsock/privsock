package psmwindow

import (
	"strings"
	"testing"
	"time"
)

func TestCookieList(t *testing.T) {
	got := cookieList([]Cookie{{"idToken-T1", "a.b.c"}, {"bad\tname", "x"}, {"v", "line\nbreak"}, {"", "x"}, {"tenantSubdomain", "acme"}})
	if got != "idToken-T1\ta.b.c\ntenantSubdomain\tacme\n" {
		t.Fatalf("%q", got)
	}
}

func TestPostPage(t *testing.T) {
	page, err := postPage(Session{Title: "srv <1>", URL: "https://gw.example.test/guac/direct", Request: `r"&<x>`})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`action="https://gw.example.test/guac/direct"`, `name="PSMGWRequest" value="r&#34;&amp;&lt;x&gt;"`, `<title>srv &lt;1&gt;</title>`, `method="post"`, `onload="document.forms[0].submit()"`} {
		if !strings.Contains(page, want) {
			t.Fatalf("missing %s in %s", want, page)
		}
	}
}

func TestOnClosed(t *testing.T) {
	got := make(chan string, 1)
	OnClosed(func(id string) { got <- id })
	defer OnClosed(nil)
	closed("psm-1")
	select {
	case id := <-got:
		if id != "psm-1" {
			t.Fatal(id)
		}
	case <-time.After(time.Second):
		t.Fatal("not called")
	}
}
