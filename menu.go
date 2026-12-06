package main

// 自绘弹层菜单。
//
// 为什么不用 TrackPopupMenu：
// TrackPopupMenu 会进入 Win32 的**嵌套模态消息循环**，在这个循环里 Windows
// 会同步地再次回调我们用 syscall.NewCallback 注册的窗口过程。Go 的 callback
// 被这样重入是危险路径 —— 实测在本机上会直接触发原生访问违例（0xC0000005），
// 进程瞬间消失，连 Go 的 recover/guarded 都拦不住（因为我们根本没回到 Go 代码，
// 是运行时在回调里踩了内存）。
//
// 所以这里用普通窗口 + 自己画的方式实现菜单：没有嵌套模态循环，
// 事件全部走正常消息分发，崩溃风险归零，视觉风格也能和面板统一。

import (
	"math"
	"syscall"
)

const (
	menuClass     = "SuspensionMenu"
	timerMenuTick = 1
)

// menuItem 是一行菜单项；Separator 为 true 时其它字段忽略。
type menuItem struct {
	Label     string
	ID        uint32
	Checked   bool
	Danger    bool
	Separator bool
}

type menuRow struct {
	item menuItem
	top  float32
	h    float32
}

type menuState struct {
	hwnd   HWND
	memDC  HDC
	memBmp HBITMAP
	memPix []uint32
	memW   int
	memH   int

	rows    []menuRow
	hover   int
	target  HWND // 选中后把 ID 投递给谁
	msg     uint32
	scale   float32
	width   float32
	height  float32
	mx, my  int     // 菜单左上角的屏幕坐标（自己记着，比 GetWindowRect 可靠）
	pending *Canvas // 本帧画布，upload 后丢弃
}

var theMenu *menuState

// showMenu 在屏幕坐标 (x, y) 处弹出菜单；选中后向 target 投递 msg，wParam 为菜单 ID。
func showMenu(items []menuItem, x, y int32, target HWND, msg uint32) {
	s := float32(dpiScaleOf(nil))
	if s < 1 {
		s = 1
	}
	m := theMenu
	if m == nil {
		inst := GetModuleHandle()
		wc := wndClassEx{
			lpfnWndProc:   syscall.NewCallback(menuProc),
			hInstance:     inst,
			hCursor:       LoadCursor(IDC_ARROW),
			lpszClassName: utf16p(menuClass),
		}
		RegisterClassEx(&wc)
		hw := CreateWindowEx(
			WS_EX_LAYERED|WS_EX_TOOLWINDOW|WS_EX_NOACTIVATE|WS_EX_TOPMOST,
			menuClass, "menu", WS_POPUP, 0, 0, 10, 10, 0, 0, inst, 0)
		if hw == 0 {
			logf("menu create failed err=%d", winErr())
			return
		}
		m = &menuState{hwnd: hw}
		theMenu = m
	}
	m.target = target
	m.msg = msg
	m.scale = s
	m.hover = -1

	// 布局
	textPx := int(math.Round(14 * float64(s)))
	rowH := float32(math.Round(31 * float64(s)))
	sepH := float32(math.Round(9 * float64(s)))
	padX := float32(math.Round(14 * float64(s)))
	padY := float32(math.Round(6 * float64(s)))
	boxW := float32(math.Round(22 * float64(s)))
	textW := float32(0)
	for _, it := range items {
		if it.Separator {
			continue
		}
		if w := measureText(it.Label, textPx, false); w > textW {
			textW = w
		}
	}
	w := textW + boxW + padX*2 + float32(math.Round(10*float64(s)))

	m.rows = m.rows[:0]
	top := padY
	for _, it := range items {
		h := rowH
		if it.Separator {
			h = sepH
		}
		m.rows = append(m.rows, menuRow{item: it, top: top, h: h})
		top += h
	}
	h := top + padY
	m.width, m.height = w, h
	m.memW, m.memH = 0, 0 // 强制重建 DIB

	// 位置：夹到工作区里
	wa := primaryWorkArea()
	wx := int(x)
	wy := int(y)
	if wx+int(w) > int(wa.Right) {
		wx = int(wa.Right) - int(w) - 4
	}
	if wy+int(h) > int(wa.Bottom) {
		wy = int(y) - int(h) - 18
	}
	if wx < int(wa.Left) {
		wx = int(wa.Left)
	}
	if wy < int(wa.Top) {
		wy = int(wa.Top)
	}
	m.mx, m.my = wx, wy

	m.render(textPx)
	m.upload(wx, wy)

	ShowWindow(m.hwnd, SW_SHOWNOACTIVATE)
	SetWindowPos(m.hwnd, HWND_TOPMOST, int32(wx), int32(wy), int32(w), int32(h), SWP_NOACTIVATE)
	SetCapture(m.hwnd)
	SetTimer(m.hwnd, timerMenuTick, 1000)
	logf("menu shown at %d,%d %.0fx%.0f rows=%d", wx, wy, w, h, len(m.rows))
}

