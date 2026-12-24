package main

import (
	"fmt"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

const gb = 1 << 30

type collector struct {
	tr      *tracer
	f       *frames
	mu      sync.Mutex
	d       snapshot
	visible bool
	wake    chan struct{}
	peaks   map[uint32]float64
	span    int
	rec     *recording
	done    *recording // finished, waiting to be saved by the window thread
	hwnd    uintptr
}

func newCollector() *collector {
	f := newFrames()
	c := &collector{f: f, tr: &tracer{f: f}, wake: make(chan struct{}, 1), peaks: map[uint32]float64{}, span: 12}
	c.d = blank()
	return c
}

func (c *collector) start() error {
	if err := c.tr.start(); err != nil {
		return err
	}
	go c.loop()
	return nil
}
func (c *collector) stop() { c.tr.stop() }

func (c *collector) setVisible(v bool) {
	c.mu.Lock()
	c.visible = v
	c.mu.Unlock()
	if v {
		c.poke()
	}
}

func (c *collector) poke() {
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

func (c *collector) setSpan(s int) {
	c.mu.Lock()
	c.span = s
	c.mu.Unlock()
}

// toggleRecording starts a run on the focused program, or ends the current one.
func (c *collector) toggleRecording() (started bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.rec != nil {
		if c.rec.stop == 0 {
			c.rec.stop = now()
		}
		return false
	}
	t := now()
	c.rec = &recording{when: time.Now(), start: t, last: t}
	c.poke()
	return true
}

func (c *collector) recording() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.rec != nil && c.rec.stop == 0
}

func (c *collector) finished() *recording {
	c.mu.Lock()
	defer c.mu.Unlock()
	r := c.done
	c.done = nil
	return r
}

func (c *collector) get() snapshot {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.d
}

// loop moves the graph four times a second, but changes the numbers only twice
// a second so they stay readable. Hardware is read once a second.
func (c *collector) loop() {
	runtime.LockOSThread()
	hw := newHardware()
	var ps procs
	n := 0
	var hist [histories][]float64
	for {
		c.mu.Lock()
		vis, span, rec := c.visible || c.rec != nil, c.span, c.rec
		c.mu.Unlock()
		if !vis {
			// Idle while hidden, apart from dropping data from closed programs.
			c.f.prune(now())
			for i := 0; i < 100; i++ {
				select {
				case <-c.wake:
					vis = true
				default:
					sleep(50)
				}
				if vis {
					break
				}
			}
			n = 0
			hist = [histories][]float64{}
			continue
		}
		fresh := n%4 == 0
		if fresh {
			ps.sample()
			hw.sample()
			c.f.prune(now())
		}
		n++
		d := blank()
		pid, name, desktop := c.target(&ps)
		c.f.fill(pid, now(), span, &d)
		d.App = name
		if desktop && d.FPS >= 0 {
			d.API = "Desktop"
		}
		d.W, d.H, d.Refresh = foregroundInfo()
		d.PC, d.Cores = ps.total, ps.cores
		if !desktop {
			d.AppRAM, d.Played = ps.info(pid)
		}
		d.Clock = time.Now().Format("15:04")
		d.Battery, d.Charging = battery()
		d.CPU, d.Thread = ps.cpu(pid)
		d.RAM, d.RAMTot = memory()
		hw.fill(pid, &d)
		if d.AppVRAM > c.peaks[pid] {
			c.peaks[pid] = d.AppVRAM
		}
		if p := c.peaks[pid]; p > 0 {
			d.PeakVRAM = p
		}
		if fresh {
			for i, v := range []float64{hGPU: d.GPU, hPC: d.PC, hTemp: d.Temp, hWatts: d.Watts, hVRAM: d.VRAM, hRAM: d.RAM, hNet: d.Down} {
				old := hist[i]
				if len(old) > 60 {
					old = old[len(old)-60:]
				}
				hist[i] = append(append(make([]float64, 0, 61), old...), v) // copied: the window may be reading the old one
			}
		}
		d.Hist = hist
		if rec != nil {
			c.record(rec, pid, name, desktop, fresh, &ps, &d)
		}
		c.mu.Lock()
		if n%2 == 0 && d.App == c.d.App && (d.FPS < 0) == (c.d.FPS < 0) && (d.Real > 0) == (c.d.Real > 0) {
			c.d.Graph, c.d.FPSGraph, c.d.Hist, c.d.Rec = d.Graph, d.FPSGraph, d.Hist, d.Rec
		} else {
			c.d = d
		}
		c.mu.Unlock()
		sleep(250)
	}
}

func (c *collector) record(r *recording, pid uint32, name string, desktop, fresh bool, ps *procs, d *snapshot) {
	if r.pid == 0 {
		r.pid, r.app, r.w, r.h = pid, name, d.W, d.H
	}
	if fresh {
		r.hw = append(r.hw, hwRow{now(), d.GPU, d.PC, d.Temp, d.Watts, d.VRAM, d.RAM})
	}
	c.mu.Lock()
	if _, alive := ps.name[r.pid]; !alive && r.stop == 0 {
		r.stop = now() // the program was closed
	}
	over := r.take(c.f, now())
	if r.stop == 0 {
		d.Rec = now() - r.start
	}
	if over {
		c.rec, c.done = nil, r
	}
	c.mu.Unlock()
	if over {
		pPostMessage.Call(c.hwnd, wmSave, 0, 0)
	}
}

// target decides whose frames to show: the focused program, a helper process
// of the same program (browsers draw from one), or the desktop itself.
func (c *collector) target(ps *procs) (uint32, string, bool) {
	fg := foreground()
	var pid uint32
	pWindowPid.Call(fg, uintptr(unsafe.Pointer(&pid)))
	name := ps.name[pid]
	t := now()
	if pid != 0 && c.f.rate(pid, t) > 0 {
		return pid, name, false
	}
	best, bestRate := uint32(0), 0.0
	var dwm uint32
	for p := range c.f.pids() {
		n := ps.name[p]
		if strings.EqualFold(n, "dwm.exe") {
			dwm = p
		} else if n != "" && n == name {
			if r := c.f.rate(p, t); r > bestRate {
				best, bestRate = p, r
			}
		}
	}
	if best != 0 {
		return best, name, false
	}
	if dwm != 0 {
		return dwm, "Desktop", true
	}
	return pid, name, false
}

type devMode struct {
	_     [68]byte
	size  uint16
	_     [98]byte
	bpp   uint32
	w, h  uint32
	flags uint32
	hz    uint32
	_     [32]byte
}

var _ = [1]struct{}{}[unsafe.Sizeof(devMode{})-220]
var _ = [1]struct{}{}[unsafe.Offsetof(devMode{}.hz)-184]

type monitorInfoEx struct {
	monitorInfo
	dev [32]uint16
}

func foregroundInfo() (int, int, float64) {
	fg := foreground()
	var r rect
	pGetClientRect.Call(fg, uintptr(unsafe.Pointer(&r)))
	mon, _, _ := pMonitorFromWindow.Call(fg, 1)
	mi := monitorInfoEx{}
	mi.size = uint32(unsafe.Sizeof(mi))
	pGetMonitorInfo.Call(mon, uintptr(unsafe.Pointer(&mi)))
	dm := devMode{size: 220}
	hz := 0.0
	if ok, _, _ := pEnumDisplay.Call(uintptr(unsafe.Pointer(&mi.dev)), 0xFFFFFFFF, uintptr(unsafe.Pointer(&dm))); ok != 0 && dm.hz > 1 {
		hz = float64(dm.hz)
	}
	return int(r.r - r.l), int(r.b - r.t), hz
}

func battery() (float64, bool) {
	var b struct {
		ac, flag, pct, _ byte
		_                [2]uint32
	}
	if r, _, _ := pPowerStatus.Call(uintptr(unsafe.Pointer(&b))); r == 0 || b.flag&128 != 0 || b.pct > 100 {
		return -1, false
	}
	return float64(b.pct), b.ac == 1
}

func memory() (float64, float64) {
	m := struct {
		size, load uint32
		v          [7]uint64
	}{size: 64}
	if r, _, _ := pMemStatus.Call(uintptr(unsafe.Pointer(&m))); r == 0 {
		return -1, 0
	}
	return float64(m.v[0]-m.v[1]) / gb, float64(m.v[0]) / gb
}

// procs takes CPU figures from the system-wide process list, so no handle to
// any game is ever opened.
type procs struct {
	buf       []byte
	name      map[uint32]string
	at        float64
	time      map[uint32]int64
	threads   map[uint32]map[uint64]int64
	pct, busy map[uint32]float64
	total     float64
	idle, all int64
	ram       map[uint32]float64
	born      map[uint32]int64
	cores     []float64
	coreOld   [][2]int64 // idle and total time per core
}

func (p *procs) sample() {
	if p.buf == nil {
		p.buf = make([]byte, 2<<20)
	}
	for {
		var need uint32
		r, _, _ := pNtQuery.Call(5, uintptr(unsafe.Pointer(&p.buf[0])), uintptr(len(p.buf)), uintptr(unsafe.Pointer(&need)))
		if uint32(r) == 0xC0000004 && len(p.buf) < 256<<20 {
			p.buf = make([]byte, max(int(need), len(p.buf))+1<<20)
			continue
		}
		if uint32(r) != 0 {
			return
		}
		break
	}
	t := now()
	dt := t - p.at
	first := p.at == 0 || dt > 5 // too old to compare against
	base := unsafe.Pointer(&p.buf[0])
	name, tm, th := map[uint32]string{}, map[uint32]int64{}, map[uint32]map[uint64]int64{}
	pct, busy := map[uint32]float64{}, map[uint32]float64{}
	cores := float64(runtime.NumCPU())
	ram, born := map[uint32]float64{}, map[uint32]int64{}
	for off := uintptr(0); ; {
		e := unsafe.Add(base, off)
		pid := uint32(*(*uint64)(unsafe.Add(e, 80)))
		nt := *(*uint32)(unsafe.Add(e, 4))
		if l := *(*uint16)(unsafe.Add(e, 56)); l > 0 {
			ptr := *(*unsafe.Pointer)(unsafe.Add(e, 64)) // points inside buf
			name[pid] = syscall.UTF16ToString(unsafe.Slice((*uint16)(ptr), l/2))
		}
		ram[pid] = float64(*(*int64)(unsafe.Add(e, 8))) / gb // private working set
		born[pid] = *(*int64)(unsafe.Add(e, 32))
		tm[pid] = *(*int64)(unsafe.Add(e, 40)) + *(*int64)(unsafe.Add(e, 48))
		if old, ok := p.time[pid]; ok && !first && pid != 0 {
			pct[pid] = min(100, max(0, float64(tm[pid]-old)/1e7/dt/cores*100))
		}
		mt := make(map[uint64]int64, nt)
		prev := p.threads[pid]
		for i := uint32(0); i < nt; i++ {
			q := unsafe.Add(e, 256+80*uintptr(i))
			id := *(*uint64)(unsafe.Add(q, 48))
			v := *(*int64)(q) + *(*int64)(unsafe.Add(q, 8))
			mt[id] = v
			if o, ok := prev[id]; ok && !first {
				busy[pid] = max(busy[pid], min(100, float64(v-o)/1e7/dt*100))
			}
		}
		th[pid] = mt
		next := *(*uint32)(e)
		if next == 0 {
			break
		}
		off += uintptr(next)
	}
	var idle, kern, user int64
	pSystemTimes.Call(uintptr(unsafe.Pointer(&idle)), uintptr(unsafe.Pointer(&kern)), uintptr(unsafe.Pointer(&user)))
	all := kern + user // kernel time includes idle
	p.total = -1
	if !first && all > p.all {
		p.total = max(0, 100*(1-float64(idle-p.idle)/float64(all-p.all)))
	}
	p.idle, p.all = idle, all
	p.name, p.time, p.threads, p.pct, p.busy, p.at = name, tm, th, pct, busy, t
	p.ram, p.born = ram, born
	p.sampleCores(first)
}

func (p *procs) sampleCores(first bool) {
	var raw [256][6]int64 // idle, kernel (includes idle), user, dpc, interrupt, count
	var got uint32
	if r, _, _ := pNtQuery.Call(8, uintptr(unsafe.Pointer(&raw)), unsafe.Sizeof(raw), uintptr(unsafe.Pointer(&got))); uint32(r) != 0 {
		p.cores, p.coreOld = nil, nil
		return
	}
	n := int(got) / 48
	next, out := make([][2]int64, n), make([]float64, n)
	for i := range next {
		next[i] = [2]int64{raw[i][0], raw[i][1] + raw[i][2]}
		if i < len(p.coreOld) {
			if t := next[i][1] - p.coreOld[i][1]; t > 0 {
				out[i] = min(100, max(0, 100*(1-float64(next[i][0]-p.coreOld[i][0])/float64(t))))
			}
		}
	}
	p.cores = out
	if first || len(p.coreOld) != n {
		p.cores = nil
	}
	p.coreOld = next
}

// info gives a program's memory in GB and how long it has been running.
func (p *procs) info(pid uint32) (float64, float64) {
	m, ok := p.ram[pid]
	if !ok {
		return -1, -1
	}
	ft := syscall.NsecToFiletime(time.Now().UnixNano())
	t := int64(ft.HighDateTime)<<32 | int64(ft.LowDateTime)
	return m, max(0, float64(t-p.born[pid])/1e7)
}

func (p *procs) cpu(pid uint32) (float64, float64) {
	v, ok := p.pct[pid]
	if !ok {
		return -1, -1
	}
	return v, p.busy[pid]
}

// hardware reads GPU figures from Windows counters, plus NVIDIA's driver
// library for load, temperature and power when it is there.
type hardware struct {
	query                       uintptr
	engine, vram, shared, pvram uintptr
	buf                         []byte
	luid                        string
	vramTot, sharedTot          float64
	gpu, vramUse, sharedUse     float64
	perPid                      map[uint32]float64
	nvml                        *syscall.LazyDLL
	dev                         uintptr
	temp, watts, nvGPU          float64
	fan, gpuClk, memClk         float64
	slow                        string
	perf, freq, down, up        uintptr // more counters
	read, write                 uintptr
	cpuClk, dn, upl, rd, wr     float64
}

func newHardware() *hardware {
	h := &hardware{buf: make([]byte, 1<<20), temp: -1, watts: -1, nvGPU: -1, gpu: -1, vramUse: -1, sharedUse: -1}
	var vendor uint32
	h.adapter(&vendor)
	pPdhOpen.Call(0, 0, uintptr(unsafe.Pointer(&h.query)))
	add := func(path string) uintptr {
		var c uintptr
		p, _ := syscall.UTF16PtrFromString(path)
		if r, _, _ := pPdhAdd.Call(h.query, uintptr(unsafe.Pointer(p)), 0, uintptr(unsafe.Pointer(&c))); r != 0 {
			return 0
		}
		return c
	}
	h.engine = add(`\GPU Engine(*)\Utilization Percentage`)
	h.vram = add(`\GPU Adapter Memory(*)\Dedicated Usage`)
	h.shared = add(`\GPU Adapter Memory(*)\Shared Usage`)
	h.pvram = add(`\GPU Process Memory(*)\Dedicated Usage`)
	h.perf = add(`\Processor Information(_Total)\% Processor Performance`)
	h.freq = add(`\Processor Information(_Total)\Processor Frequency`)
	h.down = add(`\Network Interface(*)\Bytes Received/sec`)
	h.up = add(`\Network Interface(*)\Bytes Sent/sec`)
	h.read = add(`\PhysicalDisk(_Total)\Disk Read Bytes/sec`)
	h.write = add(`\PhysicalDisk(_Total)\Disk Write Bytes/sec`)
	if vendor == 0x10DE {
		h.initNVML()
	}
	return h
}

// vcall calls a COM method by its position in the interface.
//
//go:uintptrescapes
func vcall(obj uintptr, idx uintptr, args ...uintptr) uintptr {
	o := *(*unsafe.Pointer)(unsafe.Pointer(&obj))
	fn := *(*uintptr)(unsafe.Add(*(*unsafe.Pointer)(o), idx*8))
	r, _, _ := syscall.SyscallN(fn, append([]uintptr{obj}, args...)...)
	return r
}

// adapter finds the graphics card with the most memory of its own.
func (h *hardware) adapter(vendor *uint32) {
	iid := guid{0x770aae78, 0xf26f, 0x4dba, [8]byte{0xa8, 0x29, 0x25, 0x3c, 0x83, 0xd1, 0xb3, 0x87}}
	var f uintptr
	if r, _, _ := pDxgiFactory.Call(uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&f))); r != 0 || f == 0 {
		return
	}
	defer vcall(f, 2)
	best := uint64(0)
	for i := uintptr(0); i < 16; i++ {
		ad := new(uintptr)
		if vcall(f, 12, i, uintptr(unsafe.Pointer(ad))) != 0 {
			break
		}
		d := new(struct {
			desc                [128]uint16
			vendor, dev, sub, r uint32
			vram, sys, shared   uint64
			lo                  uint32
			hi                  int32
			flags               uint32
		})
		if vcall(*ad, 10, uintptr(unsafe.Pointer(d))) == 0 && d.flags&2 == 0 && (h.luid == "" || d.vram > best) {
			best = d.vram
			*vendor = d.vendor
			h.vramTot, h.sharedTot = float64(d.vram)/gb, float64(d.shared)/gb
			h.luid = strings.ToLower(fmt.Sprintf("luid_0x%08X_0x%08X", uint32(d.hi), d.lo))
		}
		vcall(*ad, 2)
	}
}

