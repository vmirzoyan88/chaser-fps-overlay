package main

import (
	"fmt"
	"math"
	"strings"
)

// Metrics that keep a one-minute history for graphs.
const (
	hGPU = iota
	hPC
	hTemp
	hWatts
	hVRAM
	hRAM
	hNet
	histories
)

// snapshot is everything the panel shows. Negative means "not available".
type snapshot struct {
	App             string  // process being measured
	API             string  // DirectX, D3D9, Vulkan/GL, Desktop
	FPS, Real       float64 // Real > 0 only when frame generation is detected
	FrameMs         float64
	Low1, Low01     float64
	Longest         float64
	Avg, High, Low  float64   // FPS over the last minute
	Graph           []float64 // ms per bucket, oldest first; NaN = no data
	FPSGraph        []float64
	Spread          []float64 // how many frames fell in each frame-time bin
	SpreadA         float64   // ms at the left and right edges, and the median
	SpreadB, Median float64
	W, H            int
	GPU, CPU        float64
	PC, Thread      float64
	Cores           []float64
	RAM, RAMTot     float64 // GB
	AppRAM          float64
	Temp, Watts     float64
	GPUClk, MemClk  float64 // MHz
	Fan             float64
	Slow            string // why the GPU is holding back, if the driver says
	CPUClk          float64
	VRAM            float64
	VRAMTot         float64
	AppVRAM         float64
	PeakVRAM        float64
	Shared          float64
	SharedTot       float64
	Down, Up        float64 // Mbit/s
	Read, Write     float64 // MB/s
	Battery         float64
	Charging        bool
	Played          float64 // seconds since the program started
	Clock           string
	Refresh         float64
	Hist            [histories][]float64 // one value a second, newest last
	Rec             float64              // seconds recorded, or negative
}

func blank() snapshot {
	return snapshot{FPS: -1, Real: -1, FrameMs: -1, Low1: -1, Low01: -1, Longest: -1, Avg: -1, High: -1, Low: -1,
		GPU: -1, CPU: -1, PC: -1, Thread: -1, RAM: -1, AppRAM: -1, Temp: -1, Watts: -1, GPUClk: -1, MemClk: -1,
		Fan: -1, CPUClk: -1, VRAM: -1, AppVRAM: -1, PeakVRAM: -1, Shared: -1, Down: -1, Up: -1, Read: -1,
		Write: -1, Battery: -1, Played: -1, Rec: -1}
}

type option struct {
	ID, Name string
	std      bool // part of the standard layout
}

// What the full view can show, in the order it appears.
var infoOptions = []option{
	{"lows", "1% and 0.1% lows", true},
	{"average", "Average, highest, lowest FPS", false},
	{"limiter", "What is limiting you", true},
	{"gpu", "GPU load", true},
	{"cpu", "CPU load of this app", true},
	{"pc", "CPU load of the whole PC", true},
	{"thread", "Busiest thread", true},
	{"ram", "RAM", true},
	{"appram", "RAM used by this app", false},
	{"temp", "GPU temperature", true},
	{"power", "GPU power", true},
	{"gpuclock", "GPU clock", false},
	{"memclock", "VRAM clock", false},
	{"fan", "GPU fan", false},
	{"slow", "GPU slowdown reason", false},
	{"cpuclock", "CPU clock", false},
	{"network", "Network speed", false},
	{"disk", "Disk speed", false},
	{"battery", "Battery", false},
	{"played", "Time played", false},
	{"clock", "Clock", false},
	{"cores", "Load of every CPU core", false},
	{"vram", "VRAM", true},
	{"shared", "Shared memory", true},
}

var graphOptions = []option{
	{"frametime", "Frame time", true},
	{"fps", "FPS", false},
	{"spread", "Frame time spread", false},
	{"load", "GPU and CPU load", false},
	{"temp", "GPU temperature", false},
	{"power", "GPU power", false},
	{"vram", "VRAM", false},
	{"ram", "RAM", false},
	{"network", "Network", false},
}

const (
	styleFilled = iota
	styleLine
	styleBars
)

var graphStyles = []string{"Filled", "Line", "Bars"}

// look is how the panel is drawn, as opposed to the readings themselves.
type look struct {
	theme       theme
	opacity     float64 // 0..1, background only
	moving      bool    // waiting to be dragged
	show        map[string]bool
	graphs      map[string]bool
	simpleGraph string
	style       int
	span        int // seconds shown in graphs
}

