package main

// 悬浮窗：分层窗口（UpdateLayeredWindow），支持拖拽、勾选、滚轮滚动列表、托盘菜单。

import (
	"math"
	"os"
	"syscall"
	"time"
	"unsafe"
)

const (
	panelClass = "SuspensionPanel"
	trayClass  = "SuspensionTray"

	WM_TRAYICON = WM_APP + 1
	WM_TOASTOFF = WM_APP + 2

	timerAnim = 1
	timerToast = 2

	// 由第二个进程转发过来的「打开设置」请求
	WM_OPEN_SETTINGS = WM_APP + 10

	// 设置进程保存完配置后，通知面板重载
	WM_RELOAD_CONFIG = WM_APP + 11

	// 自绘菜单选中后，把菜单 ID 投递给面板
	WM_MENU_COMMAND = WM_APP + 12

	// 托盘菜单选中后，把菜单 ID 投递给托盘窗口
	WM_TRAY_MENU = WM_APP + 13

	menuEdit     = 1001
	menuTopmost  = 1002
	menuHide     = 1003
	menuExit     = 1004
	menuOpacity  = 1010
	menuReset    = 1020
	menuShow     = 1030
	menuNewTask  = 1031
)

type overlay struct {
	store  *Store
	hwnd   HWND
	mask   *textMask
	memDC  HDC
	memBmp HBITMAP
	memPix []uint32
	memW   int
	memH   int

	opacity  float64
	scale    float64
	topmost  bool
	dark     bool

	// 动画
	anim   []float32
	target []float32
	animOn bool

	// 任务列表滚动（像素，已乘 scale）
	scroll    float32
	scrollMax float32

	// 拖拽与点击
	dragging  bool
	dragMoved bool
	dragStart POINT
	winStart  POINT
	pressRow  int
	pressChk  bool

	hoverRow int

	lastCursor uintptr

	trayAdded bool

	frameW, frameH int

	// 指针来源：真实鼠标或自检注入（游戏独占原始输入时 mouse_event 不可用）
	simMode bool
	simPtr  POINT

	// 用户主动退出标记：只有它为 true 时消息循环才真正结束进程
	quitRequested bool
}

func newOverlay(store *Store) *overlay {
	o := &overlay{store: store, pressRow: -1, hoverRow: -1, lastCursor: LoadCursor(0)}
	cfg := store.Get()
	o.opacity = cfg.Opacity
	o.scale = cfg.Scale
	o.topmost = cfg.Topmost
	o.dark = cfg.Dark
	o.resetAnim(cfg)
	return o
}

func (o *overlay) resetAnim(cfg Config) {
	o.anim = make([]float32, len(cfg.Tasks))
	o.target = make([]float32, len(cfg.Tasks))
	for i, t := range cfg.Tasks {
		v := float32(0)
		if t.Done {
			v = 1
		}
		o.anim[i] = v
		o.target[i] = v
	}
}

func (o *overlay) dpiScale() float64 {
	dc := GetDC(0)
	defer ReleaseDC(0, dc)
	dpi := GetDeviceCaps(dc, LOGPIXELSX)
	if dpi <= 0 {
		return 1
	}
	return float64(dpi) / 96.0
}

func (o *overlay) effScale(cfg Config) float32 {
	return float32(o.dpiScale() * cfg.Scale)
}

func (o *overlay) create(inst HINSTANCE) bool {
	wc := wndClassEx{
		style:         CS_DBLCLKS,
		lpfnWndProc:   syscall.NewCallback(panelProc),
		hInstance:     inst,
		hCursor:       LoadCursor(IDC_HAND),
		lpszClassName: utf16p(panelClass),
	}
	if RegisterClassEx(&wc) == 0 {
		return false
	}
	style := uint32(WS_POPUP | WS_CLIPSIBLINGS)
	ex := uint32(WS_EX_LAYERED | WS_EX_TOOLWINDOW | WS_EX_NOACTIVATE)
	// 直接在建窗时带上 WS_EX_TOPMOST：实测部分环境下事后用 SetWindowPos 置顶
	// 会被系统忽略（返回成功但扩展样式里没有 TOPMOST 位），建窗时指定最可靠。
	if o.store.Get().Topmost {
		ex |= WS_EX_TOPMOST
	}
	o.hwnd = CreateWindowEx(ex, panelClass, "Suspension", style, 0, 0, 10, 10, 0, 0, inst, 0)
	if o.hwnd == 0 {
		return false
	}
	o.applyLayout(true)
	o.syncZOrder()
	debugf("create hwnd=%v", uintptr(o.hwnd))
	return true
}

