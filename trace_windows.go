package main

// Reads frame events from Windows' built-in tracing (ETW), the same source
// Intel PresentMon uses. Nothing is injected into, or read from, any game.

import (
	"fmt"
	"runtime"
	"sync/atomic"
	"syscall"
	"unsafe"
)

type guid struct {
	a    uint32
	b, c uint16
	d    [8]byte
}

var (
	provDXGI   = guid{0xCA11C036, 0x0102, 0x4A2D, [8]byte{0xA6, 0xAD, 0xF0, 0x3C, 0xFE, 0xD5, 0xD3, 0xC9}}
	provD3D9   = guid{0x783ACA0A, 0x790E, 0x4D7F, [8]byte{0x84, 0x51, 0xAA, 0x85, 0x05, 0x11, 0xC6, 0xB9}}
	provKernel = guid{0x802EC45A, 0x1E99, 0x4B83, [8]byte{0x99, 0x20, 0x87, 0xC9, 0x82, 0x77, 0xBA, 0x9D}}
	provReflex = guid{0x0D216F06, 0x82A6, 0x4D49, [8]byte{0xBC, 0x4F, 0x8F, 0x38, 0xAE, 0x56, 0xEF, 0xAB}}
)

type traceProps struct {
	bufferSize, providerID uint32
	historical             uint64
	stamp                  int64
	guid                   guid
	clientContext, flags   uint32

	bufferKB, minBuf, maxBuf, maxFile     uint32
	logMode, flushTimer, enableFlags      uint32
	ageLimit                              int32
	nBuf, freeBuf, lost, written, logLost uint32
	rtLost                                uint32
	thread                                uintptr
	fileOffset, nameOffset                uint32
	name                                  [64]uint16
}

type filterDesc struct {
	ptr        uint64
	size, kind uint32
}
type enableParams struct {
	version, property, control uint32
	source                     guid
	filter                     uintptr
	count                      uint32
}
type eventIDs struct {
	in, _ uint8
	n     uint16
	ids   [4]uint16
}

type traceLogfile struct {
	logFile, logger uintptr
	currentTime     int64
	buffersRead     uint32
	mode            uint32
	currentEvent    [88]byte
	header          [280]byte
	bufferCallback  uintptr
	bufferSize      uint32
	filled, lost    uint32
	callback        uintptr
	isKernel        uint32
	context         uintptr
}

type eventRecord struct {
	size, headerType uint16
	flags, property  uint16
	tid, pid         uint32
	stamp            int64
	provider         guid
	id               uint16
	ver, chan_       uint8
	level, opcode    uint8
	task             uint16
	keyword          uint64
	cpuTime          uint64
	activity         guid
	bufCtx           uint32
	extCount, length uint16
	ext, data        unsafe.Pointer
	user             uintptr
}

var _ = [1]struct{}{}[unsafe.Offsetof(traceProps{}.name)-120]
var _ = [1]struct{}{}[unsafe.Sizeof(enableParams{})-48]
var _ = [1]struct{}{}[unsafe.Sizeof(traceLogfile{})-448]
var _ = [1]struct{}{}[unsafe.Offsetof(traceLogfile{}.callback)-424]
var _ = [1]struct{}{}[unsafe.Sizeof(eventRecord{})-112]
var _ = [1]struct{}{}[unsafe.Offsetof(eventRecord{}.data)-96]

// pinned keeps structs that Windows reaches through other structs on the heap.
var pinned []any

const sessionName = "ChaserFrameTrace"

type tracer struct {
	f       *frames
	name    *uint16
	session uint64
	open    uint64
	stopped atomic.Bool
}

func newProps() *traceProps {
	p := &traceProps{flags: 0x20000, clientContext: 1, logMode: 0x100, flushTimer: 1,
		bufferKB: 64, minBuf: 32, maxBuf: 128, nameOffset: 120}
	p.bufferSize = uint32(unsafe.Sizeof(*p))
	return p
}

func (t *tracer) control(code uintptr) {
	p := newProps()
	pControlTrace.Call(0, uintptr(unsafe.Pointer(t.name)), uintptr(unsafe.Pointer(p)), code)
}