func num(v float64, f string) string {
	if v < 0 || math.IsNaN(v) {
		return "–"
	}
	return fmt.Sprintf(f, v)
}

func pair(a, b float64, f string) string {
	if a < 0 || b < 0 {
		return "–"
	}
	return fmt.Sprintf(f, a, b)
}

func duration(s float64) string {
	if s < 0 {
		return "–"
	}
	n := int(s)
	if n >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", n/3600, n/60%60, n%60)
	}
	return fmt.Sprintf("%d:%02d", n/60, n%60)
}

func fit(s string, st style, max float64) string {
	if textWidth(s, st) <= max {
		return s
	}
	r := []rune(s)
	for len(r) > 1 && textWidth(string(r)+"…", st) > max {
		r = r[:len(r)-1]
	}
	return string(r) + "…"
}

// painter draws in design units, offset to the current column.
type painter struct {
	c  *canvas
	th theme
	k  float64
	ox float64
}

func (p *painter) st(f string, size float64, col rgba) style { return style{f, size * p.k, 1, 0, col} }
func (p *painter) body() style                               { return p.st("body", 22.5, p.th.soft) }
func (p *painter) bold() style                               { return p.st("bold", 22.5, p.th.text) }
func (p *painter) T(x, y float64, s string, st style, al int) float64 {
	return p.c.text((p.ox+x)*p.k, y*p.k, s, st, al, 1.7*p.k)/p.k - p.ox
}
func (p *painter) R(x, y, w, h float64, col rgba) {
	p.c.rect((p.ox+x)*p.k, y*p.k, w*p.k, h*p.k, col)
}
func (p *painter) RR(x, y, w, h, r float64, col rgba) {
	p.c.round((p.ox+x)*p.k, y*p.k, w*p.k, h*p.k, r*p.k, col)
}

const (
	compactW, compactH = 447.0, 286.0
	fullW              = 504.0
	headH              = 187.0
	columnMax          = 1180.0
	footer             = 22.0
)

// block is one piece of the full view.
type block struct {
	h    float64
	row  bool
	draw func(p *painter, y float64)
}

type placed struct {
	block
	col int
	y   float64
}

// flow stacks blocks under the header, using more columns when they get tall
// and the shortest height at which everything still fits.
func flow(bs []block) (out []placed, w, h float64) {
	total := headH + footer
	for _, b := range bs {
		total += b.h
	}
	cols := int(math.Ceil(total / columnMax))
	for limit := total / float64(cols); ; limit += 8 {
		if cols == 1 {
			limit = math.Inf(1)
		}
		if out, w, h = stack(bs, limit); w <= fullW*float64(cols) {
			return
		}
	}
}

func stack(bs []block, limit float64) (out []placed, w, h float64) {
	col, y, wasRow := 0, headH, false
	for _, b := range bs {
		pad := 0.0
		if b.row && !wasRow {
			pad = 14
		}
		if y > 0 && y+pad+b.h+footer > limit {
			h = math.Max(h, y+footer)
			col, y = col+1, 0
			if b.row {
				pad = 14
			}
		}
		out = append(out, placed{b, col, y + pad})
		y += pad + b.h
		wasRow = b.row
	}
	return out, fullW * float64(col+1), math.Max(h, y+footer)
}

func panelSize(full bool, lk look) (float64, float64) {
	if !full {
		return compactW, compactH
	}
	_, w, h := flow(blocks(blank(), lk))
	return w, h
}