// applyLayout 重新计算尺寸、更新窗口位置并重绘。
func (o *overlay) applyLayout(move bool) {
	cfg := o.store.Get()
	scale := o.effScale(cfg)
	l := buildLayout(cfg, scale, o.scroll)
	o.scrollMax = l.MaxScroll
	if o.scroll > o.scrollMax {
		o.scroll = o.scrollMax
	}
	w := int(math.Ceil(float64(l.W)))
	h := int(math.Ceil(float64(l.H)))
	o.frameW, o.frameH = w, h

	var r RECT
	GetWindowRect(o.hwnd, &r)
	x, y := int(r.Left), int(r.Top)
	if move {
		wa := nearestWorkArea(o.hwnd)
		debugf("workarea L=%d T=%d R=%d B=%d screen=%dx%d",
			wa.Left, wa.Top, wa.Right, wa.Bottom,
			GetSystemMetrics(SM_CXSCREEN), GetSystemMetrics(SM_CYSCREEN))
		if cfg.X >= 0 && cfg.Y >= 0 {
			x, y = cfg.X, cfg.Y
		} else {
			x = int(wa.Right) - w - 48
			y = int(wa.Top) + 64
		}
		x, y = clampToScreen(x, y, w, h)
	}
	SetWindowPos(o.hwnd, 0, int32(x), int32(y), int32(w), int32(h), SWP_NOZORDER|SWP_NOACTIVATE)
	o.render()
	if move {
		o.savePos(x, y)
	}
}

func clampToScreen(x, y, w, h int) (int, int) {
	wa := primaryWorkArea()
	// 以主显示器为默认边界；如果窗口大部分落在别的显示器上，就按另一台算
	if x+w/2 > int(wa.Right) || x+w/2 < int(wa.Left) || y+h/2 > int(wa.Bottom) || y+h/2 < int(wa.Top) {
		if wa2 := allWorkAreaContaining(x+w/2, y+h/2); wa2 != nil {
			wa = *wa2
		}
	}
	if x+w > int(wa.Right)-8 {
		x = int(wa.Right) - w - 8
	}
	if y+h > int(wa.Bottom)-8 {
		y = int(wa.Bottom) - h - 8
	}
	if x < int(wa.Left)+8 {
		x = int(wa.Left) + 8
	}
	if y < int(wa.Top)+8 {
		y = int(wa.Top) + 8
	}
	return x, y
}

// allWorkAreaContaining 判断点是否在某显示器工作区里（只处理主显示器）。
func allWorkAreaContaining(x, y int) *RECT {
	wa := primaryWorkArea()
	if x >= int(wa.Left) && x < int(wa.Right) && y >= int(wa.Top) && y < int(wa.Bottom) {
		return &wa
	}
	return nil
}

func (o *overlay) savePos(x, y int) {
	_ = o.store.Update(func(c *Config) {
		c.X = x
		c.Y = y
	})
}

// reloadConfig 在设置进程保存后把磁盘上的配置读回来并重绘。
func (o *overlay) reloadConfig() {
	if err := o.store.Reload(); err != nil {
		logf("reloadConfig failed: %v", err)
		return
	}
	cfg := o.store.Get()
	o.opacity = cfg.Opacity
	o.scale = cfg.Scale
	o.topmost = cfg.Topmost
	o.dark = cfg.Dark
	o.resetAnim(cfg)
	o.applyLayout(false)
	o.syncZOrder()
	o.render()
	o.registerHotkeys()
	logf("config reloaded title=%q tasks=%d", cfg.Title, len(cfg.Tasks))
	// 用户要求：设置里点「保存」之后面板自动缩回托盘，
	// 不挡在游戏画面上；要看的时候点托盘图标或右键菜单「显示悬浮窗」。
	if cfg.HideAfterSave {
		if o.hwnd != 0 {
			ShowWindow(o.hwnd, SW_HIDE)
		}
		logf("panel hidden to tray after save")
	} else {
		o.toast("已保存 · " + cfg.progressLabel())
	}
}

