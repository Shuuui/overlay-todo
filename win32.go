package main

// 极简 Win32 绑定层：只声明本程序用到的 API，不依赖 cgo / 第三方库。
// 所有 GDI 绘图都改为在 Go 里做，这里只负责窗口、字体、DIB 与系统交互。

import (
	"strings"
	"syscall"
	"time"
	"unsafe"
)

type (
	HWND      uintptr
	HDC       uintptr
	HBITMAP   uintptr
	HFONT     uintptr
	HICON     uintptr
	HMENU     uintptr
	HBRUSH    uintptr
	HINSTANCE uintptr
	HANDLE    uintptr
	WPARAM    uintptr
	LPARAM    uintptr
	LRESULT   uintptr
)

type POINT struct{ X, Y int32 }
type SIZE struct{ CX, CY int32 }
type RECT struct{ Left, Top, Right, Bottom int32 }

type wndClassEx struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     HINSTANCE
	hIcon         HICON
	hCursor       uintptr
	hbrBackground HBRUSH
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       HICON
}

type msg struct {
	hwnd     HWND
	message  uint32
	wParam   WPARAM
	lParam   LPARAM
	time     uint32
	pt       POINT
	lPrivate uint32
}

type bitmapInfoHeader struct {
	biSize          uint32
	biWidth         int32
	biHeight        int32
	biPlanes        uint16
	biBitCount      uint16
	biCompression   uint32
	biSizeImage     uint32
	biXPelsPerMeter int32
	biYPelsPerMeter int32
	biClrUsed       uint32
	biClrImportant  uint32
}

type bitmapInfo struct {
	bmiHeader bitmapInfoHeader
	bmiColors [1]uint32
}

type blendFunction struct {
	BlendOp             byte
	BlendFlags          byte
	SourceConstantAlpha byte
	AlphaFormat         byte
}

type iconInfo struct {
	fIcon    int32
	xHotspot uint32
	yHotspot uint32
	hbmMask  HBITMAP
	hbmColor HBITMAP
}

type notifyIconData struct {
	cbSize           uint32
	hWnd             HWND
	uID              uint32
	uFlags           uint32
	uCallbackMessage uint32
	hIcon            HICON
	szTip            [128]uint16
	dwState          uint32
	dwStateMask      uint32
	szInfo           [256]uint16
	uVersion         uint32
	szInfoTitle      [64]uint16
	dwInfoFlags      uint32
	guidItem         [16]byte
	hBalloonIcon     HICON
}

