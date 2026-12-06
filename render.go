package main

// 悬浮窗的布局与绘制。

import (
	"math"
	"strings"
	"sync"
)

type Theme struct {
	Panel      RGBA
	Border     RGBA
	Title      RGBA
	Subtitle   RGBA
	Muted      RGBA
	Text       RGBA
	TextDone   RGBA
	Strike     RGBA
	PillBg     RGBA
	PillText   RGBA
	PillBorder RGBA
	HintPillBg RGBA
	Ring       RGBA
	RingHover  RGBA
	Accent     RGBA
	AccentText RGBA
	Divider    RGBA
	RowHover   RGBA
	Shadow     RGBA
	CheckMark  RGBA
}

func darkTheme(accent uint32) Theme {
	ac := Hex(accent, 1)
	return Theme{
		Panel:      Hex(0x15181E, 0.90),
		Border:     Hex(0xC9A227, 0.55),
		Title:      Hex(0xE9C469, 1),
		Subtitle:   Hex(0xF4F7FA, 1),
		Muted:      Hex(0x9DA7B5, 1),
		Text:       Hex(0xE6ECF3, 1),
		TextDone:   Hex(0x78828F, 1),
		Strike:     Hex(0x8B95A3, 0.95),
		PillBg:     Hex(0x1E2A20, 0.85),
		PillText:   Hex(0x9BE8AE, 1),
		PillBorder: Hex(0x5BBE78, 0.75),
		HintPillBg: Hex(0x232830, 0.95),
		Ring:       Hex(0x6C7787, 1),
		RingHover:  Hex(0xA9B6C6, 1),
		Accent:     ac,
		AccentText: Hex(0xFFFFFF, 1),
		Divider:    Hex(0xC9A227, 0.20),
		RowHover:   Hex(0xFFFFFF, 0.055),
		Shadow:     Hex(0x000000, 0.55),
		CheckMark:  Hex(0x0E1116, 1),
	}
}

func lightTheme(accent uint32) Theme {
	return Theme{
		Panel:      Hex(0xFBF9F4, 0.95),
		Border:     Hex(0xB8912F, 0.65),
		Title:      Hex(0x8A6A18, 1),
		Subtitle:   Hex(0x1E2630, 1),
		Muted:      Hex(0x6B7280, 1),
		Text:       Hex(0x232A33, 1),
		TextDone:   Hex(0x9AA1AB, 1),
		Strike:     Hex(0x8B93A0, 0.95),
		PillBg:     Hex(0xE3F3E6, 0.95),
		PillText:   Hex(0x1E7A3C, 1),
		PillBorder: Hex(0x59A86C, 0.8),
		HintPillBg: Hex(0xE9E5DA, 0.98),
		Ring:       Hex(0xA6ADB8, 1),
		RingHover:  Hex(0x6C7787, 1),
		Accent:     Hex(accent, 1),
		AccentText: Hex(0xFFFFFF, 1),
		Divider:    Hex(0xB8912F, 0.25),
		RowHover:   Hex(0x000000, 0.045),
		Shadow:     Hex(0x000000, 0.30),
		CheckMark:  Hex(0xFFFFFF, 1),
	}
}

type rectF struct{ X, Y, W, H float32 }

func (r rectF) In(x, y float32) bool {
	return x >= r.X && y >= r.Y && x <= r.X+r.W && y <= r.Y+r.H
}

type RowLayout struct {
	Index int
	Rect  rectF // 绝对画布坐标（已含滚动偏移）
	Check rectF
	TextX float32
	TextW float32
	Lines []string
	H     float32
}

type Layout struct {
	Scale     float32
	W, H      float32
	Pad       float32
	Header    rectF
	SubRow    rectF
	Title     string
	Subtitle  string
	Level     string
	LevelW    float32
	SubLevel  string
	SubPillOn bool
	Percent   string
	Pill      rectF
	SubPill   rectF
	DividerY  float32
	Rows      []RowLayout
	TextSize  float32
	RowH      float32
	BodyTop   float32
	Radius    float32

	// 滚动
	BodyH     float32 // 任务列表可视高度
	ContentH  float32 // 全部任务的总高度
	ScrollY   float32 // 当前滚动量（0 = 顶部）
	MaxScroll float32
	Scrollbar rectF // 轨道
	Thumb     rectF // 滑块
	HasScroll bool
}

