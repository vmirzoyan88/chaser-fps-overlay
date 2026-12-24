package main

// A small software renderer, so the panel looks identical on every machine.

import (
	"embed"
	"encoding/json"
	"math"
)

//go:embed assets/*.json
var fontFiles embed.FS

type glyph struct {
	A float64   `json:"a"`
	P []float64 `json:"p"`
}
type font struct {
	Upm float64          `json:"upm"`
	G   map[string]glyph `json:"g"`
}

var fonts = map[string]*font{}

func init() {
	for _, n := range []string{"body", "bold", "black"} {
		b, err := fontFiles.ReadFile("assets/" + n + ".json")
		if err != nil {
			panic(err)
		}
		f := new(font)
		if err := json.Unmarshal(b, f); err != nil {
			panic(err)
		}
		fonts[n] = f
	}
}

type rgba struct{ r, g, b, a float64 } // 0..255 colour, 0..1 alpha

// canvas is premultiplied BGRA, the format layered windows want.
type canvas struct {
	w, h int
	pix  []byte
	edge rgba // text outline
}

func newCanvas(w, h int) *canvas { return &canvas{w: w, h: h, pix: make([]byte, w*h*4)} }

// mask is an anti-aliased coverage bitmap.
type mask struct {
	x, y, w, h int
	a          []float32
}

type pt struct{ x, y float64 }

// fillMask rasterises closed polygons using signed-area accumulation.
func fillMask(polys [][]pt) mask {
	x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, p := range polys {
		for _, q := range p {
			x0, y0 = math.Min(x0, q.x), math.Min(y0, q.y)
			x1, y1 = math.Max(x1, q.x), math.Max(y1, q.y)
		}
	}
	if x1 < x0 {
		return mask{}
	}
	m := mask{x: int(math.Floor(x0)), y: int(math.Floor(y0))}
	m.w = int(math.Ceil(x1)) - m.x + 1
	m.h = int(math.Ceil(y1)) - m.y + 1
	stride := m.w + 3
	acc := make([]float64, stride*m.h)
	ox, oy := float64(m.x), float64(m.y)
	for _, p := range polys {
		for i := range p {
			a, b := p[i], p[(i+1)%len(p)]
			edge(acc, stride, m.h, a.x-ox, a.y-oy, b.x-ox, b.y-oy)
		}
	}
	m.a = make([]float32, m.w*m.h)
	for y := 0; y < m.h; y++ {
		s := 0.0
		for x := 0; x < m.w; x++ {
			s += acc[y*stride+x]
			m.a[y*m.w+x] = float32(math.Min(1, math.Abs(s)))
		}
	}
	return m
}

func edge(acc []float64, stride, h int, ax, ay, bx, by float64) {
	if ay == by {
		return
	}
	dir := 1.0
	if ay > by {
		ax, ay, bx, by, dir = bx, by, ax, ay, -1
	}
	dxdy := (bx - ax) / (by - ay)
	x := ax
	for y := int(ay); y < h && float64(y) < by; y++ {
		top := math.Max(float64(y), ay)
		dy := math.Min(float64(y+1), by) - top
		xn := x + dxdy*dy
		d := dy * dir
		l, r := x, xn
		if l > r {
			l, r = r, l
		}
		// Rounding can push a coordinate a hair outside the bitmap.
		l = math.Max(0, math.Min(l, float64(stride-2)))
		r = math.Max(l, math.Min(r, float64(stride-2)))
		li := int(math.Floor(l))
		ri := int(math.Ceil(r))
		row := acc[y*stride:]
		if ri <= li+1 {
			mid := .5*(l+r) - float64(li)
			row[li] += d * (1 - mid)
			row[li+1] += d * mid
		} else {
			s := 1 / (r - l)
			prev := 0.0 // covered area up to and including the previous pixel
			for i := li; i <= ri; i++ {
				// area to the right of the edge within pixel i
				cl, cr := math.Max(l, float64(i)), math.Min(r, float64(i+1))
				v := 1.0
				if i < ri {
					v = 0
					if cr > cl {
						v = (cr - cl) * s * (float64(i+1) - .5*(cl+cr))
					}
					v += math.Max(0, float64(i)-l) * s
				}
				row[i] += d * (v - prev)
				prev = v
			}
		}
		x = xn
	}
}