func (h *hardware) initNVML() {
	h.nvml = syscall.NewLazyDLL("nvml.dll")
	for _, n := range []string{"nvmlInit_v2", "nvmlDeviceGetHandleByIndex_v2", "nvmlDeviceGetUtilizationRates", "nvmlDeviceGetTemperature", "nvmlDeviceGetPowerUsage"} {
		if h.nvml.NewProc(n).Find() != nil {
			h.nvml = nil
			return
		}
	}
	if r, _, _ := h.nvml.NewProc("nvmlInit_v2").Call(); r != 0 {
		h.nvml = nil
		return
	}
	if r, _, _ := h.nvml.NewProc("nvmlDeviceGetHandleByIndex_v2").Call(0, uintptr(unsafe.Pointer(&h.dev))); r != 0 {
		h.nvml = nil
	}
}

// each calls fn for every instance of a wildcard counter.
func (h *hardware) each(counter uintptr, fn func(name string, v float64)) bool {
	if counter == 0 {
		return false
	}
	for try := 0; try < 3; try++ {
		size, n := uint32(len(h.buf)), uint32(0)
		r, _, _ := pPdhArray.Call(counter, 0x200|0x8000, uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&n)), uintptr(unsafe.Pointer(&h.buf[0])))
		if uint32(r) == 0x800007D2 {
			h.buf = make([]byte, int(size)*2)
			continue
		}
		if r != 0 {
			return false
		}
		for i := uint32(0); i < n; i++ {
			e := unsafe.Pointer(&h.buf[i*24])
			if *(*uint32)(unsafe.Add(e, 8)) > 1 {
				continue
			}
			p := *(*unsafe.Pointer)(e) // points inside buf
			end := uintptr(unsafe.Pointer(&h.buf[0])) + uintptr(len(h.buf))
			fn(strings.ToLower(syscall.UTF16ToString(unsafe.Slice((*uint16)(p), min(300, (end-uintptr(p))/2)))), *(*float64)(unsafe.Add(e, 16)))
		}
		return true
	}
	return false
}