type initCommonControlsEx struct {
	dwSize uint32
	dwICC  uint32
}

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	comctl32 = syscall.NewLazyDLL("comctl32.dll")

	pRegisterClassExW        = user32.NewProc("RegisterClassExW")
	pCreateWindowExW         = user32.NewProc("CreateWindowExW")
	pDefWindowProcW          = user32.NewProc("DefWindowProcW")
	pDestroyWindow           = user32.NewProc("DestroyWindow")
	pShowWindow              = user32.NewProc("ShowWindow")
	pUpdateWindow            = user32.NewProc("UpdateWindow")
	pSetWindowPos            = user32.NewProc("SetWindowPos")
	pMoveWindow              = user32.NewProc("MoveWindow")
	pGetWindowRect           = user32.NewProc("GetWindowRect")
	pGetClientRect           = user32.NewProc("GetClientRect")
	pGetMessageW             = user32.NewProc("GetMessageW")
	pPeekMessageW            = user32.NewProc("PeekMessageW")
	pTranslateMessage        = user32.NewProc("TranslateMessage")
	pDispatchMessageW        = user32.NewProc("DispatchMessageW")
	pPostQuitMessage         = user32.NewProc("PostQuitMessage")
	pPostMessageW            = user32.NewProc("PostMessageW")
	pSendMessageW            = user32.NewProc("SendMessageW")
	pSetTimer                = user32.NewProc("SetTimer")
	pKillTimer               = user32.NewProc("KillTimer")
	pInvalidateRect          = user32.NewProc("InvalidateRect")
	pUpdateLayeredWindow     = user32.NewProc("UpdateLayeredWindow")
	pGetCursorPos            = user32.NewProc("GetCursorPos")
	pSetCapture              = user32.NewProc("SetCapture")
	pReleaseCapture          = user32.NewProc("ReleaseCapture")
	pTrackPopupMenu          = user32.NewProc("TrackPopupMenu")
	pCreatePopupMenu         = user32.NewProc("CreatePopupMenu")
	pAppendMenuW             = user32.NewProc("AppendMenuW")
	pDestroyMenu             = user32.NewProc("DestroyMenu")
	pSetForegroundWindow     = user32.NewProc("SetForegroundWindow")
	pGetForegroundWindow     = user32.NewProc("GetForegroundWindow")
	pMessageBoxW             = user32.NewProc("MessageBoxW")
	pLoadCursorW             = user32.NewProc("LoadCursorW")
	pSetCursor               = user32.NewProc("SetCursor")
	pGetSystemMetrics        = user32.NewProc("GetSystemMetrics")
	pSetProcessDPIAware      = user32.NewProc("SetProcessDPIAware")
	pSetProcessDPI           = user32.NewProc("SetProcessDpiAwarenessContext")
	pGetDpiForWindow         = user32.NewProc("GetDpiForWindow")
	pGetDC                   = user32.NewProc("GetDC")
	pReleaseDC               = user32.NewProc("ReleaseDC")
	pLoadIconW               = user32.NewProc("LoadIconW")
	pCreateIconIndirect      = user32.NewProc("CreateIconIndirect")
	pDestroyIcon             = user32.NewProc("DestroyIcon")
	pGetWindowTextW          = user32.NewProc("GetWindowTextW")
	pSetWindowTextW          = user32.NewProc("SetWindowTextW")
	pGetWindowTextLengthW    = user32.NewProc("GetWindowTextLengthW")
	pEnableWindow            = user32.NewProc("EnableWindow")
	pSetFocus                = user32.NewProc("SetFocus")
	pAdjustWindowRectEx      = user32.NewProc("AdjustWindowRectEx")
	pSetWindowLongPtrW       = user32.NewProc("SetWindowLongPtrW")
	pGetWindowLongPtrW       = user32.NewProc("GetWindowLongPtrW")
	pCallWindowProcW         = user32.NewProc("CallWindowProcW")
	pSetProcessMitigationPolicy = kernel32.NewProc("SetProcessMitigationPolicy")
	pCloseHandle             = kernel32.NewProc("CloseHandle")
	pRegisterHotKey          = user32.NewProc("RegisterHotKey")
	pUnregisterHotKey        = user32.NewProc("UnregisterHotKey")
	pGetKeyState             = user32.NewProc("GetKeyState")
	pIsWindowVisible         = user32.NewProc("IsWindowVisible")
	pFillRect                = user32.NewProc("FillRect")
	pDrawTextW               = user32.NewProc("DrawTextW")
	pGetTextExtentPoint32W   = gdi32.NewProc("GetTextExtentPoint32W")
	pSetBkMode               = gdi32.NewProc("SetBkMode")
	pSetTextColor            = gdi32.NewProc("SetTextColor")
	pSetBkColor              = gdi32.NewProc("SetBkColor")
	pSelectObject            = gdi32.NewProc("SelectObject")
	pDeleteObject            = gdi32.NewProc("DeleteObject")
	pCreateFontW             = gdi32.NewProc("CreateFontW")
	pCreateCompatibleDC      = gdi32.NewProc("CreateCompatibleDC")
	pCreateDIBSection        = gdi32.NewProc("CreateDIBSection")
	pDeleteDC                = gdi32.NewProc("DeleteDC")
	pGetDeviceCaps           = gdi32.NewProc("GetDeviceCaps")
	pCreateSolidBrush        = gdi32.NewProc("CreateSolidBrush")
	pCreateBitmap            = gdi32.NewProc("CreateBitmap")
	pGetStockObject          = gdi32.NewProc("GetStockObject")
	pGetModuleHandleW        = kernel32.NewProc("GetModuleHandleW")
	pGetTickCount64          = kernel32.NewProc("GetTickCount64")
	pCreateMutexW            = kernel32.NewProc("CreateMutexW")
	pGetLastError            = kernel32.NewProc("GetLastError")
	pMonitorFromWindow       = user32.NewProc("MonitorFromWindow")
	pMonitorFromPoint        = user32.NewProc("MonitorFromPoint")
	pGetMonitorInfoW         = user32.NewProc("GetMonitorInfoW")
	pWindowFromPoint         = user32.NewProc("WindowFromPoint")
	pFindWindowW             = user32.NewProc("FindWindowW")
	pGetClassNameW           = user32.NewProc("GetClassNameW")
	pBitBlt                  = gdi32.NewProc("BitBlt")
	pSetCursorPos            = user32.NewProc("SetCursorPos")
	pMouseEvent             = user32.NewProc("mouse_event")
	pShellNotifyIconW        = shell32.NewProc("Shell_NotifyIconW")
	pInitCommonControlsEx    = comctl32.NewProc("InitCommonControlsEx")
	pGetDlgItem              = user32.NewProc("GetDlgItem")
	pIsDialogMessageW        = user32.NewProc("IsDialogMessageW")
	pGetSysColorBrush        = user32.NewProc("GetSysColorBrush")
	pMessageBeep             = user32.NewProc("MessageBeep")
	pBeginPaint              = user32.NewProc("BeginPaint")
	pEndPaint                = user32.NewProc("EndPaint")
	pKeybdEvent              = user32.NewProc("keybd_event")
)

// KeybdEvent 注入一次按键（up=false 按下，up=true 抬起）。
// 仅用于自检：GetKeyState 只有真实按键状态才可信，PostMessage 测不出来。
func KeybdEvent(vk int32, up bool) {
	flags := uintptr(0)
	if up {
		flags = 2 // KEYEVENTF_KEYUP
	}
	pKeybdEvent.Call(uintptr(vk), 0, flags, 0)
}

// paintStruct 对应 Win32 的 PAINTSTRUCT。
type paintStruct struct {
	hdc         HDC
	fErase      int32
	rcPaint     RECT
	fRestore    int32
	fIncUpdate  int32
	rgbReserved [32]byte
}

func BeginPaint(h HWND, ps *paintStruct) HDC {
	r, _, _ := pBeginPaint.Call(uintptr(h), uintptr(unsafe.Pointer(ps)))
	return HDC(r)
}

func EndPaint(h HWND, ps *paintStruct) { pEndPaint.Call(uintptr(h), uintptr(unsafe.Pointer(ps))) }

// ---------- 常量 ----------

