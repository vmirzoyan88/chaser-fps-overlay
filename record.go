package main

import (
	"bufio"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	recordDelay = .7       // events can arrive this late
	recordLimit = 30 * 60. // seconds
)

type hwRow struct{ t, gpu, cpu, temp, watts, vram, ram float64 }

// recording is one benchmark run, tied to the program it started on.
type recording struct {
	pid         uint32
	app         string
	when        time.Time
	start, stop float64 // stop is 0 while running
	last        float64
	shown, real []float64
	hw          []hwRow
	w, h        int
}

// take adds what has arrived since last time and reports whether the run is over.
func (r *recording) take(f *frames, now float64) bool {
	to := now - recordDelay
	if r.stop == 0 && now-r.start >= recordLimit {
		r.stop = now
	}
	done := false
	if r.stop > 0 && to >= r.stop {
		to, done = r.stop, true
	}
	if to > r.last {
		s, m := f.between(r.pid, now, r.last, to)
		r.shown, r.real = append(r.shown, s...), append(r.real, m...)
		r.last = to
	}
	return done
}

type summary struct {
	avg, real, low1, low01, longest, median, seconds float64
	dt                                               []float64 // slowest first
	graph                                            []float64 // times behind the graph
}

func gaps(t []float64) []float64 {
	var d []float64
	for i := 1; i < len(t); i++ {
		d = append(d, (t[i]-t[i-1])*1000)
	}
	return d
}

func (r *recording) summary() (summary, bool) {
	s := summary{real: -1, median: -1}
	if len(r.shown) < 20 {
		return s, false
	}
	s.seconds = r.shown[len(r.shown)-1] - r.shown[0]
	if s.seconds <= 0 {
		return s, false
	}
	s.avg = float64(len(r.shown)-1) / s.seconds
	s.graph = r.shown
	if n := len(r.real); n > 20 {
		v := float64(n-1) / (r.real[n-1] - r.real[0])
		if s.avg/v > 1.5 {
			s.real, s.graph = v, r.real
		}
	}
	s.dt = gaps(s.graph)
	sort.Sort(sort.Reverse(sort.Float64Slice(s.dt)))
	s.low1, s.low01, s.longest, s.median = low(s.dt, .01), low(s.dt, .001), s.dt[0], s.dt[len(s.dt)/2]
	return s, true
}

func safeName(s string) string {
	s = strings.TrimSuffix(strings.TrimSuffix(s, ".exe"), ".EXE")
	s = strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '_'
		}
		return r
	}, s)
	if s == "" {
		s = "Recording"
	}
	return s
}

// save writes the raw numbers and a one-page picture, and returns the picture's path.
func (r *recording) save(dir string, th theme) (string, error) {
	s, ok := r.summary()
	if !ok {
		return "", fmt.Errorf("the app drew too few frames")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	base := filepath.Join(dir, safeName(r.app)+" "+r.when.Format("2006-01-02 15-04-05"))
	f, err := os.Create(base + ".csv")
	if err != nil {
		return "", err
	}
	w := bufio.NewWriter(f)
	name := "frame_time_ms"
	if s.real > 0 {
		name = "real_frame_time_ms"
	}
	fmt.Fprintf(w, "time_s,%s,gpu_load_pct,cpu_load_pct,gpu_temp_c,gpu_power_w,vram_gb,ram_gb\r\n", name)
	cell := func(v float64) string {
		if v < 0 {
			return ""
		}
		return fmt.Sprintf("%.1f", v)
	}
	j := 0
	for i := 1; i < len(s.graph); i++ {
		for j+1 < len(r.hw) && r.hw[j+1].t <= s.graph[i] {
			j++
		}
		fmt.Fprintf(w, "%.4f,%.3f", s.graph[i]-r.start, (s.graph[i]-s.graph[i-1])*1000)
		q := hwRow{0, -1, -1, -1, -1, -1, -1}
		if len(r.hw) > 0 {
			q = r.hw[j]
		}
		for _, v := range []float64{q.gpu, q.cpu, q.temp, q.watts, q.vram, q.ram} {
			fmt.Fprint(w, ",", cell(v))
		}
		fmt.Fprint(w, "\r\n")
	}
	err = w.Flush()
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return "", err
	}
	o, err := os.Create(base + ".png")
	if err != nil {
		return "", err
	}
	err = png.Encode(o, toImage(r.report(s, th)))
	if e := o.Close(); err == nil {
		err = e
	}
	return base + ".png", err
}

func toImage(c *canvas) image.Image {
	im := image.NewRGBA(image.Rect(0, 0, c.w, c.h))
	for i := 0; i < len(c.pix); i += 4 {
		im.Pix[i], im.Pix[i+1], im.Pix[i+2], im.Pix[i+3] = c.pix[i+2], c.pix[i+1], c.pix[i], 255
	}
	return im
}

