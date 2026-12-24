package main

import (
	"math"
	"sort"
	"sync"
)

type source int

const (
	srcDXGI source = iota
	srcD3D9
	srcKernel // every API ends up here; used for Vulkan and OpenGL
	srcMarker // Reflex "simulation start": one per real, non-generated frame
)

type streamKey struct {
	pid  uint32
	src  source
	swap uint64
}

const keepSeconds = 62.0

// frames stores present times, in seconds, for every process on the PC.
type frames struct {
	mu sync.Mutex
	m  map[streamKey][]float64
}

func newFrames() *frames { return &frames{m: map[streamKey][]float64{}} }

func (f *frames) add(k streamKey, t float64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s := f.m[k]
	if n := len(s); n > 0 && t < s[n-1] {
		// Buffers from different CPU cores can arrive slightly out of order.
		i := sort.SearchFloat64s(s, t)
		s = append(s, 0)
		copy(s[i+1:], s[i:])
		s[i] = t
	} else {
		s = append(s, t)
	}
	if t-s[0] > keepSeconds+10 {
		i := sort.SearchFloat64s(s, t-keepSeconds)
		s = append(make([]float64, 0, (len(s)-i)*5/4+16), s[i:]...)
	}
	f.m[k] = s
}

func (f *frames) prune(now float64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for k, s := range f.m {
		if len(s) == 0 || now-s[len(s)-1] > keepSeconds {
			delete(f.m, k)
		}
	}
}

func after(s []float64, t float64) []float64 { return s[sort.SearchFloat64s(s, t):] }

// best picks the busiest swap chain of a process. Caller holds the lock.
func (f *frames) best(pid uint32, now float64) (source, []float64) {
	type cand struct {
		s []float64
		n int
	}
	var c [4]cand
	for k, s := range f.m {
		if k.pid != pid {
			continue
		}
		if n := len(after(s, now-2)); n > c[k.src].n {
			c[k.src] = cand{s, n}
		}
	}
	for _, q := range []source{srcDXGI, srcD3D9} {
		// A few stray DirectX frames must not hide a busy Vulkan game.
		if c[q].n >= 2 && !(c[q].n < 10 && c[srcKernel].n > 40) {
			return q, c[q].s
		}
	}
	if c[srcKernel].n >= 2 {
		return srcKernel, c[srcKernel].s
	}
	return srcKernel, nil
}

func (f *frames) rate(pid uint32, now float64) float64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, s := f.best(pid, now)
	return fps(s, now)
}

func (f *frames) pids() map[uint32]bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	o := map[uint32]bool{}
	for k := range f.m {
		o[k.pid] = true
	}
	return o
}

// anchor hides the short delivery delay of trace events, but lets a real
// freeze show up as a falling number.
func anchor(s []float64, now float64) float64 {
	if n := len(s); n > 0 && now-s[n-1] < 1.3 {
		return s[n-1]
	}
	return now
}

func fps(s []float64, now float64) float64 {
	a := anchor(s, now)
	w := after(s, a-1)
	if len(w) < 2 {
		w = after(s, a-3) // very slow content
	}
	if len(w) < 2 || w[len(w)-1] <= w[0] {
		return -1
	}
	return float64(len(w)-1) / (w[len(w)-1] - w[0])
}

func percentile(v []float64, p float64) float64 {
	s := append([]float64(nil), v...)
	sort.Float64s(s)
	return s[int(p*float64(len(s)-1))]
}

// low is the average rate across the slowest share of frames.
func low(sortedDesc []float64, share float64) float64 {
	if len(sortedDesc) < 20 {
		return -1
	}
	n := int(math.Ceil(float64(len(sortedDesc)) * share))
	t := 0.0
	for _, v := range sortedDesc[:n] {
		t += v
	}
	return 1000 * float64(n) / t
}

const graphBuckets = 60

// between copies the frames of a process in (from, to], plus its real-frame markers.
func (f *frames) between(pid uint32, now, from, to float64) (shown, real []float64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	cut := func(s []float64) []float64 {
		s = after(s, math.Nextafter(from, math.Inf(1)))
		return append([]float64(nil), s[:sort.SearchFloat64s(s, math.Nextafter(to, math.Inf(1)))]...)
	}
	_, s := f.best(pid, now)
	return cut(s), cut(f.markers(pid))
}

func (f *frames) markers(pid uint32) []float64 {
	var mark []float64
	for k, m := range f.m {
		if k.pid == pid && k.src == srcMarker && len(m) > len(mark) {
			mark = m
		}
	}
	return mark
}