// render 重绘并上传到分层窗口。
func (o *overlay) render() {
	cfg := o.store.Get()
	scale := o.effScale(cfg)

	l := buildLayout(cfg, scale, o.scroll)
	o.scrollMax = l.MaxScroll
	if o.scroll > o.scrollMax {
		o.scroll = o.scrollMax
	}
	w := int(math.Ceil(float64(l.W)))
	h := int(math.Ceil(float64(l.H)))
	if w != o.frameW || h != o.frameH {
		o.frameW, o.frameH = w, h
	}

	if o.mask == nil || o.mask.w < w || o.mask.h < h {
		if o.mask != nil {
			o.mask.free()
		}
		m, err := newTextMask(w, h)
		if err != nil {
			return
		}
		o.mask = m
	}
	// 清空上一个客户端的文字蒙版内容
	for i := range o.mask.pix {
		o.mask.pix[i] = 0
	}

	c := drawFrame(drawInput{
		Cfg:      cfg,
		HoverRow: o.hoverRow,
		Anim:     o.anim,
		Scale:    scale,
		Mask:     o.mask,
		Scroll:   o.scroll,
	})

	o.upload(c)
}

// resetMemDC 释放分层窗口位图缓存（重建窗口时用）。
func (o *overlay) resetMemDC() {
	if o.memBmp != 0 {
		DeleteObject(uintptr(o.memBmp))
		o.memBmp = 0
	}
	if o.memDC != 0 {
		DeleteDC(o.memDC)
		o.memDC = 0
	}
	o.memPix = nil
	o.memW, o.memH = 0, 0
}

// upload 把画布送进分层窗口。
func (o *overlay) upload(c *Canvas) {
	if o.memDC == 0 || o.memW != c.W || o.memH != c.H {
		if o.memBmp != 0 {
			DeleteObject(uintptr(o.memBmp))
			o.memBmp = 0
		}
		if o.memDC != 0 {
			DeleteDC(o.memDC)
			o.memDC = 0
		}
		bmp, dc, bits := CreateDIBSection32(c.W, c.H)
		if bmp == 0 || bits == nil {
			return
		}
		SelectObject(dc, uintptr(bmp))
		o.memBmp, o.memDC, o.memW, o.memH = bmp, dc, c.W, c.H
		o.memPix = unsafe.Slice((*uint32)(bits), c.W*c.H)
	}
	if o.memPix == nil {
		return
	}
	copy(o.memPix, c.Pix)
	if verbose {
		nz := 0
		maxA := uint32(0)
		for _, p := range c.Pix {
			if p>>24 != 0 {
				nz++
			}
			if p>>24 > maxA {
				maxA = p >> 24
			}
		}
		vlogf("canvas %dx%d nonzero-alpha=%d maxAlpha=%d px0=%08X", c.W, c.H, nz, maxA, c.Pix[0])
	}

	screenDC := GetDC(0)
	defer ReleaseDC(0, screenDC)

	var r RECT
	GetWindowRect(o.hwnd, &r)
	ptDst := POINT{r.Left, r.Top}
	sz := SIZE{int32(c.W), int32(c.H)}
	ptSrc := POINT{0, 0}
	alpha := byte(clamp01(float32(o.opacity)) * 255)
	blend := blendFunction{BlendOp: AC_SRC_OVER, SourceConstantAlpha: alpha, AlphaFormat: AC_SRC_ALPHA}
	ok := UpdateLayeredWindow(o.hwnd, screenDC, &ptDst, &sz, o.memDC, &ptSrc, 0, &blend, ULW_ALPHA)
	vlogf("upload w=%d h=%d at=%d,%d ok=%v err=%d", c.W, c.H, r.Left, r.Top, ok, winErr())
}