func (r *recording) report(s summary, th theme) *canvas {
	const W, H = 1600.0, 1000.0
	c := newCanvas(int(W), int(H))
	c.edge = rgba{} // solid background, so no outline needed
	p := &painter{c: c, th: th, k: 1}
	p.R(0, 0, W, H, th.bg)
	p.RR(50, 40, 44, 44, 9, th.accent)
	c.text(61.5, 73.5, "C", style{"black", 31, 1, .18, th.ink}, 0, 0)
	p.T(110, 73, fit(strings.TrimSuffix(r.app, ".exe"), p.st("bold", 36, th.text), 800), p.st("bold", 36, th.text), 0)
	sub := r.when.Format("Jan 2, 2006 15:04") + ", " + duration(s.seconds) + " long"
	if r.w > 0 {
		sub = fmt.Sprintf("%d×%d, ", r.w, r.h) + sub
	}
	p.T(W-50, 72, sub, p.st("body", 26, th.soft), 1)

	type tile struct{ n, v string }
	ts := []tile{{"Average FPS", num(s.avg, "%.1f")}}
	if s.real > 0 {
		ts = append(ts, tile{"Real FPS", num(s.real, "%.1f")})
	}
	ts = append(ts, tile{"1% low", num(s.low1, "%.1f")}, tile{"0.1% low", num(s.low01, "%.1f")},
		tile{"Longest frame", num(s.longest, "%.1f ms")})
	mean := func(f func(hwRow) float64) float64 {
		t, n := 0.0, 0.0
		for _, q := range r.hw {
			if v := f(q); v >= 0 {
				t, n = t+v, n+1
			}
		}
		if n == 0 {
			return -1
		}
		return t / n
	}
	ts = append(ts, tile{"GPU load", num(mean(func(q hwRow) float64 { return q.gpu }), "%.0f%%")},
		tile{"CPU load", num(mean(func(q hwRow) float64 { return q.cpu }), "%.0f%%")})
	w := (W - 100 + 16) / float64(len(ts))
	for i, t := range ts {
		x := 50 + w*float64(i)
		p.RR(x, 112, w-16, 108, 10, th.band)
		p.T(x+18, 148, t.n, p.st("body", 22, th.soft), 0)
		p.T(x+18, 198, t.v, p.st("bold", 38, th.text), 0)
	}

	box := func(x, y, w, h float64, title, note string, g chart, left float64) {
		p.RR(x, y, w, h, 10, th.band)
		p.T(x+18, y+34, title, p.st("bold", 24, th.text), 0)
		p.T(x+w-18, y+34, note, p.st("body", 20, th.soft), 1)
		drawChart(p, g, x+left, y+54, x+w-18, y+h-14, styleFilled, true)
	}
	name := "Frame time"
	if s.real > 0 {
		name = "Real frame time"
	}
	box(50, 240, W-100, 340, name+" over the run", "lower is smoother",
		chart{a: series(s.graph, 500), unit: "ms", hitches: true}, 84)

	// The spread chart insets itself, so give it a painter shifted into its box.
	n, lo, hi, mid := spread(s.dt, 60)
	p.RR(50, 600, 740, 350, 10, th.band)
	p.T(68, 634, name+" spread", p.st("bold", 24, th.text), 0)
	p.T(772, 634, num(mid, "usually %.1f ms"), p.st("body", 20, th.soft), 1)
	q := *p
	q.ox = 43
	drawChart(&q, chart{a: n, spread: true, lo: lo, hi: hi, mid: mid}, 0, 654, 754, 936, styleFilled, true)

	gpu, cpu := make([]float64, 0), make([]float64, 0)
	for _, v := range r.hw {
		for _, z := range []struct {
			v float64
			o *[]float64
		}{{v.gpu, &gpu}, {v.cpu, &cpu}} {
			if z.v < 0 {
				z.v = math.NaN()
			}
			*z.o = append(*z.o, z.v)
		}
	}
	box(810, 600, 740, 350, "Load", "", chart{a: gpu, b: cpu, unit: "%", max: 100}, 84)
	g, u := p.st("bold", 22, th.second()), p.st("bold", 22, th.accent)
	p.T(1532, 634, "CPU", g, 1)
	p.T(1472, 634, "GPU", u, 1)
	return c
}

// series squeezes a run into at most n points without averaging hitches away.
func series(t []float64, n int) []float64 {
	d := gaps(t)
	if len(d) <= n {
		return d
	}
	out := make([]float64, n)
	for i := range out {
		part := d[i*len(d)/n : (i+1)*len(d)/n]
		sum, top := 0.0, 0.0
		for _, v := range part {
			sum += v
			top = math.Max(top, v)
		}
		out[i] = sum / float64(len(part))
		if top > out[i]*1.5 {
			out[i] = top
		}
	}
	return out
}
