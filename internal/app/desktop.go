package app

import (
	"io/fs"
	"net/url"
	"runtime"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"privsock/internal/i18n"
	"privsock/internal/store"
)

// Resources are the files embedded in the executable by the main package
// (go:embed cannot reach the repository root from this package).
type Resources struct {
	Frontend         fs.FS  // the built interface, frontend/dist at its root
	AppIcon          []byte // application icon (build/appicon.png)
	TrayIcon         []byte // system tray icon (build/tray.png)
	TrayTemplateIcon []byte // macOS menu bar template image (build/tray-template.png), drawn in the bar's colour
}

// resources is set by Run before the windows are created.
var resources Resources

const mainWindowName = "main"

// desktop implements shell with Wails: the main window, the detached RDP
// windows (in the same process, on the same RDP stream), dialogs and the
// system tray.
type desktop struct {
	app  *application.App
	main *application.WebviewWindow
	tray *application.SystemTray
	core *App

	mu       sync.Mutex
	viewers  map[string]*application.WebviewWindow // detached windows by session
	quitting bool
}

// runDesktop creates the windows and runs the application until it quits.
func runDesktop(core *App, about string) error {
	d := &desktop{core: core, viewers: map[string]*application.WebviewWindow{}}
	d.app = application.New(application.Options{
		Name:        "Privilege Socket",
		Description: about,
		Icon:        resources.AppIcon,
		Services:    []application.Service{application.NewService(core)},
		Assets:      application.AssetOptions{Handler: application.AssetFileServerFS(resources.Frontend)},
		Mac: application.MacOptions{
			// The application keeps running in the system tray.
			ApplicationShouldTerminateAfterLastWindowClosed: false,
		},
		// Launching the application again shows the running one.
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID:               "io.gitlab.privsock",
			OnSecondInstanceLaunch: func(application.SecondInstanceData) { d.showMain() },
		},
		ShouldQuit: func() bool {
			d.mu.Lock()
			d.quitting = true
			d.mu.Unlock()
			return true
		},
		OnShutdown: core.shutdown,
	})

	d.main = d.app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:             mainWindowName,
		Title:            "Privilege Socket",
		Width:            1360,
		Height:           840,
		MinWidth:         980,
		MinHeight:        620,
		URL:              "/",
		BackgroundColour: application.NewRGB(24, 26, 31),
		// Files dropped from the system (RDP exchange folder, SFTP upload) on
		// the elements marked data-file-drop-target; the web view keeps its
		// own drag and drop for the panes.
		EnableFileDrop: true,
		Mac: application.MacWindow{
			TitleBar:                macTitleBar,
			InvisibleTitleBarHeight: 40,
		},
	})
	d.forwardFileDrops(d.main)
	// Closing the window keeps the application in the system tray (setting).
	d.main.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		d.mu.Lock()
		quitting := d.quitting
		d.mu.Unlock()
		if s := core.store.Settings(); !quitting && s.CloseToTray {
			e.Cancel()
			d.main.Hide()
			if !s.TrayNoticeDismissed {
				d.backgroundNotice()
			}
			return
		}
		d.app.Quit()
	})
	// macOS: clicking the Dock icon shows the hidden window again.
	d.app.Event.OnApplicationEvent(events.Mac.ApplicationShouldHandleReopen, func(*application.ApplicationEvent) { d.showMain() })

	d.tray = d.app.SystemTray.New()
	if runtime.GOOS == "darwin" {
		d.tray.SetTemplateIcon(resources.TrayTemplateIcon)
	} else {
		d.tray.SetIcon(resources.TrayIcon)
	}
	d.tray.SetTooltip("Privilege Socket")
	d.SetTray(TrayState{})

	core.start(d)
	return d.app.Run()
}

// showFatalError shows an error in a native dialog when the application
// cannot start (from Finder or Explorer, a message on the standard error
// would go unseen), then returns once it is dismissed.
func showFatalError(title, message string) {
	app := application.New(application.Options{Name: "Privilege Socket", Icon: resources.AppIcon})
	app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		go func() {
			dlg := app.Dialog.Error().SetTitle(title).SetMessage(message).SetIcon(resources.AppIcon)
			dlg.AddButton(i18n.T("tray.notice_ok")).SetAsDefault().SetAsCancel().OnClick(app.Quit)
			dlg.Show()
			if runtime.GOOS == "windows" {
				app.Quit() // the dialog is modal there: dismissed once Show returns
			}
		}()
	})
	_ = app.Run()
}

// backgroundNotice tells, when the window is closed (until "Don't show
// again"), that the application keeps running, and offers to quit on close
// instead. Shown on its own, after the window is hidden: a window cannot be
// hidden while a dialog is attached to it.
func (d *desktop) backgroundNotice() {
	msg := i18n.T("tray.notice_message_tray")
	if runtime.GOOS == "darwin" {
		msg = i18n.T("tray.notice_message_mac")
	}
	update := func(fn func(*store.Settings)) {
		_ = d.core.store.UpdateSettings(fn)
		d.core.emit("settings:changed")
	}
	q := d.app.Dialog.Question().SetTitle(i18n.T("tray.notice_title")).SetMessage(msg).SetIcon(resources.AppIcon)
	q.AddButton(i18n.T("tray.notice_ok")).SetAsDefault().SetAsCancel()
	q.AddButton(i18n.T("tray.notice_dont_show")).OnClick(func() {
		update(func(s *store.Settings) { s.TrayNoticeDismissed = true })
	})
	q.AddButton(i18n.T("tray.notice_quit_on_close")).OnClick(func() {
		update(func(s *store.Settings) { s.CloseToTray = false })
		d.app.Quit()
	})
	q.Show()
}

