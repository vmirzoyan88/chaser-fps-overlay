package main

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

const appName = "Chaser"

const (
	modeOff = iota
	modeSimple
	modeFull
)

type hotkey struct {
	Name string
	mods uintptr
	vk   uintptr
}

var hotkeys = []hotkey{
	{"F9", 0, 0x78}, {"F8", 0, 0x77}, {"F10", 0, 0x79}, {"Ctrl+F9", 2, 0x78},
	{"Alt+F9", 1, 0x78}, {"Shift+F9", 4, 0x78}, {"Ctrl+Shift+F9", 6, 0x78},
}

// None of these may also be in the list above. The count is recordKeyCount.
var recordKeys = [recordKeyCount]hotkey{
	{"Ctrl+F10", 2, 0x79}, {"Ctrl+F11", 2, 0x7A}, {"Ctrl+F8", 2, 0x77}, {"Ctrl+Shift+F10", 6, 0x79}, {"None", 0, 0},
}
var spans = []int{12, 30, 60}
var corners = []string{"Top left", "Top right", "Bottom left", "Bottom right"}
var sizes = []int{50, 75, 100, 125, 150, 200}

type app struct {
	hwnd    uintptr
	mode    int
	cfg     config
	stats   *collector
	hkOK    bool
	icon    uintptr
	taskbar uint32
	dc, bmp uintptr
	bits    unsafe.Pointer
	bw, bh  int
	shown   bool
	quit    bool // close once the recording is saved

	x, y, w, h int // where the panel is now, in screen pixels
	scale      float64
	moving     bool // Free move is on, waiting for a drag
	dragging   bool
	dragged    bool // the mouse has actually moved since the press
	grab       point
	start      point
}

var a app

func main() {
	runtime.LockOSThread()
	// Per-monitor DPI awareness, so sizes and positions are in real pixels.
	pSetDpi.Call(^uintptr(3)) // PER_MONITOR_AWARE_V2 = -4

	if r, _, _ := pIsAdmin.Call(); r == 0 {
		// Windows only lets administrators read frame events.
		exe, _ := os.Executable()
		r, _, _ := pShellExecute.Call(0, str("runas"), str(exe), 0, 0, 1)
		if r <= 32 {
			message("Chaser needs administrator permission, because Windows only shares frame timing with administrators.\n\nNothing was started.")
		}
		return
	}
	_, _, e := pCreateMutex.Call(0, 0, str("ChaserOverlaySingleInstance"))
	if e == syscall.Errno(183) {
		message("Chaser is already running. Look for the yellow C near the clock.")
		return
	}

	a.cfg = loadConfig()
	inst, _, _ := pGetModuleHandle.Call(0)
	cls := str("ChaserOverlay")
	wc := wndClassEx{wndProc: syscall.NewCallback(wndProc), instance: inst, class: cls}
	wc.size = uint32(unsafe.Sizeof(wc))
	pRegisterClass.Call(uintptr(unsafe.Pointer(&wc)))
	// Layered, click-through, always on top, no taskbar button, never takes focus.
	const ex = 0x80000 | 0x20 | 0x8 | 0x80 | 0x08000000
	h, _, err := pCreateWindow.Call(ex, cls, str(appName), 0x80000000, 0, 0, 10, 10, 0, 0, inst, 0)
	if h == 0 {
		message("Could not create the overlay window: " + err.Error())
		return
	}
	a.hwnd = h
	a.icon = makeIcon()
	t, _, _ := pRegisterMessage.Call(str("TaskbarCreated"))
	a.taskbar = uint32(t)
	pMsgFilter.Call(h, t, 1, 0)

	a.stats = newCollector()
	a.stats.hwnd = h
	a.stats.setSpan(a.cfg.GraphSpan)
	if err := a.stats.start(); err != nil {
		message("Could not start reading frame timing:\n\n" + err.Error())
		return
	}
	defer a.stats.stop()

	setHotkey()
	setRecordKey()
	tray(0)
	if a.hkOK {
		balloon("Press " + hotkeys[a.cfg.Hotkey].Name + " to show the counter. Press again for more detail, and a third time to hide it.")
	}
	pSetTimer.Call(h, 1, 250, 0)

	var m msg
	for {
		r, _, _ := pGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		pDispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
	}
}

