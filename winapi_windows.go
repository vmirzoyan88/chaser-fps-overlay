package main

import (
	"os"
	"syscall"
	"unsafe"
)

func loadConfig() config {
	b, _ := os.ReadFile(configPath())
	return parseConfig(b, len(hotkeys))
}

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	advapi32 = syscall.NewLazyDLL("advapi32.dll")
	ntdll    = syscall.NewLazyDLL("ntdll.dll")
	pdh      = syscall.NewLazyDLL("pdh.dll")
	dxgi     = syscall.NewLazyDLL("dxgi.dll")

	pSetDpi             = user32.NewProc("SetProcessDpiAwarenessContext")
	pRegisterClass      = user32.NewProc("RegisterClassExW")
	pCreateWindow       = user32.NewProc("CreateWindowExW")
	pDestroyWindow      = user32.NewProc("DestroyWindow")
	pDefWindowProc      = user32.NewProc("DefWindowProcW")
	pShowWindow         = user32.NewProc("ShowWindow")
	pSetWindowPos       = user32.NewProc("SetWindowPos")
	pUpdateLayered      = user32.NewProc("UpdateLayeredWindow")
	pGetMessage         = user32.NewProc("GetMessageW")
	pTranslateMessage   = user32.NewProc("TranslateMessage")
	pDispatchMessage    = user32.NewProc("DispatchMessageW")
	pPostQuit           = user32.NewProc("PostQuitMessage")
	pSetTimer           = user32.NewProc("SetTimer")
	pRegisterHotKey     = user32.NewProc("RegisterHotKey")
	pUnregisterHotKey   = user32.NewProc("UnregisterHotKey")
	pRegisterMessage    = user32.NewProc("RegisterWindowMessageW")
	pMsgFilter          = user32.NewProc("ChangeWindowMessageFilterEx")
	pGetForeground      = user32.NewProc("GetForegroundWindow")
	pSetForeground      = user32.NewProc("SetForegroundWindow")
	pWindowPid          = user32.NewProc("GetWindowThreadProcessId")
	pGetClientRect      = user32.NewProc("GetClientRect")
	pMonitorFromWindow  = user32.NewProc("MonitorFromWindow")
	pGetMonitorInfo     = user32.NewProc("GetMonitorInfoW")
	pEnumDisplay        = user32.NewProc("EnumDisplaySettingsW")
	pCreateMenu         = user32.NewProc("CreatePopupMenu")
	pAppendMenu         = user32.NewProc("AppendMenuW")
	pTrackMenu          = user32.NewProc("TrackPopupMenu")
	pDestroyMenu        = user32.NewProc("DestroyMenu")
	pGetCursorPos       = user32.NewProc("GetCursorPos")
	pCreateIcon         = user32.NewProc("CreateIconIndirect")
	pMonitorFromPoint   = user32.NewProc("MonitorFromPoint")
	pSetCapture         = user32.NewProc("SetCapture")
	pReleaseCapture     = user32.NewProc("ReleaseCapture")
	pLoadCursor         = user32.NewProc("LoadCursorW")
	pSetCursor          = user32.NewProc("SetCursor")
	pGetWindowLong      = user32.NewProc("GetWindowLongPtrW")
	pSetWindowLong      = user32.NewProc("SetWindowLongPtrW")
	pIsWindow           = user32.NewProc("IsWindow")
	pPostMessage        = user32.NewProc("PostMessageW")
	pMessageBox         = user32.NewProc("MessageBoxW")
	pCreateCompatibleDC = gdi32.NewProc("CreateCompatibleDC")
	pCreateDIB          = gdi32.NewProc("CreateDIBSection")
	pCreateBitmap       = gdi32.NewProc("CreateBitmap")
	pSelectObject       = gdi32.NewProc("SelectObject")
	pDeleteObject       = gdi32.NewProc("DeleteObject")
	pGetModuleHandle    = kernel32.NewProc("GetModuleHandleW")
	pCreateMutex        = kernel32.NewProc("CreateMutexW")
	pQPC                = kernel32.NewProc("QueryPerformanceCounter")
	pQPF                = kernel32.NewProc("QueryPerformanceFrequency")
	pPowerStatus        = kernel32.NewProc("GetSystemPowerStatus")
	pMemStatus          = kernel32.NewProc("GlobalMemoryStatusEx")
	pSystemTimes        = kernel32.NewProc("GetSystemTimes")
	pShellExecute       = shell32.NewProc("ShellExecuteW")
	pFolderPath         = shell32.NewProc("SHGetFolderPathW")
	pNotifyIcon         = shell32.NewProc("Shell_NotifyIconW")
	pIsAdmin            = shell32.NewProc("IsUserAnAdmin")
	pStartTrace         = advapi32.NewProc("StartTraceW")
	pControlTrace       = advapi32.NewProc("ControlTraceW")
	pEnableTrace        = advapi32.NewProc("EnableTraceEx2")
	pOpenTrace          = advapi32.NewProc("OpenTraceW")
	pProcessTrace       = advapi32.NewProc("ProcessTrace")
	pCloseTrace         = advapi32.NewProc("CloseTrace")
	pNtQuery            = ntdll.NewProc("NtQuerySystemInformation")
	pPdhOpen            = pdh.NewProc("PdhOpenQueryW")
	pPdhAdd             = pdh.NewProc("PdhAddEnglishCounterW")
	pPdhCollect         = pdh.NewProc("PdhCollectQueryData")
	pPdhArray           = pdh.NewProc("PdhGetFormattedCounterArrayW")
	pDxgiFactory        = dxgi.NewProc("CreateDXGIFactory1")
)