func (m *menuState) render(textPx int) {
	w, h := int(m.width), int(m.height)
	c := NewCanvas(w, h)
	s := m.scale
	r := float32(math.Round(10 * float64(s)))
	c.FillRoundRect(0.5, 0.5, float32(w)-1, float32(h)-1, r, Hex(0x1B2029, 0.985))
	c.StrokeRoundRectSolid(0.5, 0.5, float32(w)-1, float32(h)-1, r, 1.1*s, Hex(0xC9A227, 0.40))

	boxW := float32(math.Round(22 * float64(s)))
	padX := float32(math.Round(14 * float64(s)))
	inset := float32(math.Round(4 * float64(s)))

	mask, err := newTextMask(w, h)
	if err == nil {
		defer mask.free()
	}
	for i, row := range m.rows {
		it := row.item
		if it.Separator {
			y := float32(math.Round(float64(row.top + row.h/2)))
			c.FillRect(int(padX), int(y), w-int(padX)*2, 1, Hex(0xC9A227, 0.16))
			continue
		}
		if i == m.hover {
			c.FillRoundRect(inset, row.top+1*s, float32(w)-inset*2, row.h-2*s,
				float32(math.Round(6*float64(s))), Hex(0xFFFFFF, 0.075))
		}
		ty := int(row.top)
		th := int(row.h)
		// 勾选标记
		if it.Checked {
			cx := padX + boxW*0.34
			cy := row.top + row.h/2
			tick := 4.2 * s
			drawSegment(c, [2]float32{cx - tick, cy}, [2]float32{cx - tick*0.15, cy + tick*0.75}, 1.8*s, Hex(0x6FE39A, 1))
			drawSegment(c, [2]float32{cx - tick*0.15, cy + tick*0.75}, [2]float32{cx + tick, cy - tick*0.85}, 1.8*s, Hex(0x6FE39A, 1))
		}
		if mask != nil {
			col := Hex(0xE6ECF3, 1)
			if it.Danger {
				col = Hex(0xEE8B8B, 1)
			}
			tx := int(padX + boxW)
			tw := w - tx - int(padX)
			mask.drawText(it.Label, Font(textPx, false), tx, ty, tw, th, DT_LEFT|DT_SINGLELINE|DT_VCENTER)
			mask.composite(c, col, tx, ty, tw, th)
		}
	}
	m.pending = c
}

func (m *menuState) upload(x, y int) {
	c := m.pending
	if c == nil {
		return
	}
	if m.memDC == 0 || m.memW != c.W || m.memH != c.H {
		if m.memBmp != 0 {
			DeleteObject(uintptr(m.memBmp))
			m.memBmp = 0
		}
		if m.memDC != 0 {
			DeleteDC(m.memDC)
			m.memDC = 0
		}
		bmp, dc, bits := CreateDIBSection32(c.W, c.H)
		if bmp == 0 || bits == nil {
			return
		}
		SelectObject(dc, uintptr(bmp))
		m.memBmp, m.memDC, m.memW, m.memH = bmp, dc, c.W, c.H
		m.memPix = unsafeSliceU32(bits, c.W*c.H)
	}
	if m.memPix == nil {
		return
	}
	copy(m.memPix, c.Pix)

	sdc := GetDC(0)
	defer ReleaseDC(0, sdc)
	ptDst := POINT{int32(x), int32(y)}
	sz := SIZE{int32(c.W), int32(c.H)}
	ptSrc := POINT{0, 0}
	blend := blendFunction{
		BlendOp:             AC_SRC_OVER,
		SourceConstantAlpha: 255,
		AlphaFormat:         AC_SRC_ALPHA,
	}
	UpdateLayeredWindow(m.hwnd, sdc, &ptDst, &sz, m.memDC, &ptSrc, 0, &blend, ULW_ALPHA)
}

