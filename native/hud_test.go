package main

import (
	"testing"
	"time"
)

func TestPlayerHUD(t *testing.T) {
	now := time.Now()
	a := newApp("")
	a.Volume = .95
	a.volumeHUD(now)
	if a.hud.text != "Volume: 95%" {
		t.Fatal(a.hud.text)
	}
	if a.hud.opacity(now.Add(time.Second), false) != 1 || a.hud.opacity(now.Add(hudDuration), false) != 0 {
		t.Fatal("HUD lifetime")
	}
	if a.hud.opacity(now, true) != 1 {
		t.Fatal("reduced motion")
	}
	delta := 10.0
	a.seekHUD(70, &delta, now)
	if a.hud.text != "1:10 [+10s]" {
		t.Fatal(a.hud.text)
	}
	if got := a.seekBase(61, now.Add(100*time.Millisecond)); got != 70 {
		t.Fatal("pending seek", got)
	}
	if got := a.seekBase(75, now.Add(time.Second)); got != 75 {
		t.Fatal("resolved seek", got)
	}
	delta = -10
	a.seekHUD(60, &delta, now)
	if a.hud.text != "1:00 [-10s]" {
		t.Fatal(a.hud.text)
	}
	a.seekHUD(12, nil, now)
	if a.hud.text != "0:12" {
		t.Fatal(a.hud.text)
	}
}

func TestSeekTargetUnknownDuration(t *testing.T) {
	if seekTarget(35, 0) != 35 || seekTarget(-5, 0) != 0 || seekTarget(35, 20) != 20 {
		t.Fatal("seek bounds")
	}
}
