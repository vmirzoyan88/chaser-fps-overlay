package main

import (
	"fmt"
	"math"
)

type chart struct {
	title, value, value2 string
	unit                 string
	a, b                 []float64 // b is an optional second line
	max                  float64   // top of the scale; 0 = fit to the data
	hitches              bool      // colour unusually high points
	spread               bool      // a histogram running from lo to hi
	lo, hi, mid          float64
}

func makeChart(id string, d snapshot, lk look) chart {
	h := func(i int) []float64 {
		n := lk.span + 1
		out := make([]float64, n)
		s := d.Hist[i]
		for j := range out {
			out[j] = math.NaN()
			if q := len(s) - n + j; q >= 0 && s[q] >= 0 {
				out[j] = s[q]
			}
		}
		return out
	}
	switch id {
	case "fps":
		return chart{title: "FPS", value: num(d.Avg, "average %.0f"), a: d.FPSGraph, unit: "fps"}
	case "spread":
		return chart{title: "Frame time spread", value: num(d.Median, "usually %.1f ms"), a: d.Spread, spread: true,
			lo: d.SpreadA, hi: d.SpreadB, mid: d.Median}
	case "load":
		return chart{title: "Load", value: "GPU " + num(d.GPU, "%.0f%%"), value2: "CPU " + num(d.PC, "%.0f%%"),
			a: h(hGPU), b: h(hPC), unit: "%", max: 100}
	case "temp":
		return chart{title: "GPU temperature", value: num(d.Temp, "%.0f°C"), a: h(hTemp), unit: "°C", max: 100}
	case "power":
		return chart{title: "GPU power", value: num(d.Watts, "%.0f W"), a: h(hWatts), unit: "W"}
	case "vram":
		return chart{title: "VRAM", value: vramText(d.VRAM, d.VRAMTot), a: h(hVRAM), unit: "GB", max: d.VRAMTot}
	case "ram":
		return chart{title: "RAM", value: vramText(d.RAM, d.RAMTot), a: h(hRAM), unit: "GB", max: d.RAMTot}
	case "network":
		return chart{title: "Download", value: num(d.Down, "%.1f Mbps"), a: h(hNet), unit: "Mb"}
	}
	t := "Frame time"
	if d.Real > 0 {
		t = "Real frame time"
	}
	return chart{title: t, value: num(d.FrameMs, "%.1f ms"), a: d.Graph, unit: "ms", hitches: true}
}

