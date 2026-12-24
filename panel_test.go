package main

import (
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// Preview pictures land here. The build sets CHASER_OUT to make the README images.
var outDir = func() string {
	if d := os.Getenv("CHASER_OUT"); d != "" {
		return d
	}
	return os.TempDir()
}()

func feed(f *frames, pid uint32, fg int, sec float64) {
	r := rand.New(rand.NewSource(4))
	t := 1000.0
	for t < 1000+sec {
		dt := .030 + r.Float64()*.002
		if r.Intn(28) == 0 {
			dt = .055 + r.Float64()*.03
		}
		if fg > 1 {
			f.add(streamKey{pid, srcMarker, 0}, t)
		}
		for i := 0; i < fg; i++ {
			f.add(streamKey{pid, srcDXGI, 7}, t+dt*float64(i)/float64(fg))
		}
		t += dt
	}
}

func TestSteady(t *testing.T) {
	f := newFrames()
	for i := 0; i < 144*70; i++ {
		f.add(streamKey{5, srcKernel, 0}, 10+float64(i)/144)
		f.add(streamKey{5, srcDXGI, 1}, 10+float64(i)/144)
	}
	var d snapshot
	now := 10 + 70.0 + .1
	f.fill(5, now, 12, &d)
	if math.Abs(d.FPS-144) > .5 || math.Abs(d.FrameMs-1000./144) > .05 || math.Abs(d.Low1-144) > .5 || d.Real > 0 || d.API != "DirectX" {
		t.Fatalf("%+v", d)
	}
	f.fill(5, now+5, 12, &d) // process stopped presenting
	if d.FPS >= 0 {
		t.Fatal("stalled app should have no fps", d.FPS)
	}
	f.fill(99, now, 12, &d)
	if d.FPS >= 0 {
		t.Fatal("unknown pid")
	}
	f.prune(now + 100)
	if len(f.m) != 0 {
		t.Fatal("prune")
	}
}

func TestFrameGenAndOrder(t *testing.T) {
	f := newFrames()
	feed(f, 1, 4, 65)
	var d snapshot
	f.fill(1, 1065.05, 12, &d)
	if r := d.FPS / d.Real; r < 3.7 || r > 4.3 {
		t.Fatalf("ratio %v", r)
	}
	g := newFrames()
	for _, v := range []float64{1, 3, 2, 5, 4} {
		g.add(streamKey{1, srcDXGI, 0}, v)
	}
	s := g.m[streamKey{1, srcDXGI, 0}]
	for i := 1; i < len(s); i++ {
		if s[i] < s[i-1] {
			t.Fatal("order", s)
		}
	}
}

func save(c *canvas, name string) {
	pad := 30
	im := image.NewRGBA(image.Rect(0, 0, c.w+2*pad, c.h+2*pad))
	for y := 0; y < c.h+2*pad; y++ {
		for x := 0; x < c.w+2*pad; x++ {
			b := [3]float64{120 + 60*math.Sin(float64(x)/90), 140 + 40*math.Sin(float64(y)/140), 160 - float64(y)/12}
			if X, Y := x-pad, y-pad; X >= 0 && Y >= 0 && X < c.w && Y < c.h {
				p := c.pix[(Y*c.w+X)*4:]
				i := 1 - float64(p[3])/255
				b = [3]float64{float64(p[2]) + b[0]*i, float64(p[1]) + b[1]*i, float64(p[0]) + b[2]*i}
			}
			im.Set(x, y, color.RGBA{uint8(b[0]), uint8(b[1]), uint8(b[2]), 255})
		}
	}
	o, err := os.Create(filepath.Join(outDir, name))
	if err != nil {
		panic(err)
	}
	png.Encode(o, im)
	o.Close()
}

func TestPreview(t *testing.T) {
	f := newFrames()
	feed(f, 1, 4, 65)
	d := snapshot{App: "GameName.exe", W: 2560, H: 1600, GPU: 93, CPU: 40, PC: 46, Thread: 97, RAM: 16.5, RAMTot: 31.4,
		Temp: 71, Watts: 148, VRAM: 13.1, VRAMTot: 23.9, AppVRAM: 9.5, PeakVRAM: 10.2, Shared: 1.5, SharedTot: 17.1, Refresh: 240}
	f.fill(1, 1065.05, 12, &d)
	save(render(d, false, 1, with(themes[0], .6)), "compact.png")
	save(render(d, true, 1, with(themes[0], .6)), "full.png")
	save(render(d, true, .7, with(themes[0], .6)), "full70.png")
	for i, th := range themes {
		save(render(d, i%2 == 1, .8, with(th, .7)), fmt.Sprintf("th%02d.png", i))
		save(render(d, true, .6, with(th, .7)), fmt.Sprintf("tf%02d.png", i))
	}
	for i, o := range []float64{0, .3, 1} {
		save(render(d, false, .8, with(themes[0], o)), fmt.Sprintf("op%d.png", i))
	}
	save(render(d, false, .8, config{Theme: "Classic", Graphs: []string{}, Show: []string{}, GraphSpan: 12}.look(true)), "op3.png")
	e := snapshot{App: "averyveryverylongprocessname.exe", FPS: -1, Real: -1, FrameMs: -1, Low1: -1, Low01: -1, Longest: -1, GPU: -1, CPU: -1, PC: 5, Thread: -1, RAM: -1, Temp: -1, Watts: -1, VRAM: -1, AppVRAM: -1, PeakVRAM: -1, Shared: -1}
	save(render(e, true, .7, with(themes[0], .6)), "empty.png")
	e.FPS, e.API, e.FrameMs, e.Low1 = 1240, "Vulkan / GL", .8, 900
	e.W, e.H, e.Refresh = 3840, 2400, 240
	save(render(e, false, 1, with(themes[0], .6)), "nofg.png")
}

func BenchmarkFull(b *testing.B) {
	f := newFrames()
	feed(f, 1, 1, 65)
	d := snapshot{GPU: 50, VRAM: 4, VRAMTot: 8}
	f.fill(1, 1065, 12, &d)
	for i := 0; i < b.N; i++ {
		render(d, true, 1, with(themes[0], .6))
	}
}

func TestPlace(t *testing.T) {
	// A second screen to the left of the main one has negative coordinates.
	for _, m := range [][4]int{{0, 0, 2560, 1600}, {-2560, 200, 0, 1800}} {
		for _, p := range [][2]int{{0, 0}, {2100, 1300}, {900, 40}, {30, 1200}} {
			x, y := place(m[0]+p[0], m[1]+p[1], 0, 380, 243, m[0], m[1], m[2], m[3])
			px, py, c := pin(x, y, 380, 243, m[0], m[1], m[2], m[3])
			if X, Y := place(px, py, c, 380, 243, m[0], m[1], m[2], m[3]); X != x || Y != y {
				t.Fatal("moved after drop", x, y, X, Y)
			}
			X, Y := place(px, py, c, 428, 903, m[0], m[1], m[2], m[3]) // full view
			if X < m[0] || Y < m[1] || X+428 > m[2] || Y+903 > m[3] {
				t.Fatal("off screen", X, Y)
			}
		}
	}
}

func with(th theme, o float64) look {
	l := parseConfig(nil, 7).look(false)
	l.theme, l.opacity = th, o
	return l
}

func TestConfig(t *testing.T) {
	for _, bad := range []string{"garbage", `{"show":["nope"],"graphs":null,"graph_style":77,"graph_seconds":-3,"record_key":50,"corner":-4,"size":9000,"hotkey":99}`} {
		c := parseConfig([]byte(bad), 7)
		if c.Hotkey != 0 || c.Corner != 0 || c.Size > 200 || c.GraphSpan != 12 || c.GraphStyle != 0 || c.RecordKey != 0 || !reflect.DeepEqual(c.Graphs, []string{"frametime"}) {
			t.Fatalf("%+v", c)
		}
	}
	// A file from the previous version keeps its settings and the standard layout.
	c := parseConfig([]byte(`{"hotkey":1,"corner":4,"size":125,"opacity":0,"theme":"Ocean","free_x":-900,"free_y":44,"free_pin":3}`), 7)
	if c.Theme != "Ocean" || c.Opacity != 0 || c.FreeX != -900 || !reflect.DeepEqual(c.Show, standard(infoOptions)) {
		t.Fatalf("%+v", c)
	}
	// Choices, including "nothing at all", survive saving and loading.
	c.Show, c.Graphs = []string{}, []string{"fps", "load"}
	b, _ := json.Marshal(c)
	if d := parseConfig(b, 7); !reflect.DeepEqual(c, d) {
		t.Fatalf("%+v\n%+v", c, d)
	}
	if x := toggle(toggle([]string{"a"}, "b"), "a"); !reflect.DeepEqual(x, []string{"b"}) {
		t.Fatal(x)
	}
}

func rich() snapshot {
	f := newFrames()
	feed(f, 1, 4, 65)
	d := blank()
	f.fill(1, 1065.05, 30, &d)
	d.App, d.W, d.H, d.Refresh = "GameName.exe", 2560, 1600, 240
	d.GPU, d.CPU, d.PC, d.Thread = 93, 40, 46, 97
	d.RAM, d.RAMTot, d.AppRAM = 16.5, 31.4, 9.8
	d.Temp, d.Watts, d.Fan, d.GPUClk, d.MemClk, d.CPUClk, d.Slow = 71, 148, 62, 2145, 14001, 5130, "Power limit"
	d.VRAM, d.VRAMTot, d.AppVRAM, d.PeakVRAM, d.Shared, d.SharedTot = 13.1, 23.9, 9.5, 10.2, 1.5, 17.1
	d.Down, d.Up, d.Read, d.Write, d.Battery, d.Charging, d.Played, d.Clock = 212.4, 18.3, 1204.5, 88.1, 84, true, 4354, "21:47"
	for i := 0; i < 24; i++ {
		d.Cores = append(d.Cores, 50+48*math.Sin(float64(i)*1.7))
	}
	for i := 0; i < 61; i++ {
		x := float64(i)
		for h, v := range []float64{90 + 6*math.Sin(x/3), 45 + 15*math.Sin(x/5), 60 + x/6, 140 + 20*math.Sin(x/4), 9 + x/15, 15 + x/40, 100 + 90*math.Sin(x/2)} {
			d.Hist[h] = append(d.Hist[h], v)
		}
	}
	return d
}

func TestNewViews(t *testing.T) {
	d := rich()
	c := parseConfig(nil, 7)
	c.GraphSpan = 30
	save(render(d, true, .8, c.look(false)), "n0.png")
	c.Show, c.Graphs = everything(infoOptions), everything(graphOptions)
	c.Theme = "Midnight"
	save(render(d, true, .8, c.look(false)), "n1.png")
	c.Show, c.Graphs, c.GraphStyle, c.Theme = []string{"average", "gpuclock", "cores"}, []string{"fps", "load", "spread"}, styleBars, "Ocean"
	save(render(d, true, .8, c.look(false)), "n2.png")
	c.GraphStyle, c.Theme, c.SimpleGraph = styleLine, "Daylight", "load"
	d.Rec = 34
	save(render(d, false, .8, c.look(false)), "n3.png")
	c.SimpleGraph = "vram"
	save(render(d, false, .8, c.look(false)), "n4.png")
	// Every combination of nothing, one thing and no data must draw and fit its size.
	for _, s := range []snapshot{d, blank(), {}} {
		for _, o := range infoOptions {
			for _, g := range graphOptions {
				for st := range graphStyles {
					c.Show, c.Graphs, c.GraphStyle, c.SimpleGraph = []string{o.ID}, []string{g.ID}, st, g.ID
					l := c.look(false)
					w, h := panelSize(true, l)
					if q := render(s, true, .25, l); q.w != int(math.Round(w*.25)) || q.h != int(math.Round(h*.25)) {
						t.Fatal("size", o.ID, g.ID)
					}
					render(s, false, .25, l)
				}
			}
		}
	}
	c.Show, c.Graphs = []string{}, []string{}
	render(d, true, .5, c.look(false))
}

func TestMinute(t *testing.T) {
	f := newFrames()
	x := 100.0
	for x < 165 { // 100 fps, then a slower stretch at 50
		f.add(streamKey{1, srcDXGI, 0}, x)
		if x > 130 && x < 140 {
			x += .02
		} else {
			x += .01
		}
	}
	d := blank()
	f.fill(1, x, 60, &d)
	if math.Abs(d.High-100) > 1.1 || math.Abs(d.Low-50) > 1.1 || d.Avg < 85 || d.Avg > 95 {
		t.Fatal(d.High, d.Low, d.Avg)
	}
	if v := d.FPSGraph[len(d.FPSGraph)-3]; math.Abs(v-100) > 1 {
		t.Fatal(v)
	}
}

func TestRecording(t *testing.T) {
	src := newFrames()
	feed(src, 1, 4, 40)
	all, marks := src.m[streamKey{1, srcDXGI, 7}], src.m[streamKey{1, srcMarker, 0}]
	f := newFrames()
	r := &recording{pid: 1, app: "Game: Name.exe", when: time.Date(2026, 12, 24, 0, 30, 0, 0, time.UTC), start: 1005, last: 1005, w: 2560, h: 1600}
	i, j := 0, 0
	over := false
	for now := 1000.0; now < 1045 && !over; now += .25 { // events arrive half a second late
		for ; i < len(all) && all[i] < now-.5; i++ {
			f.add(streamKey{1, srcDXGI, 7}, all[i])
		}
		for ; j < len(marks) && marks[j] < now-.5; j++ {
			f.add(streamKey{1, srcMarker, 0}, marks[j])
		}
		if now >= 1035 && r.stop == 0 {
			r.stop = 1035
		}
		if now >= 1005 {
			over = r.take(f, now)
			r.hw = append(r.hw, hwRow{now, 90 + 5*math.Sin(now), 45 + 9*math.Sin(now/2), 70, 140, 9, 16})
		}
	}
	want := 0
	for _, v := range all {
		if v > 1005 && v <= 1035 {
			want++
		}
	}
	if !over || len(r.shown) != want {
		t.Fatal("lost or doubled frames", over, len(r.shown), want)
	}
	dir := t.TempDir()
	p, err := r.save(dir, themeByName("Classic"))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	os.WriteFile(filepath.Join(outDir, "report.png"), b, 0o644)
	csv, _ := os.ReadFile(strings.TrimSuffix(p, ".png") + ".csv")
	os.WriteFile(filepath.Join(outDir, "report.csv"), csv, 0o644)
	if n := strings.Count(string(csv), "\n"); n != len(r.real) {
		t.Fatal("csv rows", n, len(r.real))
	}
	if _, err := (&recording{app: "x"}).save(dir, themes[0]); err == nil {
		t.Fatal("empty recording should not save")
	}
}

// TestDocs draws the README pictures, using made-up readings.
func TestDocs(t *testing.T) {
	if os.Getenv("CHASER_OUT") == "" {
		t.Skip("only for the README pictures")
	}
	d := rich()
	c := parseConfig(nil, 7)
	save(render(d, false, 1, c.look(false)), "simple.png")
	save(render(d, true, .8, c.look(false)), "full.png")
	c.Theme, c.Show, c.Graphs = "Midnight", everything(infoOptions), everything(graphOptions)
	save(render(d, true, .8, c.look(false)), "everything.png")
	var all *canvas
	for i, th := range themes {
		c.Theme = th.Name
		p := render(d, false, .6, c.look(false))
		if all == nil {
			all = newCanvas(4*(p.w+16)-16, 3*(p.h+16)-16)
		}
		for y := 0; y < p.h; y++ {
			at := ((i/4*(p.h+16)+y)*all.w + i%4*(p.w+16)) * 4
			copy(all.pix[at:at+p.w*4], p.pix[y*p.w*4:])
		}
	}
	save(all, "themes.png")
}
