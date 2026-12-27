package main

import "github.com/egoist/mygo/ui"

// Conversion progress must remain visible until the job finishes. An
// ordinary nonfatal player error can be dismissed without leaving playback.
func (s screen) drawPlayerNotice() {
	a, c := s.app, s.c
	msg := a.playerNotice()
	if msg == "" {
		return
	}
	preparing := a.trackJobCurrent(a.trackJob)
	width := max(float32(100), s.w-48)
	textWidth := width - 28
	if !preparing {
		textWidth -= 32
	}
	ui.Row(c).Absolute().Top(90).Left(24).MaxWidth(width).Background(ui.RGBA(0, 0, 0, .8)).Radius(8).Padding(8, 14).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, msg).Font("Onest").FontSize(14).TextColor(ui.Hex("#ffffff")).MaxWidth(textWidth).MaxLines(2)
		if !preparing {
			ui.Row(c.Key("dismiss player notice")).Size(24, 24).Center().Label("Dismiss notice").Tooltip("Dismiss notice").Focusable().Cursor(ui.CursorPointer).OnClick(func() {
				if a.notice == msg {
					a.notice = ""
				}
			}).Children(func() { ui.Icon(c, icons["Close"]).Size(14, 14).TextColor(ui.Hex("#ffffff")) })
		}
	})
}
