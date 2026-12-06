package main

// 离屏渲染：把悬浮窗画成 PNG，用于检查视觉效果（--render out.png）。
// 同时实现了最小 PNG 编码器，避免引入第三方依赖。

import (
	"encoding/binary"
	"hash/crc32"
	"os"
)

// savePreview 用当前配置渲染一帧并写 PNG。
func savePreview(cfg Config, path string) {
	sc := float32(1)
	if cfg.Scale > 0 {
		sc = float32(cfg.Scale)
	}
	l := buildLayout(cfg, sc, 0)
	w := int(l.W) + 2
	h := int(l.H) + 2
	if w < 8 || h < 8 {
		return
	}
	m, err := newTextMask(w, h)
	if err != nil {
		return
	}
	defer m.free()

	// 让面板居中留 1px 边距
	c := NewCanvas(w, h)
	// 背景：模拟桌面（棋盘格），直观看到透明度与边缘
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			v := uint32(0x2A2F38)
			if ((x/12)+(y/12))%2 == 0 {
				v = uint32(0x333A45)
			}
			c.Pix[y*w+x] = packPremulCol(Hex(v, 1))
		}
	}

	anim := make([]float32, len(cfg.Tasks))
	for i, t := range cfg.Tasks {
		if t.Done {
			anim[i] = 1
		}
	}
	frame := drawFrame(drawInput{
		Cfg:      cfg,
		HoverRow: -1,
		Anim:     anim,
		Scale:    sc,
		Mask:     m,
	})
	// frame 与 c 尺寸可能差 1，按最小区域合成
	fw, fh := frame.W, frame.H
	for y := 0; y < fh && y < h; y++ {
		for x := 0; x < fw && x < w; x++ {
			src := frame.Pix[y*fw+x]
			if src>>24 == 0 {
				continue
			}
			c.Pix[y*w+x] = blendOver(c.Pix[y*w+x], src)
		}
	}
	_ = writePNG(path, c)
}

// blendOver 把预乘 src 叠到预乘 dst 上。
func blendOver(dst, src uint32) uint32 {
	sa := float32(src>>24) / 255
	da := float32(dst>>24) / 255
	sr := float32((src>>16)&0xff) / 255
	sg := float32((src>>8)&0xff) / 255
	sb := float32(src&0xff) / 255
	dr := float32((dst>>16)&0xff) / 255
	dg := float32((dst>>8)&0xff) / 255
	db := float32(dst&0xff) / 255
	na := sa + da*(1-sa)
	if na <= 0 {
		return 0
	}
	nr := sr + dr*(1-sa)
	ng := sg + dg*(1-sa)
	nb := sb + db*(1-sa)
	return packPremul(nr, ng, nb, na)
}

func packPremulCol(col RGBA) uint32 {
	return packPremul4(col.R*col.A, col.G*col.A, col.B*col.A, col.A)
}

func packPremul4(r, g, b, a float32) uint32 {
	ir := uint32(clamp01(r)*255 + 0.5)
	ig := uint32(clamp01(g)*255 + 0.5)
	ib := uint32(clamp01(b)*255 + 0.5)
	ia := uint32(clamp01(a)*255 + 0.5)
	return ia<<24 | ir<<16 | ig<<8 | ib
}

// writePNG 写出一张不透明 PNG（直接把预乘 alpha 还原成直通 alpha）。
func writePNG(path string, c *Canvas) error {
	w, h := c.W, c.H
	// 原始扫描线：每行 1 字节 filter + RGB
	raw := make([]byte, 0, h*(1+w*3))
	for y := 0; y < h; y++ {
		raw = append(raw, 0)
		for x := 0; x < w; x++ {
			p := c.Pix[y*w+x]
			a := float32(p>>24) / 255
			r := float32((p>>16)&0xff) / 255
			g := float32((p>>8)&0xff) / 255
			b := float32(p&0xff) / 255
			if a > 0.001 {
				r /= a
				g /= a
				b /= a
			} else {
				r, g, b = 0, 0, 0
			}
			raw = append(raw, byte(clamp01(r)*255+0.5), byte(clamp01(g)*255+0.5), byte(clamp01(b)*255+0.5))
		}
	}

	var z zbuf
	z.compress(raw)

	var out []byte
	out = append(out, 0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a)

	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:], uint32(w))
	binary.BigEndian.PutUint32(ihdr[4:], uint32(h))
	ihdr[8] = 8 // bit depth
	ihdr[9] = 2 // RGB
	out = appendChunk(out, "IHDR", ihdr)
	out = appendChunk(out, "IDAT", z.bytes())
	out = appendChunk(out, "IEND", nil)
	return os.WriteFile(path, out, 0o644)
}

func appendChunk(dst []byte, typ string, data []byte) []byte {
	var l [4]byte
	binary.BigEndian.PutUint32(l[:], uint32(len(data)))
	dst = append(dst, l[:]...)
	dst = append(dst, typ...)
	dst = append(dst, data...)
	crc := crc32.NewIEEE()
	crc.Write([]byte(typ))
	crc.Write(data)
	var c [4]byte
	binary.BigEndian.PutUint32(c[:], crc.Sum32())
	return append(dst, c[:]...)
}

// ---------- 极简 deflate（固定 Huffman + 无匹配） ----------

type zbuf struct {
	out []byte
	bits uint64
	n    uint
}

func (z *zbuf) writeBits(v uint64, n uint) {
	z.bits |= v << z.n
	z.n += n
	for z.n >= 8 {
		z.out = append(z.out, byte(z.bits))
		z.bits >>= 8
		z.n -= 8
	}
}

// huff 写固定 Huffman 编码的符号（lit/len 或 距离）。
func (z *zbuf) huff(code uint32, n uint, reversed bool) {
	if reversed {
		var r uint32
		for i := uint(0); i < n; i++ {
			r = (r << 1) | ((code >> i) & 1)
		}
		code = r
	}
	z.writeBits(uint64(code), n)
}

func (z *zbuf) compress(data []byte) {
	z.out = append(z.out, 0x78, 0x01) // zlib header, no dict, fastest
	z.bits, z.n = 0, 0

	// 单个固定 Huffman 块
	z.writeBits(1, 1) // BFINAL
	z.writeBits(1, 2) // BTYPE=01 fixed

	for _, b := range data {
		z.litFixed(uint32(b))
	}
	z.litFixed(256) // end of block

	if z.n > 0 {
		z.out = append(z.out, byte(z.bits))
		z.bits, z.n = 0, 0
	}
	// adler32
	a, bb := uint32(1), uint32(0)
	for _, v := range data {
		a = (a + uint32(v)) % 65521
		bb = (bb + a) % 65521
	}
	var ad [4]byte
	binary.BigEndian.PutUint32(ad[:], bb<<16|a)
	z.out = append(z.out, ad[:]...)
}

// litFixed 用固定 Huffman 表编码一个 0..287 的符号。
func (z *zbuf) litFixed(sym uint32) {
	switch {
	case sym <= 143:
		z.huff(0x30+sym, 8, true)
	case sym <= 255:
		z.huff(0x190+sym-144, 9, true)
	case sym <= 279:
		z.huff(sym-256, 7, true)
	default:
		z.huff(0xC0+sym-280, 8, true)
	}
}

func (z *zbuf) bytes() []byte { return z.out }
