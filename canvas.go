package main

// 纯 Go 的 2D 画布：输出预乘 alpha 的 BGRA 像素，用于 UpdateLayeredWindow。
// 形状用解析 SDF 抗锯齿绘制；文字用 GDI 画成灰度蒙版再合成，
// 这样中文能正常抗锯齿显示，又完全不需要 cgo。

import (
	"math"
	"syscall"
	"unsafe"
)

type RGBA struct {
	R, G, B, A float32
}

// Hex 由 0xRRGGBB 和透明度构造颜色。
func Hex(rgb24 uint32, a float32) RGBA {
	return RGBA{
		R: float32((rgb24>>16)&0xff) / 255,
		G: float32((rgb24>>8)&0xff) / 255,
		B: float32(rgb24&0xff) / 255,
		A: a,
	}
}

// WithA 返回改了透明度的副本。
func (c RGBA) WithA(a float32) RGBA {
	c.A *= a
	return c
}

type Canvas struct {
	W, H int
	Pix  []uint32 // 预乘 alpha，0xAARRGGBB（内存序 B,G,R,A）

	// 裁剪矩形：任务列表滚动时，超出行区域的像素必须被切掉。
	// 默认覆盖整块画布；SetClip/ResetClip 临时收紧。
	clipX0, clipY0, clipX1, clipY1 int
}

func NewCanvas(w, h int) *Canvas {
	c := &Canvas{W: w, H: h, Pix: make([]uint32, w*h)}
	c.ResetClip()
	return c
}

// SetClip 把后续绘制限制在矩形内（像素坐标，右/下边界不含）。
func (c *Canvas) SetClip(x, y, w, h int) {
	c.clipX0, c.clipY0 = x, y
	c.clipX1, c.clipY1 = x+w, y+h
}

// ResetClip 恢复整块画布可见。
func (c *Canvas) ResetClip() {
	c.clipX0, c.clipY0 = 0, 0
	c.clipX1, c.clipY1 = c.W, c.H
}

func (c *Canvas) Clear() {
	for i := range c.Pix {
		c.Pix[i] = 0
	}
}

func clamp01(v float32) float32 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// blend 以预乘方式把颜色混合到画布。
func (c *Canvas) blend(x, y int, col RGBA) {
	if x < 0 || y < 0 || x >= c.W || y >= c.H {
		return
	}
	if x < c.clipX0 || y < c.clipY0 || x >= c.clipX1 || y >= c.clipY1 {
		return
	}
	a := clamp01(col.A)
	if a <= 0 {
		return
	}
	i := y*c.W + x
	d := c.Pix[i]
	da := float32(d>>24) / 255
	dr := float32((d>>16)&0xff) / 255
	dg := float32((d>>8)&0xff) / 255
	db := float32(d&0xff) / 255

	na := a + da*(1-a)
	nr := col.R*a + dr*(1-a)
	ng := col.G*a + dg*(1-a)
	nb := col.B*a + db*(1-a)

	c.Pix[i] = packPremul(nr, ng, nb, na)
}

func packPremul(r, g, b, a float32) uint32 {
	ir := uint32(clamp01(r)*255 + 0.5)
	ig := uint32(clamp01(g)*255 + 0.5)
	ib := uint32(clamp01(b)*255 + 0.5)
	ia := uint32(clamp01(a)*255 + 0.5)
	return ia<<24 | ir<<16 | ig<<8 | ib
}

func sdRoundRect(px, py, cx, cy, hw, hh, r float32) float32 {
	qx := float32(math.Abs(float64(px - cx))) - (hw - r)
	qy := float32(math.Abs(float64(py - cy))) - (hh - r)
	ax := float32(0)
	if qx > 0 {
		ax = qx
	}
	ay := float32(0)
	if qy > 0 {
		ay = qy
	}
	mx := qx
	if qy > mx {
		mx = qy
	}
	if mx > 0 {
		mx = 0
	}
	return float32(math.Hypot(float64(ax), float64(ay))) + mx - r
}