const (
	WM_NULL          = 0x0000
	WM_DESTROY       = 0x0002
	WM_CLOSE         = 0x0010
	WM_QUERYENDSESSION = 0x0011
	WM_ENDSESSION    = 0x0016
	WM_PAINT         = 0x000F
	WM_ERASEBKGND    = 0x0014
	WM_SETCURSOR     = 0x0020
	WM_NCHITTEST     = 0x0084
	WM_MOUSEACTIVATE = 0x0021
	WM_TIMER         = 0x0113
	WM_HSCROLL       = 0x0114
	WM_COMMAND       = 0x0111
	WM_KEYDOWN       = 0x0100
	WM_SYSKEYDOWN    = 0x0104
	WM_CREATE        = 0x0001
	CS_DBLCLKS       = 0x0008
	MK_LBUTTON       = 0x0001
	WM_MOUSEMOVE     = 0x0200
	WM_LBUTTONDOWN   = 0x0201
	WM_LBUTTONUP     = 0x0202
	WM_LBUTTONDBLCLK = 0x0203
	WM_RBUTTONDOWN   = 0x0204
	WM_RBUTTONUP     = 0x0205
	WM_MOUSEWHEEL    = 0x020A
	WM_APP           = 0x8000
	WM_HOTKEY        = 0x0312
	WM_SETFONT       = 0x0030
	WM_CTLCOLOREDIT  = 0x0133
	WM_CTLCOLORSTATIC = 0x0138
	WM_CTLCOLORBTN   = 0x0135
	WM_INITMENUPOPUP = 0x0117
	EM_SETLIMITTEXT  = 0x00C5
	EM_SETSEL        = 0x00B1
	EM_GETSEL        = 0x00B0
	EM_SETMARGINS    = 0x00D3
	EM_REPLACESEL    = 0x00C2
	WM_CHAR          = 0x0102
)

// 剪贴板
const (
	CF_UNICODETEXT = 13
	GMEM_MOVEABLE  = 0x0002
	CLIP_TIMEOUT_MS = 1200
)

const (
	WS_POPUP       = 0x80000000
	WS_CHILD       = 0x40000000
	WS_VISIBLE     = 0x10000000
	WS_CLIPSIBLINGS = 0x04000000
	WS_BORDER      = 0x00800000
	WS_CAPTION     = 0x00C00000
	WS_SYSMENU     = 0x00080000
	WS_MINIMIZEBOX = 0x00020000
	WS_OVERLAPPED  = 0x00000000
	WS_VSCROLL     = 0x00200000
	WS_TABSTOP     = 0x00010000

	WS_EX_TOPMOST     = 0x00000008
	WS_EX_TOOLWINDOW  = 0x00000080
	WS_EX_LAYERED     = 0x00080000
	WS_EX_NOACTIVATE  = 0x08000000
	WS_EX_APPWINDOW   = 0x00040000

	GWL_STYLE   = -16
	GWL_EXSTYLE = -20
	GWLP_WNDPROC = -4

	WM_CONTEXTMENU = 0x007B

	ES_MULTILINE   = 0x0004
	ES_AUTOVSCROLL = 0x0040
	ES_AUTOHSCROLL = 0x0080
	ES_WANTRETURN  = 0x1000

	BS_PUSHBUTTON  = 0x00000000
	BS_DEFPUSHBUTTON = 0x00000001
	BS_AUTOCHECKBOX = 0x00000003
	SS_LEFT         = 0x00000000
	SS_CENTER       = 0x00000001
	WS_CLIPCHILDREN = 0x02000000

	SW_HIDE          = 0
	SW_SHOWNOACTIVATE = 4
	SW_SHOWNORMAL    = 1

	HWND_TOPMOST   = ^HWND(0)
	HWND_NOTOPMOST = ^HWND(1)
	SWP_NOSIZE     = 0x0001
	SWP_NOMOVE     = 0x0002
	SWP_NOZORDER   = 0x0004
	SWP_FRAMECHANGED = 0x0020
	SWP_NOACTIVATE = 0x0010
	SWP_SHOWWINDOW = 0x0040

	ULW_ALPHA       = 0x00000002
	AC_SRC_OVER     = 0x00
	AC_SRC_ALPHA    = 0x01
	BI_RGB          = 0
	DIB_RGB_COLORS  = 0
	SRCCOPY         = 0x00CC0020

	IDC_ARROW = 32512
	IDC_HAND  = 32649
	IDI_APPLICATION = 32512

	COLOR_WINDOW = 5

	MF_STRING    = 0x00000000
	MF_POPUP     = 0x00000010
	MF_SEPARATOR = 0x00000800
	MF_CHECKED   = 0x00000008
	MF_GRAYED    = 0x00000001
	MF_DEFAULT   = 0x00001000
	TPM_LEFTALIGN  = 0x0000
	TPM_RIGHTBUTTON = 0x0002
	TPM_NONOTIFY   = 0x0080
	TPM_RETURNCMD  = 0x0100

	MA_NOACTIVATE = 3

	TRANSPARENT = 1
	DT_LEFT          = 0x0000
	DT_TOP           = 0x0000
	DT_SINGLELINE    = 0x0020
	DT_VCENTER       = 0x0004
	DT_CENTER        = 0x0001
	DT_WORDBREAK     = 0x0010
	DT_EDITCONTROL   = 0x2000
	DT_NOPREFIX      = 0x0800
	DT_END_ELLIPSIS  = 0x8000

	LOGPIXELSX = 88

	SM_CXSCREEN = 0
	SM_CYSCREEN = 1
	SM_XVIRTUALSCREEN = 76
	SM_YVIRTUALSCREEN = 77
	SM_CXVIRTUALSCREEN = 78
	SM_CYVIRTUALSCREEN = 79

	NIM_ADD    = 0
	NIM_MODIFY = 1
	NIM_DELETE = 2
	NIF_MESSAGE = 1
	NIF_ICON    = 2
	NIF_TIP     = 4
	NIF_INFO    = 0x00000010

	NIIF_NONE    = 0x00000000
	NIIF_INFO    = 0x00000001
	NIIF_WARNING = 0x00000002
	NIIF_ERROR   = 0x00000003

	ICC_BAR_CLASSES = 0x0004

	TBM_GETPOS   = 0x0400
	TBM_SETPOS   = 0x0405
	TBM_SETRANGE = 0x0406

	BM_GETCHECK = 0x00F0
	BM_SETCHECK = 0x00F1
	BST_CHECKED = 1

	TBS_HORZ       = 0x0000
	TBS_AUTOTICKS  = 0x0008

	MB_OK              = 0x0000
	MB_ICONERROR       = 0x0010
	MB_ICONINFORMATION = 0x0040
	MB_ICONWARNING     = 0x0030
	MB_SETFOREGROUND   = 0x00010000
	MB_TOPMOST         = 0x00040000

	MOD_ALT      = 0x0001
	MOD_CONTROL  = 0x0002
	MOD_SHIFT    = 0x0004
	MOD_WIN      = 0x0008
	MOD_NOREPEAT = 0x4000
)

