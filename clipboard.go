package main

// 剪贴板与「打开文件」对话框的绑定。
//
// 单独立一个文件，原因有二：
//   1. win32.go 已经接近一千行，再塞进来不好找；
//   2. 剪贴板要用 kernel32 + user32 两边的 API，
//      而这些 API 只有本文件在用，没必要污染公共绑定层。

import (
	"strings"
	"syscall"
	"time"
	"unsafe"
)

var (
	comdlg32 = syscall.NewLazyDLL("comdlg32.dll")

	pOpenClipboard      = user32.NewProc("OpenClipboard")
	pCloseClipboard     = user32.NewProc("CloseClipboard")
	pEmptyClipboard     = user32.NewProc("EmptyClipboard")
	pGetClipboardData   = user32.NewProc("GetClipboardData")
	pSetClipboardData   = user32.NewProc("SetClipboardData")
	pIsClipboardFormat  = user32.NewProc("IsClipboardFormatAvailable")
	pGlobalAlloc        = kernel32.NewProc("GlobalAlloc")
	pGlobalFree         = kernel32.NewProc("GlobalFree")
	pGlobalLock         = kernel32.NewProc("GlobalLock")
	pGlobalUnlock       = kernel32.NewProc("GlobalUnlock")
	pGetOpenFileNameW   = comdlg32.NewProc("GetOpenFileNameW")
	pMultiByteToWideChar = kernel32.NewProc("MultiByteToWideChar")
)

const codePageGBK = 936

// 供 settings.go 调用的小桥（避免在那边再引一次 unsafe）。
func unsafePointerOfBytes(p *byte) unsafe.Pointer { return unsafe.Pointer(p) }
func unsafePointerOfU16(p *uint16) unsafe.Pointer { return unsafe.Pointer(p) }

