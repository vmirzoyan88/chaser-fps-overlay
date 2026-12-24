package main

// corner bits: 1 = right edge, 2 = bottom edge. cornerFree uses a saved spot.
const cornerFree = 4

// place returns the panel's top-left for a point that pins one of its corners,
// kept fully inside the screen area l,t,r,b.
func place(x, y, corner, w, h, l, t, r, b int) (int, int) {
	if corner&1 != 0 {
		x -= w
	}
	if corner&2 != 0 {
		y -= h
	}
	return max(l, min(x, r-w)), max(t, min(y, b-h))
}

// pin records a dropped panel by the corner nearest the screen's own corner, so
// a panel left at the bottom right grows up and left when the full view opens.
func pin(x, y, w, h, l, t, r, b int) (px, py, corner int) {
	px, py = x, y
	if x+w/2 > (l+r)/2 {
		corner |= 1
		px += w
	}
	if y+h/2 > (t+b)/2 {
		corner |= 2
		py += h
	}
	return
}