// FillRoundRect 填充一个抗锯齿的圆角矩形（坐标为像素，像素中心在 x+0.5）。
func (c *Canvas) FillRoundRect(x, y, w, h, r float32, col RGBA) {
	if w <= 0 || h <= 0 {
		return
	}
	if r > w/2 {
		r = w / 2
	}
	if r > h/2 {
		r = h / 2
	}
	if r < 0 {
		r = 0
	}
	cx := x + w/2
	cy := y + h/2
	hw := w / 2
	hh := h / 2
	x0 := int(math.Floor(float64(x - 1)))
	y0 := int(math.Floor(float64(y - 1)))
	x1 := int(math.Ceil(float64(x + w + 1)))
	y1 := int(math.Ceil(float64(y + h + 1)))
	for py := y0; py < y1; py++ {
		for px := x0; px < x1; px++ {
			d := sdRoundRect(float32(px)+0.5, float32(py)+0.5, cx, cy, hw, hh, r)
			if d > 1 {
				continue
			}
			cov := clamp01(0.5 - d)
			if cov <= 0 {
				continue
			}
			cc := col
			cc.A = col.A * cov
			c.blend(px, py, cc)
		}
	}
}

// FillRect 填充轴对齐矩形。
func (c *Canvas) FillRect(x, y, w, h int, col RGBA) {
	for py := y; py < y+h; py++ {
		for px := x; px < x+w; px++ {
			c.blend(px, py, col)
		}
	}
}

// Shadow 在圆角矩形外侧画柔和阴影。
func (c *Canvas) Shadow(x, y, w, h, r, blur float32, col RGBA) {
	cx := x + w/2
	cy := y + h/2
	hw := w / 2
	hh := h / 2
	m := blur * 2.5
	x0 := int(math.Floor(float64(x - m)))
	y0 := int(math.Floor(float64(y - m)))
	x1 := int(math.Ceil(float64(x + w + m)))
	y1 := int(math.Ceil(float64(y + h + m)))
	for py := y0; py < y1; py++ {
		for px := x0; px < x1; px++ {
			d := sdRoundRect(float32(px)+0.5, float32(py)+0.5, cx, cy, hw, hh, r)
			if d < 0 {
				d = 0
			}
			if d > m {
				continue
			}
			t := 1 - d/m
			a := col.A * t * t
			if a <= 0.001 {
				continue
			}
			c.blend(px, py, RGBA{col.R, col.G, col.B, a})
		}
	}
}

// StrokeRoundRect 用点线沿圆角矩形轮廓描边（对应参考图那种虚线/点状边框）。
func (c *Canvas) StrokeRoundRect(x, y, w, h, r float32, col RGBA, dotEvery, dotR float32) {
	pts := roundRectPath(x, y, w, h, r, dotEvery)
	for _, p := range pts {
		c.FillRoundRect(p[0]-dotR, p[1]-dotR, dotR*2, dotR*2, dotR, col)
	}
}

// StrokeRoundRectSolid 用实线沿圆角矩形轮廓描边。
func (c *Canvas) StrokeRoundRectSolid(x, y, w, h, r, width float32, col RGBA) {
	hw := w / 2
	hh := h / 2
	cx := x + hw
	cy := y + hh
	half := width / 2
	x0 := int(math.Floor(float64(x - width)))
	y0 := int(math.Floor(float64(y - width)))
	x1 := int(math.Ceil(float64(x + w + width)))
	y1 := int(math.Ceil(float64(y + h + width)))
	for py := y0; py < y1; py++ {
		for px := x0; px < x1; px++ {
			d := sdRoundRect(float32(px)+0.5, float32(py)+0.5, cx, cy, hw, hh, r)
			cov := clamp01(half + 0.5 - float32(math.Abs(float64(d))))
			if cov <= 0 {
				continue
			}
			cc := col
			cc.A = col.A * cov
			c.blend(px, py, cc)
		}
	}
}

// roundRectPath 按弧长等距采样圆角矩形轮廓。
func roundRectPath(x, y, w, h, r, step float32) [][2]float32 {
	pts := make([][2]float32, 0, 256)
	if step <= 0.5 {
		step = 0.5
	}
	// 顺时针：上边、右上角、右边、右下角、下边、左下角、左边、左上角
	addLine := func(x0, y0, x1, y1 float32) {
		dx := x1 - x0
		dy := y1 - y0
		length := float32(math.Hypot(float64(dx), float64(dy)))
		if length == 0 {
			return
		}
		n := int(math.Round(float64(length / step)))
		if n < 1 {
			n = 1
		}
		for i := 0; i <= n; i++ {
			t := float32(i) / float32(n)
			pts = append(pts, [2]float32{x0 + dx*t, y0 + dy*t})
		}
	}
	addArc := func(cx, cy, a0, a1 float32) {
		length := float32(math.Abs(float64(a1-a0))) * r
		n := int(math.Round(float64(length / step)))
		if n < 1 {
			n = 1
		}
		for i := 0; i <= n; i++ {
			a := a0 + (a1-a0)*float32(i)/float32(n)
			pts = append(pts, [2]float32{cx + r*float32(math.Cos(float64(a))), cy + r*float32(math.Sin(float64(a)))})
		}
	}
	const pi = math.Pi
	addLine(x+r, y, x+w-r, y)
	addArc(x+w-r, y+r, -pi/2, 0)
	addLine(x+w, y+r, x+w, y+h-r)
	addArc(x+w-r, y+h-r, 0, pi/2)
	addLine(x+w-r, y+h, x+r, y+h)
	addArc(x+r, y+h-r, pi/2, pi)
	addLine(x, y+h-r, x, y+r)
	addArc(x+r, y+r, pi, 1.5*pi)
	return pts
}

