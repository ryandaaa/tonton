package app

import (
	"github.com/egoist/mygo/ui"
)

var brand = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 183 48" fill="currentColor">` +
	`<g transform="translate(7 0) skewX(-12)"><path d="M5 7L16 4V15H24V23H16V33Q16 38 23 35V43Q5 48 5 34V23H1V15H5Z"/><path fill-rule="evenodd" d="M40 14A16 15.5 0 1 1 39.99 14M40 23A5.5 6.5 0 1 0 40.01 23"/><path d="M58 15H69V19C76 10 88 13 88 25V44H77V28C77 21 69 22 69 29V44H58Z"/></g><g transform="translate(96 0) skewX(-12)"><path d="M5 7L16 4V15H24V23H16V33Q16 38 23 35V43Q5 48 5 34V23H1V15H5Z"/><path fill-rule="evenodd" d="M40 14A16 15.5 0 1 1 39.99 14M40 23A5.5 6.5 0 1 0 40.01 23"/><path d="M58 15H69V19C76 10 88 13 88 25V44H77V28C77 21 69 22 69 29V44H58Z"/></g></svg>`))

func (s screen) drop(label, name string) {
	b := ui.Row(s.c.Key(name)).Height(40).AlignItems(ui.Center).Padding(0, 16).Radius(16).Background(s.soft).Gap(12).Cursor(ui.CursorPointer).Label(name).Focusable()
	r := b.Bounds()
	b.OnClick(func() { s.popup(name, "", r.X+r.W-268, r.Y+r.H+4) })
	b.Children(func() { s.txt(label, 14); ui.Icon(s.c, icons["Next"]).Size(14, 14).TextColor(s.mut).Rotate(90) })
}

// Keep the column count stable as both rails animate. Only resizing the
// actual window changes the number of tiles in a row.
func (s screen) columns() int { w, _ := s.c.Size(); return max(2, min(7, int((w-100)/254))) }