func winErr() uint32 {
	_, _, e := pGetLastError.Call()
	if e == nil {
		return 0
	}
	if en, ok := e.(syscall.Errno); ok {
		return uint32(en)
	}
	return 0
}

// syncZOrder 同步置顶状态。
func (o *overlay) syncZOrder() {
	cfg := o.store.Get()
	after := HWND_NOTOPMOST
	if cfg.Topmost {
		after = HWND_TOPMOST
	}
	ok := SetWindowPos(o.hwnd, after, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_NOACTIVATE)
	ex := GetWindowLongPtr(o.hwnd, GWL_EXSTYLE)
	debugf("syncZOrder topmost=%v after=%#x ok=%v exstyle=%#x topmostBit=%v",
		cfg.Topmost, uintptr(after), ok, ex, ex&WS_EX_TOPMOST != 0)
	// SetWindowPos 有时会被窗口管理器忽略（例如窗口刚创建、或前台进程抢 Z 序），
	// 这里再显式写一次扩展样式作为兜底，保证「置顶」真的生效。
	if cfg.Topmost && ex&WS_EX_TOPMOST == 0 {
		SetWindowLongPtr(o.hwnd, GWL_EXSTYLE, ex|WS_EX_TOPMOST)
		ex2 := GetWindowLongPtr(o.hwnd, GWL_EXSTYLE)
		debugf("syncZOrder fallback set exstyle=%#x topmostBit=%v", ex2, ex2&WS_EX_TOPMOST != 0)
	}
}

func (o *overlay) show(show bool) {
	if show {
		ShowWindow(o.hwnd, SW_SHOWNOACTIVATE)
		o.syncZOrder()
		o.render()
	} else {
		ShowWindow(o.hwnd, SW_HIDE)
	}
}

func (o *overlay) toggleRow(i int) {
	cfg := o.store.Get()
	if i < 0 || i >= len(cfg.Tasks) {
		return
	}
	_ = o.store.Update(func(c *Config) {
		if i < len(c.Tasks) {
			c.Tasks[i].Done = !c.Tasks[i].Done
			if c.Tasks[i].Done {
				// 记下完成时间，「最近三条」按它排序，回头补划也能正确跟随。
				c.Tasks[i].DoneAt = time.Now().Unix()
			} else {
				c.Tasks[i].DoneAt = 0
			}
		}
	})
	cfg = o.store.Get()
	if len(o.target) != len(cfg.Tasks) {
		o.resetAnim(cfg)
	}
	if i < len(o.target) {
		if cfg.Tasks[i].Done {
			o.target[i] = 1
		} else {
			o.target[i] = 0
		}
	}
	o.startAnim()
	o.render()
	if cfg.Tasks[i].Done {
		// 划线后自动上翻：让「最近完成的几条」整块落在可视区里，
		// 而不是只保证刚点的那一行露出来。
		o.ensureRowVisible(i)
	}
	o.toast(cfg.progressLabel())
}

func (cfg Config) progressLabel() string {
	done := 0
	for _, t := range cfg.Tasks {
		if t.Done {
			done++
		}
	}
	if len(cfg.Tasks) == 0 {
		return "0 / 0"
	}
	return itoa(done) + " / " + itoa(len(cfg.Tasks))
}

func (o *overlay) startAnim() {
	if o.animOn {
		return
	}
	o.animOn = true
	SetTimer(o.hwnd, timerAnim, 15)
}

func (o *overlay) tickAnim() {
	moving := false
	for i := range o.anim {
		if i >= len(o.target) {
			continue
		}
		d := o.target[i] - o.anim[i]
		if math.Abs(float64(d)) < 0.02 {
			o.anim[i] = o.target[i]
			continue
		}
		o.anim[i] += d * 0.35
		moving = true
	}
	o.render()
	if !moving && !o.animOnDone() {
		KillTimer(o.hwnd, timerAnim)
		o.animOn = false
	}
}