func setHotkey() {
	pUnregisterHotKey.Call(a.hwnd, 1)
	k := hotkeys[a.cfg.Hotkey]
	r, _, _ := pRegisterHotKey.Call(a.hwnd, 1, k.mods|0x4000, k.vk)
	a.hkOK = r != 0
	if !a.hkOK {
		balloon(k.Name + " is already used by another program. Right-click this icon and pick a different hotkey.")
	}
}

func setRecordKey() {
	pUnregisterHotKey.Call(a.hwnd, 2)
	k := recordKeys[a.cfg.RecordKey]
	if k.vk == 0 {
		return
	}
	if r, _, _ := pRegisterHotKey.Call(a.hwnd, 2, k.mods|0x4000, k.vk); r == 0 {
		balloon("The recording key " + k.Name + " is already used by another program. You can pick another one under Record.")
	}
}

func record() {
	if a.stats.toggleRecording() {
		s := "Recording. Use the menu to stop."
		if k := recordKeys[a.cfg.RecordKey]; k.vk != 0 {
			s = "Recording. Press " + k.Name + " again to stop."
		}
		if a.mode == modeOff {
			balloon(s)
		}
	}
}

func recordingsDir() string {
	buf := new([260]uint16)
	if r, _, _ := pFolderPath.Call(0, 5, 0, 0, uintptr(unsafe.Pointer(buf))); r == 0 { // Documents
		return filepath.Join(syscall.UTF16ToString(buf[:]), "Chaser recordings")
	}
	return filepath.Join(filepath.Dir(configPath()), "recordings")
}

func saveRecording() {
	r := a.stats.finished()
	if r == nil {
		return
	}
	if a.quit {
		defer pDestroyWindow.Call(a.hwnd)
	}
	p, err := r.save(recordingsDir(), themeByName(a.cfg.Theme))
	if err != nil {
		balloon("The recording was not saved: " + err.Error() + ".")
		return
	}
	balloon("Saved to Documents, Chaser recordings: " + filepath.Base(p))
}

func setMode(m int) {
	a.mode = m
	if m == modeOff {
		endMove()
	}
	a.stats.setVisible(m != modeOff)
	if m == modeOff {
		pShowWindow.Call(a.hwnd, 0)
		a.shown = false
		return
	}
	draw()
}

func wndProc(h, m, w, l uintptr) uintptr {
	switch uint32(m) {
	case wmSave:
		saveRecording()
		return 0
	case 0x0312: // WM_HOTKEY
		if w == 2 {
			record()
			return 0
		}
		setMode((a.mode + 1) % 3)
		return 0
	case 0x0201: // WM_LBUTTONDOWN
		if a.moving {
			pGetCursorPos.Call(uintptr(unsafe.Pointer(&a.start)))
			a.grab = point{a.start.x - int32(a.x), a.start.y - int32(a.y)}
			a.dragging, a.dragged = true, false
			pSetCapture.Call(h)
		}
		return 0
	case 0x0200: // WM_MOUSEMOVE
		if a.dragging {
			dragTo()
		}
		return 0
	case 0x0202: // WM_LBUTTONUP
		if a.dragging {
			dragTo()
			drop()
		}
		return 0
	case 0x0215: // WM_CAPTURECHANGED: something else took the mouse mid-drag
		if a.dragging {
			drop()
		}
		return 0
	case 0x0020: // WM_SETCURSOR
		if a.moving {
			c, _, _ := pLoadCursor.Call(0, 32646) // four-way move arrow
			pSetCursor.Call(c)
			return 1
		}
	case 0x0113: // WM_TIMER
		if a.mode != modeOff {
			draw()
		}
		return 0
	case wmTray:
		switch uint32(l) & 0xffff {
		case 0x0205: // right click
			menu()
		case 0x0203: // double click
			setMode((a.mode + 1) % 3)
		}
		return 0
	case 0x0010, 0x0011: // WM_CLOSE, WM_QUERYENDSESSION
		if uint32(m) == 0x0010 {
			pDestroyWindow.Call(h)
			return 0
		}
		return 1
	case 0x0016: // WM_ENDSESSION
		if w != 0 {
			a.stats.stop()
		}
		return 0
	case 0x0002: // WM_DESTROY
		tray(2)
		pPostQuit.Call(0)
		return 0
	}
	if a.taskbar != 0 && uint32(m) == a.taskbar {
		tray(0) // Explorer restarted
		return 0
	}
	r, _, _ := pDefWindowProc.Call(h, m, w, l)
	return r
}

