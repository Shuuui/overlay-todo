package main

// 轻量提示气泡：一个独立的分层小窗口，几秒后淡出。

import (
	"math"
	"syscall"
)

const (
	toastClass     = "SuspensionToast"
	timerToastFade = 3
)

type toastState struct {
	hwnd  HWND
	memDC HDC
	memBmp HBITMAP
	memPix []uint32
	memW   int
	memH   int
	alpha float64
}

var toastInst *toastState

func (o *overlay) toast(msg string) {
	if msg == "" {
		return
	}
	cfg := o.store.Get()
	scale := o.effScale(cfg)
	px := int(math.Round(13 * float64(scale)))
	if px < 11 {
		px = 11
	}
	tw := int(measureText(msg, px, false))
	padX := int(math.Round(20 * float64(scale)))
	h := int(math.Round(34 * float64(scale)))
	w := tw + padX*2
	if w < 90 {
		w = 90
	}

	if toastInst == nil {
		inst := GetModuleHandle()
		wc := wndClassEx{
			lpfnWndProc:   syscall.NewCallback(toastProc),
			hInstance:     inst,
			lpszClassName: utf16p(toastClass),
		}
		RegisterClassEx(&wc)
		hw := CreateWindowEx(
			WS_EX_LAYERED|WS_EX_TOOLWINDOW|WS_EX_NOACTIVATE|WS_EX_TOPMOST,
			toastClass, "toast", WS_POPUP, 0, 0, 10, 10, 0, 0, inst, 0)
		if hw == 0 {
			return
		}
		toastInst = &toastState{hwnd: hw}
	}
	t := toastInst

	// 布局
	var wr RECT
	GetWindowRect(o.hwnd, &wr)
	x := int(wr.Left) + int(math.Round(10*float64(scale)))
	y := int(wr.Bottom) + int(math.Round(8*float64(scale)))
	x, y = clampToScreen(x, y, w, h)

	// 绘制
	c := NewCanvas(w, h)
	r := float32(8 * scale)
	c.FillRoundRect(0.5, 0.5, float32(w)-1, float32(h)-1, r, Hex(0x1B2029, 0.97))
	c.StrokeRoundRectSolid(0.5, 0.5, float32(w)-1, float32(h)-1, r, 1.2*float32(scale), Hex(0x4A9EFF, 0.55))

	m, err := newTextMask(w, h)
	if err == nil {
		tx := padX
		m.drawText(msg, Font(px, false), tx, 0, tw+4, h, DT_LEFT|DT_SINGLELINE|DT_VCENTER)
		m.composite(c, Hex(0xEAF1FA, 1), tx, 0, tw+4, h)
		m.free()
	}

	t.upload(c, x, y, 1)
	t.alpha = 1
	ShowWindow(t.hwnd, SW_SHOWNOACTIVATE)
	SetWindowPos(t.hwnd, HWND_TOPMOST, int32(x), int32(y), int32(w), int32(h), SWP_NOACTIVATE)
	SetTimer(t.hwnd, timerToastFade, 1600)
}

func (t *toastState) upload(c *Canvas, x, y int, alpha float64) {
	if t.memDC == 0 || t.memW != c.W || t.memH != c.H {
		if t.memBmp != 0 {
			DeleteObject(uintptr(t.memBmp))
			t.memBmp = 0
		}
		if t.memDC != 0 {
			DeleteDC(t.memDC)
			t.memDC = 0
		}
		bmp, dc, bits := CreateDIBSection32(c.W, c.H)
		if bmp == 0 || bits == nil {
			return
		}
		SelectObject(dc, uintptr(bmp))
		t.memBmp, t.memDC, t.memW, t.memH = bmp, dc, c.W, c.H
		t.memPix = unsafeSliceU32(bits, c.W*c.H)
	}
	if t.memPix == nil {
		return
	}
	copy(t.memPix, c.Pix)

	sdc := GetDC(0)
	defer ReleaseDC(0, sdc)
	ptDst := POINT{int32(x), int32(y)}
	sz := SIZE{int32(c.W), int32(c.H)}
	ptSrc := POINT{0, 0}
	blend := blendFunction{
		BlendOp:             AC_SRC_OVER,
		SourceConstantAlpha: byte(clamp01(float32(alpha)) * 255),
		AlphaFormat:         AC_SRC_ALPHA,
	}
	UpdateLayeredWindow(t.hwnd, sdc, &ptDst, &sz, t.memDC, &ptSrc, 0, &blend, ULW_ALPHA)
}

func toastProc(h HWND, m uint32, w, l uintptr) uintptr {
	return guarded("toastProc", func() uintptr { return toastProcInner(h, m, w, l) })
}

func toastProcInner(h HWND, m uint32, w, l uintptr) uintptr {
	switch m {
	case WM_TIMER:
		if toastInst == nil {
			return 0
		}
		toastInst.alpha -= 0.12
		if toastInst.alpha <= 0 {
			KillTimer(h, timerToastFade)
			ShowWindow(h, SW_HIDE)
			toastInst.alpha = 0
			return 0
		}
		// 用当前像素重新上传，只改整体 alpha
		if toastInst.memDC != 0 {
			sdc := GetDC(0)
			var r RECT
			GetWindowRect(h, &r)
			ptDst := POINT{r.Left, r.Top}
			sz := SIZE{int32(r.Right - r.Left), int32(r.Bottom - r.Top)}
			ptSrc := POINT{0, 0}
			blend := blendFunction{
				BlendOp:             AC_SRC_OVER,
				SourceConstantAlpha: byte(clamp01(float32(toastInst.alpha)) * 255),
				AlphaFormat:         AC_SRC_ALPHA,
			}
			UpdateLayeredWindow(h, sdc, &ptDst, &sz, toastInst.memDC, &ptSrc, 0, &blend, ULW_ALPHA)
			ReleaseDC(0, sdc)
		}
		return 0
	case WM_DESTROY:
		return 0
	}
	return DefWindowProc(h, m, w, l)
}

func destroyToast() {
	if toastInst == nil {
		return
	}
	if toastInst.memBmp != 0 {
		DeleteObject(uintptr(toastInst.memBmp))
	}
	if toastInst.memDC != 0 {
		DeleteDC(toastInst.memDC)
	}
	DestroyWindow(toastInst.hwnd)
	toastInst = nil
}