func (o *overlay) animOnDone() bool {
	for i := range o.anim {
		if i < len(o.target) && math.Abs(float64(o.target[i]-o.anim[i])) > 0.001 {
			return false
		}
	}
	return true
}

// ---------- 窗口过程 ----------

// panelProc 是注册给 Windows 的回调；guarded 保证回调里的 panic
// 不会直接把进程干掉（详见 debug.go:guarded）。
func panelProc(h HWND, m uint32, w, l uintptr) uintptr {
	return guarded("panelProc", func() uintptr { return panelProcInner(h, m, w, l) })
}

func panelProcInner(h HWND, m uint32, w, l uintptr) uintptr {
	o := instanceOf(h)
	if o == nil {
		return DefWindowProc(h, m, w, l)
	}
	switch m {
	case WM_MOUSEACTIVATE:
		return MA_NOACTIVATE
	case WM_CLOSE:
		// 关键：外部（任务管理器、游戏反作弊注入模块、别的程序 CloseWindow、Alt+F4 等）
		// 发来的关闭请求一律无视，面板继续可见。
		// 旧版把 WM_CLOSE 交给 DefWindowProc -> DestroyWindow -> PostQuitMessage，
		// 结果就是「打开过一会面板突然没了、进程也没了、日志里什么都没有」。
		// 真正的退出只走托盘/右键菜单里的「退出」。
		logf("WINDOW_CLOSE ignored (external close request), panel stays visible")
		return 0
	case WM_QUERYENDSESSION:
		logf("WM_QUERYENDSESSION (system shutdown)")
		return 1
	case WM_ENDSESSION:
		if w != 0 {
			logf("WM_ENDSESSION: system is shutting down, exiting")
			o.quitRequested = true
			PostQuitMessage(0)
		}
		return 0
	case WM_LBUTTONDOWN:
		o.onLButtonDown(l)
		return 0
	case WM_LBUTTONUP:
		o.onLButtonUp(l)
		return 0
	// 外部编辑配置保存后通知面板重载（设置窗口跑在独立进程里）
	case WM_RELOAD_CONFIG:
		o.reloadConfig()
		return 0
	case WM_OPEN_SETTINGS:
		openSettings(o)
		return 0
	case WM_LBUTTONDBLCLK:
		// 双击任务行只当误触（单击已经切换过状态），双击标题/空白处才打开设置
		cx, cy := o.clientPoint(l)
		if row, _ := o.hitRow(cx, cy); row >= 0 {
			return 0
		}
		openSettings(o)
		return 0
	case WM_MOUSEMOVE:
		o.onMouseMove(l)
		return 0
	case WM_RBUTTONUP:
		o.showContextMenu()
		return 0
	case WM_MENU_COMMAND:
		o.handleMenu(uint32(w))
		return 0
	case WM_MOUSEWHEEL:
		// 滚轮 = 滚动任务列表（不再用来调透明度）
		delta := float32(int16(hiword(w))) / 120
		o.scrollBy(-delta * 46 * float32(o.effScale(o.store.Get())))
		return 0
	case WM_HOTKEY:
		o.handleHotkey(uint32(w))
		return 0
	case WM_TIMER:
		switch w {
		case timerAnim:
			o.tickAnim()
		}
		return 0
	case WM_DESTROY:
		PostQuitMessage(0)
		return 0
	}
	return DefWindowProc(h, m, w, l)
}

func (o *overlay) hitRow(x, y float32) (int, bool) {
	cfg := o.store.Get()
	l := buildLayout(cfg, o.effScale(cfg), o.scroll)
	if y < l.BodyTop || y > l.BodyTop+l.BodyH {
		return -1, false
	}
	for _, row := range l.Rows {
		if row.Rect.In(x, y) {
			return row.Index, row.Check.In(x, y)
		}
	}
	return -1, false
}

// scrollBy 滚动任务列表。
func (o *overlay) scrollBy(delta float32) {
	if o.scrollMax <= 0 {
		return
	}
	o.scroll += delta
	if o.scroll < 0 {
		o.scroll = 0
	}
	if o.scroll > o.scrollMax {
		o.scroll = o.scrollMax
	}
	o.render()
}

