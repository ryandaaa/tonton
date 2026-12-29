package app

// A native popup is anchored in content-space DIPs, the same coordinate
// system as Context.Size, Element.Bounds and PointerPosition. Only the
// available viewport limits its position; never reserve an invisible
// maximum-height box above the pointer.
type popupPlacement struct {
	left, width, height, inset float32
	above                      bool
}

func anchoredPopup(w, h, x, y, desiredW, desiredH float32) popupPlacement {
	// Keep the popup clear of the viewport edges (and the exact click).
	mx, my := min(float32(8), w/3), min(float32(8), h/3)
	gap := min(float32(4), h/12)
	width := max(1, min(desiredW, w-2*mx))
	// Prefer the pointer as the left edge, or the right edge when
	// opening to the right would run off the viewport. A corner click
	// therefore opens up-and-left at the cursor, not at a fixed screen edge.
	left := x
	if x+width > w-mx && x-width >= mx {
		left = x - width
	}
	left = max(mx, min(w-width-mx, left))
	y = max(my, min(h-my, y))
	top := min(h-my, y+gap)
	bottom := max(my, y-gap)
	belowRoom := max(0, h-my-top)
	aboveRoom := max(0, bottom-my)
	if belowRoom < desiredH && aboveRoom > belowRoom {
		return popupPlacement{left: left, width: width, height: max(1, min(desiredH, aboveRoom)), inset: h - bottom, above: true}
	}
	return popupPlacement{left: left, width: width, height: max(1, min(desiredH, belowRoom)), inset: top}
}