// setClickable switches between letting the mouse through and catching it.
func setClickable(on bool) {
	const exStyle = ^uintptr(19) // GWL_EXSTYLE = -20
	st, _, _ := pGetWindowLong.Call(a.hwnd, exStyle)
	st |= 0x20
	if on {
		st &^= 0x20
	}
	pSetWindowLong.Call(a.hwnd, exStyle, st)
}

func beginMove() {
	if a.mode == modeOff {
		setMode(modeSimple)
	}
	a.moving = true
	setClickable(true)
	draw()
}

// endMove locks the panel again. Without a drop, its old position still applies.
func endMove() {
	if !a.moving {
		return
	}
	held := a.dragging
	a.moving, a.dragging = false, false
	if held {
		pReleaseCapture.Call()
	}
	setClickable(false)
}

func dragTo() {
	var p point
	pGetCursorPos.Call(uintptr(unsafe.Pointer(&p)))
	if dx, dy := p.x-a.start.x, p.y-a.start.y; dx*dx+dy*dy >= 9 {
		a.dragged = true
	}
	if a.dragged {
		a.x, a.y = int(p.x-a.grab.x), int(p.y-a.grab.y)
		pSetWindowPos.Call(a.hwnd, ^uintptr(0), uintptr(a.x), uintptr(a.y), 0, 0, 0x1|0x10)
	}
}

func drop() {
	if !a.dragged { // a plain click: stay in Free move
		a.dragging = false
		pReleaseCapture.Call()
		return
	}
	if mi, ok := monitorAt(a.x+a.w/2, a.y+a.h/2); ok {
		m := mi.mon
		l, t, r, b := int(m.l), int(m.t), int(m.r), int(m.b)
		x, y := place(a.x, a.y, 0, a.w, a.h, l, t, r, b)
		a.cfg.FreeX, a.cfg.FreeY, a.cfg.FreePin = pin(x, y, a.w, a.h, l, t, r, b)
		a.cfg.Corner = cornerFree
		a.cfg.save()
	}
	endMove()
	draw()
}

func monitorAt(x, y int) (monitorInfo, bool) {
	// A POINT is passed by value as two 32-bit halves of one register.
	mon, _, _ := pMonitorFromPoint.Call(uintptr(uint32(int32(x)))|uintptr(uint32(int32(y)))<<32, 2)
	return monitorOf(mon)
}

func monitorOf(mon uintptr) (monitorInfo, bool) {
	mi := monitorInfo{size: 40}
	r, _, _ := pGetMonitorInfo.Call(mon, uintptr(unsafe.Pointer(&mi)))
	return mi, r != 0
}