const (
	baseTitleSize = 16.0
	baseSubSize   = 19.0
	baseTextSize  = 15.0
	basePad       = 16.0
)

// wrapText 按像素宽度把一行文字折成多行。中文按字断，英文尽量按空格断。
func wrapText(s string, px int, maxW float32) []string {
	if s == "" {
		return []string{""}
	}
	if maxW <= 0 {
		return []string{s}
	}
	var out []string
	var cur []rune
	curW := float32(0)
	runes := []rune(s)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		w := measureText(string(r), px, false)
		if curW+w > maxW && len(cur) > 0 {
			// 英文单词尽量整词换行：回退到最近的空格
			if r != ' ' && r != '\t' {
				cut := -1
				for j := len(cur) - 1; j >= 0 && j > len(cur)-24; j-- {
					if cur[j] == ' ' || cur[j] == '-' || cur[j] == '，' || cur[j] == '。' {
						cut = j
						break
					}
				}
				if cut > 0 && cut < len(cur)-1 {
					rest := append([]rune(nil), cur[cut+1:]...)
					cur = cur[:cut]
					out = append(out, string(cur))
					cur = rest
					curW = 0
					for _, rr := range cur {
						curW += measureText(string(rr), px, false)
					}
					cur = append(cur, r)
					curW += w
					continue
				}
			}
			out = append(out, string(cur))
			cur = cur[:0]
			curW = 0
			if r == ' ' || r == '\t' {
				continue
			}
		}
		cur = append(cur, r)
		curW += w
	}
	if len(cur) > 0 || len(out) == 0 {
		out = append(out, string(cur))
	}
	return out
}

// buildLayout 计算全部几何。scroll 是任务列表的滚动量（逻辑像素乘过 scale）。
func buildLayout(cfg Config, scale float32, scroll float32) *Layout {
	l := &Layout{Scale: scale}
	s := scale
	pad := float32(basePad * s)
	titleSize := float32(baseTitleSize * s)
	subSize := float32(baseSubSize * s)
	textSize := float32(baseTextSize * s)
	pillH := float32(21 * s)
	lineGap := float32(math.Round(float64(textSize * 1.38)))

	l.Pad = pad
	l.TextSize = textSize
	l.Radius = float32(12 * s)

	w := float32(cfg.Width) * s
	innerW := w - pad*2

	y := pad

	// 第一行：标题 / 等级 / 进度胶囊
	if cfg.ShowHeader {
		lineH := titleSize * 1.5
		if pillH > lineH {
			lineH = pillH
		}
		titleW := measureText(cfg.Title, int(titleSize), true)
		lvl := cfg.Level
		lvlW := float32(0)
		if lvl != "" {
			lvlW = measureText(lvl, int(titleSize*0.82), false)
		}
		pw := measureText("100%", int(titleSize*0.78), true) + float32(16*s)
		pillX := pad + titleW + 10*s
		if lvl != "" {
			pillX += lvlW + 12*s
		}
		if pillX+pw > pad+innerW {
			pillX = pad + innerW - pw
		}
		l.Pill = rectF{pillX, y + (lineH-pillH)/2, pw, pillH}
		l.Percent = "100%"
		l.Title = cfg.Title
		l.Level = lvl
		l.LevelW = lvlW
		l.Header = rectF{pad, y, innerW, lineH}
		y += lineH + 4*s

		// 第二行：副标题 / 难度胶囊
		subLineH := subSize * 1.45
		if pillH > subLineH {
			subLineH = pillH
		}
		subW := measureText(cfg.Subtitle, int(subSize), true)
		subLvl := cfg.SubLevel
		spw := float32(0)
		spX := pad + subW + 10*s
		if subLvl != "" {
			spw = measureText(subLvl, int(titleSize*0.8), false) + float32(16*s)
			if spX+spw > pad+innerW {
				spX = pad + innerW - spw
			}
		}
		l.SubPill = rectF{spX, y + (subLineH-pillH)/2, spw, pillH}
		l.SubRow = rectF{pad, y, innerW, subLineH}
		l.Subtitle = cfg.Subtitle
		l.SubLevel = subLvl
		l.SubPillOn = subLvl != ""
		y += subLineH + 8*s
	}

	// 分隔线
	l.DividerY = y
	y += 12 * s

	l.BodyTop = y

	// 面板高度固定：任务超出部分靠滚动查看
	totalH := float32(cfg.PanelHeight) * s
	if totalH < y+float32(60*s) {
		totalH = y + float32(60*s)
	}
	l.W = w
	l.H = totalH

	bodyH := totalH - y - pad + 4*s
	if bodyH < 20*s {
		bodyH = 20 * s
	}
	l.BodyH = bodyH

	// 任务行：先算每行折行后的高度
	checkD := float32(15 * s)
	textX := pad + checkD + 11*s
	textW := maxF(0, pad+innerW-textX-2*s)
	rowPadY := float32(5 * s)

	type rowGeom struct {
		h     float32
		lines []string
	}
	geoms := make([]rowGeom, 0, len(cfg.Tasks))
	contentH := float32(0)
	for _, t := range cfg.Tasks {
		lines := wrapTextCached(t.Text, int(math.Round(float64(textSize))), textW)
		h := float32(len(lines))*lineGap + rowPadY*2
		if h < checkD+rowPadY*2 {
			h = checkD + rowPadY*2
		}
		geoms = append(geoms, rowGeom{h: h, lines: lines})
		contentH += h
	}
	l.ContentH = contentH
	l.MaxScroll = maxF(0, contentH-bodyH)
	if scroll < 0 {
		scroll = 0
	}
	if scroll > l.MaxScroll {
		scroll = l.MaxScroll
	}
	l.ScrollY = scroll

	rr := y - scroll
	for i := range cfg.Tasks {
		g := geoms[i]
		// 所有行都保留布局信息（即使滚出可视区），
		// 这样 hitRow / 自动上翻能按行号找到它的坐标；绘制时再按 visibleRow 过滤。
		r := rectF{pad - 6*s, rr, innerW + 12*s, g.h}
		cx := pad + checkD/2 + 1*s
		cy := rr + rowPadY + lineGap/2
		check := rectF{cx - checkD/2, cy - checkD/2, checkD, checkD}
		l.Rows = append(l.Rows, RowLayout{
			Index: i,
			Rect:  r,
			Check: check,
			TextX: textX,
			TextW: textW,
			Lines: g.lines,
			H:     g.h,
		})
		rr += g.h
	}

	// 滚动条
	l.HasScroll = l.MaxScroll > 0.5
	if l.HasScroll {
		trackW := float32(4 * s)
		trackX := w - pad*0.35 - trackW
		l.Scrollbar = rectF{trackX, y, trackW, bodyH}
		thumbH := bodyH * bodyH / contentH
		if thumbH < 24*s {
			thumbH = 24 * s
		}
		if thumbH > bodyH {
			thumbH = bodyH
		}
		ty := y + (bodyH-thumbH)*(scroll/l.MaxScroll)
		l.Thumb = rectF{trackX, ty, trackW, thumbH}
	}

	return l
}