// hitRow 用窗口内坐标判断落在哪一行（分隔行返回 -1）。
func (m *menuState) hitRow(cx, cy float32) int {
	for i, row := range m.rows {
		if row.item.Separator {
			continue
		}
		if cy >= row.top && cy < row.top+row.h && cx >= 0 && cx < m.width {
			return i
		}
	}
	return -1
}

func hideMenu() {
	m := theMenu
	if m == nil {
		return
	}
	ReleaseCapture()
	KillTimer(m.hwnd, timerMenuTick)
	ShowWindow(m.hwnd, SW_HIDE)
	m.hover = -1
	m.pending = nil
}

// localPoint 返回指针在菜单窗口内的坐标。
// 鼠标消息的 lParam 里本来就是客户区坐标，优先用它；
// 只有 lParam 为 0（程序内部合成消息）时才退回 GetCursorPos 减 m.mx/m.my。
// 注意不能用 GetWindowRect：分层窗口上它对不上，实测会偏移。
func (m *menuState) localPoint(l uintptr) (float32, float32) {
	if l != 0 {
		x := int32(int16(uint16(l & 0xFFFF)))
		y := int32(int16(uint16((l >> 16) & 0xFFFF)))
		return float32(x), float32(y)
	}
	var p POINT
	GetCursorPos(&p)
	return float32(p.X - int32(m.mx)), float32(p.Y - int32(m.my))
}

func menuProc(h HWND, m uint32, w, l uintptr) uintptr {
	return guarded("menuProc", func() uintptr { return menuProcInner(h, m, w, l) })
}

func menuProcInner(h HWND, m uint32, w, l uintptr) uintptr {
	st := theMenu
	if st == nil {
		return DefWindowProc(h, m, w, l)
	}
	switch m {
	case WM_MOUSEMOVE:
		cx, cy := st.localPoint(l)
		row := st.hitRow(cx, cy)
		if row != st.hover {
			st.hover = row
			st.render(int(math.Round(14 * float64(st.scale))))
			st.upload(st.mx, st.my)
		}
		return 0
	case WM_LBUTTONDOWN:
		cx, cy := st.localPoint(l)
		inside := cx >= 0 && cy >= 0 && cx < st.width && cy < st.height
		row := -1
		if inside {
			row = st.hitRow(cx, cy)
		}
		target, msg := st.target, st.msg
		id := uint32(0)
		if row >= 0 {
			id = st.rows[row].item.ID
		}
		var cp POINT
		GetCursorPos(&cp)
		logf("menu click cursor=%d,%d origin=%d,%d cx=%d cy=%d inside=%v row=%d id=%d", cp.X, cp.Y, st.mx, st.my, int(cx), int(cy), inside, row, id)
		hideMenu()
		if id != 0 {
			// 回到正常消息分发里执行动作，避免在窗口过程里做重活
			ok := PostMessage(target, msg, uintptr(id), 0)
			logf("menu command posted id=%d to=%d ok=%v", id, uintptr(target), ok)
		}
		return 0
	case WM_RBUTTONDOWN:
		hideMenu()
		return 0
	case WM_TIMER:
		if w == timerMenuTick {
			var p POINT
			GetCursorPos(&p)
			if p.X < int32(st.mx) || p.X >= int32(st.mx)+int32(st.width) ||
				p.Y < int32(st.my) || p.Y >= int32(st.my)+int32(st.height) {
				hideMenu()
			}
		}
		return 0
	case WM_MOUSEWHEEL:
		return 0
	}
	return DefWindowProc(h, m, w, l)
}

func destroyMenu() {
	m := theMenu
	if m == nil {
		return
	}
	if m.memBmp != 0 {
		DeleteObject(uintptr(m.memBmp))
	}
	if m.memDC != 0 {
		DeleteDC(m.memDC)
	}
	DestroyWindow(m.hwnd)
	theMenu = nil
}