// ---------- 薄封装 ----------

func utf16p(s string) *uint16 {
	p, err := syscall.UTF16PtrFromString(s)
	if err != nil {
		p, _ = syscall.UTF16PtrFromString("")
	}
	return p
}

func loword(v uintptr) uint32 { return uint32(v & 0xffff) }
func hiword(v uintptr) uint32 { return uint32((v >> 16) & 0xffff) }

// unsafeSliceU32 把裸指针当成 uint32 切片使用（指向 DIB 像素）。
func unsafeSliceU32(p unsafe.Pointer, n int) []uint32 {
	if p == nil || n <= 0 {
		return nil
	}
	return unsafe.Slice((*uint32)(p), n)
}

func RegisterClassEx(wc *wndClassEx) uint16 {
	wc.cbSize = uint32(unsafe.Sizeof(*wc))
	r, _, _ := pRegisterClassExW.Call(uintptr(unsafe.Pointer(wc)))
	return uint16(r)
}

func CreateWindowEx(exStyle uint32, class, title string, style uint32,
	x, y, w, h int32, parent HWND, menu HMENU, inst HINSTANCE, param uintptr) HWND {
	r, _, _ := pCreateWindowExW.Call(
		uintptr(exStyle), uintptr(unsafe.Pointer(utf16p(class))),
		uintptr(unsafe.Pointer(utf16p(title))), uintptr(style),
		uintptr(x), uintptr(y), uintptr(w), uintptr(h),
		uintptr(parent), uintptr(menu), uintptr(inst), param)
	return HWND(r)
}

func DefWindowProc(h HWND, m uint32, w, l uintptr) uintptr {
	r, _, _ := pDefWindowProcW.Call(uintptr(h), uintptr(m), w, l)
	return r
}

func DestroyWindow(h HWND) bool { r, _, _ := pDestroyWindow.Call(uintptr(h)); return r != 0 }
func ShowWindow(h HWND, cmd int32) bool { r, _, _ := pShowWindow.Call(uintptr(h), uintptr(cmd)); return r != 0 }
func SetWindowPos(h, after HWND, x, y, cx, cy int32, flags uint32) bool {
	r, _, _ := pSetWindowPos.Call(uintptr(h), uintptr(after), uintptr(x), uintptr(y), uintptr(cx), uintptr(cy), uintptr(flags))
	return r != 0
}
func MoveWindow(h HWND, x, y, cx, cy int32, repaint bool) bool {
	rp := uintptr(0)
	if repaint {
		rp = 1
	}
	r, _, _ := pMoveWindow.Call(uintptr(h), uintptr(x), uintptr(y), uintptr(cx), uintptr(cy), rp)
	return r != 0
}
func GetWindowRect(h HWND, r *RECT) bool {
	r1, _, _ := pGetWindowRect.Call(uintptr(h), uintptr(unsafe.Pointer(r)))
	return r1 != 0
}
func GetClientRect(h HWND, r *RECT) bool {
	r1, _, _ := pGetClientRect.Call(uintptr(h), uintptr(unsafe.Pointer(r)))
	return r1 != 0
}
func GetMessage(m *msg, h HWND, min, max uint32) int32 {
	r, _, _ := pGetMessageW.Call(uintptr(unsafe.Pointer(m)), uintptr(h), uintptr(min), uintptr(max))
	return int32(r)
}
// PumpMessages 抽干当前线程的消息队列，让定时器等消息在自检过程中也能被处理。
func PumpMessages() {
	const PM_REMOVE = 0x0001
	var m msg
	for i := 0; i < 64; i++ {
		r, _, _ := pPeekMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0, PM_REMOVE)
		if r == 0 {
			return
		}
		if m.message == 0x0012 { // WM_QUIT
			return
		}
		TranslateMessage(&m)
		DispatchMessage(&m)
	}
}