// ensureRowVisible 让第 i 行以及「最近划掉的几条」整块出现在可视区内；
// 需要时把列表往上翻（用户说的「划线后自动上翻」）。
//
// 之所以不只保证第 i 行可见：面板只认最近 MaxStrikes 条删除线，
// 如果那几条分散在可视区之外，用户划掉一条后看到的仍然是空白，
// 所以这里把它们当成一个整体来对齐。
func (o *overlay) ensureRowVisible(i int) {
	cfg := o.store.Get()
	l := buildLayout(cfg, o.effScale(cfg), o.scroll)

	// 需要同屏的行：刚完成的这条 + 最近完成的其余几条。
	want := map[int]bool{i: true}
	for _, k := range cfg.recentStrikes() {
		want[k] = true
	}

	var minTop, maxBottom float32
	found := false
	var selfTop, selfBottom float32
	for _, row := range l.Rows {
		if row.Index == i {
			selfTop, selfBottom = row.Rect.Y, row.Rect.Y+row.Rect.H
		}
		if !want[row.Index] {
			continue
		}
		top, bottom := row.Rect.Y, row.Rect.Y+row.Rect.H
		if !found {
			minTop, maxBottom = top, bottom
			found = true
		} else {
			minTop = minF(minTop, top)
			maxBottom = maxF(maxBottom, bottom)
		}
	}
	if !found {
		return
	}

	viewTop := l.BodyTop
	viewBottom := l.BodyTop + l.BodyH

	// 这几条本身比可视区还高时（超长任务），退化成只对齐刚完成的那条。
	if maxBottom-minTop > l.BodyH-2 {
		minTop, maxBottom = selfTop, selfBottom
	}

	if maxBottom > viewBottom {
		o.scroll += maxBottom - viewBottom + 2
	} else if minTop < viewTop {
		o.scroll -= viewTop - minTop + 2
	}
	if o.scroll < 0 {
		o.scroll = 0
	}
	if o.scroll > o.scrollMax {
		o.scroll = o.scrollMax
	}
	o.render()
}

// pointer 返回当前指针位置：真实鼠标，或自检注入的坐标。
func (o *overlay) pointer() POINT {
	if o.simMode {
		return o.simPtr
	}
	var p POINT
	GetCursorPos(&p)
	return p
}

func (o *overlay) clientPoint(l uintptr) (float32, float32) {
	// 鼠标消息的 lParam 里本来就是客户区坐标，直接用它最准：
	// 用 GetCursorPos 反推在光标已经移开时（例如双击的第二下）会算错。
	if l != 0 {
		return float32(int16(loword(l))), float32(int16(hiword(l)))
	}
	p := o.pointer()
	var r RECT
	GetWindowRect(o.hwnd, &r)
	return float32(p.X - r.Left), float32(p.Y - r.Top)
}

func (o *overlay) onLButtonDown(l uintptr) {
	p := o.pointer()
	var r RECT
	GetWindowRect(o.hwnd, &r)
	cx := float32(p.X - r.Left)
	cy := float32(p.Y - r.Top)
	o.pressRow, o.pressChk = o.hitRow(cx, cy)
	debugf("lbuttondown cursor=%d,%d client=%.0f,%.0f row=%d", p.X, p.Y, cx, cy, o.pressRow)
	o.dragging = true
	o.dragMoved = false
	o.dragStart = p
	o.winStart = POINT{r.Left, r.Top}
	SetCapture(o.hwnd)
}

func (o *overlay) onLButtonUp(l uintptr) {
	if !o.dragging {
		return
	}
	o.dragging = false
	ReleaseCapture()
	if o.dragMoved {
		var r RECT
		GetWindowRect(o.hwnd, &r)
		o.savePos(int(r.Left), int(r.Top))
		o.pressRow = -1
		return
	}
	if o.pressRow >= 0 {
		o.toggleRow(o.pressRow)
	}
	o.pressRow = -1
}

