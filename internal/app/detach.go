package app

import (
	"encoding/base64"

	"privsock/internal/i18n"
)

// Detached windows: a session tab shown in a window of its own, without
// reconnecting. The session keeps running in the backend; the window is
// another web view of the application on it:
//   - RDP: a second viewer of the same stream (/?viewer=<id>);
//   - terminals (SSH, database command-line clients): a terminal bound to
//     the same sshterm session, its recent output from the scrollback
//     (/?detached=ssh&session=<id>);
//   - database tabs: the tab rebuilt on the same engine tab from a snapshot
//     of its interface state (DBTabStateSet / DBTabStateGet,
//     /?detached=db&session=<id>).
//
// Closing the window, or re-attaching, shows the session in its tab again.

// Kinds of detached windows (ViewerInfo.Kind).
const (
	detachRDP = "rdp"
	detachSSH = "ssh"
	detachDB  = "db"
)

// detach opens the window of a session, or brings it forward when it is
// already open; attachedEvent is sent to the interface once it closes.
func (a *App) detach(info ViewerInfo, attachedEvent string) error {
	if a.ui == nil {
		return errNoUI
	}
	id := info.SessionID
	// Each window has its own entry: the closing of a window (reported
	// once, or late) only ever removes its own, never the one of a window
	// opened since for the same session.
	entry := &viewer{info: info}
	a.viewersMu.Lock()
	_, open := a.viewers[id]
	if !open {
		a.viewers[id] = entry
	}
	a.viewersMu.Unlock()
	if open {
		// Already detached: bring that window forward rather than open a second one.
		a.ui.FocusViewer(id)
		return nil
	}
	forget := func() bool {
		a.viewersMu.Lock()
		defer a.viewersMu.Unlock()
		if a.viewers[id] != entry {
			return false
		}
		delete(a.viewers, id)
		return true
	}
	err := a.ui.OpenViewer(info, func() {
		if forget() {
			a.emit(attachedEvent, id)
		}
	})
	if err != nil {
		forget()
		return i18n.Errorf("app.unable_to_open_detached", err)
	}
	return nil
}

// viewer is the detached window of a session (App.viewers).
type viewer struct{ info ViewerInfo }

// attach closes the detached window of a session, if any.
func (a *App) attach(id string) {
	a.viewersMu.Lock()
	_, ok := a.viewers[id]
	a.viewersMu.Unlock()
	if ok && a.ui != nil {
		a.ui.CloseViewer(id)
	}
}

// SessionDetach shows a terminal ("ssh": SSH or a database command-line
// client) or a database tab ("db") in its own window, the one already open
// if any. The session must be open; it keeps running. "session:attached"
// (ID) is sent when the window closes.
func (a *App) SessionDetach(kind, sessionID, title, protocol string, width, height int) error {
	switch kind {
	case detachSSH:
		if !a.ssh.Alive(sessionID) {
			return i18n.Error("ssh.session_closed_2")
		}
	case detachDB:
		if !a.dbOpen(sessionID) {
			return i18n.Error("db.database_connection_closed")
		}
	default:
		return i18n.Errorf("common.unsupported_protocol", kind)
	}
	return a.detach(ViewerInfo{Kind: kind, SessionID: sessionID, Title: title, Protocol: protocol, Width: width, Height: height}, "session:attached")
}

// SessionAttach closes the detached window of a session (any kind); its tab
// shows it again.
func (a *App) SessionAttach(sessionID string) { a.attach(sessionID) }

// FocusDetached brings the detached window of a session forward; false when
// the session is not detached.
func (a *App) FocusDetached(sessionID string) bool {
	a.viewersMu.Lock()
	_, ok := a.viewers[sessionID]
	a.viewersMu.Unlock()
	if ok && a.ui != nil {
		a.ui.FocusViewer(sessionID)
	}
	return ok
}

// SSHScrollback is the recent output of a terminal session (base64) and its
// offset: the "ssh:data" events carry the offset after their chunk, so that
// a window attaching to the session joins the stream without gap nor
// duplicate.
type SSHScrollback struct {
	Data string `json:"data"`
	End  int64  `json:"end"`
}

// SSHScrollback returns the recent output of a running terminal session
// (at most sshterm.ScrollbackSize bytes).
func (a *App) SSHScrollback(tabID string) (SSHScrollback, error) {
	sb, ok := a.ssh.Scrollback(tabID)
	if !ok {
		return SSHScrollback{}, i18n.Error("ssh.session_closed_2")
	}
	return SSHScrollback{Data: base64.StdEncoding.EncodeToString(sb.Data), End: sb.End}, nil
}