// drawChart draws into the box x0,top,x1,bot. With axis, the scale label sits
// just left of x0.
func drawChart(p *painter, ch chart, x0, top, x1, bot float64, style int, axis bool) {
	th, c, k, g := p.th, p.c, p.k, ch.a
	lab := p.st("bold", 19, th.text)
	var ok []float64
	peak := 0.0
	for _, v := range g {
		if !math.IsNaN(v) {
			ok = append(ok, v)
			peak = math.Max(peak, v)
		}
	}
	if len(ok) < 2 || len(g) < 2 {
		return
	}
	if ch.spread {
		drawSpread(p, ch, peak, x0, top, x1, bot, axis)
		return
	}
	ref := percentile(ok, .5)
	hi := ch.max
	hot := math.Inf(1)
	switch {
	case ch.hitches:
		hi = math.Min(math.Max(peak*1.12, ref*2), ref*5)
		hot = ref * 1.5
	case hi <= 0:
		hi = peak * 1.25
	}
	if hi <= 0 {
		hi = 1
	}
	Y := func(v float64) float64 { return bot - math.Max(0, math.Min(1, v/hi))*(bot-top) }
	x0, x1 = x0+p.ox, x1+p.ox
	step := (x1 - x0) / float64(len(g)-1)
	if axis {
		c.rect(x0*k, Y(ref)*k, (x1-x0)*k, 1.5*k, th.track)
		at := math.Max(top+12, math.Min(Y(ref)+6, bot-26))
		f := "%.0f"
		if ref < 9.95 {
			f = "%.1f"
		}
		p.T(x0-p.ox-11, at, fmt.Sprintf(f, ref), lab, 1)
		p.T(x0-p.ox-11, at+22, ch.unit, lab, 1)
	}
	if style == styleBars {
		w := (x1 - x0) / float64(len(g))
		for i, v := range g {
			if math.IsNaN(v) {
				continue
			}
			col := th.accent
			if v > hot {
				col = th.hotLine
			}
			h := math.Max(1.5, bot-Y(v))
			c.rect((x0+w*float64(i))*k, (bot-h)*k, w*.72*k, h*k, col)
		}
		lineOnly(p, ch.b, x0, step, Y)
		return
	}
	// Split each run of valid points at the hitch threshold, so spikes turn pink.
	type seg struct {
		p   []pt
		hot bool
	}
	var segs []seg
	for i := 0; i+1 < len(g); i++ {
		a, b := g[i], g[i+1]
		if math.IsNaN(a) || math.IsNaN(b) {
			continue
		}
		pa, pb := pt{x0 + step*float64(i), a}, pt{x0 + step*float64(i+1), b}
		add := func(p, q pt) {
			h := (p.y+q.y)/2 > hot
			if n := len(segs); n > 0 && segs[n-1].hot == h && segs[n-1].p[len(segs[n-1].p)-1] == p {
				segs[n-1].p = append(segs[n-1].p, q)
			} else {
				segs = append(segs, seg{[]pt{p, q}, h})
			}
		}
		if (a > hot) != (b > hot) && a != hot && b != hot {
			t := (hot - a) / (b - a)
			m := pt{pa.x + t*step, hot}
			add(pa, m)
			add(m, pb)
		} else {
			add(pa, pb)
		}
	}
	px := func(p pt) pt { return pt{p.x * k, Y(p.y) * k} }
	// Fill under each unbroken run in one go so no seams show, then the hitches.
	area := func(run []pt, level float64, col rgba) {
		poly := make([]pt, 0, len(run)+2)
		for _, q := range run {
			if level == bot {
				q.y = math.Min(q.y, hot)
			}
			poly = append(poly, px(q))
		}
		poly = append(poly, pt{run[len(run)-1].x * k, level * k}, pt{run[0].x * k, level * k})
		c.poly(poly, col)
	}
	var run []pt
	for i, s := range segs {
		run = append(run, s.p...)
		if i == len(segs)-1 || segs[i+1].p[0] != s.p[len(s.p)-1] {
			if style == styleFilled {
				area(run, bot, th.fill)
			}
			run = nil
		}
	}
	for _, s := range segs {
		if s.hot && style == styleFilled {
			area(s.p, Y(hot), th.hot)
		}
	}
	for pass := 0; pass < 2; pass++ {
		for _, s := range segs {
			if s.hot != (pass == 1) {
				continue
			}
			col := th.accent
			if s.hot {
				col = th.hotLine
			}
			var l []pt
			for _, q := range s.p {
				l = append(l, px(q))
			}
			c.line(l, 3.2*k, col)
		}
	}
	lineOnly(p, ch.b, x0, step, Y)
}

func lineOnly(p *painter, g []float64, x0, step float64, Y func(float64) float64) {
	var l []pt
	for i, v := range g {
		if math.IsNaN(v) {
			p.c.line(l, 3.2*p.k, p.th.second())
			l = nil
			continue
		}
		l = append(l, pt{(x0 + step*float64(i)) * p.k, Y(v) * p.k})
	}
	p.c.line(l, 3.2*p.k, p.th.second())
}

func drawSpread(p *painter, ch chart, peak, x0, top, x1, bot float64, axis bool) {
	if peak <= 0 || ch.hi <= ch.lo {
		return
	}
	small := p.st("bold", 19, p.th.text)
	floor := bot
	if axis {
		x0, x1 = 25, x1-25
		floor = bot - 28
		p.T(x0, bot-8, fmt.Sprintf("%.1f ms", ch.lo), small, 0)
		p.T(x1, bot-8, fmt.Sprintf("%.1f ms", ch.hi), small, 1)
	}
	w := (x1 - x0) / float64(len(ch.a))
	for i, v := range ch.a {
		if v <= 0 {
			continue
		}
		// Square root keeps the few slow frames visible beside the thousands of normal ones.
		h := math.Max(2, math.Sqrt(v/peak)*(floor-top))
		col := p.th.accent
		if ch.lo+(float64(i)+.5)/float64(len(ch.a))*(ch.hi-ch.lo) > ch.mid*1.5 {
			col = p.th.hotLine
		}
		p.R(x0+w*float64(i), floor-h, w*.8, h, col)
	}
}