func render(d snapshot, full bool, scale float64, lk look) *canvas {
	th := lk.theme
	// Strips and graph fade with the background, so 0% leaves only the readings.
	fade := math.Min(1, lk.opacity/.6)
	th.strong = th.band
	th.band.a *= fade
	th.strong.a *= 1.8 * fade
	th.fill.a *= .4 + .6*fade
	th.hot.a *= .4 + .6*fade
	lk.theme = th

	W, H := compactW, compactH
	var ps []placed
	if full {
		ps, W, H = flow(blocks(d, lk))
	}
	c := newCanvas(int(math.Round(W*scale)), int(math.Round(H*scale)))
	c.edge = th.edge
	k := scale
	p := &painter{c: c, th: th, k: k}
	bg := th.bg
	bg.a = lk.opacity
	if lk.moving {
		bg.a = math.Max(.5, bg.a) // needs something solid to grab
	}
	p.R(0, 0, W+1, H+1, bg)
	if full {
		header(p, d, lk, fullW)
		for _, b := range ps {
			p.ox = float64(b.col) * fullW
			b.draw(p, b.y)
		}
		p.ox = 0
		for x := fullW; x < W-1; x += fullW {
			p.R(x-.75, 0, 1.5, H, th.track)
		}
	} else {
		header(p, d, lk, W)
		p.R(0, 186, W+1, 101, th.band)
		g := makeChart(lk.simpleGraph, d, lk)
		if g.value2 != "" {
			g.value += " " + g.value2
		}
		x := p.T(25, 218, g.title+" ", p.body(), 0)
		right := W - 25
		low := num(d.Low1, "%.0f")
		lx := right - textWidth(low, p.bold())/k
		start := lx - textWidth("1% low ", p.body())/k
		p.T(x, 218, fit(g.value, p.bold(), (start-x-12)*k), p.bold(), 0)
		p.T(right, 218, low, p.bold(), 1)
		p.T(lx, 218, "1% low ", p.body(), 1)
		drawChart(p, g, 0, 232, W, H, lk.style, false)
	}
	c.clipRound(14 * k)
	if lk.moving {
		q := roundPts(2*k, 2*k, (W-4)*k, (H-4)*k, 12*k)
		c.line(append(q, q[0]), 4*k, th.accent)
	}
	return c
}

func header(p *painter, d snapshot, lk look, W float64) {
	th, k := p.th, p.k
	right := W - 25
	p.RR(25, 18, 32, 32, 7, th.accent)
	p.c.text(33.5*k, 42.5*k, "C", style{"black", 23 * k, 1, .18, th.ink}, 0, 0)
	end := p.T(68, 41, "CHASER", style{"black", 21.5 * k, 1.16, .2, th.text}, 0)
	if lk.moving {
		d.App = "Drag to move"
	} else if d.Rec >= 0 {
		s := p.bold()
		s.col = th.warn
		x := right - textWidth("REC "+duration(d.Rec), s)/k
		p.RR(x-22, 27, 13, 13, 6.5, rgba{232, 40, 48, 1})
		p.T(right, 41, "REC "+duration(d.Rec), s, 1)
		d.App = ""
	}
	p.T(right, 41, fit(d.App, p.body(), (right-end-24)*k), p.body(), 1)

	hero := style{"black", 78 * k, 1.2, .2, th.text}
	e := p.T(18, 121, num(d.FPS, "%.0f"), hero, 0)
	e = math.Max(e+20, 150)
	p.T(e, 84, "FPS", style{"black", 23 * k, 1.12, .2, th.text}, 0)
	if d.Real > 0 {
		x := p.T(e, 118, num(d.Real, "%.0f"), p.st("bold", 35, th.text), 0)
		p.T(x+8, 118, "real FPS", p.bold(), 0)
	} else {
		p.T(e, 118, d.API, p.bold(), 0)
	}
	if d.W > 0 {
		p.T(25, 163, fmt.Sprintf("%d×%d", d.W, d.H), p.bold(), 0)
	}
	tag := ""
	if d.Real > 0 {
		tag = fmt.Sprintf("Frame gen %.0fx", math.Max(2, math.Round(d.FPS/d.Real)))
	} else if d.Refresh > 0 {
		tag = fmt.Sprintf("%.0f Hz", d.Refresh)
	}
	p.T(right, 163, tag, p.bold(), 1)
}

const right = fullW - 25