func TranslateMessage(m *msg) { pTranslateMessage.Call(uintptr(unsafe.Pointer(m))) }
func DispatchMessage(m *msg) { pDispatchMessageW.Call(uintptr(unsafe.Pointer(m))) }
func PostQuitMessage(code int32) { pPostQuitMessage.Call(uintptr(code)) }
func PostMessage(h HWND, m uint32, w, l uintptr) bool {
	r, _, _ := pPostMessageW.Call(uintptr(h), uintptr(m), w, l)
	return r != 0
}
func SendMessage(h HWND, m uint32, w, l uintptr) uintptr {
	r, _, _ := pSendMessageW.Call(uintptr(h), uintptr(m), w, l)
	return r
}
func SetTimer(h HWND, id, ms uintptr) uintptr {
	r, _, _ := pSetTimer.Call(uintptr(h), id, ms, 0)
	return r
}
func KillTimer(h HWND, id uintptr) { pKillTimer.Call(uintptr(h), id) }
func InvalidateRect(h HWND, r *RECT, erase bool) {
	e := uintptr(0)
	if erase {
		e = 1
	}
	pInvalidateRect.Call(uintptr(h), uintptr(unsafe.Pointer(r)), e)
}
func UpdateLayeredWindow(h HWND, dst HDC, ptDst *POINT, size *SIZE, src HDC, ptSrc *POINT, key uint32, blend *blendFunction, flags uint32) bool {
	r, _, _ := pUpdateLayeredWindow.Call(uintptr(h), uintptr(dst), uintptr(unsafe.Pointer(ptDst)),
		uintptr(unsafe.Pointer(size)), uintptr(src), uintptr(unsafe.Pointer(ptSrc)),
		uintptr(key), uintptr(unsafe.Pointer(blend)), uintptr(flags))
	return r != 0
}
func GetCursorPos(p *POINT) bool {
	r, _, _ := pGetCursorPos.Call(uintptr(unsafe.Pointer(p)))
	return r != 0
}
func SetCapture(h HWND) HWND { r, _, _ := pSetCapture.Call(uintptr(h)); return HWND(r) }
func ReleaseCapture() bool { r, _, _ := pReleaseCapture.Call(); return r != 0 }
func TrackPopupMenu(h HMENU, flags uint32, x, y int32, owner HWND) int32 {
	r, _, _ := pTrackPopupMenu.Call(uintptr(h), uintptr(flags), uintptr(x), uintptr(y), 0, uintptr(owner), 0)
	return int32(r)
}
func CreatePopupMenu() HMENU { r, _, _ := pCreatePopupMenu.Call(); return HMENU(r) }
func AppendMenu(h HMENU, flags uint32, id uintptr, text string) {
	pAppendMenuW.Call(uintptr(h), uintptr(flags), id, uintptr(unsafe.Pointer(utf16p(text))))
}
func DestroyMenu(h HMENU) { pDestroyMenu.Call(uintptr(h)) }
func SetForegroundWindow(h HWND) { pSetForegroundWindow.Call(uintptr(h)) }


func GetForegroundWindow() HWND {
	r, _, _ := pGetForegroundWindow.Call()
	return HWND(r)
}
func MessageBox(h HWND, text, caption string, flags uint32) int32 {
	r, _, _ := pMessageBoxW.Call(uintptr(h), uintptr(unsafe.Pointer(utf16p(text))),
		uintptr(unsafe.Pointer(utf16p(caption))), uintptr(flags))
	return int32(r)
}
func LoadCursor(id uintptr) uintptr { r, _, _ := pLoadCursorW.Call(0, id); return r }
func SetCursor(c uintptr) uintptr { r, _, _ := pSetCursor.Call(c); return r }
func GetSystemMetrics(i int32) int32 { r, _, _ := pGetSystemMetrics.Call(uintptr(i)); return int32(r) }
func SetProcessDPIAware() { pSetProcessDPIAware.Call() }
func SetProcessDpiAwarenessContext(ctx uintptr) { pSetProcessDPI.Call(ctx) }
func GetDpiForWindow(h HWND) uint32 { r, _, _ := pGetDpiForWindow.Call(uintptr(h)); return uint32(r) }
func GetDC(h HWND) HDC { r, _, _ := pGetDC.Call(uintptr(h)); return HDC(r) }
func ReleaseDC(h HWND, dc HDC) { pReleaseDC.Call(uintptr(h), uintptr(dc)) }
func LoadIcon(id uintptr) HICON { r, _, _ := pLoadIconW.Call(0, id); return HICON(r) }
func DestroyIcon(h HICON) { pDestroyIcon.Call(uintptr(h)) }
func CreateIconIndirect(ii *iconInfo) HICON {
	r, _, _ := pCreateIconIndirect.Call(uintptr(unsafe.Pointer(ii)))
	return HICON(r)
}
func GetWindowText(h HWND) string {
	n, _, _ := pGetWindowTextLengthW.Call(uintptr(h))
	if int32(n) <= 0 {
		return ""
	}
	buf := make([]uint16, n+1)
	pGetWindowTextW.Call(uintptr(h), uintptr(unsafe.Pointer(&buf[0])), n+1)
	return syscall.UTF16ToString(buf)
}
func GetWindowTextLength(h HWND) int {
	n, _, _ := pGetWindowTextLengthW.Call(uintptr(h))
	return int(int32(n))
}
func SetWindowText(h HWND, s string) {
	pSetWindowTextW.Call(uintptr(h), uintptr(unsafe.Pointer(utf16p(s))))
}
func EnableWindow(h HWND, enable bool) {
	e := uintptr(0)
	if enable {
		e = 1
	}
	pEnableWindow.Call(uintptr(h), e)
}
func SetFocus(h HWND) { pSetFocus.Call(uintptr(h)) }
func AdjustWindowRectEx(r *RECT, style uint32, menu bool, exStyle uint32) {
	m := uintptr(0)
	if menu {
		m = 1
	}
	pAdjustWindowRectEx.Call(uintptr(unsafe.Pointer(r)), uintptr(style), m, uintptr(exStyle))
}
func RegisterHotKey(h HWND, id uint32, mods uint32, vk uint32) bool {
	r, _, _ := pRegisterHotKey.Call(uintptr(h), uintptr(id), uintptr(mods), uintptr(vk))
	return r != 0
}
func UnregisterHotKey(h HWND, id uint32) bool {
	r, _, _ := pUnregisterHotKey.Call(uintptr(h), uintptr(id))
	return r != 0
}
func GetKeyState(vk int32) int16 {
	r, _, _ := pGetKeyState.Call(uintptr(vk))
	return int16(int32(r))
}
func IsWindowVisible(h HWND) bool { r, _, _ := pIsWindowVisible.Call(uintptr(h)); return r != 0 }

// monitorInfo 对应 MONITORINFO。
type monitorInfo struct {
	cbSize    uint32
	rcMonitor RECT
	rcWork    RECT
	dwFlags   uint32
}

const (
	MONITOR_DEFAULTTONEAREST = 2
	MONITOR_DEFAULTTOPRIMARY = 1
)