func draw() {
	var mi monitorInfo
	var ok bool
	switch {
	case a.moving:
		mi, ok = monitorAt(a.x+a.w/2, a.y+a.h/2)
	case a.cfg.Corner == cornerFree:
		// Step just inside the panel, so a pin on a screen edge finds that screen.
		x, y := a.cfg.FreeX+8, a.cfg.FreeY+8
		if a.cfg.FreePin&1 != 0 {
			x -= 16
		}
		if a.cfg.FreePin&2 != 0 {
			y -= 16
		}
		mi, ok = monitorAt(x, y)
	default:
		mon, _, _ := pMonitorFromWindow.Call(foreground(), 1)
		mi, ok = monitorOf(mon)
	}
	if !ok {
		return
	}
	d := a.stats.get()
	full := a.mode == modeFull
	l, t, r, b := int(mi.mon.l), int(mi.mon.t), int(mi.mon.r), int(mi.mon.b)
	mw, mh := float64(r-l), float64(b-t)
	lk := a.cfg.look(a.moving)
	pw, ph := panelSize(full, lk)
	margin := math.Round(mh * .015)
	// At 100% the panel is about a fifth of a 16:10 screen wide.
	s := mh / 1600 * .85 * float64(a.cfg.Size) / 100
	s = math.Min(s, math.Min((mh-2*margin)/ph, (mw-2*margin)/pw))
	if a.dragging {
		s = a.scale // do not resize under the cursor
	}
	if s < .2 {
		return
	}
	a.scale = s
	c := render(d, full, s, lk)
	switch g := int(margin); {
	case a.dragging:
	case a.moving:
		a.x, a.y = place(a.x, a.y, 0, c.w, c.h, l, t, r, b)
	case a.cfg.Corner == cornerFree:
		a.x, a.y = place(a.cfg.FreeX, a.cfg.FreeY, a.cfg.FreePin, c.w, c.h, l, t, r, b)
	default:
		x, y := l+g, t+g
		if a.cfg.Corner&1 != 0 {
			x = r - g
		}
		if a.cfg.Corner&2 != 0 {
			y = b - g
		}
		a.x, a.y = place(x, y, a.cfg.Corner, c.w, c.h, l, t, r, b)
	}
	a.w, a.h = c.w, c.h
	if !surface(c.w, c.h) {
		return
	}
	copy(unsafe.Slice((*byte)(a.bits), len(c.pix)), c.pix)
	pos, size, src := point{int32(a.x), int32(a.y)}, point{int32(c.w), int32(c.h)}, point{}
	blend := [4]byte{0, 0, 255, 1} // per-pixel alpha
	pUpdateLayered.Call(a.hwnd, 0, uintptr(unsafe.Pointer(&pos)), uintptr(unsafe.Pointer(&size)),
		a.dc, uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&blend)), 2)
	if !a.shown {
		pShowWindow.Call(a.hwnd, 8) // show without activating
		a.shown = true
	}
	// Games often raise themselves above other topmost windows; go back on top.
	pSetWindowPos.Call(a.hwnd, ^uintptr(0), 0, 0, 0, 0, 0x1|0x2|0x10)
}

