package pamtest

import (
	"encoding/json"
	"net/http"
	"strings"
)

// The identity service: StartAuthentication / AdvanceAuthentication (the
// password, then the MFA challenge, an expired password, out-of-band polls),
// the federated IdP (OobAuthStatus, PIN) and the platform token refresh.

func (t *Tenant) serveIdentity(w http.ResponseWriter, r *http.Request, body []byte) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{})
		return
	}
	var req map[string]any
	_ = json.Unmarshal(body, &req)
	str := func(k string) string { s, _ := req[k].(string); return s }
	t.mu.Lock()
	defer t.mu.Unlock()
	switch strings.ToLower(r.URL.Path) {
	case "/security/startauthentication":
		t.startAuthLocked(w)
	case "/security/advanceauthentication":
		t.advanceLocked(w, str("SessionId"), str("MechanismId"), str("Action"), str("Answer"))
	case "/security/oobauthstatus":
		s := t.sessions[str("SessionId")]
		if s == nil || s.stage != "idp" {
			writeJSON(w, http.StatusOK, map[string]any{"Success": true, "Result": map[string]any{"State": "NotFound"}})
			return
		}
		s.polls++
		if s.polls <= t.Identity.IdPPolls {
			writeJSON(w, http.StatusOK, map[string]any{"Success": true, "Result": map[string]any{"State": "Pending"}})
			return
		}
		tok, refresh, life := t.issueLocked()
		delete(t.sessions, str("SessionId"))
		writeJSON(w, http.StatusOK, map[string]any{"Success": true, "Result": map[string]any{
			"State": "Success", "Token": tok, "RefreshToken": refresh, "TokenLifetime": life}})
	case "/oauth2/refreshplatformtoken":
		c, err := r.Cookie("refreshToken-" + t.TenantID)
		if err != nil || c.Value != t.refreshToken || t.Identity.RefuseRefresh {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "invalid_grant"})
			return
		}
		tok, refresh, _ := t.issueLocked()
		t.refreshes++
		http.SetCookie(w, &http.Cookie{Name: "idToken-" + t.TenantID, Value: tok, Path: "/", Secure: true, HttpOnly: true})
		http.SetCookie(w, &http.Cookie{Name: "refreshToken-" + t.TenantID, Value: refresh, Path: "/", Secure: true, HttpOnly: true})
		writeJSON(w, http.StatusOK, map[string]any{"success": true})
	default:
		writeJSON(w, http.StatusNotFound, map[string]any{"Success": false, "Message": "unknown route"})
	}
}

func mechJSON(m Mechanism) map[string]any {
	return map[string]any{"Name": m.Name, "MechanismId": m.ID, "AnswerType": m.AnswerType, "PromptMechChosen": m.Prompt, "PromptSelectMech": m.Name}
}

func (t *Tenant) newSessionLocked(stage string) string {
	t.nextSession++
	id := sprintf("%s-s%d", t.Subdomain, t.nextSession)
	t.sessions[id] = &authSession{stage: stage}
	return id
}

func (t *Tenant) startAuthLocked(w http.ResponseWriter) {
	id := t.Identity
	if id.IdP {
		sid := t.newSessionLocked("idp")
		writeJSON(w, http.StatusOK, map[string]any{"Success": true, "Result": map[string]any{
			"IdpRedirectUrl":        "https://idp." + t.p.Domain + "/login?s=" + sid,
			"IdpRedirectShortUrl":   "https://idp." + t.p.Domain + "/s/" + sid,
			"IdpLoginSessionId":     sid,
			"IdpOobAuthPinRequired": id.IdPPin != "",
		}})
		return
	}
	sid := t.newSessionLocked("password")
	challenges := []any{map[string]any{"Mechanisms": []any{mechJSON(Mechanism{Name: "UP", ID: "m-up", AnswerType: "Text", Prompt: "Password"})}}}
	if len(id.MFA) > 0 {
		var mechs []any
		for _, m := range id.MFA {
			mechs = append(mechs, mechJSON(m))
		}
		challenges = append(challenges, map[string]any{"Mechanisms": mechs})
	}
	writeJSON(w, http.StatusOK, map[string]any{"Success": true, "Result": map[string]any{"SessionId": sid, "Challenges": challenges}})
}