func (o *overlay) onMouseMove(l uintptr) {
	cfg := o.store.Get()
	if o.dragging {
		p := o.pointer()
		dx := p.X - o.dragStart.X
		dy := p.Y - o.dragStart.Y
		if !o.dragMoved && (absInt(int(dx)) > 3 || absInt(int(dy)) > 3) {
			o.dragMoved = true
		}
		if o.dragMoved {
			w, h := o.frameW, o.frameH
			x, y := clampToScreen(int(o.winStart.X+dx), int(o.winStart.Y+dy), w, h)
			SetWindowPos(o.hwnd, 0, int32(x), int32(y), 0, 0, SWP_NOSIZE|SWP_NOZORDER|SWP_NOACTIVATE)
			// 拖动时悬停高亮先清掉
			if o.hoverRow != -1 {
				o.hoverRow = -1
				o.render()
			}
		}
		return
	}
	cx, cy := o.clientPoint(l)
	row, _ := o.hitRow(cx, cy)
	if row != o.hoverRow {
		o.hoverRow = row
		o.render()
	}
	_ = cfg
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func (o *overlay) adjustOpacity(delta float64) {
	o.opacity += delta
	if o.opacity < 0.2 {
		o.opacity = 0.2
	}
	if o.opacity > 1 {
		o.opacity = 1
	}
	_ = o.store.Update(func(c *Config) { c.Opacity = o.opacity })
	o.render()
	o.toast("透明度 " + itoa(int(math.Round(o.opacity*100))) + "%")
}

// ---------- 菜单 ----------

// showContextMenu 弹出右键菜单。
//
// 这里刻意**不用** Win32 的 TrackPopupMenu：它会进入嵌套的模态消息循环，
// 在那个循环里 Windows 会重新回调我们的窗口过程，Go 的 syscall 回调被这样
// 重入会直接崩（实测 0xC0000005，进程秒退）。改用自绘菜单（menu.go）。
func (o *overlay) showContextMenu() {
	cfg := o.store.Get()
	items := []menuItem{
		{Label: "编辑内容…", ID: menuEdit},
		{Label: "添加任务…", ID: menuNewTask},
		{Separator: true},
		{Label: "窗口置顶", ID: menuTopmost, Checked: cfg.Topmost},
		{Label: "重置透明度为 92%", ID: menuOpacity},
		{Label: "清除全部删除线", ID: menuReset},
		{Separator: true},
		{Label: "隐藏到托盘", ID: menuHide},
		{Label: "退出", ID: menuExit, Danger: true},
	}
	var p POINT
	GetCursorPos(&p)
	showMenu(items, p.X, p.Y, o.hwnd, WM_MENU_COMMAND)
}

func (o *overlay) handleMenu(id uint32) {
	switch id {
	case menuEdit, menuNewTask:
		openSettings(o)
	case menuTopmost:
		o.topmost = !o.topmost
		_ = o.store.Update(func(c *Config) { c.Topmost = o.topmost })
		o.syncZOrder()
	case menuOpacity:
		o.opacity = 0.92
		_ = o.store.Update(func(c *Config) { c.Opacity = 0.92 })
		o.render()
		o.toast("透明度 92%")
	case menuReset:
		_ = o.store.Update(func(c *Config) {
			for i := range c.Tasks {
				c.Tasks[i].Done = false
				c.Tasks[i].DoneAt = 0
			}
		})
		cfg := o.store.Get()
		o.resetAnim(cfg)
		o.render()
		o.toast("已清除删除线")
	case menuHide:
		o.show(false)
		trayBalloon("悬浮清单", "面板已收起。点这个图标可以重新打开设置。")
	case menuExit:
		o.quit()
	}
}

func (o *overlay) quit() {
	logf("quit requested by user (menu/tray)")
	o.quitRequested = true
	if o.mask != nil {
		o.mask.free()
	}
	o.resetMemDC()
	o.unregisterHotkeys()
	removeTray(o)
	DestroyWindow(o.hwnd)
	os.Exit(0)
}

// ---------- 实例映射 ----------

var instances = map[HWND]*overlay{}

func instanceOf(h HWND) *overlay { return instances[h] }

func (o *overlay) bind() { instances[o.hwnd] = o }
