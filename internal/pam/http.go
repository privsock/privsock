package pam

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/cyberark/idsec-sdk-golang/pkg/auth"
	"github.com/cyberark/idsec-sdk-golang/pkg/common"
	"github.com/cyberark/idsec-sdk-golang/pkg/common/isp"
	"github.com/cyberark/idsec-sdk-golang/pkg/services"
	"github.com/cyberark/idsec-sdk-golang/pkg/services/pcloud/accounts"

	"privsock/internal/i18n"
)

// Platform REST calls the SDK has no typed method for go through the SDK's
// clients (*common.IdsecClient: host of the service, platform token, refresh
// on 401) and are read here: readBody, then the caller decodes.

// restClient is the REST part of the SDK's platform clients (faked in tests).
type restClient interface {
	Get(ctx context.Context, route string, params interface{}) (*http.Response, error)
	Post(ctx context.Context, route string, body interface{}) (*http.Response, error)
	Delete(ctx context.Context, route string, body interface{}, params interface{}) (*http.Response, error)
	SetHeader(key, value string)
}

// maxBody bounds what is read of a platform answer.
const maxBody = 8 << 20

// readBody reads a platform answer: its body when 2xx, an *httpError
// otherwise (err: the error of the request, returned as is).
func readBody(resp *http.Response, err error) ([]byte, error) {
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		e := &httpError{status: resp.StatusCode, body: data}
		if resp.Request != nil && resp.Request.URL != nil {
			// Path only, no query.
			e.request = resp.Request.Method + " " + resp.Request.URL.EscapedPath()
		}
		return nil, e
	}
	return data, nil
}

// httpError is an answer of the platform that is not a success.
type httpError struct {
	status  int
	body    []byte
	request string // "METHOD path" when known
}

// Error is the platform's message; a bare status says nothing of what was
// asked, so the request is named then (a wrong route from a wrong ID).
func (e *httpError) Error() string {
	msg := platformError(e.status, e.body)
	if msg == i18n.Tf("pam.http_status", e.status) && e.request != "" {
		msg += " (" + e.request + ")"
	}
	return msg
}

// statusBody is the status and the start of the body of an error answer
// (for the messages that show them: "answered HTTP %d: %s"), ok false for
// another error.
func statusBody(err error) (status int, body []byte, ok bool) {
	var e *httpError
	if !errors.As(err, &e) {
		return 0, nil, false
	}
	body = e.body
	if len(body) > 2000 {
		body = body[:2000]
	}
	return e.status, body, true
}

// platformError extracts the message of an error answer: the vault's
// {"ErrorCode","ErrorMessage"}, or the usual {"message"}, {"detail"}…
func platformError(status int, data []byte) string {
	var doc any
	if json.Unmarshal(data, &doc) == nil {
		m := asMap(doc)
		if msg := str(field(m, "ErrorMessage")); msg != "" {
			if code := str(field(m, "ErrorCode")); code != "" {
				return code + ": " + msg
			}
			return msg
		}
		if msg := errorText(doc, 0); msg != "" {
			return msg
		}
	}
	return i18n.Tf("pam.http_status", status)
}

// sdkStatusError is the end of the SDK services' error for an answer that is
// not a success: "failed to <operation> - [<status>] - [<body>]".
var sdkStatusError = regexp.MustCompile(`(?s) - \[(\d{3})\] - \[(.*)\]$`)

// sdkError gives an error of an SDK service the platform's message (see
// platformError) when it carries the answer, unchanged otherwise.
func sdkError(err error) error {
	m := sdkStatusError.FindStringSubmatch(err.Error())
	if m == nil {
		return err
	}
	status, _ := strconv.Atoi(m[1])
	return fmt.Errorf("%s", platformError(status, []byte(m[2])))
}

func errorText(v any, depth int) string {
	if depth > 3 {
		return ""
	}
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case []any:
		var parts []string
		for _, it := range x {
			if s := errorText(it, depth+1); s != "" {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, "; ")
	case map[string]any:
		for _, k := range []string{"message", "detail", "details", "description", "error_description", "msg", "error", "title"} {
			if s := errorText(field(x, k), depth+1); s != "" {
				return s
			}
		}
	}
	return ""
}

// vaultClient is a client of the session's vault (the SDK's vault accounts
// service). A new one per call: PSMConnect sets a header on it, and the
// services are cheap to build (the token is read from the session's
// authenticator, refreshed through it).
func (c *Client) vaultClient() (*isp.IdsecISPServiceClient, error) {
	if _, err := c.currentToken(); err != nil {
		return nil, err
	}
	s, err := accounts.NewIdsecPCloudAccountsService(c.isp)
	if err != nil {
		return nil, err
	}
	return s.ISPClient(), nil
}

// ispService is a platform service the SDK has no service type for (or only
// a base one): its host is "<subdomain>.<name>.<domain>", its token the
// session's, refreshed through the authenticator.
func ispService(ispAuth *auth.IdsecISPAuth, name string) (*services.IdsecISPBaseService, error) {
	return services.NewIdsecISPBaseService(ispAuth, name, ".", "", func(cl *common.IdsecClient) error {
		return isp.RefreshClient(cl, ispAuth)
	})
}
