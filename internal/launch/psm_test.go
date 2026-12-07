package launch

import (
	"strings"
	"testing"
)

func TestPSMGatewayPage(t *testing.T) {
	page, err := PSMGatewayPage(`Srv <b>"x"`, "https://gw.example/guac/?a=1&b=2", `tok"><script>`)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`action="https://gw.example/guac/?a=1&amp;b=2"`, `name="PSMGWRequest"`, `method="post"`, "document.forms[0].submit()"} {
		if !strings.Contains(page, want) {
			t.Errorf("%q missing in %s", want, page)
		}
	}
	if strings.Contains(page, `tok"><script>`) || strings.Contains(page, "<b>") {
		t.Errorf("values not escaped: %s", page)
	}
}