func (c *canvas) drawMask(m mask, dx, dy int, col rgba) {
	x0, x1 := max(0, -(m.x+dx)), min(m.w, c.w-(m.x+dx))
	A := col.a * 256
	r, g, b := uint32(col.r), uint32(col.g), uint32(col.b)
	for y := 0; y < m.h; y++ {
		Y := m.y + y + dy
		if Y < 0 || Y >= c.h || x1 <= x0 {
			continue
		}
		row := m.a[y*m.w+x0 : y*m.w+x1]
		p := c.pix[(Y*c.w+m.x+x0+dx)*4:]
		for i, v := range row {
			if v <= 0 {
				continue
			}
			a := uint32(float64(v)*A + .5)
			if a > 256 {
				a = 256
			}
			q := p[i*4 : i*4+4 : i*4+4]
			n := 256 - a
			q[0] = byte((b*a + uint32(q[0])*n + 128) >> 8)
			q[1] = byte((g*a + uint32(q[1])*n + 128) >> 8)
			q[2] = byte((r*a + uint32(q[2])*n + 128) >> 8)
			q[3] = byte((255*a + uint32(q[3])*n + 128) >> 8)
		}
	}
}

func (c *canvas) poly(p []pt, col rgba) { c.drawMask(fillMask([][]pt{p}), 0, 0, col) }

func (c *canvas) rect(x, y, w, h float64, col rgba) {
	if w > 0 && h > 0 {
		c.poly([]pt{{x, y}, {x + w, y}, {x + w, y + h}, {x, y + h}}, col)
	}
}

func roundPts(x, y, w, h, r float64) []pt {
	r = math.Min(r, math.Min(w, h)/2)
	var p []pt
	for i, q := range []pt{{x + w - r, y + r}, {x + w - r, y + h - r}, {x + r, y + h - r}, {x + r, y + r}} {
		for k := 0; k <= 10; k++ {
			t := (float64(i-1) + float64(k)/10) * math.Pi / 2
			p = append(p, pt{q.x + r*math.Cos(t), q.y + r*math.Sin(t)})
		}
	}
	return p
}

func (c *canvas) round(x, y, w, h, r float64, col rgba) {
	if w > 0 && h > 0 {
		c.poly(roundPts(x, y, w, h, r), col)
	}
}

// clipRound trims everything outside a rounded rectangle covering the canvas.
func (c *canvas) clipRound(r float64) {
	m := fillMask([][]pt{roundPts(0, 0, float64(c.w), float64(c.h), r)})
	for y := 0; y < c.h; y++ {
		for x := 0; x < c.w; x++ {
			if v := m.a[y*m.w+x]; v < .999 {
				p := c.pix[(y*c.w+x)*4:]
				for k := 0; k < 4; k++ {
					p[k] = byte(float32(p[k]) * v)
				}
			}
		}
	}
}

func (c *canvas) line(pts []pt, width float64, col rgba) {
	// Draw as one mask (max of segments) so joints do not double-blend.
	var out mask
	x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, q := range pts {
		x0, y0 = math.Min(x0, q.x), math.Min(y0, q.y)
		x1, y1 = math.Max(x1, q.x), math.Max(y1, q.y)
	}
	if len(pts) < 2 {
		return
	}
	pad := width + 2
	out.x, out.y = int(x0-pad), int(y0-pad)
	out.w, out.h = int(x1+pad)-out.x+1, int(y1+pad)-out.y+1
	out.a = make([]float32, out.w*out.h)
	hw := width / 2
	for i := 0; i+1 < len(pts); i++ {
		a, b := pts[i], pts[i+1]
		dx, dy := b.x-a.x, b.y-a.y
		l2 := dx*dx + dy*dy
		for y := int(math.Min(a.y, b.y) - pad); y <= int(math.Max(a.y, b.y)+pad); y++ {
			for x := int(math.Min(a.x, b.x) - pad); x <= int(math.Max(a.x, b.x)+pad); x++ {
				xi, yi := x-out.x, y-out.y
				if xi < 0 || yi < 0 || xi >= out.w || yi >= out.h {
					continue
				}
				px, py := float64(x)+.5-a.x, float64(y)+.5-a.y
				t := 0.0
				if l2 > 0 {
					t = math.Max(0, math.Min(1, (px*dx+py*dy)/l2))
				}
				d := hw + .5 - math.Hypot(px-t*dx, py-t*dy)
				if v := float32(math.Min(1, d)); v > out.a[yi*out.w+xi] {
					out.a[yi*out.w+xi] = v
				}
			}
		}
	}
	c.drawMask(out, 0, 0, col)
}

