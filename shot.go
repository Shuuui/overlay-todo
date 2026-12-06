package main

// 截屏自检：把屏幕上指定矩形拷出来存成 PNG（--shot x y w h out.png）。
// 用 BitBlt 直接拷到 32 位 DIB，再走自写 PNG 编码器，方便在没有第三方库的环境里验证渲染效果。

import (
	"strconv"
)

func captureScreen(x, y, w, h int, out string) {
	if w <= 0 || h <= 0 {
		return
	}
	screen := GetDC(0)
	defer ReleaseDC(0, screen)

	bmp, _, bits := CreateDIBSection32(w, h)
	if bmp == 0 || bits == nil {
		return
	}
	defer DeleteObject(uintptr(bmp))

	mem := CreateCompatibleDC(screen)
	if mem == 0 {
		return
	}
	defer DeleteDC(mem)
	SelectObject(mem, uintptr(bmp))

	BitBlt(mem, 0, 0, int32(w), int32(h), screen, int32(x), int32(y))

	c := &Canvas{W: w, H: h, Pix: unsafeSliceU32(bits, w*h)}
	_ = writePNG(out, c)
}

// runShot 解析 --shot 参数。
func runShot(args []string) {
	if len(args) < 5 {
		println("usage: --shot x y w h out.png")
		return
	}
	x, _ := strconv.Atoi(args[0])
	y, _ := strconv.Atoi(args[1])
	w, _ := strconv.Atoi(args[2])
	h, _ := strconv.Atoi(args[3])
	captureScreen(x, y, w, h, args[4])
	println("saved", args[4])
}