func surface(w, h int) bool {
	if a.bmp != 0 && a.bw == w && a.bh == h {
		return true
	}
	if a.dc == 0 {
		a.dc, _, _ = pCreateCompatibleDC.Call(0)
	}
	bi := bitmapInfo{size: 40, w: int32(w), h: -int32(h), planes: 1, bits: 32}
	var bits unsafe.Pointer
	b, _, _ := pCreateDIB.Call(a.dc, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if b == 0 {
		return false
	}
	pSelectObject.Call(a.dc, b)
	if a.bmp != 0 {
		pDeleteObject.Call(a.bmp)
	}
	a.bmp, a.bits, a.bw, a.bh = b, bits, w, h
	return true
}

func makeIcon() uintptr {
	c := newCanvas(32, 32)
	c.round(0, 0, 32, 32, 7, themes[0].accent)
	c.text(7, 25, "C", style{"black", 25, 1, .18, themes[0].ink}, 0, 0)
	bi := bitmapInfo{size: 40, w: 32, h: -32, planes: 1, bits: 32}
	var bits unsafe.Pointer
	b, _, _ := pCreateDIB.Call(0, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if b == 0 {
		return 0
	}
	copy(unsafe.Slice((*byte)(bits), len(c.pix)), c.pix)
	m, _, _ := pCreateBitmap.Call(32, 32, 1, 1, 0)
	ii := iconInfo{icon: 1, mask: m, color: b}
	h, _, _ := pCreateIcon.Call(uintptr(unsafe.Pointer(&ii)))
	pDeleteObject.Call(b)
	pDeleteObject.Call(m)
	return h
}

func trayData() notifyIcon {
	n := notifyIcon{hwnd: a.hwnd, id: 1, flags: 1 | 2 | 4, callback: wmTray, icon: a.icon}
	n.size = uint32(unsafe.Sizeof(n))
	put(n.tip[:], "Chaser FPS overlay ("+hotkeys[a.cfg.Hotkey].Name+")")
	return n
}

func tray(op uintptr) {
	n := trayData()
	pNotifyIcon.Call(op, uintptr(unsafe.Pointer(&n)))
}

func balloon(s string) {
	n := trayData()
	tray(0) // harmless if the icon is already there
	n.flags |= 0x10
	put(n.info[:], s)
	put(n.title[:], appName)
	pNotifyIcon.Call(1, uintptr(unsafe.Pointer(&n)))
}

const (
	menuSeparator = 0x800
	menuPopup     = 0x10
)

func addItem(m uintptr, id int, s string, on bool) {
	f := uintptr(0)
	if on {
		f = 8
	}
	pAppendMenu.Call(m, f, uintptr(id), str(s))
}

func popup(m uintptr, p point) int {
	pSetForeground.Call(a.hwnd)
	id, _, _ := pTrackMenu.Call(m, 0x100|0x2, uintptr(p.x), uintptr(p.y), 0, a.hwnd, 0)
	return int(int32(id))
}

// Menu numbers. Each group has room for its whole list.
const (
	idMode      = 100
	idHotkey    = 200
	idCorner    = 300
	idSize      = 400
	idOpacity   = 500
	idTheme     = 700
	idRecord    = 800
	idFolder    = 801
	idRecordKey = 810
	idExit      = 900
	idInfo      = 1000
	idInfoStd   = 1098
	idInfoAll   = 1099
	idGraph     = 1100
	idStyle     = 1200
	idSpan      = 1250
	idSimple    = 1300
)

func fillInfo(m uintptr) {
	addItem(m, idInfoStd, "Standard layout", false)
	addItem(m, idInfoAll, "Everything", false)
	pAppendMenu.Call(m, menuSeparator, 0, 0)
	on := set(a.cfg.Show)
	for i, o := range infoOptions {
		addItem(m, idInfo+i, o.Name, on[o.ID])
	}
}

func fillGraphs(m uintptr) {
	on := set(a.cfg.Graphs)
	for i, o := range graphOptions {
		addItem(m, idGraph+i, o.Name, on[o.ID])
	}
	pAppendMenu.Call(m, menuSeparator, 0, 0)
	for i, s := range graphStyles {
		addItem(m, idStyle+i, s, a.cfg.GraphStyle == i)
	}
	pAppendMenu.Call(m, menuSeparator, 0, 0)
	for i, v := range spans {
		addItem(m, idSpan+i, fmt.Sprintf("Last %d seconds", v), a.cfg.GraphSpan == v)
	}
}

func menu() {
	root, _, _ := pCreateMenu.Call()
	sep := func(m uintptr) { pAppendMenu.Call(m, menuSeparator, 0, 0) }
	sub := func(name string) uintptr {
		m, _, _ := pCreateMenu.Call()
		pAppendMenu.Call(root, menuPopup, m, str(name))
		return m
	}
	for i, s := range []string{"Off", "Simple", "Full"} {
		addItem(root, idMode+i, s, a.mode == i)
	}
	sep(root)
	fillInfo(sub("Info in full view"))
	fillGraphs(sub("Graphs"))
	m := sub("Graph in simple view")
	for i, o := range graphOptions {
		addItem(m, idSimple+i, o.Name, a.cfg.SimpleGraph == o.ID)
	}
	m = sub("Record")
	if a.stats.recording() {
		addItem(m, idRecord, "Stop and save", false)
	} else {
		addItem(m, idRecord, "Start recording", false)
	}
	addItem(m, idFolder, "Open recordings folder", false)
	sep(m)
	for i, k := range recordKeys {
		addItem(m, idRecordKey+i, "Key: "+k.Name, a.cfg.RecordKey == i)
	}
	sep(root)
	m = sub("Hotkey")
	for i, k := range hotkeys {
		addItem(m, idHotkey+i, k.Name, a.cfg.Hotkey == i)
	}
	m = sub("Position")
	for i, s := range corners {
		addItem(m, idCorner+i, s, a.cfg.Corner == i)
	}
	sep(m)
	addItem(m, idCorner+cornerFree, "Free move (drag it, then let go)", a.moving || a.cfg.Corner == cornerFree)
	m = sub("Size")
	for i, v := range sizes {
		addItem(m, idSize+i, fmt.Sprintf("%d%%", v), a.cfg.Size == v)
	}
	m = sub("Opacity")
	for v := 0; v <= 100; v += 10 {
		addItem(m, idOpacity+v, fmt.Sprintf("%d%%", v), a.cfg.Opacity == v)
	}
	m = sub("Theme")
	for i, t := range themes {
		addItem(m, idTheme+i, t.Name, a.cfg.Theme == t.Name)
	}
	sep(root)
	addItem(root, idExit, "Exit", false)

	var p point
	pGetCursorPos.Call(uintptr(unsafe.Pointer(&p)))
	id := popup(root, p)
	pDestroyMenu.Call(root)
	choose(id)
	// Checklists stay open, so several boxes can be ticked in one go.
	for id >= idInfo && id < idSimple {
		m, _, _ := pCreateMenu.Call()
		if id < idGraph {
			fillInfo(m)
		} else {
			fillGraphs(m)
		}
		id = popup(m, p)
		pDestroyMenu.Call(m)
		choose(id)
	}
}

func choose(i int) {
	want := a.mode
	switch {
	case i <= 0:
		return
	case i >= idSimple:
		a.cfg.SimpleGraph = graphOptions[i-idSimple].ID
		want = modeSimple
	case i >= idSpan:
		a.cfg.GraphSpan = spans[i-idSpan]
		a.stats.setSpan(a.cfg.GraphSpan)
	case i >= idStyle:
		a.cfg.GraphStyle = i - idStyle
	case i >= idGraph:
		a.cfg.Graphs = toggle(a.cfg.Graphs, graphOptions[i-idGraph].ID)
		want = modeFull
	case i == idInfoAll:
		a.cfg.Show = everything(infoOptions)
		want = modeFull
	case i == idInfoStd:
		a.cfg.Show, a.cfg.Graphs = standard(infoOptions), standard(graphOptions)
		want = modeFull
	case i >= idInfo:
		a.cfg.Show = toggle(a.cfg.Show, infoOptions[i-idInfo].ID)
		want = modeFull
	case i == idExit:
		if a.stats.recording() {
			a.quit = true
			a.stats.toggleRecording()
			return
		}
		pDestroyWindow.Call(a.hwnd)
		return
	case i >= idRecordKey:
		a.cfg.RecordKey = i - idRecordKey
		setRecordKey()
	case i == idFolder:
		dir := recordingsDir()
		os.MkdirAll(dir, 0o755)
		pShellExecute.Call(0, str("open"), str(dir), 0, 0, 1)
		return
	case i == idRecord:
		record()
		return
	case i >= idTheme:
		a.cfg.Theme = themes[i-idTheme].Name
	case i >= idOpacity:
		a.cfg.Opacity = i - idOpacity
	case i >= idSize:
		a.cfg.Size = sizes[i-idSize]
	case i == idCorner+cornerFree:
		beginMove()
		return
	case i >= idCorner:
		endMove()
		a.cfg.Corner = i - idCorner
	case i >= idHotkey:
		a.cfg.Hotkey = i - idHotkey
		setHotkey()
		tray(1)
	default:
		setMode(i - idMode)
		return
	}
	a.cfg.save()
	if want != a.mode {
		setMode(want) // show the view that was just changed
	} else if a.mode != modeOff {
		draw()
	}
}

var lastForeground atomic.Uintptr

// foreground is the window in use, ignoring Chaser itself: opening our own menu
// takes focus, and that must not make us lose track of the game.
func foreground() uintptr {
	h, _, _ := pGetForeground.Call()
	var pid uint32
	pWindowPid.Call(h, uintptr(unsafe.Pointer(&pid)))
	if h != 0 && int(pid) != os.Getpid() {
		lastForeground.Store(h)
		return h
	}
	last := lastForeground.Load()
	if ok, _, _ := pIsWindow.Call(last); ok != 0 {
		return last
	}
	return h
}

func now() float64 {
	var t int64
	pQPC.Call(uintptr(unsafe.Pointer(&t)))
	return float64(t) / qpf
}

var qpf = func() float64 {
	var f int64
	pQPF.Call(uintptr(unsafe.Pointer(&f)))
	return float64(f)
}()

func sleep(ms int) { time.Sleep(time.Duration(ms) * time.Millisecond) }