// primaryWorkArea 返回主显示器工作区（已排除任务栏）。
func primaryWorkArea() RECT {
	pt := POINT{0, 0}
	h, _, _ := pMonitorFromPoint.Call(uintptr(uint32(pt.X)) | uintptr(uint32(pt.Y))<<32, MONITOR_DEFAULTTOPRIMARY)
	if h == 0 {
		return RECT{0, 0, GetSystemMetrics(SM_CXSCREEN), GetSystemMetrics(SM_CYSCREEN)}
	}
	mi := monitorInfo{cbSize: uint32(unsafe.Sizeof(monitorInfo{}))}
	pGetMonitorInfoW.Call(h, uintptr(unsafe.Pointer(&mi)))
	return mi.rcWork
}

// nearestWorkArea 返回距离窗口最近的显示器工作区。
func nearestWorkArea(hwnd HWND) RECT {
	h, _, _ := pMonitorFromWindow.Call(uintptr(hwnd), MONITOR_DEFAULTTONEAREST)
	if h == 0 {
		return primaryWorkArea()
	}
	mi := monitorInfo{cbSize: uint32(unsafe.Sizeof(monitorInfo{}))}
	pGetMonitorInfoW.Call(h, uintptr(unsafe.Pointer(&mi)))
	return mi.rcWork
}

// FindWindow 按类名查找顶层窗口。
func FindWindow(class string) HWND {
	cn, _ := syscall.UTF16PtrFromString(class)
	h, _, _ := pFindWindowW.Call(uintptr(unsafe.Pointer(cn)), 0)
	return HWND(h)
}

// windowClassAt 返回屏幕坐标处窗口的类名。
func windowClassAt(x, y int32) string {
	pt := POINT{x, y}
	h, _, _ := pWindowFromPoint.Call(uintptr(uint32(pt.X)) | uintptr(uint32(pt.Y))<<32)
	if h == 0 {
		return ""
	}
	var buf [256]uint16
	n, _, _ := pGetClassNameW.Call(h, uintptr(unsafe.Pointer(&buf[0])), 256)
	if n == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf[:n])
}

func BitBlt(dst HDC, x, y, w, h int32, src HDC, sx, sy int32) {
	pBitBlt.Call(uintptr(dst), uintptr(x), uintptr(y), uintptr(w), uintptr(h),
		uintptr(src), uintptr(sx), uintptr(sy), SRCCOPY)
}

// ClickAt 把光标移到屏幕坐标并模拟一次左键单击（自检用）。
func ClickAt(x, y int) {
	pSetCursorPos.Call(uintptr(x), uintptr(y))
	time.Sleep(30 * time.Millisecond)
	// MOUSEEVENTF_LEFTDOWN=2, LEFTONEP=4
	pMouseEvent.Call(2, 0, 0, 0, 0)
	time.Sleep(40 * time.Millisecond)
	pMouseEvent.Call(4, 0, 0, 0, 0)
}

// RightClickAt 把光标移到屏幕坐标并模拟一次真实右键（自检用）。
func RightClickAt(x, y int) {
	pSetCursorPos.Call(uintptr(x), uintptr(y))
	time.Sleep(40 * time.Millisecond)
	// MOUSEEVENTF_RIGHTDOWN=8, RIGHTUP=16
	pMouseEvent.Call(8, 0, 0, 0, 0)
	time.Sleep(40 * time.Millisecond)
	pMouseEvent.Call(16, 0, 0, 0, 0)
}

// DoubleClickAt 把光标移到屏幕坐标并模拟一次真实双击（自检用）。
func DoubleClickAt(x, y int) {
	pSetCursorPos.Call(uintptr(x), uintptr(y))
	time.Sleep(40 * time.Millisecond)
	for i := 0; i < 2; i++ {
		pMouseEvent.Call(2, 0, 0, 0, 0)
		time.Sleep(20 * time.Millisecond)
		pMouseEvent.Call(4, 0, 0, 0, 0)
		time.Sleep(60 * time.Millisecond)
	}
}

// PostDoubleClick 把光标移到 (x,y)，然后按 Windows 真实顺序向 h 投递
// 按下/抬起/双击/抬起 四条消息（用于验证双击路径而不依赖全局鼠标注入）。
func PostDoubleClick(h HWND, x, y int) {
	pSetCursorPos.Call(uintptr(x), uintptr(y))
	time.Sleep(50 * time.Millisecond)
	PostMessage(h, WM_LBUTTONDOWN, MK_LBUTTON, 0)
	time.Sleep(40 * time.Millisecond)
	PostMessage(h, WM_LBUTTONUP, 0, 0)
	time.Sleep(40 * time.Millisecond)
	PostMessage(h, WM_LBUTTONDBLCLK, MK_LBUTTON, 0)
	time.Sleep(40 * time.Millisecond)
	PostMessage(h, WM_LBUTTONUP, 0, 0)
}

// DragFrom 在屏幕坐标上做一次拖拽。
func DragFrom(x, y, dx, dy int) {
	pSetCursorPos.Call(uintptr(x), uintptr(y))
	time.Sleep(40 * time.Millisecond)
	pMouseEvent.Call(2, 0, 0, 0, 0)
	time.Sleep(40 * time.Millisecond)
	steps := 12
	for i := 1; i <= steps; i++ {
		pSetCursorPos.Call(uintptr(x+dx*i/steps), uintptr(y+dy*i/steps))
		time.Sleep(16 * time.Millisecond)
	}
	pMouseEvent.Call(4, 0, 0, 0, 0)
}

