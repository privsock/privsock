package app

// shell is the desktop side of the application: events to the interface,
// native dialogs, browser, clipboard, windows and the system tray. desktop.go
// implements it with Wails; it is nil in the tests (the App then works
// without a user interface).
type shell interface {
	// Emit sends an event to the interface, its arguments as one array
	// (spread again by api.on in the frontend).
	Emit(name string, args []any)
	OpenFile(title string) (string, error)
	OpenDirectory(title string) (string, error)
	// SaveFile asks where to save a file ("" when canceled).
	SaveFile(opts saveOptions) (string, error)
	OpenURL(url string)
	ClipboardText() (string, error)
	SetClipboardText(text string) error
	// OpenViewer shows a session (embedded RDP, terminal, database tab) in
	// a window of its own; onClosed is called when that window closes.
	OpenViewer(info ViewerInfo, onClosed func()) error
	// FocusViewer brings the detached window of a session forward.
	FocusViewer(sessionID string)
	CloseViewer(sessionID string)
	// SetTray updates the system tray menu (sessions, favorites).
	SetTray(state TrayState)
}

type saveOptions struct {
	Title, Directory, Filename string
	FilterName, FilterPattern  string // optional
}

// ViewerInfo describes the session shown by a detached window.
type ViewerInfo struct {
	// Kind of session: "rdp" (/?viewer=<id>), "ssh" (terminal: SSH or a
	// database command-line client) or "db" (database tab), the last two
	// at /?detached=<kind>&session=<id>.
	Kind      string `json:"kind"`
	SessionID string `json:"sessionId"`
	URL       string `json:"url"` // RDP: the viewer stream
	// Protocol of the connection (icon colour), terminals and database tabs.
	Protocol string `json:"protocol"`
	Title    string `json:"title"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
}

// TrayItem is an entry of the system tray menu.
type TrayItem struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// TrayState is what the system tray menu shows, sent by the interface.
type TrayState struct {
	Sessions  []TrayItem `json:"sessions"`  // open tabs: activate one
	Favorites []TrayItem `json:"favorites"` // favorite connections: connect
}