const (
	wmTray = 0x8001
	wmSave = 0x8002 // a recording is ready
)

type point struct{ x, y int32 }
type rect struct{ l, t, r, b int32 }
type msg struct {
	hwnd    uintptr
	message uint32
	w, l    uintptr
	time    uint32
	p       point
	_       uint32
}
type wndClassEx struct {
	size, style                uint32
	wndProc                    uintptr
	clsExtra, wndExtra         int32
	instance, icon, cursor, bg uintptr
	menu, class, iconSm        uintptr
}
type monitorInfo struct {
	size      uint32
	mon, work rect
	flags     uint32
}
type bitmapInfo struct {
	size         uint32
	w, h         int32
	planes, bits uint16
	rest         [7]uint32
}
type iconInfo struct {
	icon, x, y  uint32
	mask, color uintptr
}
type notifyIcon struct {
	size            uint32
	hwnd            uintptr
	id, flags       uint32
	callback        uint32
	icon            uintptr
	tip             [128]uint16
	state, stateMsk uint32
	info            [256]uint16
	version         uint32
	title           [64]uint16
	infoFlags       uint32
	guid            [16]byte
	balloon         uintptr
}

// Compile-time checks that the layouts match 64-bit Windows.
var _ = [1]struct{}{}[unsafe.Sizeof(notifyIcon{})-976]
var _ = [1]struct{}{}[unsafe.Sizeof(wndClassEx{})-80]
var _ = [1]struct{}{}[unsafe.Sizeof(msg{})-48]
var _ = [1]struct{}{}[unsafe.Sizeof(iconInfo{})-32]
var _ = [1]struct{}{}[unsafe.Sizeof(bitmapInfo{})-44]

var strKeep = map[string]*uint16{}

// str returns a UTF-16 string that stays alive for the life of the program.
// Only the window thread calls it, always with a small fixed set of strings.
func str(s string) uintptr {
	p, ok := strKeep[s]
	if !ok {
		p, _ = syscall.UTF16PtrFromString(s)
		strKeep[s] = p
	}
	return uintptr(unsafe.Pointer(p))
}

func put(dst []uint16, s string) {
	u, _ := syscall.UTF16FromString(s)
	copy(dst[:len(dst)-1], u)
}

func message(s string) { pMessageBox.Call(0, str(s), str(appName), 0x40000|0x30) }
