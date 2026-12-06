package main

// 端到端自检：把指针位置注入 overlay，再用 PostMessage 把鼠标消息送进真实的窗口过程，
// 走的是和用户点击完全一致的代码路径（panelProc -> onLButtonDown/Up -> toggleRow）。
// 每步截图保存，用于人工核对视觉效果。
// 用法：suspension.exe --selftest

import (
	"os"
	"time"
)

// settle 在等待期间持续抽消息，让动画定时器真正跑起来。
func settle(ms int) {
	deadline := time.Now().Add(time.Duration(ms) * time.Millisecond)
	for time.Now().Before(deadline) {
		PumpMessages()
		time.Sleep(10 * time.Millisecond)
	}
}

// simClick 在屏幕坐标 (x,y) 注入一次按下+抬起（走真实消息路径）。
func (o *overlay) simClick(x, y int) {
	o.simMode = true
	o.simPtr = POINT{int32(x), int32(y)}
	PostMessage(o.hwnd, WM_LBUTTONDOWN, MK_LBUTTON, 0)
	settle(60)
	PostMessage(o.hwnd, WM_LBUTTONUP, 0, 0)
	settle(520) // 等删除线画完
}

// simDrag 从 (x,y) 拖到 (x+dx,y+dy)。
func (o *overlay) simDrag(x, y, dx, dy int) {
	o.simMode = true
	o.simPtr = POINT{int32(x), int32(y)}
	PostMessage(o.hwnd, WM_LBUTTONDOWN, MK_LBUTTON, 0)
	settle(60)
	steps := 10
	for i := 1; i <= steps; i++ {
		o.simPtr = POINT{int32(x + dx*i/steps), int32(y + dy*i/steps)}
		PostMessage(o.hwnd, WM_MOUSEMOVE, MK_LBUTTON, 0)
		settle(20)
	}
	PostMessage(o.hwnd, WM_LBUTTONUP, 0, 0)
	settle(320)
}

func (o *overlay) selftest() {
	settle(400)

	// 自检会改动配置（勾选 / 拖动位置 / 透明度）。先把原文件读进内存，
	// 结束时原样写回，避免把用户自己的清单弄脏。
	origCfg, _ := os.ReadFile(o.store.Path())

	var r RECT
	GetWindowRect(o.hwnd, &r)
	debugf("selftest rect=%d,%d,%d,%d", r.Left, r.Top, r.Right, r.Bottom)

	cfg := o.store.Get()
	l := buildLayout(cfg, o.effScale(cfg), o.scroll)

	snap := func(name string, rr RECT, extraH int) {
		x, y := int(rr.Left)-10, int(rr.Top)-10
		if x < 0 {
			x = 0
		}
		if y < 0 {
			y = 0
		}
		captureScreen(x, y, int(l.W)+20, int(l.H)+20+extraH, name)
		debugf("snapshot %s at %d,%d", name, x, y)
	}

	snap("t1_before.png", r, 0)
	debugf("progress=%s", cfg.progressLabel())

	// 1) 点击第一行的圆圈 -> 勾选 + 删除线生长
	if len(l.Rows) > 0 {
		row := l.Rows[0]
		cx := int(r.Left + int32(row.Check.X+row.Check.W/2))
		cy := int(r.Top + int32(row.Check.Y+row.Check.H/2))
		debugf("click row0 check at %d,%d", cx, cy)
		o.simClick(cx, cy)
		snap("t2_row0_done.png", r, 0)
		debugf("after row0: progress=%s anim0=%.2f", o.store.Get().progressLabel(), o.anim[0])
	}

	// 2) 点击第二行文字区域（整行可点）
	if len(l.Rows) > 1 {
		row := l.Rows[1]
		cx := int(r.Left + int32(row.TextX+40))
		cy := int(r.Top + int32(row.Rect.Y+row.Rect.H/2))
		o.simClick(cx, cy)
		snap("t3_row1_done.png", r, 0)
		debugf("after row1: progress=%s", o.store.Get().progressLabel())
	}

	// 3) 拖拽到左下方
	o.simDrag(int(r.Left+int32(l.W/2)), int(r.Top)+14, -260, 120)
	var r2 RECT
	GetWindowRect(o.hwnd, &r2)
	debugf("after drag rect=%d,%d (expected %d,%d)", r2.Left, r2.Top, r.Left-260, r.Top+120)
	cfg2 := o.store.Get()
	debugf("saved pos=%d,%d", cfg2.X, cfg2.Y)

	// 4) 降低透明度
	before := o.opacity
	o.adjustOpacity(-0.35)
	debugf("opacity %.2f -> %.2f", before, o.opacity)
	settle(250)
	snap("t4_after_drag.png", r2, 70) // 多截一段，顺便看 toast

	// 5) 再点一次第一行，取消勾选（删除线收缩）
	if len(l.Rows) > 0 {
		row := l.Rows[0]
		cx := int(r2.Left + int32(row.Check.X+row.Check.W/2))
		cy := int(r2.Top + int32(row.Check.Y+row.Check.H/2))
		o.simClick(cx, cy)
		snap("t5_after_undo.png", r2, 70)
		debugf("after undo: progress=%s anim0=%.2f", o.store.Get().progressLabel(), o.anim[0])
	}

	// 6) 全部完成 -> 100%
	_ = o.store.Update(func(c *Config) {
		for i := range c.Tasks {
			c.Tasks[i].Done = true
		}
	})
	cfg3 := o.store.Get()
	o.resetAnim(cfg3)
	o.render()
	settle(200)
	snap("t6_all_done.png", r2, 70)
	debugf("all done: progress=%s", cfg3.progressLabel())

	o.simMode = false
	// 还原调用前的配置文件，自检不留副作用。
	if origCfg != nil {
		_ = os.WriteFile(o.store.Path(), origCfg, 0644)
		debugf("config restored (%d bytes)", len(origCfg))
	}
	debugf("selftest done")
}

// runSelfTest 由 main 调用：创建窗口后跑自检并退出。
func runSelfTest(o *overlay) {
	o.selftest()
	o.quit()
}