type style struct {
	font        string
	size        float64
	wide, slant float64
	col         rgba
}

type glyphKey struct {
	f           string
	ch          rune
	size        float64
	wide, slant float64
	sub         int
	outline     float64
}
type glyphPair struct{ fill, edge mask }

var glyphCache = map[glyphKey]glyphPair{}

func getGlyph(k glyphKey) glyphPair {
	if g, ok := glyphCache[k]; ok {
		return g
	}
	f := fonts[k.f]
	g := f.G[string(k.ch)]
	s := k.size / f.Upm
	off := float64(k.sub) / 4
	tr := func(x, y float64) pt { return pt{x*s*k.wide + y*s*k.slant + off, -y * s} }
	var polys [][]pt
	var cur []pt
	for i := 0; i < len(g.P); {
		switch g.P[i] {
		case 0:
			cur = []pt{tr(g.P[i+1], g.P[i+2])}
			i += 3
		case 1:
			cur = append(cur, tr(g.P[i+1], g.P[i+2]))
			i += 3
		case 2:
			a, q, e := cur[len(cur)-1], tr(g.P[i+1], g.P[i+2]), tr(g.P[i+3], g.P[i+4])
			for n := 1; n <= 6; n++ {
				t := float64(n) / 6
				u := 1 - t
				cur = append(cur, pt{u*u*a.x + 2*u*t*q.x + t*t*e.x, u*u*a.y + 2*u*t*q.y + t*t*e.y})
			}
			i += 5
		default:
			polys = append(polys, cur)
			i++
		}
	}
	var out glyphPair
	if len(polys) > 0 {
		out.fill = fillMask(polys)
		out.edge = dilate(out.fill, k.outline)
	}
	if len(glyphCache) > 4000 {
		glyphCache = map[glyphKey]glyphPair{}
	}
	glyphCache[k] = out
	return out
}

func dilate(m mask, r float64) mask {
	n := int(math.Ceil(r)) + 1
	o := mask{m.x - n, m.y - n, m.w + 2*n, m.h + 2*n, nil}
	o.a = make([]float32, o.w*o.h)
	for ky := -n; ky <= n; ky++ {
		for kx := -n; kx <= n; kx++ {
			w := float32(math.Min(1, r+.5-math.Hypot(float64(kx), float64(ky))))
			if w <= 0 {
				continue
			}
			for y := 0; y < m.h; y++ {
				for x := 0; x < m.w; x++ {
					v := m.a[y*m.w+x] * w
					if d := (y+n+ky)*o.w + x + n + kx; v > o.a[d] {
						o.a[d] = v
					}
				}
			}
		}
	}
	return o
}

func textWidth(s string, st style) float64 {
	f := fonts[st.font]
	w := 0.0
	for _, r := range s {
		w += f.G[string(r)].A
	}
	return w * st.size / f.Upm * st.wide
}

// text draws outlined text. align: 0 left, 1 right. Returns the end x.
func (c *canvas) text(x, y float64, s string, st style, align int, outline float64) float64 {
	if st.wide == 0 {
		st.wide = 1
	}
	if align == 1 {
		x -= textWidth(s, st)
	}
	f := fonts[st.font]
	for pass := 0; pass < 2; pass++ {
		px := x
		for _, r := range s {
			q := math.Round(px*4) / 4
			ix := math.Floor(q)
			g := getGlyph(glyphKey{st.font, r, st.size, st.wide, st.slant, int((q - ix) * 4), outline})
			if pass == 0 {
				c.drawMask(g.edge, int(ix), int(math.Round(y)), c.edge)
			} else {
				c.drawMask(g.fill, int(ix), int(math.Round(y)), st.col)
			}
			px += f.G[string(r)].A * st.size / f.Upm * st.wide
		}
	}
	return x + textWidth(s, st)
}