func (h *hardware) sample() {
	pPdhCollect.Call(h.query)
	eng := map[string]float64{}
	h.gpu = -1
	if h.each(h.engine, func(n string, v float64) {
		if i := strings.Index(n, "luid_"); i >= 0 && strings.Contains(n, h.luid) {
			eng[n[i:]] += v // add up every process using the same engine
		}
	}) {
		h.gpu = 0
		for _, v := range eng {
			h.gpu = max(h.gpu, min(100, v))
		}
	}
	sum := func(c uintptr) float64 {
		t := 0.0
		if !h.each(c, func(n string, v float64) {
			if strings.Contains(n, h.luid) {
				t += v
			}
		}) {
			return -1
		}
		return t / gb
	}
	h.vramUse, h.sharedUse = sum(h.vram), sum(h.shared)
	h.perPid = map[uint32]float64{}
	h.each(h.pvram, func(n string, v float64) {
		var pid uint32
		if _, err := fmt.Sscanf(n, "pid_%d_", &pid); err == nil && strings.Contains(n, h.luid) {
			h.perPid[pid] += v / gb
		}
	})
	top := func(c uintptr) float64 {
		t := -1.0
		h.each(c, func(_ string, v float64) { t = max(t, v) })
		return t
	}
	h.cpuClk = -1
	if p, f := top(h.perf), top(h.freq); p > 0 && f > 0 {
		h.cpuClk = f * p / 100
	}
	// The busiest adapter: adding them up would count VPNs and bridges twice.
	mega := func(v, by float64) float64 {
		if v < 0 {
			return -1
		}
		return v * by / 1e6
	}
	h.dn, h.upl = mega(top(h.down), 8), mega(top(h.up), 8)
	h.rd, h.wr = mega(top(h.read), 1), mega(top(h.write), 1)
	h.temp, h.watts, h.nvGPU, h.fan, h.gpuClk, h.memClk, h.slow = -1, -1, -1, -1, -1, -1, ""
	if h.nvml != nil {
		u := new([2]uint32)
		if r, _, _ := h.nvml.NewProc("nvmlDeviceGetUtilizationRates").Call(h.dev, uintptr(unsafe.Pointer(u))); r == 0 {
			h.nvGPU = float64(u[0])
		}
		if r, _, _ := h.nvml.NewProc("nvmlDeviceGetTemperature").Call(h.dev, 0, uintptr(unsafe.Pointer(u))); r == 0 {
			h.temp = float64(u[0])
		}
		if r, _, _ := h.nvml.NewProc("nvmlDeviceGetPowerUsage").Call(h.dev, uintptr(unsafe.Pointer(u))); r == 0 {
			h.watts = float64(u[0]) / 1000
		}
		// Optional readings: laptops often have no fan reading, for example.
		opt := func(name string, args ...uintptr) bool {
			p := h.nvml.NewProc(name)
			if p.Find() != nil {
				return false
			}
			r, _, _ := p.Call(args...)
			return r == 0
		}
		if opt("nvmlDeviceGetClockInfo", h.dev, 0, h.nvOut()) {
			h.gpuClk = float64(nvBuf[0])
		}
		if opt("nvmlDeviceGetClockInfo", h.dev, 2, h.nvOut()) {
			h.memClk = float64(nvBuf[0])
		}
		if opt("nvmlDeviceGetFanSpeed", h.dev, h.nvOut()) {
			h.fan = float64(nvBuf[0])
		}
		if opt("nvmlDeviceGetCurrentClocksThrottleReasons", h.dev, h.nvOut()) {
			switch b := nvBuf[0]; { // low half of the 64-bit flags
			case b&(0x20|0x40) != 0:
				h.slow = "Heat"
			case b&(0x4|0x80) != 0:
				h.slow = "Power limit"
			case b&0x8 != 0:
				h.slow = "Hardware"
			default:
				h.slow = "None"
			}
		}
	}
}

// nvBuf is global so its address stays valid across the driver call.
var nvBuf [2]uint32

func (h *hardware) nvOut() uintptr {
	nvBuf = [2]uint32{}
	return uintptr(unsafe.Pointer(&nvBuf))
}

func (h *hardware) fill(pid uint32, d *snapshot) {
	d.GPU = h.gpu
	if h.nvGPU >= 0 {
		d.GPU = h.nvGPU
	}
	d.Temp, d.Watts, d.Fan, d.GPUClk, d.MemClk, d.Slow = h.temp, h.watts, h.fan, h.gpuClk, h.memClk, h.slow
	d.CPUClk, d.Down, d.Up, d.Read, d.Write = h.cpuClk, h.dn, h.upl, h.rd, h.wr
	d.VRAM, d.VRAMTot, d.Shared, d.SharedTot = h.vramUse, h.vramTot, h.sharedUse, h.sharedTot
	if v, ok := h.perPid[pid]; ok {
		d.AppVRAM = v
	}
}