func (t *Tenant) loginSuccessLocked(w http.ResponseWriter, sid string) {
	tok, refresh, life := t.issueLocked()
	delete(t.sessions, sid)
	writeJSON(w, http.StatusOK, map[string]any{"Success": true, "Result": map[string]any{
		"Summary": "LoginSuccess", "Token": tok, "RefreshToken": refresh, "TokenLifetime": life}})
}

func deny(w http.ResponseWriter, msg string) {
	writeJSON(w, http.StatusOK, map[string]any{"Success": false, "Message": msg})
}

func (t *Tenant) advanceLocked(w http.ResponseWriter, sid, mech, action, answer string) {
	s := t.sessions[sid]
	if s == nil {
		deny(w, "Session expired")
		return
	}
	id := &t.Identity
	switch {
	case s.stage == "idp":
		if mech == "OOBAUTHPIN" && id.IdPPin != "" && answer == id.IdPPin {
			t.loginSuccessLocked(w, sid)
			return
		}
		deny(w, "Invalid PIN")
	case mech == "m-up":
		if answer != id.Password {
			deny(w, "Authentication (login or password) failed.")
			return
		}
		if id.ExpiredPassword {
			s.stage = "reset"
			writeJSON(w, http.StatusOK, map[string]any{"Success": true, "Result": map[string]any{"Summary": "NewPackage", "Challenges": []any{
				map[string]any{"Mechanisms": []any{map[string]any{"Name": "RESET", "MechanismId": "m-reset", "AnswerType": "Text",
					"PromptMechChosen": "New password", "PasswordComplexityHint": id.PasswordHint}}},
			}}})
			return
		}
		if len(id.MFA) > 0 {
			s.stage = "mfa"
			writeJSON(w, http.StatusOK, map[string]any{"Success": true, "Result": map[string]any{"Summary": "StartNextChallenge"}})
			return
		}
		t.loginSuccessLocked(w, sid)
	case mech == "m-reset" && s.stage == "reset":
		if answer == id.Password {
			deny(w, "The new password must differ from the current one.")
			return
		}
		t.newPasswords = append(t.newPasswords, answer)
		id.Password = answer
		s.resets++
		if !id.ExpiredTwice || len(t.newPasswords) >= 2 {
			id.ExpiredPassword = false
		}
		// As the real service: confirmed without signing in.
		delete(t.sessions, sid)
		writeJSON(w, http.StatusOK, map[string]any{"Success": true, "Result": map[string]any{"Summary": "NoncommitalSuccess"}})
	case s.stage == "mfa":
		var m *Mechanism
		for i := range id.MFA {
			if id.MFA[i].ID == mech {
				m = &id.MFA[i]
			}
		}
		if m == nil {
			deny(w, "Unknown mechanism")
			return
		}
		switch action {
		case "StartOOB":
			writeJSON(w, http.StatusOK, map[string]any{"Success": true, "Result": map[string]any{"Summary": "OobPending", "GeneratedAuthValue": "42"}})
		case "Poll":
			s.polls++
			if s.polls <= id.PushPolls {
				writeJSON(w, http.StatusOK, map[string]any{"Success": true, "Result": map[string]any{"Summary": "OobPending"}})
				return
			}
			t.loginSuccessLocked(w, sid)
		case "Answer":
			if answer != id.Code {
				deny(w, "Invalid code")
				return
			}
			t.loginSuccessLocked(w, sid)
		default:
			deny(w, "Unknown action")
		}
	default:
		deny(w, "Unexpected request")
	}
}