func (t *tracer) enable(g *guid, level uintptr, keyword uint64, ids ...uint16) uintptr {
	ep := &enableParams{version: 2}
	ev := &eventIDs{in: 1, n: uint16(len(ids))}
	fd := &filterDesc{size: uint32(4 + 2*len(ids)), kind: 0x80000200}
	pinned = append(pinned, ev, fd, ep)
	if len(ids) > 0 {
		copy(ev.ids[:], ids)
		fd.ptr = uint64(uintptr(unsafe.Pointer(ev)))
		ep.filter = uintptr(unsafe.Pointer(fd))
		ep.count = 1
	}
	r, _, _ := pEnableTrace.Call(uintptr(t.session), uintptr(unsafe.Pointer(g)), 1, level,
		uintptr(keyword), 0, 0, uintptr(unsafe.Pointer(ep)))
	return r
}

func (t *tracer) start() error {
	t.name, _ = syscall.UTF16PtrFromString(sessionName)
	t.control(1) // clear a session left behind by a crash
	p := newProps()
	if r, _, _ := pStartTrace.Call(uintptr(unsafe.Pointer(&t.session)), uintptr(unsafe.Pointer(t.name)),
		uintptr(unsafe.Pointer(p))); r != 0 {
		return fmt.Errorf("StartTrace: %w", syscall.Errno(r))
	}
	rd := t.enable(&provDXGI, 5, 0, 42, 55)
	t.enable(&provD3D9, 5, 0, 1)
	rk := t.enable(&provKernel, 5, 0x8000001, 184)
	t.enable(&provReflex, 5, 0)
	if rd != 0 && rk != 0 {
		t.control(1)
		return fmt.Errorf("EnableTraceEx2: %w", syscall.Errno(rd))
	}
	ready := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		lf := &traceLogfile{logger: uintptr(unsafe.Pointer(t.name)), mode: 0x100 | 0x1000 | 0x10000000,
			callback: syscall.NewCallback(t.event)}
		h, _, err := pOpenTrace.Call(uintptr(unsafe.Pointer(lf)))
		if h == ^uintptr(0) {
			ready <- fmt.Errorf("OpenTrace: %w", err)
			return
		}
		t.open = uint64(h)
		ready <- nil
		pProcessTrace.Call(uintptr(unsafe.Pointer(&t.open)), 1, 0, 0) // blocks until stopped
	}()
	if err := <-ready; err != nil {
		t.control(1)
		return err
	}
	go func() {
		// By default Windows hands events over once a second; ask more often.
		for !t.stopped.Load() {
			t.control(3)
			sleep(150)
		}
	}()
	return nil
}

func (t *tracer) stop() {
	if t.stopped.Swap(true) {
		return
	}
	t.control(1)
	pCloseTrace.Call(uintptr(t.open))
}

func (t *tracer) event(e *eventRecord) uintptr {
	k := streamKey{pid: e.pid}
	switch e.provider {
	case provDXGI:
		if e.id != 42 && e.id != 55 {
			return 0
		}
		ptr := uint16(8)
		if e.flags&0x20 != 0 { // 32-bit process
			ptr = 4
		}
		if e.length >= ptr+4 {
			if ptr == 8 {
				k.swap = *(*uint64)(e.data)
			} else {
				k.swap = uint64(*(*uint32)(e.data))
			}
			// DXGI_PRESENT_TEST only asks a question; it does not show a frame.
			if e.id == 42 && *(*uint32)(unsafe.Add(e.data, ptr))&1 != 0 {
				return 0
			}
		}
		k.src = srcDXGI
	case provD3D9:
		if e.id != 1 {
			return 0
		}
		k.src = srcD3D9
	case provKernel:
		if e.id != 184 {
			return 0
		}
		k.src = srcKernel
	case provReflex:
		// PCLStatsEvent is {uint32 marker, uint64 frame}; marker 0 starts a frame.
		if e.length < 12 || *(*uint32)(e.data) != 0 {
			return 0
		}
		k.src = srcMarker
	default:
		return 0
	}
	t.f.add(k, float64(e.stamp)/qpf)
	return 0
}
