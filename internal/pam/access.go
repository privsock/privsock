package pam

import (
	"strings"
	"time"
	"unicode"

	"github.com/cyberark/idsec-sdk-golang/pkg/services/ars/requests"

	"privsock/internal/i18n"
)

// Access requests (dual control): a target may require an approval before it
// can be opened. Two services hold them:
//
//   - the vault, for vaulted accounts ("My requests"): GET / POST
//     /PasswordVault/API/MyRequests, DELETE /PasswordVault/API/MyRequests/{id};
//   - the access requests service (ARS), for zero standing privileges
//     targets: the SDK's ars/requests service (list, submit, cancel, request
//     forms; it picks the host, "uar" in production).
//
// Only empty lists were seen on a real tenant: the vault's request objects
// and the ARS request details are read defensively (keys compared without
// case nor underscores, unknown scalar values kept as details).

// Access request sources.
const (
	SourceVault = "vault"
	SourceZSP   = "zsp"
)

// Normalized statuses of an access request.
const (
	StatusPending  = "pending"
	StatusApproved = "approved"
	StatusRejected = "rejected"
	StatusExpired  = "expired"
	StatusCanceled = "canceled"
	StatusFailed   = "failed"
	StatusUnknown  = "unknown"
)

// AccessRequest is an access request of the user, from the vault or ARS.
type AccessRequest struct {
	ID         string
	Source     string // SourceVault or SourceZSP
	AccountID  string // vault: the vaulted account ID
	Target     string // address of the target
	TargetType string
	Account    string // target account (user name)
	Status     string // normalized status (Status* constants)
	State      string // status as sent by the platform (vault StatusTitle, ARS request_state)
	Result     string // ARS request_result
	From       time.Time
	To         time.Time
	Reason     string
	Created    time.Time
	Approvers  []string
	Details    map[string]string // other values sent by the platform
}

// Access gives the access requests of a session.
type Access struct {
	vault func() (restClient, error)
	ars   func() (arsService, error)
}

// Access returns the access requests API of the session.
func (c *Client) Access() *Access {
	return &Access{
		vault: func() (restClient, error) {
			cl, err := c.vaultClient()
			if err != nil {
				return nil, err
			}
			return cl, nil
		},
		ars: func() (arsService, error) {
			if _, err := c.currentToken(); err != nil {
				return nil, err
			}
			return requests.NewIdsecARSRequestsService(c.isp)
		},
	}
}

func checkPeriod(from, to time.Time) error {
	if from.IsZero() || to.IsZero() || !to.After(from) {
		return i18n.Error("pam.access_invalid_period")
	}
	return nil
}

// validPathID tells whether an ID can go into a route.
//
// Routes carry IDs as they are: the SDK's client escapes each path segment
// itself (IdsecClient.doRequest): escaping here too sent an ID with a space
// or another reserved character escaped twice (" " → %2520), and the vault
// answered 404 to the cancellation.
func validPathID(id string) bool {
	return id != "" && id != "." && id != ".." && !strings.ContainsAny(id, "/?#\\")
}

// afterPeriod turns an approval whose period is over into "expired".
func afterPeriod(status string, to time.Time) string {
	if status == StatusApproved && !to.IsZero() && to.Before(time.Now()) {
		return StatusExpired
	}
	return status
}

// normalizeStatus maps a status text of the platform to a normalized status.
func normalizeStatus(s string) string {
	l := strings.ToLower(s)
	has := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(l, w) {
				return true
			}
		}
		return false
	}
	switch {
	case l == "":
		return StatusUnknown
	case has("partial", "wait", "pend", "running", "start", "new", "open", "progress"):
		return StatusPending
	case has("reject", "denied", "deny", "declin", "disapprov"):
		return StatusRejected
	case has("expir"):
		return StatusExpired
	case has("cancel", "delet", "withdraw", "revok"):
		return StatusCanceled
	case has("fail", "invalid", "error"):
		return StatusFailed
	case negatedApproval(l):
		return StatusUnknown // "Not approved", "Unconfirmed", "Inactive": never approved
	case has("confirm", "approv", "grant", "active"):
		return StatusApproved
	}
	return StatusUnknown
}

// negatedApproval tells whether a lower-case status negates an approval word:
// preceded by "not" / "no" / "non" ("Not approved", "non-granted") or with a
// negative prefix ("unconfirmed", "inactive").
func negatedApproval(l string) bool {
	words := strings.FieldsFunc(l, func(r rune) bool { return !unicode.IsLetter(r) })
	for i, w := range words {
		for _, stem := range []string{"confirm", "approv", "grant", "active"} {
			at := strings.Index(w, stem)
			if at < 0 {
				continue
			}
			switch w[:at] {
			case "un", "in", "non", "not":
				return true
			case "":
				if i > 0 && (words[i-1] == "not" || words[i-1] == "no" || words[i-1] == "non") {
					return true
				}
			}
		}
	}
	return false
}

// appendName adds the name of an approver (a name, a user or a group with
// members) to names, once.
func appendName(names []string, v any) []string {
	name := str(v)
	if m := asMap(v); m != nil {
		name = firstNonEmpty(
			str(field(m, "display_name", "DisplayName", "name", "entity_name", "user_name", "username", "email")),
			str(field(asMap(field(m, "entity", "approver", "user", "principal")), "display_name", "name", "user_name", "username", "email", "id")),
			str(field(m, "id", "entity_id")),
		)
		if action := str(field(m, "action", "result", "status")); name != "" && action != "" {
			name += " (" + strings.ToLower(action) + ")"
		}
		if name == "" {
			for _, mem := range asList(field(m, "Members")) {
				names = appendName(names, mem)
			}
			return names
		}
	}
	if name == "" {
		return names
	}
	for _, n := range names {
		if n == name {
			return names
		}
	}
	return append(names, name)
}
