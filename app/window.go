package app

import (
	"log"
	"net/url"
	"os"
	"strings"

	"github.com/egoist/mygo"
)

// openWindow opens the app window, keeps it on its page and loads a dead page again. A close only hides the window
// while running reports true: the app stays in the tray.
func openWindow(logger *log.Logger, running func() bool) *mygo.Window {
	win := mygo.NewWindow(mygo.WindowOptions{Title: "stillboard", URL: "/", Width: 1440, Height: 900,
		Hidden:          mygo.App.WasOpenedAtLogin(),
		BackgroundColor: "light-dark(#ebe9e4, #181b1e)"}) // the page ground: no white flash on a dark desktop
	origin := appOrigin(mygo.IsDev(), os.Getenv("MYGO_DEV_URL"))
	win.Page().OnWillNavigate(func(e *mygo.NavigateEvent) { // a link to elsewhere must not get the bindings
		if !sameOrigin(e.URL, origin) {
			e.PreventDefault()
		}
	})
	win.Page().OnRenderProcessGone(func(reason string) { // else the window stays empty until a restart
		logger.Printf("the window page ended (%s): loading it again", reason)
		win.Page().Reload()
	})
	win.Page().SetWindowOpenHandler(func(mygo.WindowOpenRequest) *mygo.WindowOptions { return nil })
	win.OnClose(func(e *mygo.CloseEvent) {
		if running() {
			e.PreventDefault()
			win.Hide()
		}
	})
	return win
}

// addTray adds the tray icon and its menu, and gives its state, or nil when there is no tray. show shows the window;
// the other items call s.
func addTray(s *Service, show func(), logger *log.Logger) *trayState {
	const first = "done"
	icon, _ := trayIcons.ReadFile("tray/" + first + ".png")
	name := &mygo.MenuItem{Label: trayTips[first], Disabled: true} // GNOME shows no tooltip: the menu has its text
	tray, err := mygo.NewTray(mygo.TrayOptions{Icon: icon, IconIsTemplate: true, ToolTip: trayTips[first],
		Menu: mygo.NewMenu([]*mygo.MenuItem{
			name,
			mygo.Separator(),
			{Label: "Show window", Click: func(*mygo.MenuItem, *mygo.Window) { show() }},
			{Label: "Send now", Click: func(*mygo.MenuItem, *mygo.Window) { _ = s.SendNow() }},
			{Label: "Previous view", Click: func(*mygo.MenuItem, *mygo.Window) { _ = s.PrevView() }},
			{Label: "Next view", Click: func(*mygo.MenuItem, *mygo.Window) { _ = s.NextView() }},
			mygo.Separator(),
			{Label: "Quit", Click: func(*mygo.MenuItem, *mygo.Window) { mygo.App.Quit() }},
		})})
	if err != nil {
		logger.Printf("tray: %v", err)
		return nil
	}
	return &trayState{shown: first, set: func(state string) { // each call waits for the main thread by itself
		icon, _ := trayIcons.ReadFile("tray/" + state + ".png")
		if err := tray.SetIcon(icon, true); err != nil {
			logger.Printf("tray: %v", err)
		}
		tray.SetToolTip(trayTips[state])
		name.SetLabel(trayTips[state])
	}}
}

// appOrigin is the origin the window loads "/" from: MyGo's dev server in `mygo dev`, else its frontend scheme.
// WebView2 serves mygo://localhost as http://mygo.localhost, but MyGo gives handlers the mygo:// URL on every OS.
func appOrigin(dev bool, devURL string) string {
	if dev && devURL != "" {
		if u, err := url.Parse(devURL); err == nil && u.Host != "" {
			return strings.ToLower(u.Scheme + "://" + u.Host)
		}
	}
	return "mygo://localhost"
}

// sameOrigin reports whether raw is a URL at origin ("scheme://host[:port]"), with any path, query or hash.
func sameOrigin(raw, origin string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Opaque != "" || u.User != nil || u.Host == "" {
		return false
	}
	return strings.ToLower(u.Scheme+"://"+u.Host) == origin
}
