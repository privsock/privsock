package launch

import (
	"bytes"
	"html/template"
)

// psmGatewayPage posts the one-time request of a PSM connection to the HTML5
// gateway, as the vault's web portal does: the browser opens it from a
// private temporary file and is redirected to the session. Only used when the
// gateway refuses to be framed (PSM sessions otherwise open in a tab).
var psmGatewayPage = template.Must(template.New("psm").Parse(`<!DOCTYPE html>
<html><head><meta charset="utf-8"><meta name="referrer" content="no-referrer"><title>{{.Title}}</title></head>
<body onload="document.forms[0].submit()" style="font-family:sans-serif;color:#555;margin:3em">
<form method="post" action="{{.URL}}"><input type="hidden" name="PSMGWRequest" value="{{.Request}}">
<noscript><button type="submit">{{.Title}}</button></noscript></form>
</body></html>
`))

// PSMGatewayPage is the HTML page that opens a PSM session in the HTML5
// gateway (url: the gateway, request: the one-time token).
func PSMGatewayPage(title, url, request string) (string, error) {
	var b bytes.Buffer
	err := psmGatewayPage.Execute(&b, struct{ Title, URL, Request string }{title, url, request})
	return b.String(), err
}