// openClipboard 打开剪贴板并重试。
// 剪贴板是全局独占资源，别的程序（输入法、浏览器）随时可能正拿着它，
// 所以必须容忍失败重试，不能一次打不开就当作「没有内容」。
func openClipboard(owner HWND) bool {
	deadline := time.Now().Add(CLIP_TIMEOUT_MS * time.Millisecond)
	for {
		r, _, _ := pOpenClipboard.Call(uintptr(owner))
		if r != 0 {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(15 * time.Millisecond)
	}
}

// readClipboardText 读取剪贴板里的 Unicode 文本。
func readClipboardText() (string, bool) {
	if r, _, _ := pIsClipboardFormat.Call(CF_UNICODETEXT); r == 0 {
		return "", false
	}
	if !openClipboard(0) {
		logf("clipboard: open failed")
		return "", false
	}
	defer pCloseClipboard.Call()

	h, _, _ := pGetClipboardData.Call(CF_UNICODETEXT)
	if h == 0 {
		return "", false
	}
	p, _, _ := pGlobalLock.Call(h)
	if p == 0 {
		return "", false
	}
	defer pGlobalUnlock.Call(h)

	// 数据以 NUL 结尾；逐字扫描到 NUL 为止。
	// 用 unsafe.Slice 会比逐字节算偏移安全，先按一个上限切出窗口再找结尾。
	var units []uint16
	limit := 1 << 20 // 极端情况下最多看 100 万个字符
	for i := 0; i < limit; i++ {
		u := *(*uint16)(uintptrToPtr(p + uintptr(i*2)))
		if u == 0 {
			break
		}
		units = append(units, u)
	}
	if len(units) == 0 {
		return "", false
	}
	return syscall.UTF16ToString(units), true
}

// writeClipboardText 把文本写进剪贴板（保留给「复制」菜单用）。
func writeClipboardText(s string) bool {
	if !openClipboard(0) {
		return false
	}
	defer pCloseClipboard.Call()
	pEmptyClipboard.Call()

	u, _ := syscall.UTF16FromString(s)
	size := uintptr(len(u) * 2)
	h, _, _ := pGlobalAlloc.Call(GMEM_MOVEABLE, size)
	if h == 0 {
		return false
	}
	p, _, _ := pGlobalLock.Call(h)
	if p == 0 {
		pGlobalFree.Call(h)
		return false
	}
	dst := unsafe.Slice((*uint16)(uintptrToPtr(p)), len(u))
	copy(dst, u)
	pGlobalUnlock.Call(h)

	if r, _, _ := pSetClipboardData.Call(CF_UNICODETEXT, h); r == 0 {
		pGlobalFree.Call(h)
		return false
	}
	return true
}

// cleanImportedText 清洗外部文本。
//
// 「从 txt 复制过去会格式错乱」的根子在于文本里混着各种不可见字符：
//   - UTF-8 BOM（\uFEFF）会被当成一个宽字符显示成方框；
//   - 全角空格（U+3000）在等宽对齐的菜单里宽度诡异；
//   - 不间断空格（U+00A0、U+2007）看着像空格但不是空格；
//   - 零宽字符（U+200B~U+200D、U+FEFF）完全不可见却占位；
//   - Markdown 硬换行留下的行尾反斜杠和两空格；
//   - Tab 在面板里没有制表位，会显示成一个大方块。
//
// 这里统一换成普通空格或直接丢掉，行尾统一 TrimRight。
func cleanImportedText(s string) string {
	s = strings.TrimPrefix(s, "\uFEFF")
	repl := strings.NewReplacer(
		"\uFEFF", "",
		"\u3000", " ",
		"\u00A0", " ",
		"\u2007", " ",
		"\u202F", " ",
		"\u200B", "",
		"\u200C", "",
		"\u200D", "",
		"\u2028", "\n",
		"\u2029", "\n",
		"\t", " ",
		"\r\n", "\n",
		"\r", "\n",
		"\v", " ",
		"\f", " ",
	)
	s = repl.Replace(s)

	lines := strings.Split(s, "\n")
	out := make([]string, 0, len(lines))
	for _, ln := range lines {
		// 行尾的「\」是 Markdown 硬换行标记，不属于正文
		ln = strings.TrimSuffix(strings.TrimRight(ln, " "), `\`)
		ln = strings.TrimRight(ln, " ")
		out = append(out, ln)
	}
	// 去掉首尾的空行，但保留中间的空行（章节分隔用得上）
	for len(out) > 0 && strings.TrimSpace(out[0]) == "" {
		out = out[1:]
	}
	for len(out) > 0 && strings.TrimSpace(out[len(out)-1]) == "" {
		out = out[:len(out)-1]
	}
	return strings.Join(out, "\n")
}

// ── 「打开文件」对话框 ────────────────────────────────────────────────

// openFileNameW 对应 OPENFILENAMEW。
// 字段顺序必须和 Win32 头文件严格一致，否则 GetOpenFileNameW
// 会读到垃圾指针直接访问违例（这个结构体在 x64 下是 152 字节）。
type openFileNameW struct {
	lStructSize       uint32
	hwndOwner         HWND
	hInstance         HINSTANCE
	lpstrFilter       *uint16
	lpstrCustomFilter *uint16
	nMaxCustFilter    uint32
	nFilterIndex      uint32
	lpstrFile         *uint16
	nMaxFile          uint32
	lpstrFileTitle    *uint16
	nMaxFileTitle     uint32
	lpstrInitialDir   *uint16
	lpstrTitle        *uint16
	flags             uint32
	nFileOffset       uint16
	nFileExtension    uint16
	lpstrDefExt       *uint16
	lCustData         uintptr
	lpfnHook          uintptr
	lpTemplateName    *uint16
	pvReserved        unsafe.Pointer
	dwReserved        uint32
	flagsEx           uint32
}

const (
	OFN_FILEMUSTEXIST = 0x00001000
	OFN_PATHMUSTEXIST = 0x00000800
	OFN_HIDEREADONLY  = 0x00000004
	OFN_EXPLORER      = 0x00080000
	OFN_NOCHANGEDIR   = 0x00000008
)

// pickTextFile 弹出「打开」对话框让用户选一个 txt，返回完整路径。
// 用户取消时返回空字符串。
func pickTextFile(owner HWND) string {
	buf := make([]uint16, 1024)
	// 过滤器是「显示名\x00通配符\x00...\x00\x00」的双 NUL 结尾格式
	filter := []uint16{}
	for _, part := range []string{"文本文件 (*.txt)", "*.txt", "所有文件 (*.*)", "*.*"} {
		u, _ := syscall.UTF16FromString(part)
		filter = append(filter, u...)
	}
	filter = append(filter, 0)

	title, _ := syscall.UTF16FromString("导入任务文本")
	titlePtr := &title[0]

	ofn := openFileNameW{
		hwndOwner:   owner,
		lpstrFilter: &filter[0],
		lpstrFile:   &buf[0],
		nMaxFile:    uint32(len(buf)),
		lpstrTitle:  titlePtr,
		flags:       OFN_FILEMUSTEXIST | OFN_PATHMUSTEXIST | OFN_HIDEREADONLY | OFN_EXPLORER | OFN_NOCHANGEDIR,
	}
	ofn.lStructSize = uint32(unsafe.Sizeof(ofn))

	r, _, _ := pGetOpenFileNameW.Call(uintptr(unsafe.Pointer(&ofn)))
	if r == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf)
}