// visibleRow 判断某行是否落在任务列表可视区域内。
func (l *Layout) visibleRow(r RowLayout) bool {
	return r.Rect.Y+r.Rect.H > l.BodyTop-1 && r.Rect.Y < l.BodyTop+l.BodyH+1
}

func maxF(a, b float32) float32 {
	if a > b {
		return a
	}
	return b
}

// measureText 量文字宽度。为了性能做了两层缓存：
//   - 复用同一个屏幕 DC（原来每次调用都 GetDC/ReleaseDC，161 行折行时每帧上千次）；
//   - 按 (文字, 字号, 粗细) 记住结果，文字重复时零 GDI 调用。
var (
	measureMu    sync.Mutex
	measureDC    HDC
	measureCache = map[string]float32{}
)

const measureCacheMax = 4096

func measureText(s string, px int, bold bool) float32 {
	if s == "" {
		return 0
	}
	key := itoa(px) + ":" + string(rune('0'+b2i(bold))) + ":" + s

	measureMu.Lock()
	if v, ok := measureCache[key]; ok {
		measureMu.Unlock()
		return v
	}
	if measureDC == 0 {
		measureDC = GetDC(0)
	}
	dc := measureDC
	measureMu.Unlock()

	f := Font(px, bold)
	old := SelectObject(dc, uintptr(f))
	w, _ := TextExtent(dc, s)
	SelectObject(dc, old)

	measureMu.Lock()
	if len(measureCache) >= measureCacheMax {
		measureCache = map[string]float32{}
	}
	measureCache[key] = float32(w)
	measureMu.Unlock()
	return float32(w)
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// wrapCache 缓存折行结果，键包含文字、字号与可用宽度。
var (
	wrapMu    sync.Mutex
	wrapCache = map[string][]string{}
)

const wrapCacheMax = 2048

func wrapTextCached(s string, px int, maxW float32) []string {
	key := itoa(px) + ":" + itoa(int(maxW)) + ":" + s
	wrapMu.Lock()
	if v, ok := wrapCache[key]; ok {
		wrapMu.Unlock()
		return v
	}
	wrapMu.Unlock()

	v := wrapText(s, px, maxW)

	wrapMu.Lock()
	if len(wrapCache) >= wrapCacheMax {
		wrapCache = map[string][]string{}
	}
	wrapCache[key] = v
	wrapMu.Unlock()
	return v
}

// ---------- 绘制 ----------

type Frame struct {
	Canvas *Canvas
	Layout *Layout
}

type drawInput struct {
	Cfg      Config
	HoverRow int
	Anim     []float32 // 每行删除线的进度 0..1
	Scale    float32
	Mask     *textMask
	Progress float64
	Scroll   float32
}

func drawFrame(in drawInput) *Canvas {
	cfg := in.Cfg
	scale := in.Scale
	theme := darkTheme(cfg.Accent)
	if !cfg.Dark {
		theme = lightTheme(cfg.Accent)
	}
	l := buildLayout(cfg, scale, in.Scroll)
	c := NewCanvas(int(math.Ceil(float64(l.W))), int(math.Ceil(float64(l.H))))

	// 阴影
	sh := float32(6 * scale)
	c.Shadow(1*scale, 2*scale, l.W-2*scale, l.H-3*scale, l.Radius, sh, theme.Shadow)

	// 面板
	c.FillRoundRect(0.5, 0.5, l.W-1, l.H-1, l.Radius, theme.Panel)

	// 边框点线
	c.StrokeRoundRect(1*scale, 1*scale, l.W-2*scale, l.H-2*scale, l.Radius-1*scale,
		theme.Border, 7*scale, 1.1*scale)

	if cfg.ShowHeader {
		drawHeader(c, l, theme, in)
	}

	// 分隔线
	ly := l.DividerY
	c.FillRect(int(l.Pad-6*scale), int(ly), int(l.W-2*l.Pad+12*scale), int(maxF(1, scale)), theme.Divider)

	// 任务行：裁剪到列表区域，超出部分不画（滚动效果）
	c.SetClip(int(math.Floor(float64(l.Pad-10*scale))), int(math.Floor(float64(l.BodyTop))),
		int(math.Ceil(float64(l.W))), int(math.Ceil(float64(l.BodyH))))
	for _, row := range l.Rows {
		if !l.visibleRow(row) {
			continue
		}
		drawRow(c, l, row, theme, in, cfg)
	}
	c.ResetClip()

	if l.HasScroll {
		c.FillRoundRect(l.Scrollbar.X, l.Scrollbar.Y, l.Scrollbar.W, l.Scrollbar.H,
			l.Scrollbar.W/2, Hex(0xFFFFFF, 0.06))
		c.FillRoundRect(l.Thumb.X, l.Thumb.Y, l.Thumb.W, l.Thumb.H,
			l.Thumb.W/2, Hex(0xFFFFFF, 0.32))
	}

	return c
}

func drawHeader(c *Canvas, l *Layout, theme Theme, in drawInput) {
	cfg := in.Cfg
	scale := l.Scale
	m := in.Mask

	titlePx := int(math.Round(float64(baseTitleSize * scale)))
	subPx := int(math.Round(float64(baseSubSize * scale)))
	smallPx := int(math.Round(float64(baseTitleSize * 0.82 * scale)))
	pillPx := int(math.Round(float64(baseTitleSize * 0.78 * scale)))

	// 标题
	tx := int(l.Pad)
	ty := int(l.Header.Y)
	m.drawText(cfg.Title, Font(titlePx, true), tx, ty, int(measureText(cfg.Title, titlePx, true))+2, int(l.Header.H),
		DT_LEFT|DT_SINGLELINE|DT_TOP)
	m.composite(c, theme.Title, tx, ty, int(l.Header.W), int(l.Header.H))

	// 等级
	if cfg.Level != "" {
		lx := tx + int(measureText(cfg.Title, titlePx, true)) + int(10*scale)
		m.drawText(cfg.Level, Font(smallPx, false), lx, ty, int(l.LevelW)+2, int(l.Header.H),
			DT_LEFT|DT_SINGLELINE|DT_TOP)
		m.composite(c, theme.Muted, lx, ty, int(l.LevelW)+2, int(l.Header.H))
	}

	// 进度胶囊
	drawPill(c, l.Pill, in.ProgressText(), pillPx, theme.PillBg, theme.PillBorder, theme.PillText, l.Scale, m)

	// 副标题
	sx := int(l.Pad)
	sy := int(l.SubRow.Y)
	subW := int(measureText(cfg.Subtitle, subPx, true)) + 2
	m.drawText(cfg.Subtitle, Font(subPx, true), sx, sy, subW, int(l.SubRow.H), DT_LEFT|DT_SINGLELINE|DT_TOP)
	m.composite(c, theme.Subtitle, sx, sy, subW, int(l.SubRow.H))

	// 难度胶囊
	if l.SubPillOn && cfg.SubLevel != "" {
		drawPill(c, l.SubPill, cfg.SubLevel, int(math.Round(float64(baseTitleSize*0.8*scale))),
			theme.HintPillBg, RGBA{}, theme.Muted, l.Scale, m)
	}
}

func drawPill(c *Canvas, r rectF, text string, px int, bg, border, fg RGBA, scale float32, m *textMask) {
	rad := float32(6 * scale)
	c.FillRoundRect(r.X, r.Y, r.W, r.H, rad, bg)
	if border.A > 0 {
		c.StrokeRoundRectSolid(r.X, r.Y, r.W, r.H, rad, 1.2*scale, border)
	}
	if text == "" {
		return
	}
	tw := int(measureText(text, px, true))
	x := int(r.X + (r.W-float32(tw))/2)
	y := int(r.Y)
	m.drawText(text, Font(px, true), x, y, int(r.W), int(r.H), DT_LEFT|DT_SINGLELINE|DT_TOP)
	m.composite(c, fg, x, y, tw+2, int(r.H))
}

func (in drawInput) ProgressText() string {
	total := len(in.Cfg.Tasks)
	done := 0
	for _, t := range in.Cfg.Tasks {
		if t.Done {
			done++
		}
	}
	p := 0
	if total > 0 {
		p = int(math.Round(float64(done) / float64(total) * 100))
	}
	return itoa(p) + "%"
}

func itoa(v int) string {
	// 早期版本用固定 4 字节缓冲区，只能表示 0~9999；退出码可能是 -1 或
	// 4294967295 这类值，会把下标写成负数并 panic。这里改为通用实现。
	if v == 0 {
		return "0"
	}
	neg := v < 0
	var b [20]byte
	i := len(b)
	u := uint64(v)
	if neg {
		// 注意 -v 对最小整数会溢出，用无符号取负
		u = uint64(-(v + 1)) + 1
	}
	for u > 0 {
		i--
		b[i] = byte('0' + u%10)
		u /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

func drawRow(c *Canvas, l *Layout, row RowLayout, theme Theme, in drawInput, cfg Config) {
	scale := l.Scale
	task := cfg.Tasks[row.Index]
	anim := float32(0)
	if row.Index < len(in.Anim) {
		anim = in.Anim[row.Index]
	}

	if in.HoverRow == row.Index {
		c.FillRoundRect(row.Rect.X, row.Rect.Y, row.Rect.W, row.Rect.H, 7*scale, theme.RowHover)
	}

	// 勾选框
	ch := row.Check
	ring := theme.Ring
	if in.HoverRow == row.Index {
		ring = theme.RingHover
	}
	// 完成度驱动填充
	if task.Done || anim > 0 {
		fill := theme.Accent
		fill.A = theme.Accent.A * clamp01(anim*1.35)
		c.FillRoundRect(ch.X, ch.Y, ch.W, ch.H, ch.W/2, fill)
		// 对勾
		if anim > 0.35 {
			drawCheck(c, ch, theme.CheckMark.WithA(clamp01((anim-0.35)/0.5)))
		}
	}
	if anim < 0.98 {
		ringCol := ring
		ringCol.A = ring.A * (1 - anim)
		c.StrokeRoundRectSolid(ch.X, ch.Y, ch.W, ch.H, ch.W/2, 1.1*scale, ringCol)
	}

	// 文字（可能多行）
	px := int(math.Round(float64(baseTextSize * scale)))
	tx := int(row.TextX)
	lineGap := float32(math.Round(float64(l.TextSize * 1.38)))
	top := row.Rect.Y + (row.Rect.H-float32(len(row.Lines))*lineGap)/2
	col := theme.Text
	if task.Done || anim > 0.6 {
		col = blendColor(theme.Text, theme.TextDone, clamp01((anim-0.5)*2))
	}
	m := in.Mask
	for i, ln := range row.Lines {
		ly := top + float32(i)*lineGap
		m.drawText(ln, Font(px, false), tx, int(ly), int(row.TextW)+2, int(lineGap)+2,
			DT_LEFT|DT_SINGLELINE|DT_TOP)
		m.composite(c, col, tx, int(ly), int(row.TextW)+2, int(lineGap)+2)
	}

	// 删除线：每一行文字各划一条，从左往右生长。
	// 「最多保留两条」：超出的旧完成项只保留勾选，不再画删除线。
	strikeT := anim
	if !cfg.strikeVisible(row.Index) {
		strikeT = 0
	}
	if strikeT > 0.001 {
		col2 := theme.Strike
		col2.A = theme.Strike.A * clamp01(strikeT*2)
		for i, ln := range row.Lines {
			if strings.TrimSpace(ln) == "" {
				continue
			}
			tw, th2 := textExtentCached(ln, px)
			ly := top + float32(i)*lineGap
			lineY := ly + lineGap/2 + float32(th2)*0.02
			lw := float32(tw) * strikeT
			c.FillRoundRect(float32(tx), lineY-float32(0.9*scale), lw, float32(1.8*scale),
				float32(0.9*scale), col2)
		}
	}
}

func drawCheck(c *Canvas, r rectF, col RGBA) {
	// 在圆内画对勾
	cx := r.X + r.W/2
	cy := r.Y + r.H/2
	s := r.W
	p0 := [2]float32{cx - s*0.22, cy + s*0.02}
	p1 := [2]float32{cx - s*0.04, cy + s*0.20}
	p2 := [2]float32{cx + s*0.24, cy - s*0.18}
	drawSegment(c, p0, p1, s*0.115, col)
	drawSegment(c, p1, p2, s*0.115, col)
}

func drawSegment(c *Canvas, a, b [2]float32, width float32, col RGBA) {
	half := width / 2
	minX := int(math.Floor(float64(minF(a[0], b[0]) - half - 1)))
	maxX := int(math.Ceil(float64(maxF(a[0], b[0]) + half + 1)))
	minY := int(math.Floor(float64(minF(a[1], b[1]) - half - 1)))
	maxY := int(math.Ceil(float64(maxF(a[1], b[1]) + half + 1)))
	dx := b[0] - a[0]
	dy := b[1] - a[1]
	length2 := dx*dx + dy*dy
	if length2 == 0 {
		return
	}
	for y := minY; y <= maxY; y++ {
		for x := minX; x <= maxX; x++ {
			px := float32(x) + 0.5
			py := float32(y) + 0.5
			t := ((px-a[0])*dx + (py-a[1])*dy) / length2
			if t < 0 {
				t = 0
			}
			if t > 1 {
				t = 1
			}
			projX := a[0] + dx*t
			projY := a[1] + dy*t
			d := float32(math.Hypot(float64(px-projX), float64(py-projY)))
			cov := clamp01(half + 0.5 - d)
			if cov <= 0 {
				continue
			}
			cc := col
			cc.A = col.A * cov
			c.blend(x, y, cc)
		}
	}
}

var extentCache = map[string][2]int{}

func textExtentCached(s string, px int) (int, int) {
	key := s + "\x00" + itoa(px)
	if v, ok := extentCache[key]; ok {
		return v[0], v[1]
	}
	dc := GetDC(0)
	f := Font(px, false)
	old := SelectObject(dc, uintptr(f))
	w, h := TextExtent(dc, s)
	SelectObject(dc, old)
	ReleaseDC(0, dc)
	extentCache[key] = [2]int{w, h}
	return w, h
}

func blendColor(a, b RGBA, t float32) RGBA {
	t = clamp01(t)
	return RGBA{
		R: a.R + (b.R-a.R)*t,
		G: a.G + (b.G-a.G)*t,
		B: a.B + (b.B-a.B)*t,
		A: a.A + (b.A-a.A)*t,
	}
}

// sanitizeLine 清理粘贴进来的换行与多余空白。
func sanitizeLine(s string) string {
	s = strings.ReplaceAll(s, "\r", "")
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.TrimSpace(s)
}

func minF(a, b float32) float32 {
	if a < b {
		return a
	}
	return b
}