// ---------- 文字（GDI 灰度蒙版） ----------

type textMask struct {
	w, h int
	dc   HDC
	bmp  HBITMAP
	old  uintptr
	pix  []uint32
}

func newTextMask(w, h int) (*textMask, error) {
	if w <= 0 || h <= 0 {
		return nil, syscall.EINVAL
	}
	bmp, dc, bits := CreateDIBSection32(w, h)
	if bmp == 0 || bits == nil {
		return nil, syscall.EINVAL
	}
	old := SelectObject(dc, uintptr(bmp))
	m := &textMask{w: w, h: h, dc: dc, bmp: bmp, old: old}
	m.pix = unsafe.Slice((*uint32)(bits), w*h)
	for i := range m.pix {
		m.pix[i] = 0
	}
	return m, nil
}

func (m *textMask) free() {
	if m == nil {
		return
	}
	if m.old != 0 {
		SelectObject(m.dc, m.old)
	}
	if m.bmp != 0 {
		DeleteObject(uintptr(m.bmp))
	}
	if m.dc != 0 {
		DeleteDC(m.dc)
	}
}

func (m *textMask) clearRect(x, y, w, h int) {
	if x < 0 {
		w += x
		x = 0
	}
	if y < 0 {
		h += y
		y = 0
	}
	if x+w > m.w {
		w = m.w - x
	}
	if y+h > m.h {
		h = m.h - y
	}
	if w <= 0 || h <= 0 {
		return
	}
	for py := y; py < y+h; py++ {
		row := m.pix[py*m.w : py*m.w+m.w]
		for px := x; px < x+w; px++ {
			row[px] = 0
		}
	}
}

// composite 把蒙版区域的灰度作为覆盖率，用 col 颜色合成到画布。
func (m *textMask) composite(c *Canvas, col RGBA, x, y, w, h int) {
	x0, y0 := x, y
	x1, y1 := x+w, y+h
	if x0 < 0 {
		x0 = 0
	}
	if y0 < 0 {
		y0 = 0
	}
	if x1 > m.w {
		x1 = m.w
	}
	if y1 > m.h {
		y1 = m.h
	}
	for py := y0; py < y1; py++ {
		row := m.pix[py*m.w : py*m.w+m.w]
		for px := x0; px < x1; px++ {
			cov := float32(row[px]&0xff) / 255
			if cov <= 0 {
				continue
			}
			cc := col
			cc.A = col.A * cov
			c.blend(px, py, cc)
		}
	}
}

// measure 返回文本宽高。
func (m *textMask) measure(s string, font HFONT) (int, int) {
	if s == "" {
		return 0, 0
	}
	old := SelectObject(m.dc, uintptr(font))
	w, h := TextExtent(m.dc, s)
	SelectObject(m.dc, old)
	return w, h
}

// drawText 在蒙版上画一段文字（白字黑底），返回实际占据的矩形。
func (m *textMask) drawText(s string, font HFONT, x, y, w, h int, flags uint32) {
	if s == "" || w <= 0 || h <= 0 {
		return
	}
	m.clearRect(x, y, w, h)
	oldF := SelectObject(m.dc, uintptr(font))
	SetBkMode(m.dc, TRANSPARENT)
	SetBkColor(m.dc, 0)
	SetTextColor(m.dc, 0xffffff)
	r := RECT{int32(x), int32(y), int32(x + w), int32(y + h)}
	DrawTextLine(m.dc, s, &r, flags|DT_NOPREFIX)
	SelectObject(m.dc, oldF)
}
