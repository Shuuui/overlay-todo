package main

// 系统托盘图标：隐藏窗口后可从托盘恢复。

import (
	"syscall"
	"unsafe"
)

type tray struct {
	hwnd HWND
	icon HICON
	menu HMENU
	nid  notifyIconData
}

var theTray *tray

func (o *overlay) addTray() {
	if theTray != nil {
		return
	}
	inst := GetModuleHandle()
	wc := wndClassEx{
		lpfnWndProc:   syscall.NewCallback(trayProc),
		hInstance:     inst,
		lpszClassName: utf16p(trayClass),
	}
	RegisterClassEx(&wc)
	hw := CreateWindowEx(0, trayClass, "SuspensionTray", WS_POPUP, 0, 0, 0, 0, 0, 0, inst, 0)
	if hw == 0 {
		return
	}
	icon := makeAppIcon(int(o.effScale(o.store.Get()) * 32))
	if icon == 0 {
		icon = LoadIcon(IDI_APPLICATION)
	}
	t := &tray{hwnd: hw, icon: icon}
	t.nid.hWnd = hw
	t.nid.uID = 1
	t.nid.uFlags = NIF_MESSAGE | NIF_ICON | NIF_TIP
	t.nid.uCallbackMessage = WM_TRAYICON
	t.nid.hIcon = icon
	copyTip(&t.nid.szTip, "悬浮清单 · 单击打开设置")
	ShellNotifyIcon(true, &t.nid)
	// 注：试过在这里用 NIM_SETVERSION 切到 NOTIFYICON_VERSION_4，
	// 本机始终返回失败（结构体比 v2 多一个 hBalloonIcon 字段，Shell 校验 cbSize 较严）。
	// 老版本下 lParam 的低 16 位就是消息，trayProcInner 用 loword(l) 取，
	// 实测单击/双击/右键都能正常收到，所以不再折腾版本。
	theTray = t
}

// trayBalloon 弹一条托盘气泡。Windows 11 上气泡可能被系统折叠，
// 但它能保证用户至少看到一次「图标在这里」。
func trayBalloon(title, text string) {
	if theTray == nil {
		return
	}
	var n notifyIconData
	n.hWnd = theTray.nid.hWnd
	n.uID = theTray.nid.uID
	n.hIcon = theTray.nid.hIcon
	n.uFlags = NIF_INFO
	n.dwInfoFlags = NIIF_INFO
	copyWide(n.szInfoTitle[:], title)
	copyWide(n.szInfo[:], text)
	ShellNotifyIconOp(NIM_MODIFY, &n)
}

func copyTip(dst *[128]uint16, s string) {
	u, _ := syscall.UTF16FromString(s)
	n := len(u)
	if n > len(dst) {
		n = len(dst)
	}
	for i := 0; i < n; i++ {
		dst[i] = u[i]
	}
	dst[n-1] = 0
}

func trayProc(h HWND, m uint32, w, l uintptr) uintptr {
	return guarded("trayProc", func() uintptr { return trayProcInner(h, m, w, l) })
}

func trayProcInner(h HWND, m uint32, w, l uintptr) uintptr {
	switch m {
	case WM_TRAYICON:
		// lParam 的低 16 位是鼠标消息（老版本 notify icon 的约定，
		// 本机实测 NIM_SETVERSION 到 v4 始终失败，所以统一按老版本解析）。
		switch loword(l) {
		case WM_LBUTTONDBLCLK, WM_LBUTTONUP:
			// 用户要求：点托盘图标直接打开设置页，改完保存后自动缩回托盘。
			// 想重新看到面板走右键菜单里的「显示悬浮窗」。
			openSettingsFirst()
		case WM_RBUTTONUP, WM_CONTEXTMENU:
			showTrayMenu()
		}
		return 0
	case WM_TRAY_MENU:
		switch uint32(w) {
		case menuShow:
			restoreAll()
		case menuEdit:
			openSettingsFirst()
		case menuHide:
			hideAll()
		case menuExit:
			for _, o := range instances {
				o.quit()
			}
			osExit(0)
		}
		return 0
	case WM_DESTROY:
		return 0
	}
	return DefWindowProc(h, m, w, l)
}

func restoreAll() {
	for _, o := range instances {
		o.show(true)
	}
}

// openSettingsFirst 打开设置窗口。设置窗口跑在独立进程里，
// 不需要面板在屏幕上，所以这里不动面板的显示状态。
func openSettingsFirst() {
	for _, o := range instances {
		openSettings(o)
		return
	}
}

func hideAll() {
	for _, o := range instances {
		o.show(false)
	}
}

func showTrayMenu() {
	if theTray == nil {
		return
	}
	items := []menuItem{
		{Label: "显示悬浮窗", ID: menuShow},
		{Label: "编辑内容…", ID: menuEdit},
		{Label: "隐藏到托盘", ID: menuHide},
		{Separator: true},
		{Label: "退出", ID: menuExit, Danger: true},
	}
	var p POINT
	GetCursorPos(&p)
	// 注：这里同样不用 TrackPopupMenu（嵌套模态循环会让 Go 回调重入而崩溃），
	// 改成自绘菜单，选中后把 ID 投递给托盘窗口自己处理。
	showMenu(items, p.X, p.Y, theTray.hwnd, WM_TRAY_MENU)
}

func removeTray(o *overlay) {
	if theTray == nil {
		return
	}
	ShellNotifyIcon(false, &theTray.nid)
	if theTray.icon != 0 {
		DestroyIcon(theTray.icon)
	}
	DestroyWindow(theTray.hwnd)
	theTray = nil
}

// makeAppIcon 现场画一个程序图标：圆角方块 + 对勾。
func makeAppIcon(size int) HICON {
	if size < 8 {
		size = 8
	}
	c := NewCanvas(size, size)
	s := float32(size)
	// 底色渐变感的圆角块
	c.FillRoundRect(0, 0, s, s, s*0.24, Hex(0x1D232E, 1))
	c.StrokeRoundRect(0.5, 0.5, s-1, s-1, s*0.24, Hex(0x4A9EFF, 0.95), 9999, float32(size)/22)
	// 对勾
	cx, cy := s/2, s/2
	p0 := [2]float32{cx - s*0.26, cy + s*0.01}
	p1 := [2]float32{cx - s*0.06, cy + s*0.20}
	p2 := [2]float32{cx + s*0.27, cy - s*0.20}
	drawSegment(c, p0, p1, s*0.115, Hex(0x6FE39A, 1))
	drawSegment(c, p1, p2, s*0.115, Hex(0x6FE39A, 1))

	colorBmp, colorDC, bits := CreateDIBSection32(size, size)
	if colorBmp == 0 || bits == nil {
		return 0
	}
	defer DeleteDC(colorDC)
	copy(unsafeSliceU32(bits, size*size), c.Pix)

	maskBmp := createMaskBitmap(size, size)
	if maskBmp == 0 {
		DeleteObject(uintptr(colorBmp))
		return 0
	}
	ii := iconInfo{fIcon: 1, hbmMask: maskBmp, hbmColor: colorBmp}
	ic := CreateIconIndirect(&ii)
	DeleteObject(uintptr(maskBmp))
	DeleteObject(uintptr(colorBmp))
	return ic
}

func createMaskBitmap(w, h int) HBITMAP {
	r, _, _ := pCreateBitmap.Call(uintptr(w), uintptr(h), 1, 1, 0)
	return HBITMAP(r)
}

func osExit(code int) {
	// 未设置时直接退出进程
	syscall.Exit(code)
}

var _ = unsafe.Pointer(nil)