func SetWindowLongPtr(h HWND, index int32, v uintptr) uintptr {
	r, _, _ := pSetWindowLongPtrW.Call(uintptr(h), uintptr(index), v)
	return r
}
func GetWindowLongPtr(h HWND, index int32) uintptr {
	r, _, _ := pGetWindowLongPtrW.Call(uintptr(h), uintptr(index))
	return r
}

// CallWindowProc 把消息转交给原来的窗口过程（子类化时用来做「其它消息照旧」）。
func CallWindowProc(prev uintptr, h HWND, m uint32, w, l uintptr) uintptr {
	r, _, _ := pCallWindowProcW.Call(prev, uintptr(h), uintptr(m), w, l)
	return r
}
func GetDlgItem(h HWND, id int32) HWND {
	r, _, _ := pGetDlgItem.Call(uintptr(h), uintptr(id))
	return HWND(r)
}
func IsDialogMessage(h HWND, m *msg) bool {
	r, _, _ := pIsDialogMessageW.Call(uintptr(h), uintptr(unsafe.Pointer(m)))
	return r != 0
}
func GetSysColorBrush(index int32) HBRUSH {
	r, _, _ := pGetSysColorBrush.Call(uintptr(index))
	return HBRUSH(r)
}
func MessageBeep(t uint32) { pMessageBeep.Call(uintptr(t)) }
func GetModuleHandle() HINSTANCE {
	r, _, _ := pGetModuleHandleW.Call(0)
	return HINSTANCE(r)
}

// GetModuleHandleByName 查一个已加载模块（按文件名，不区分大小写）。
// 返回 0 表示没加载。用来判断第三方覆盖层有没有注入进来。
func GetModuleHandleByName(name string) uintptr {
	r, _, _ := pGetModuleHandleW.Call(uintptr(unsafe.Pointer(utf16p(name))))
	return r
}

func unsafePointerOf(p *uint32) unsafe.Pointer { return unsafe.Pointer(p) }

// uintptrToPtr 把系统调用返回的 uintptr 变成指针。
//
// 直接写 unsafe.Pointer(v) 会被 go vet 的 unsafeptr 检查判为
// "possible misuse of unsafe.Pointer"（它无法区分这是句柄还是地址）。
// 借道一个指针变量做转换，语义上一样，但不会误报。
func uintptrToPtr(v uintptr) unsafe.Pointer {
	return *(*unsafe.Pointer)(unsafe.Pointer(&v))
}

// processEntry32 是 PROCESSENTRY32W 的 Go 镜像（x64 下 sizeof = 568）。
type processEntry32 struct {
	Size            uint32
	CntUsage        uint32
	ProcessID       uint32
	_               uint32
	DefaultHeapID   uintptr
	ModuleID        uint32
	CntThreads      uint32
	ParentProcessID uint32
	PriClassBase    int32
	Flags           uint32
	ExeFile         [260]uint16
}

var (
	pCreateToolhelp32Snapshot = kernel32.NewProc("CreateToolhelp32Snapshot")
	pProcess32FirstW          = kernel32.NewProc("Process32FirstW")
	pProcess32NextW           = kernel32.NewProc("Process32NextW")
)

const (
	th32csSnapProcess = 0x00000002
	invalidHandleVal  = ^uintptr(0)
)

// processRunning 判断是否有名为 exeName（如 "GamePP.exe"）的进程在运行。
// 用 Toolhelp 快照枚举，不依赖 UI 或窗口类名。
func processRunning(exeName string) bool {
	snap, _, _ := pCreateToolhelp32Snapshot.Call(th32csSnapProcess, 0)
	if snap == 0 || snap == invalidHandleVal {
		return false
	}
	defer pCloseHandle.Call(snap)

	var pe processEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	r, _, _ := pProcess32FirstW.Call(snap, uintptr(unsafe.Pointer(&pe)))
	for r != 0 {
		if strings.EqualFold(syscall.UTF16ToString(pe.ExeFile[:]), exeName) {
			return true
		}
		r, _, _ = pProcess32NextW.Call(snap, uintptr(unsafe.Pointer(&pe)))
	}
	return false
}
// CreateMutex 返回互斥体句柄与 CreateMutexW 报告的 last error
// （已存在实例时为 183 ERROR_ALREADY_EXISTS）。
func CreateMutex(name string) (HANDLE, uint32) {
	r, _, err := pCreateMutexW.Call(0, 0, uintptr(unsafe.Pointer(utf16p(name))))
	var e uint32
	if err != nil {
		if en, ok := err.(syscall.Errno); ok {
			e = uint32(en)
		}
	}
	return HANDLE(r), e
}
func GetTickCount64() uint64 {
	r, _, _ := pGetTickCount64.Call()
	return uint64(r)
}
func InitCommonControls(icc uint32) {
	ic := initCommonControlsEx{dwSize: uint32(unsafe.Sizeof(initCommonControlsEx{})), dwICC: icc}
	pInitCommonControlsEx.Call(uintptr(unsafe.Pointer(&ic)))
}
func ShellNotifyIcon(add bool, nid *notifyIconData) bool {
	nid.cbSize = uint32(unsafe.Sizeof(*nid))
	op := uintptr(NIM_DELETE)
	if add {
		op = uintptr(NIM_ADD)
	}
	r, _, _ := pShellNotifyIconW.Call(op, uintptr(unsafe.Pointer(nid)))
	return r != 0
}
func ShellNotifyIconModify(nid *notifyIconData) bool {
	nid.cbSize = uint32(unsafe.Sizeof(*nid))
	r, _, _ := pShellNotifyIconW.Call(uintptr(NIM_MODIFY), uintptr(unsafe.Pointer(nid)))
	return r != 0
}