func (d *desktop) showMain() {
	d.main.Show()
	d.main.UnMinimise()
	d.main.Focus()
}

// forwardFileDrops sends the files dropped on a window to its interface:
// the paths, the drop zone (its data-drop attribute) and the point of the
// drop (the element under it: an SFTP folder row).
func (d *desktop) forwardFileDrops(w *application.WebviewWindow) {
	w.OnWindowEvent(events.Common.WindowFilesDropped, func(e *application.WindowEvent) {
		ctx := e.Context()
		drop := map[string]any{"paths": ctx.DroppedFiles()}
		if t := ctx.DropTargetDetails(); t != nil {
			drop["target"], drop["x"], drop["y"] = t.Attributes["data-drop"], t.X, t.Y
		}
		w.EmitEvent("files:dropped", []any{drop})
	})
}

// ---------------------------------------------------------------- shell

func (d *desktop) Emit(name string, args []any) {
	if args == nil {
		args = []any{}
	}
	d.app.Event.Emit(name, args)
}

func (d *desktop) OpenFile(title string) (string, error) {
	return d.app.Dialog.OpenFile().SetTitle(title).AttachToWindow(d.main).PromptForSingleSelection()
}

func (d *desktop) OpenDirectory(title string) (string, error) {
	return d.app.Dialog.OpenFile().SetTitle(title).CanChooseFiles(false).CanChooseDirectories(true).
		CanCreateDirectories(true).AttachToWindow(d.main).PromptForSingleSelection()
}

func (d *desktop) SaveFile(o saveOptions) (string, error) {
	dlg := d.app.Dialog.SaveFile().SetMessage(o.Title).SetFilename(o.Filename).CanCreateDirectories(true).AttachToWindow(d.main)
	if o.Directory != "" {
		dlg.SetDirectory(o.Directory)
	}
	if o.FilterPattern != "" {
		dlg.AddFilter(o.FilterName, o.FilterPattern)
	}
	return dlg.PromptForSingleSelection()
}

func (d *desktop) OpenURL(u string) { _ = d.app.Browser.OpenURL(u) }

func (d *desktop) ClipboardText() (string, error) {
	text, _ := d.app.Clipboard.Text()
	return text, nil
}

func (d *desktop) SetClipboardText(text string) error {
	if !d.app.Clipboard.SetText(text) {
		return i18n.Error("app.clipboard_write_refused")
	}
	return nil
}

func (d *desktop) OpenViewer(info ViewerInfo, onClosed func()) error {
	w, h := info.Width, info.Height
	if w < 640 || h < 400 {
		w, h = 1280, 800
	}
	page := "/?viewer=" + url.QueryEscape(info.SessionID)
	if info.Kind != detachRDP {
		page = "/?detached=" + url.QueryEscape(info.Kind) + "&session=" + url.QueryEscape(info.SessionID)
	}
	win := d.app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:             "viewer-" + info.SessionID,
		Title:            info.Title + " — Privilege Socket",
		Width:            w,
		Height:           h + 36, // session bar
		MinWidth:         480,
		MinHeight:        320,
		URL:              page,
		BackgroundColour: application.NewRGB(20, 22, 27),
		EnableFileDrop:   true,
	})
	d.forwardFileDrops(win)
	win.OnWindowEvent(events.Common.WindowClosing, func(*application.WindowEvent) {
		d.mu.Lock()
		if d.viewers[info.SessionID] == win {
			delete(d.viewers, info.SessionID)
		}
		d.mu.Unlock()
		onClosed()
	})
	d.mu.Lock()
	d.viewers[info.SessionID] = win
	d.mu.Unlock()
	win.Show()
	return nil
}

func (d *desktop) FocusViewer(sessionID string) {
	d.mu.Lock()
	win := d.viewers[sessionID]
	d.mu.Unlock()
	if win != nil {
		win.Show()
		win.UnMinimise()
		win.Focus()
	}
}

func (d *desktop) CloseViewer(sessionID string) {
	d.mu.Lock()
	win := d.viewers[sessionID]
	d.mu.Unlock()
	if win != nil {
		win.Close()
	}
}

// SetTray rebuilds the system tray menu: show the window, the open tabs, the
// favorites, quit.
func (d *desktop) SetTray(state TrayState) {
	menu := d.app.NewMenu()
	menu.Add(i18n.T("tray.show_window")).OnClick(func(*application.Context) { d.showMain() })
	if len(state.Sessions) > 0 {
		menu.AddSeparator()
		menu.Add(i18n.T("tray.open_sessions")).SetEnabled(false)
		for _, s := range state.Sessions {
			id := s.ID
			menu.Add(s.Label).OnClick(func(*application.Context) {
				d.showMain()
				d.core.emit("tray:activate", id)
			})
		}
	}
	if len(state.Favorites) > 0 {
		menu.AddSeparator()
		favs := menu.AddSubmenu(i18n.T("tray.favourites"))
		for _, f := range state.Favorites {
			id := f.ID
			favs.Add(f.Label).OnClick(func(*application.Context) {
				d.showMain()
				d.core.emit("tray:connect", id)
			})
		}
	}
	menu.AddSeparator()
	menu.Add(i18n.T("tray.quit")).OnClick(func(*application.Context) { d.app.Quit() })
	d.tray.SetMenu(menu)
}

// macTitleBar is the title bar of the main window on macOS: hidden, the
// content under it, the window buttons inset in a compact toolbar (40 pt:
// the height of the header, .app-header in styles.css, so that the buttons
// are centred on it; the automatic toolbar style is 52 pt or more, and its
// buttons sat lower than the brand).
var macTitleBar = func() application.MacTitleBar {
	tb := application.MacTitleBarHiddenInset
	tb.ToolbarStyle = application.MacToolbarStyleUnifiedCompact
	return tb
}()