func blocks(d snapshot, lk look) []block {
	var bs []block
	add := func(on bool, h float64, f func(p *painter, y float64)) {
		if on {
			bs = append(bs, block{h, false, f})
		}
	}
	on := lk.show
	first := true
	for _, o := range graphOptions {
		if !lk.graphs[o.ID] {
			continue
		}
		g, sep := makeChart(o.ID, d, lk), !first
		first = false
		add(true, 168, func(p *painter, y float64) {
			p.R(0, y, fullW+1, 168, p.th.band)
			if sep {
				p.R(0, y, fullW, 1.5, p.th.track)
			}
			p.T(25, y+31, g.title, p.body(), 0)
			if g.b != nil {
				s := p.bold()
				s.col = p.th.second()
				x := right - textWidth(g.value2, s)/p.k
				p.T(right, y+31, g.value2, s, 1)
				s.col = p.th.accent
				p.T(x-16, y+31, g.value, s, 1)
			} else {
				p.T(right, y+31, g.value, p.bold(), 1)
			}
			drawChart(p, g, 67, y+48, fullW, y+168, lk.style, true)
		})
	}
	trio := func(l [3]string, v [3]string) func(p *painter, y float64) {
		return func(p *painter, y float64) {
			for i, x := range []float64{25, 145, 272} {
				p.T(x, y+36, l[i], p.body(), 0)
				p.T(x, y+70, v[i], p.st("bold", 25, p.th.text), 0)
			}
		}
	}
	add(on["lows"], 91, trio([3]string{"1% low", "0.1% low", "Longest, last minute"},
		[3]string{num(d.Low1, "%.0f"), num(d.Low01, "%.0f"), num(d.Longest, "%.1f ms")}))
	add(on["average"], 91, trio([3]string{"Average", "Highest", "Lowest, last minute"},
		[3]string{num(d.Avg, "%.0f"), num(d.High, "%.0f"), num(d.Low, "%.0f")}))
	add(on["limiter"], 122, func(p *painter, y float64) {
		p.R(0, y, fullW+1, 122, p.th.strong)
		a, b := limiter(d)
		p.T(25, y+37, a, p.st("bold", 24, p.th.text), 0)
		for i, l := range strings.Split(b, "\n") {
			p.T(25, y+68+29*float64(i), l, p.body(), 0)
		}
	})

	row := func(id, name string, frac float64, val string, hot float64) {
		if !on[id] {
			return
		}
		bs = append(bs, block{35.2, true, func(p *painter, y float64) {
			y += 25
			p.T(25, y, name, p.body(), 0)
			if frac >= 0 {
				f := math.Min(1, frac)
				p.RR(194, y-12, 169, 9, 4.5, p.th.track)
				if f > .02 {
					p.RR(194, y-12, 169*f, 9, 4.5, p.th.bar)
				}
			}
			s := p.bold()
			if frac >= hot {
				s.col = p.th.warn
			}
			p.T(right, y, val, s, 1)
		}})
	}
	pct := func(id, n string, v, hot float64) { row(id, n, v/100, num(v, "%.0f%%"), hot) }
	plain := func(id, n, v string) { row(id, n, -1, v, 9) }
	pct("gpu", "GPU", d.GPU, .97)
	pct("cpu", "CPU", d.CPU, .9)
	pct("pc", "Whole PC", d.PC, .9)
	pct("thread", "Busiest thread", d.Thread, .9)
	row("ram", "RAM", ratio(d.RAM, d.RAMTot), num(d.RAM, "%.1f GB"), .9)
	plain("appram", "RAM, this app", num(d.AppRAM, "%.1f GB"))
	plain("temp", "GPU temperature", num(d.Temp, "%.0f°C"))
	plain("power", "GPU power", num(d.Watts, "%.0f W"))
	plain("gpuclock", "GPU clock", num(d.GPUClk, "%.0f MHz"))
	plain("memclock", "VRAM clock", num(d.MemClk, "%.0f MHz"))
	pct("fan", "GPU fan", d.Fan, 9)
	slow := d.Slow
	if slow == "" {
		slow = "–"
	}
	plain("slow", "GPU slowdown", slow)
	plain("cpuclock", "CPU clock", num(d.CPUClk/1000, "%.2f GHz"))
	plain("network", "Network, Mbps", pair(d.Down, d.Up, "%.1f down, %.1f up"))
	plain("disk", "Disk, MB/s", pair(d.Read, d.Write, "%.1f read, %.1f write"))
	bat := num(d.Battery, "%.0f%%")
	if d.Charging && d.Battery >= 0 {
		bat += ", plugged in"
	}
	plain("battery", "Battery", bat)
	plain("played", "Time played", duration(d.Played))
	clock := d.Clock
	if clock == "" {
		clock = "–"
	}
	plain("clock", "Clock", clock)

	add(on["cores"], 112, func(p *painter, y float64) {
		p.T(25, y+36, "CPU cores", p.body(), 0)
		n := len(d.Cores)
		if n == 0 {
			p.T(right, y+36, "–", p.bold(), 1)
			return
		}
		top := 0.0
		w := (right - 25) / float64(n)
		gap := math.Min(4, w*.25)
		for i, v := range d.Cores {
			top = math.Max(top, v)
			x, h := 25+w*float64(i), 48*math.Min(1, v/100)
			p.R(x, y+52, w-gap, 48, p.th.track)
			col := p.th.bar
			if v >= 90 {
				col = p.th.warn
			}
			p.R(x, y+100-h, w-gap, h, col)
		}
		p.T(right, y+36, fmt.Sprintf("%d, busiest %.0f%%", n, top), p.bold(), 1)
	})
	add(on["vram"], 146, func(p *painter, y float64) { vramBlock(p, d, y+40) })
	add(on["shared"], 49, func(p *painter, y float64) {
		p.R(25, y+7, right-25, 1.5, p.th.track)
		p.T(25, y+41, "Shared memory", p.body(), 0)
		p.T(right, y+41, vramText(d.Shared, d.SharedTot), p.bold(), 1)
	})
	return bs
}

