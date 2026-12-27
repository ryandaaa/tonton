package app

import (
	"fmt"
	"github.com/egoist/mygo"
	"os"
)

func (a *app) theme() {
	if a.win == nil {
		return
	}
	t, b, f := mygo.ThemeDark, "#202735", "#f1f4fa"
	if a.Light {
		t, b, f = mygo.ThemeLight, "#e1eaf5", "#19202b"
	}
	if a.ThemeMode == "System" {
		t = mygo.ThemeSystem
		if mygo.Theme.Source() != t {
			mygo.Theme.SetSource(t)
		}
		a.Light = mygo.Theme.IsDark() == false
		b, f = "#202735", "#f1f4fa"
		if a.Light {
			b, f = "#e1eaf5", "#19202b"
		}
	}
	if mygo.Theme.Source() != t {
		mygo.Theme.SetSource(t)
	}
	a.win.SetWindowButtonsTheme(t)
	a.win.SetBackgroundColor(b)
	// The native GTK surface, not just the title bar, needs an opaque
	// background during partial repaint, resize and compositor damage.
	if e := mygo.Theme.SetGTKCSS(fmt.Sprintf("window.background {background-image:none;background-color:%s;} headerbar.titlebar, window > .titlebar, headerbar.titlebar:backdrop, window > .titlebar:backdrop {background-image:none;background-color:%s;color:%s;border:none;border-bottom-width:0;box-shadow:none;outline:none;} .titlebar label, .titlebar button {color:%s;text-shadow:none;}", b, b, f, f)); e != nil {
		fmt.Fprintln(os.Stderr, e)
	}
}