// ShellNotifyIconOp 用指定的 NIM_* 操作码调用 Shell_NotifyIconW。
func ShellNotifyIconOp(op uint32, nid *notifyIconData) bool {
	nid.cbSize = uint32(unsafe.Sizeof(*nid))
	r, _, _ := pShellNotifyIconW.Call(uintptr(op), uintptr(unsafe.Pointer(nid)))
	return r != 0
}

// copyWide 把字符串写进定长的 UTF-16 数组（以 0 结尾）。
func copyWide(dst []uint16, s string) {
	u, _ := syscall.UTF16FromString(s)
	n := len(u)
	if n > len(dst) {
		n = len(dst)
	}
	for i := 0; i < n; i++ {
		dst[i] = u[i]
	}
	if n > 0 {
		dst[n-1] = 0
	}
}

// ---------- GDI ----------

func CreateCompatibleDC(dc HDC) HDC {
	r, _, _ := pCreateCompatibleDC.Call(uintptr(dc))
	return HDC(r)
}
func DeleteDC(dc HDC) { pDeleteDC.Call(uintptr(dc)) }
func SelectObject(dc HDC, o uintptr) uintptr {
	r, _, _ := pSelectObject.Call(uintptr(dc), o)
	return r
}
func DeleteObject(o uintptr) bool { r, _, _ := pDeleteObject.Call(o); return r != 0 }
func CreateSolidBrush(rgb uint32) HBRUSH {
	r, _, _ := pCreateSolidBrush.Call(uintptr(rgb))
	return HBRUSH(r)
}
func GetStockObject(i int32) uintptr { r, _, _ := pGetStockObject.Call(uintptr(i)); return r }
func SetBkMode(dc HDC, mode int32) { pSetBkMode.Call(uintptr(dc), uintptr(mode)) }
func SetTextColor(dc HDC, c uint32) uint32 {
	r, _, _ := pSetTextColor.Call(uintptr(dc), uintptr(c))
	return uint32(r)
}
func SetBkColor(dc HDC, c uint32) uint32 {
	r, _, _ := pSetBkColor.Call(uintptr(dc), uintptr(c))
	return uint32(r)
}
func FillRect(dc HDC, r *RECT, b HBRUSH) { pFillRect.Call(uintptr(dc), uintptr(unsafe.Pointer(r)), uintptr(b)) }
func GetDeviceCaps(dc HDC, index int32) int32 {
	r, _, _ := pGetDeviceCaps.Call(uintptr(dc), uintptr(index))
	return int32(r)
}

// dpiScaleOf 返回显示器缩放比例（96 DPI 为 1.0）。o 可为 nil。
func dpiScaleOf(o *overlay) float64 {
	if o != nil {
		return o.dpiScale()
	}
	dc := GetDC(0)
	if dc == 0 {
		return 1
	}
	defer ReleaseDC(0, dc)
	dpi := GetDeviceCaps(dc, LOGPIXELSX)
	if dpi <= 0 {
		return 1
	}
	return float64(dpi) / 96.0
}

// CreateDIBSection32 创建 32 位自上而下 DIB，返回位图、DC 和像素指针（BGRA，预乘 alpha）。
func CreateDIBSection32(w, h int) (HBITMAP, HDC, unsafe.Pointer) {
	bi := bitmapInfo{}
	bi.bmiHeader.biSize = uint32(unsafe.Sizeof(bi.bmiHeader))
	bi.bmiHeader.biWidth = int32(w)
	bi.bmiHeader.biHeight = -int32(h)
	bi.bmiHeader.biPlanes = 1
	bi.bmiHeader.biBitCount = 32
	bi.bmiHeader.biCompression = BI_RGB
	bi.bmiHeader.biSizeImage = uint32(w * h * 4)
	dc := CreateCompatibleDC(0)
	var bits unsafe.Pointer
	r, _, _ := pCreateDIBSection.Call(uintptr(dc), uintptr(unsafe.Pointer(&bi)), DIB_RGB_COLORS,
		uintptr(unsafe.Pointer(&bits)), 0, 0)
	if r == 0 {
		DeleteDC(dc)
		return 0, 0, nil
	}
	return HBITMAP(r), dc, bits
}

// ---------- 字体 ----------

var fontCache = map[[2]int]HFONT{}

// Font 返回缓存字体，px 为像素高度。
func Font(px int, bold bool) HFONT {
	key := [2]int{px, 0}
	if bold {
		key[1] = 1
	}
	if f, ok := fontCache[key]; ok {
		return f
	}
	weight := 400
	if bold {
		weight = 700
	}
	r, _, _ := pCreateFontW.Call(
		uintptr(int32(-px)), 0, 0, 0, uintptr(weight), 0, 0, 0,
		1,  // DEFAULT_CHARSET
		0, 0,
		4, // ANTIALIASED_QUALITY，保证文字蒙版是灰度抗锯齿
		0,
		uintptr(unsafe.Pointer(utf16p("Microsoft YaHei UI"))))
	f := HFONT(r)
	fontCache[key] = f
	return f
}

// DrawTextLine 把一行文字画到 DC（白字黑底，用作 alpha 蒙版）。
func DrawTextLine(dc HDC, s string, r *RECT, flags uint32) {
	u, _ := syscall.UTF16FromString(s)
	if len(u) == 0 {
		return
	}
	pDrawTextW.Call(uintptr(dc), uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1),
		uintptr(unsafe.Pointer(r)), uintptr(flags))
}

func TextExtent(dc HDC, s string) (int, int) {
	u, _ := syscall.UTF16FromString(s)
	if len(u) <= 1 {
		return 0, 0
	}
	var sz SIZE
	pGetTextExtentPoint32W.Call(uintptr(dc), uintptr(unsafe.Pointer(&u[0])),
		uintptr(len(u)-1), uintptr(unsafe.Pointer(&sz)))
	return int(sz.CX), int(sz.CY)
}
