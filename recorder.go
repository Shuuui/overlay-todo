package main

// 快捷键录制小窗。
//
// 需求是「快捷键需要支持自定义」。做法是弹一个极小的窗口，
// 标题写着「按下新的快捷键」，用户按什么就记什么。
//
// 为什么不用在主设置窗口里监听键盘：设置窗口里有一堆 EDIT 控件，
// 一旦在主窗口过程里拦截按键，正常的打字就被吃掉了。
// 独立小窗只负责录一次键，录完立即销毁，互不干扰。

import (
	"syscall"
)

type recorderWin struct {
	hwnd  HWND
	owner *settingsWin
	scale float32
	bg    HBRUSH
}

var currentRecorder *recorderWin

// openRecorder 打开录制小窗。
func openRecorder(parent *settingsWin) {
	if currentRecorder != nil {
		SetForegroundWindow(currentRecorder.hwnd)
		return
	}
	s := parent.scale
	cw := int(340 * s)
	ch := int(120 * s)

	inst := GetModuleHandle()
	// 背景刷成深色，省掉自己处理 WM_ERASEBKGND
	bg := CreateSolidBrush(0x202020)
	wc := wndClassEx{
		lpfnWndProc:   syscall.NewCallback(recorderProc),
		hInstance:     inst,
		hCursor:       LoadCursor(IDC_ARROW),
		hbrBackground: bg,
		lpszClassName: utf16p(recorderClass),
	}
	RegisterClassEx(&wc)

	style := uint32(WS_CAPTION | WS_SYSMENU | WS_POPUP)
	rect := RECT{0, 0, int32(cw), int32(ch)}
	AdjustWindowRectEx(&rect, style, false, 0)
	ww := rect.Right - rect.Left
	wh := rect.Bottom - rect.Top

	var pr RECT
	GetWindowRect(parent.hwnd, &pr)
	x := int(pr.Left) + (int(pr.Right-pr.Left)-int(ww))/2
	y := int(pr.Top) + (int(pr.Bottom-pr.Top)-int(wh))/2

	h := CreateWindowEx(WS_EX_TOPMOST, recorderClass, "按下新的快捷键", style,
		int32(x), int32(y), ww, wh, parent.hwnd, 0, inst, 0)
	if h == 0 {
		logf("recorder CreateWindowEx failed err=%d", winErr())
		DeleteObject(uintptr(bg))
		return
	}
	currentRecorder = &recorderWin{hwnd: h, owner: parent, scale: s, bg: bg}

	// 提示文字直接由父窗口自己画（不用 STATIC 子控件）：
	// STATIC 用系统默认白底，在深色小窗里非常刺眼，而且 WM_CTLCOLORSTATIC
	// 在不同 Windows 版本上对 SS_CENTER 的处理并不一致。自绘最稳。
	ShowWindow(h, SW_SHOWNORMAL)
	SetForegroundWindow(h)
	SetFocus(h)
	logf("hotkey recorder opened hwnd=%d", uintptr(h))
}

func recorderProc(h HWND, m uint32, w, l uintptr) uintptr {
	return guarded("recorderProc", func() uintptr { return recorderProcInner(h, m, w, l) })
}

func recorderProcInner(h HWND, m uint32, w, l uintptr) uintptr {
	switch m {
	case WM_KEYDOWN, WM_SYSKEYDOWN:
		vk := uint32(w)
		var mods uint32
		if GetKeyState(vkControl) < 0 {
			mods |= MOD_CONTROL
		}
		if GetKeyState(vkMenu) < 0 {
			mods |= MOD_ALT
		}
		if GetKeyState(vkShift) < 0 {
			mods |= MOD_SHIFT
		}
		if vk == vkEscape {
			closeRecorder()
			return 0
		}
		// 只按修饰键不算完整快捷键
		if vk == vkControl || vk == vkMenu || vk == vkShift || vk == 0x5B || vk == 0x5C {
			return 0
		}
		// 至少要有一个修饰键，否则会和普通打字冲突
		if mods == 0 {
			MessageBeep(0x00000030) // MB_ICONWARNING
			return 0
		}
		code := hotkeyCode(mods, vk)
		if op := currentRecorder; op != nil && op.owner != nil {
			op.owner.hotkey = code
			SetWindowText(GetDlgItem(op.owner.hwnd, idHotkey), hotkeyString(code))
			logf("hotkey recorded: %s (code=%#x)", hotkeyString(code), code)
		}
		closeRecorder()
		return 0

	case WM_CTLCOLORSTATIC:
		// 让提示文字跟着深色背景走，不然会是一块刺眼的白底
		dc := HDC(w)
		SetTextColor(dc, 0xE9E9E9)
		SetBkColor(dc, 0x202020)
		SetBkMode(dc, 1) // TRANSPARENT
		if r := currentRecorder; r != nil {
			return uintptr(r.bg)
		}
		return 0

	case WM_ERASEBKGND:
		// 背景交给 WM_PAINT 一次画完，避免闪烁
		return 1

	case WM_PAINT:
		var ps paintStruct
		dc := BeginPaint(h, &ps)
		r := currentRecorder
		if r != nil {
			var rc RECT
			GetClientRect(h, &rc)
			br := CreateSolidBrush(0x202020)
			FillRect(dc, &rc, br)
			DeleteObject(uintptr(br))

			SetBkMode(dc, 1) // TRANSPARENT
			SetTextColor(dc, 0xE9E9E9)
			prev := SelectObject(dc, uintptr(Font(int(15*r.scale), false)))
			tr := RECT{
				Left:   int32(10 * r.scale),
				Top:    int32(14 * r.scale),
				Right:  int32(330 * r.scale),
				Bottom: int32(96 * r.scale),
			}
			DrawTextLine(dc, "请直接按下想用的快捷键\r\n（需要含 Ctrl / Alt / Shift）", &tr, DT_CENTER|DT_WORDBREAK|DT_EDITCONTROL)
			SelectObject(dc, prev)
		}
		EndPaint(h, &ps)
		return 0

	case WM_CLOSE:
		closeRecorder()
		return 0

	case WM_DESTROY:
		if r := currentRecorder; r != nil {
			if r.bg != 0 {
				DeleteObject(uintptr(r.bg))
			}
			r.bg = 0
		}
		currentRecorder = nil
		return 0
	}
	return DefWindowProc(h, m, w, l)
}

func closeRecorder() {
	if currentRecorder == nil {
		return
	}
	h := currentRecorder.hwnd
	currentRecorder = nil
	DestroyWindow(h)
}