// spread sorts frame times into bins, ignoring the most extreme half percent.
func spread(sortedDesc []float64, bins int) (n []float64, lo, hi, mid float64) {
	c := len(sortedDesc)
	if c < 20 {
		return nil, 0, 0, -1
	}
	hi, lo, mid = sortedDesc[c/200], sortedDesc[c-1-c/200], sortedDesc[c/2]
	// Steady games would otherwise look noisy: always span a fair range.
	lo, hi = math.Min(lo, mid*.7), math.Max(hi, mid*1.4)
	n = make([]float64, bins)
	for _, v := range sortedDesc {
		i := int((v - lo) / (hi - lo) * float64(bins))
		n[max(0, min(bins-1, i))]++
	}
	return
}

// perSecond finds the best and worst whole second.
func perSecond(s []float64) (hi, lo float64) {
	if len(s) < 2 {
		return -1, -1
	}
	a, b := math.Ceil(s[0]), math.Floor(s[len(s)-1])
	if b-a < 1 {
		return -1, -1
	}
	n := make([]float64, int(b-a))
	for _, t := range s {
		if i := int(math.Floor(t - a)); i >= 0 && i < len(n) {
			n[i]++
		}
	}
	hi, lo = n[0], n[0]
	for _, v := range n {
		hi, lo = math.Max(hi, v), math.Min(lo, v)
	}
	return
}

func (f *frames) fill(pid uint32, now float64, span int, d *snapshot) {
	f.mu.Lock()
	src, s := f.best(pid, now)
	s = append([]float64(nil), s...)
	mark := append([]float64(nil), f.markers(pid)...)
	f.mu.Unlock()

	d.FPS, d.Real, d.FrameMs, d.Low1, d.Low01, d.Longest = -1, -1, -1, -1, -1, -1
	d.Avg, d.High, d.Low, d.Median = -1, -1, -1, -1
	switch src {
	case srcDXGI:
		d.API = "DirectX"
	case srcD3D9:
		d.API = "DirectX 9"
	default:
		d.API = "Vulkan / GL"
	}
	d.FPS = fps(s, now)
	if d.FPS < 0 {
		d.API = ""
		return
	}
	if m := after(s, anchor(s, now)-60); len(m) > 2 {
		d.Avg = float64(len(m)-1) / (m[len(m)-1] - m[0])
		d.High, d.Low = perSecond(m)
	}
	d.FPSGraph = fpsBuckets(s, anchor(s, now), span)
	if r := fps(mark, now); r > 5 && d.FPS/r > 1.5 {
		d.Real = r
		s = mark
	}
	a := anchor(s, now)
	if w := after(s, a-.5); len(w) > 1 {
		d.FrameMs = (w[len(w)-1] - w[0]) * 1000 / float64(len(w)-1)
	} else if r := fps(s, now); r > 0 {
		d.FrameMs = 1000 / r
	}

	s = after(s, a-60)
	var dt []float64
	// Buckets are aligned to the clock so the graph scrolls without shimmering.
	bw := float64(span) / graphBuckets
	last := math.Floor(a / bw)
	d.Graph = make([]float64, graphBuckets)
	sum, cnt, mx := make([]float64, graphBuckets), make([]float64, graphBuckets), make([]float64, graphBuckets)
	for i := 1; i < len(s); i++ {
		ms := (s[i] - s[i-1]) * 1000
		dt = append(dt, ms)
		if b := graphBuckets - 1 - int(last-math.Floor(s[i]/bw)); b >= 0 && b < graphBuckets {
			sum[b] += ms
			cnt[b]++
			mx[b] = math.Max(mx[b], ms)
		}
	}
	prev := math.NaN()
	for i := range d.Graph {
		if cnt[i] > 0 {
			prev = sum[i] / cnt[i]
			if mx[i] > prev*1.5 {
				prev = mx[i] // never average a hitch away
			}
		}
		d.Graph[i] = prev
	}
	sort.Sort(sort.Reverse(sort.Float64Slice(dt)))
	if len(dt) > 0 {
		d.Longest = dt[0]
	}
	d.Spread, d.SpreadA, d.SpreadB, d.Median = spread(dt, 40)
	d.Low1, d.Low01 = low(dt, .01), low(dt, .001)
}

// fpsBuckets averages the frame rate over each step of the graph.
func fpsBuckets(s []float64, a float64, span int) []float64 {
	bw := float64(span) / graphBuckets
	last := math.Floor(a / bw)
	sum, cnt, out := make([]float64, graphBuckets), make([]float64, graphBuckets), make([]float64, graphBuckets)
	s = after(s, a-float64(span)-1)
	for i := 1; i < len(s); i++ {
		if b := graphBuckets - 1 - int(last-math.Floor(s[i]/bw)); b >= 0 && b < graphBuckets {
			sum[b] += s[i] - s[i-1]
			cnt[b]++
		}
	}
	prev := math.NaN()
	for i := range out {
		if sum[i] > 0 {
			prev = cnt[i] / sum[i]
		}
		out[i] = prev
	}
	return out
}
