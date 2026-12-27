package main

import (
	"fmt"
	"github.com/egoist/mygo/ui"
	"strings"
)

// A small set of original landscape plates, cropped like contact prints.
var plates [3]*ui.SVG

func init() {
	for i, p := range [][5]string{
		{"#dd9466", "#ffe0a7", "#ac6256", "#713f48", "#351f30"},
		{"#627b9a", "#e0f3ea", "#496581", "#294457", "#142334"},
		{"#87a9a7", "#fff4ce", "#658888", "#31555d", "#142e39"},
	} {
		var b strings.Builder
		fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 900 315"><path fill="%s" d="M0 0H900V315H0Z"/><circle cx="%d" cy="129" r="75" fill="%s"/>`, p[0], 660-i*173, p[1])
		if i == 1 {
			for x := 0; x < 65; x++ {
				fmt.Fprintf(&b, `<circle cx="%d" cy="%d" r="1" fill="%s"/>`, (x*239)%900, (x*x*29)%142, p[1])
			}
		}
		fmt.Fprintf(&b, `<path fill="%s" d="M0 122L112 90 182 130 220 118 304 168 410 123 463 153 541 140 642 191 775 131 804 144 900 76V315H0Z"/><path fill="%s" d="M0 130L153 153 260 200 360 194 521 228 650 205 674 208 789 168 900 149V315H0Z"/><path fill="%s" d="M0 196Q200 217 366 250T900 202V315H0Z"/>`, p[2], p[3], p[4])
		for x := 0; x < 90; x++ {
			h := 14 + (31*x)%39
			pos := x * 9
			if pos > 305 {
				pos += 240
			}
			y := 210 + min(pos, 900-pos)/6
			fmt.Fprintf(&b, `<path fill="%s" d="M%d %dl-10 %dh20Z"/>`, p[4], pos, y-h, h+23)
		}
		fmt.Fprintf(&b, `<path fill="%s" d="M401 315Q608 280 497 255Q678 277 524 315Z"/>`, p[2])
		b.WriteString("</svg>")
		plates[i] = ui.MustParseSVG([]byte(b.String()))
	}
}
func (s screen) scene() {
	c, w := s.c, s.w
	h := min(308, w*.34)
	if s.page == "Home" {
		h = min(416, w*.39)
	}
	mode := s.page
	if s.query != "" {
		mode = "Search"
		h = min(h, 172)
	}
	frame := func(i int, width float32) {
		ui.Image(c, plates[i]).Size(width, h).Fit(ui.Cover)
	}
	ui.Row(c).Height(h).Clip().Radius(9).Children(func() {
		switch mode {
		case "Library":
			frame(1, w*.58)
			frame(0, w*.21)
			frame(2, w*.21)
		case "Playlists":
			frame(2, w/3)
			frame(0, w/3)
			frame(1, w/3)
		case "History":
			for i := range 5 {
				ui.Column(c).Width(w / 5).Height(h).Clip().Children(func() {
					frame(i%3, w/5)
					for _, y := range []float32{0, h - 17} {
						ui.Row(c).Absolute().Left(0).Top(y).Width(w / 5).Height(17).Padding(4).Background(s.paper).Gap(9).Children(func() {
							for range int(w / 120) {
								ui.Row(c).Size(15, 9).Radius(2).Background(s.soft)
							}
						})
					}
				})
			}
		case "My List":
			frame(1, w)
			ui.Icon(c, icons["My List"]).Absolute().Top(10).Right(28).Size(54, 54).TextColor(ui.Hex("#ffffff"))
		case "Folders":
			frame(2, w)
			ui.Row(c).Absolute().Left(w*.31).Right(0).Top(0).Height(21).Radius(0, 0, 0, 16).Background(s.paper)
		case "Search":
			frame(1, w)
		default:
			frame(0, w)
		}
	})
}