func vramBlock(p *painter, d snapshot, y float64) {
	th := p.th
	p.T(25, y, "VRAM", p.body(), 0)
	p.T(right, y, vramText(d.VRAM, d.VRAMTot), p.bold(), 1)
	bx, bw := 25.0, right-25.0
	p.RR(bx, y+16, bw, 14, 3, th.track)
	app := math.Max(0, math.Min(d.AppVRAM, d.VRAM))
	if d.VRAMTot > 0 && d.VRAM > 0 {
		wa := bw * math.Min(1, app/d.VRAMTot)
		wt := bw * math.Min(1, d.VRAM/d.VRAMTot)
		p.RR(bx, y+16, wt, 14, 3, th.other)
		p.RR(bx, y+16, wa, 14, 3, th.bar)
		p.R(bx+wa-1, y+16, 2, 14, th.bg)
		if d.PeakVRAM > 0 {
			p.RR(bx+bw*math.Min(1, d.PeakVRAM/d.VRAMTot)-3, y+11, 6, 24, 2, th.accent)
		}
	}
	leg := func(x, y float64, col rgba, n string, v, r float64) {
		p.RR(x, y-13, 14, 14, 3, col)
		p.T(x+24, y, n, p.body(), 0)
		p.T(r, y, num(v, "%.1f"), p.bold(), 1)
	}
	other, free := -1.0, -1.0
	if d.VRAM >= 0 {
		other = d.VRAM - app
		free = math.Max(0, d.VRAMTot-d.VRAM)
	}
	leg(25, y+65, th.bar, "This app", d.AppVRAM, 238)
	leg(267, y+65, th.other, "Other apps", other, right)
	leg(25, y+97, th.track, "Free", free, 238)
	leg(267, y+97, th.accent, "App peak", d.PeakVRAM, right)
}

func ratio(a, b float64) float64 {
	if a < 0 || b <= 0 {
		return -1
	}
	return a / b
}

func vramText(a, b float64) string {
	if a < 0 || b <= 0 {
		return "–"
	}
	return fmt.Sprintf("%.1f of %.1f GB", a, b)
}

func limiter(d snapshot) (string, string) {
	switch {
	case d.FPS < 0:
		return "Waiting for frames", "Click into a game or app\nthat is drawing something"
	case d.API == "Desktop":
		return "Showing the desktop", "Windows only draws when something\nchanges, so low numbers are normal"
	case d.VRAMTot > 0 && d.VRAM/d.VRAMTot > .96:
		return "VRAM is nearly full", "Lower texture quality\nor close other apps"
	case d.RAMTot > 0 && d.RAM/d.RAMTot > .94:
		return "RAM is nearly full", "Close background apps"
	case d.Refresh > 0 && d.GPU < 92 && math.Abs(d.FPS-d.Refresh) < d.Refresh*.02:
		return "Capped at your refresh rate", "VSync or a frame cap is holding it\nat " + fmt.Sprintf("%.0f Hz", d.Refresh)
	case d.Slow == "Heat" && d.GPU > 70:
		return "GPU is slowing down from heat", "Improve the cooling\nor cap the frame rate"
	case d.GPU >= 92:
		if d.Real > 0 {
			return "GPU is the limit", "Lower the graphics settings\nor the upscaling mode"
		}
		return "GPU is the limit", "Lower the resolution or\ngraphics settings"
	case d.Thread >= 85:
		return "CPU is the limit", "One thread is maxed out. Lower crowd,\ndraw distance or physics settings"
	case d.PC >= 92:
		return "CPU is the limit", "Close background apps"
	case d.GPU < 0:
		return "Limit unknown", "GPU load is not available"
	}
	return "Nothing is maxed out", "Probably a frame cap, or the game\nis waiting on loading"
}
