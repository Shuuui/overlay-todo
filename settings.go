package main

// 设置窗口：原生控件（EDIT/BUTTON），中文输入法可直接使用。

import (
	"math"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"unicode/utf8"
)

const (
	settingsClass = "SuspensionSettings"

	idTitle    = 101
	idSubtitle = 102
	idTasks    = 103
	idWidth    = 104
	idOpacity  = 105
	idScale    = 106
	idTopmost  = 107
	idDark     = 108
	idLevel    = 109
	idSubLevel = 110
	idHeight   = 111
	idStrikes  = 112
	idHotkey   = 113
	idImport   = 114
	idClearKey = 115
	idHideSave = 116
	idSave     = 201
	idCancel   = 202
	idDefault  = 203
)

// 快捷键录制状态。
//
// 录制用独立的、可聚焦的窗口类（「按一下新的快捷键」那个小窗），
// 而不是在主设置窗口里抢键：主窗口里 EDIT 控件多，
// 一抢键就会把正常的打字吃掉。录制窗口很小、只认一次按键就关。
const (
	recorderClass = "SuspensionHotkeyRecorder"

	idRecCancel = 210
)

type settingsWin struct {
	hwnd   HWND
	store  *Store
	scale  float32
	darkBg HBRUSH
	font   HFONT
	fontSm HFONT

	// hotkey 是界面里正在编辑的快捷键（还没保存到配置）。
	hotkey uint32
}

var currentSettings *settingsWin

// openSettings 在**独立进程**里打开设置窗口。
//
// 这是本轮最关键的结构改动：设置窗口原来和面板同进程同线程，
// 一旦设置界面里出现任何意外（panic、消息处理出错、控件异常），
// 整个面板进程连同悬浮窗一起消失，用户看到的就是「双击想改配置就闪退」。
// 现在设置界面完全隔离，即使它崩了，面板依然稳稳显示在屏幕上。
func openSettings(o *overlay) {
	// 已经有设置窗口就把它提到前面，不再开新的
	if h := FindWindow(settingsClass); h != 0 {
		ShowWindow(h, SW_SHOWNORMAL)
		SetForegroundWindow(h)
		return
	}
	cmd := exec.Command(exePath(), "--settings-win")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := cmd.Start(); err != nil {
		logf("spawn settings process failed: %v", err)
		MessageBox(0, "无法打开设置窗口：\n"+toString(err), "悬浮清单", MB_OK|MB_ICONERROR)
		return
	}
	logf("settings process spawned pid=%d", cmd.Process.Pid)
	_ = cmd.Process.Release()
}

// exePath 返回当前可执行文件路径（独立进程拉起自身时用）。
func exePath() string {
	if p, err := os.Executable(); err == nil {
		return p
	}
	return os.Args[0]
}

// createSettingsWindow 真正创建设置窗口（只在设置进程里调用）。
func createSettingsWindow(store *Store) bool {
	cfg := store.Get()
	s := float32(dpiScaleOf(nil))
	if s < 1 {
		s = 1
	}

	cw := int(520 * float64(s)) // 客户区宽
	inst := GetModuleHandle()
	wc := wndClassEx{
		lpfnWndProc:   syscall.NewCallback(settingsProc),
		hInstance:     inst,
		hCursor:       LoadCursor(IDC_ARROW),
		lpszClassName: utf16p(settingsClass),
	}
	RegisterClassEx(&wc)

	style := uint32(WS_CAPTION | WS_SYSMENU | WS_MINIMIZEBOX | WS_CLIPCHILDREN)
	rect := RECT{0, 0, int32(cw), int32(int(600 * float64(s)))}
	AdjustWindowRectEx(&rect, style, false, 0)
	ww := rect.Right - rect.Left
	wh := rect.Bottom - rect.Top
	sw := GetSystemMetrics(SM_CXSCREEN)
	sh := GetSystemMetrics(SM_CYSCREEN)
	x := (sw - ww) / 2
	y := (sh - wh) / 2

	hw := CreateWindowEx(WS_EX_TOPMOST, settingsClass, "编辑悬浮清单", style,
		int32(x), int32(y), ww, wh, 0, 0, inst, 0)
	if hw == 0 {
		debugf("settings CreateWindowEx failed err=%d", winErr())
		return false
	}
	debugf("settings hwnd=%d at %d,%d %dx%d", uintptr(hw), x, y, ww, wh)

	sw2 := &settingsWin{
		hwnd:   hw,
		store:  store,
		scale:  s,
		darkBg: CreateSolidBrush(0x202020),
		font:   Font(int(math.Round(15*float64(s))), false),
		fontSm: Font(int(math.Round(12*float64(s))), false),
		hotkey: cfg.HotkeyStrike,
	}
	currentSettings = sw2

	sw2.build(cfg)
	ShowWindow(hw, SW_SHOWNORMAL)
	SetWindowPos(hw, HWND_TOPMOST, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_SHOWWINDOW)
	SetForegroundWindow(hw)
	SetFocus(GetDlgItem(hw, idTasks))
	return true
}

func (s *settingsWin) static(text string, x, y, w, h int) HWND {
	hw := CreateWindowEx(0, "STATIC", text,
		WS_CHILD|WS_VISIBLE|SS_LEFT,
		int32(x), int32(y), int32(w), int32(h), s.hwnd, 0, GetModuleHandle(), 0)
	SendMessage(hw, WM_SETFONT, uintptr(s.font), 1)
	return hw
}

func (s *settingsWin) edit(id int, text string, x, y, w, h int, extra uint32) HWND {
	hw := CreateWindowEx(0, "EDIT", text,
		WS_CHILD|WS_VISIBLE|WS_BORDER|WS_TABSTOP|extra,
		int32(x), int32(y), int32(w), int32(h),
		s.hwnd, HMENU(uintptr(id)), GetModuleHandle(), 0)
	SendMessage(hw, WM_SETFONT, uintptr(s.font), 1)
	subclassEdit(hw)
	return hw
}

// ── EDIT 控件子类化：绕开系统右键菜单 ────────────────────────────────
//
// 为什么必须绕开：本机上「游戏加加」注入的 GPP64.dll 会在原生 EDIT
// 右键菜单这条代码路径上发生访问违例（0xc0000005，偏移固定 0x9e956），
// 而且它是在我们的进程里崩溃，Go 的 recover / guarded 都拦不到 ——
// 表现就是「右键编辑框，设置窗口直接消失」。
//
// 做法：把 EDIT 的窗口过程换成自己的，拦截 WM_CONTEXTMENU / WM_RBUTTONUP，
// 弹出我们自绘的菜单（与面板右键菜单同一套 UI），其它消息原样转交。

const (
	idCtxCut    = 2001
	idCtxCopy   = 2002
	idCtxPaste  = 2003
	idCtxSelAll = 2004
	idCtxClear  = 2005

	WM_CUT   = 0x0300
	WM_COPY  = 0x0301
	WM_PASTE = 0x0302
	WM_CLEAR = 0x0303
)

// editPrevProc 记录每个被接管的 EDIT 控件原本的窗口过程。
var editPrevProc = map[uintptr]uintptr{}

// editProcCB 只创建一次。syscall.NewCallback 每次调用都会申请一块回调槽，
// 反复创建会泄漏，所以这里是包级变量。
var editProcCB = syscall.NewCallback(func(h HWND, m uint32, w, l uintptr) uintptr {
	return guarded("editProc", func() uintptr { return editProcInner(h, m, w, l) })
})

func subclassEdit(h HWND) {
	prev := SetWindowLongPtr(h, GWLP_WNDPROC, editProcCB)
	if prev != 0 {
		editPrevProc[uintptr(h)] = prev
	}
}

// openEditMenu 在光标处弹出编辑框的右键菜单。
func openEditMenu(h HWND) {
	var p POINT
	GetCursorPos(&p)
	showMenu([]menuItem{
		{Label: "剪切", ID: idCtxCut},
		{Label: "复制", ID: idCtxCopy},
		{Label: "粘贴", ID: idCtxPaste},
		{Separator: true},
		{Label: "全选", ID: idCtxSelAll},
		{Label: "清空", ID: idCtxClear, Danger: true},
	}, p.X, p.Y, h, WM_MENU_COMMAND)
}

func editProcInner(h HWND, m uint32, w, l uintptr) uintptr {
	switch m {
	case WM_CONTEXTMENU:
		// 键盘菜单键（Shift+F10）也会走到这里
		openEditMenu(h)
		return 0
	case WM_RBUTTONUP:
		// 注意：只有把 WM_RBUTTONUP 交给 DefWindowProc，系统才会补发
		// WM_CONTEXTMENU。既然我们要绕开系统菜单（它正是崩溃源），
		// 就必须自己在这里弹菜单，否则右键点了什么都不会出现。
		openEditMenu(h)
		return 0
	case WM_KEYDOWN, WM_SYSKEYDOWN:
		// Ctrl+A 全选。
		//
		// 单行 EDIT 在老版本 Windows 上根本不认 Ctrl+A（只有多行的认），
		// 而「编辑弹框里不能全选」这条反馈正是这么来的。
		// 这里自己兜住，单行/多行都能全选。
		if w == 'A' && GetKeyState(vkControl) < 0 {
			SendMessage(h, EM_SETSEL, 0, ^uintptr(0))
			return 0
		}
		// Ctrl+V 走我们自己的粘贴（会先清洗格式），
		// 否则系统粘贴会把 txt 里的 BOM / 全角空格 / Tab 原样塞进来。
		if w == 'V' && GetKeyState(vkControl) < 0 {
			pasteClean(h)
			return 0
		}
	// Ctrl+A / Ctrl+V 的可靠兜底：不管 GetKeyState 有没有读到修饰键，
	// EDIT 收到 Ctrl+A 都会产生 WM_CHAR 0x01、Ctrl+V 产生 WM_CHAR 0x16。
	// 这样单行和多行编辑框都能全选 / 走我们的清洗粘贴。
	case WM_CHAR:
		switch uint32(w) {
		case 0x01: // Ctrl+A
			SendMessage(h, EM_SETSEL, 0, ^uintptr(0))
			return 0
		case 0x16: // Ctrl+V
			pasteClean(h)
			return 0
		}
	case WM_PASTE:
		pasteClean(h)
		return 0
	case WM_MENU_COMMAND:
		switch uint32(w) {
		case idCtxCut:
			SendMessage(h, WM_CUT, 0, 0)
		case idCtxCopy:
			SendMessage(h, WM_COPY, 0, 0)
		case idCtxPaste:
			pasteClean(h)
		case idCtxSelAll:
			SendMessage(h, EM_SETSEL, 0, ^uintptr(0))
		case idCtxClear:
			SendMessage(h, EM_SETSEL, 0, ^uintptr(0))
			SendMessage(h, WM_CLEAR, 0, 0)
		}
		return 0
	}
	prev := editPrevProc[uintptr(h)]
	if prev == 0 {
		return DefWindowProc(h, m, w, l)
	}
	return CallWindowProc(prev, h, m, w, l)
}

// pasteClean 把剪贴板文本清洗后插入到光标处。
//
// 用 EM_REPLACESEL 而不是 WM_PASTE，是为了：
//   1. 插入的是我们处理过的文本；
//   2. 仍然保留撤销（Ctrl+Z）能力 —— 直接 SetWindowText 会丢掉撤销栈。
func pasteClean(h HWND) {
	text, ok := readClipboardText()
	if !ok {
		return
	}
	text = cleanImportedText(text)
	if text == "" {
		return
	}
	// 多行编辑框里粘贴时把 \n 统一成 \r\n，否则只显示第一行
	text = strings.ReplaceAll(text, "\n", "\r\n")
	u, _ := syscall.UTF16FromString(text)
	if len(u) == 0 {
		return
	}
	SendMessage(h, EM_REPLACESEL, 1, uintptr(unsafePointerOfU16(&u[0])))
}

func (s *settingsWin) button(id int, text string, x, y, w, h int, extra uint32) HWND {
	hw := CreateWindowEx(0, "BUTTON", text,
		WS_CHILD|WS_VISIBLE|WS_TABSTOP|extra,
		int32(x), int32(y), int32(w), int32(h),
		s.hwnd, HMENU(uintptr(id)), GetModuleHandle(), 0)
	SendMessage(hw, WM_SETFONT, uintptr(s.font), 1)
	return hw
}

func (s *settingsWin) build(cfg Config) {
	sc := float64(s.scale)
	px := func(v float64) int { return int(math.Round(v * sc)) }

	pad := px(20)
	lblW := px(88)
	fieldX := pad + lblW
	fieldW := px(500) - lblW - pad + pad
	fieldW = px(500) - lblW - pad
	y := px(18)

	// 标题
	s.static("标题", pad, y+px(4), lblW, px(24))
	s.edit(idTitle, cfg.Title, fieldX, y, fieldW-px(120), px(30), ES_AUTOHSCROLL)
	s.static("标签", fieldX+fieldW-px(112), y+px(4), px(44), px(24))
	s.edit(idLevel, cfg.Level, fieldX+fieldW-px(66), y, px(66), px(30), ES_AUTOHSCROLL)
	y += px(42)

	// 副标题
	s.static("副标题", pad, y+px(4), lblW, px(24))
	s.edit(idSubtitle, cfg.Subtitle, fieldX, y, fieldW-px(120), px(30), ES_AUTOHSCROLL)
	s.static("标签", fieldX+fieldW-px(112), y+px(4), px(44), px(24))
	s.edit(idSubLevel, cfg.SubLevel, fieldX+fieldW-px(66), y, px(66), px(30), ES_AUTOHSCROLL)
	y += px(42)

	// 任务列表
	s.static("任务列表", pad, y+px(4), lblW, px(24))
	// 「导入 txt」放在任务列表标题右边，紧挨着它才符合使用顺序
	impW := px(104)
	s.button(idImport, "导入 txt…", px(500)-pad-impW, y, impW, px(26), BS_PUSHBUTTON)

	th := px(240)
	te := s.edit(idTasks, formatTasks(cfg.Tasks), pad, y+px(28), px(500)-pad*2, th,
		WS_VSCROLL|ES_MULTILINE|ES_AUTOVSCROLL|ES_WANTRETURN)
	SendMessage(te, EM_SETLIMITTEXT, 8000, 0)
	y += px(28) + th + px(8)

	s.static("每行一条任务；行首 ✔ 或 [x] 表示已完成。可以直接从 txt 粘贴，会自动清理格式。",
		pad, y, px(500)-pad*2, px(20))
	y += px(26)

	// 宽度 / 高度 / 透明度 / 缩放
	// 一行放四个输入框，列坐标手动排好，保证最右边也不会顶出客户区（480 逻辑像素内）。
	s.static("宽", pad, y+px(6), px(28), px(24))
	s.edit(idWidth, itoa(cfg.Width), pad+px(34), y, px(56), px(30), ES_AUTOHSCROLL)

	cx := pad + px(100)
	s.static("高", cx, y+px(6), px(28), px(24))
	s.edit(idHeight, itoa(cfg.PanelHeight), cx+px(34), y, px(56), px(30), ES_AUTOHSCROLL)

	cx = pad + px(200)
	s.static("透明度%", cx, y+px(6), px(64), px(24))
	s.edit(idOpacity, itoa(int(math.Round(cfg.Opacity*100))), cx+px(66), y, px(48), px(30), ES_AUTOHSCROLL)

	cx = pad + px(326)
	s.static("缩放%", cx, y+px(6), px(52), px(24))
	s.edit(idScale, itoa(int(math.Round(cfg.Scale*100))), cx+px(54), y, px(48), px(30), ES_AUTOHSCROLL)
	y += px(46)

	// 删除线保留条数
	s.static("同时划线最多", pad, y+px(6), px(96), px(24))
	s.edit(idStrikes, itoa(cfg.MaxStrikes), pad+px(100), y, px(48), px(30), ES_AUTOHSCROLL)
	s.static("条（0 = 不限制）", pad+px(156), y+px(6), px(150), px(24))
	y += px(46)

	// 快速划线快捷键
	s.static("快速划线快捷键", pad, y+px(6), px(112), px(24))
	s.button(idHotkey, hotkeyString(s.hotkey), pad+px(116), y+px(1), px(126), px(28), BS_PUSHBUTTON)
	s.button(idClearKey, "清除", pad+px(248), y+px(1), px(54), px(28), BS_PUSHBUTTON)
	s.static("点按钮后按下组合键", pad+px(306), y+px(6), px(174), px(24))
	y += px(46)

	// 复选框
	chk := func(text string, id int, checked bool, x, w int) {
		hw := s.button(id, text, x, y, w, px(26), BS_AUTOCHECKBOX)
		if checked {
			SendMessage(hw, BM_SETCHECK, BST_CHECKED, 0)
		}
	}
	chk("窗口置顶", idTopmost, cfg.Topmost, pad, px(110))
	chk("深色主题", idDark, cfg.Dark, pad+px(140), px(110))
	y += px(34)
	chk("保存后自动隐藏到托盘", idHideSave, cfg.HideAfterSave, pad, px(240))
	y += px(48)

	// 按钮行
	btnW := px(104)
	btnH := px(34)
	right := px(500) - pad
	s.button(idDefault, "恢复默认", right-btnW*3-px(24), y, btnW, btnH, BS_PUSHBUTTON)
	s.button(idCancel, "取消", right-btnW*2-px(12), y, btnW, btnH, BS_PUSHBUTTON)
	s.button(idSave, "保存", right-btnW, y, btnW, btnH, BS_PUSHBUTTON)
	y += btnH + px(12)

	// 客户区高度按内容精确调整：用 AdjustWindowRectEx 反推窗口尺寸，
	// 避免 GetClientRect 差值在 DPI 缩放下偏大导致底部留白。
	if y < px(200) {
		y = px(200)
	}
	cr := RECT{0, 0, int32(px(520)), int32(y)}
	AdjustWindowRectEx(&cr, WS_CAPTION|WS_SYSMENU|WS_MINIMIZEBOX, false, WS_EX_TOPMOST)
	var wr RECT
	GetWindowRect(s.hwnd, &wr)
	ww := int(cr.Right - cr.Left)
	wh := int(cr.Bottom - cr.Top)
	MoveWindow(s.hwnd, wr.Left, wr.Top, int32(ww), int32(wh), true)
}

func formatTasks(tasks []Task) string {
	var b strings.Builder
	for i, t := range tasks {
		if i > 0 {
			b.WriteString("\r\n")
		}
		if t.Done {
			b.WriteString("✔ ")
		}
		b.WriteString(t.Text)
	}
	return b.String()
}

func parseTasks(s string) []Task {
	lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	out := make([]Task, 0, len(lines))
	for _, ln := range lines {
		ln = strings.TrimRight(ln, " \t\r")
		t := strings.TrimLeft(ln, " \t")
		done := false
		for _, mark := range []string{"✔", "[x]", "[X]", "[√]", "☑", "√"} {
			if strings.HasPrefix(t, mark) {
				done = true
				t = strings.TrimLeft(strings.TrimPrefix(t, mark), " \t")
				break
			}
		}
		if t == "" && !done {
			continue
		}
		out = append(out, Task{Text: t, Done: done})
	}
	return out
}

func settingsProc(h HWND, m uint32, w, l uintptr) uintptr {
	return guarded("settingsProc", func() uintptr { return settingsProcInner(h, m, w, l) })
}

func settingsProcInner(h HWND, m uint32, w, l uintptr) uintptr {
	// 崩溃取证用：把每条消息先落盘，万一进程被杀，日志最后一行就是出事的那条消息。
	// 只在 --log / --selftest 下开启，平时不写。
	if verbose && m != WM_MOUSEMOVE && m != WM_NCHITTEST && m != WM_SETCURSOR && m != WM_PAINT {
		vlogf("settings msg 0x%04X w=%d l=%d", m, w, l)
	}
	switch m {
	case WM_COMMAND:
		s := currentSettings
		if s == nil {
			return 0
		}
		switch int(loword(w)) {
		case idSave:
			s.save()
			return 0
		case idCancel:
			s.close()
			return 0
		case idDefault:
			s.applyDefaults()
			return 0
		case idImport:
			s.importText()
			return 0
		case idHotkey:
			openRecorder(s)
			return 0
		case idClearKey:
			s.hotkey = 0
			SetWindowText(GetDlgItem(s.hwnd, idHotkey), hotkeyString(0))
			return 0
		}
		return 0
	case WM_CTLCOLOREDIT, WM_CTLCOLORSTATIC:
		s := currentSettings
		if s == nil {
			return DefWindowProc(h, m, w, l)
		}
		dc := HDC(w)
		SetTextColor(dc, 0xE9E9E9)
		SetBkColor(dc, 0x202020)
		return uintptr(s.darkBg)
	case WM_ERASEBKGND:
		if s := currentSettings; s != nil {
			var r RECT
			GetClientRect(h, &r)
			FillRect(HDC(w), &r, s.darkBg)
			return 1
		}
		return 0
	case WM_CLOSE:
		if s := currentSettings; s != nil {
			s.close()
			return 0
		}
		return 0
	case WM_DESTROY:
		// 设置进程只有一个窗口，窗口没了就该退出进程。
		PostQuitMessage(0)
		return 0
	}
	return DefWindowProc(h, m, w, l)
}

func (s *settingsWin) close() {
	currentSettings = nil
	DestroyWindow(s.hwnd)
}

func (s *settingsWin) applyDefaults() {
	d := defaultConfig()
	SetWindowText(GetDlgItem(s.hwnd, idTitle), d.Title)
	SetWindowText(GetDlgItem(s.hwnd, idSubtitle), d.Subtitle)
	SetWindowText(GetDlgItem(s.hwnd, idLevel), d.Level)
	SetWindowText(GetDlgItem(s.hwnd, idSubLevel), d.SubLevel)
	SetWindowText(GetDlgItem(s.hwnd, idTasks), formatTasks(d.Tasks))
	SetWindowText(GetDlgItem(s.hwnd, idWidth), itoa(d.Width))
	SetWindowText(GetDlgItem(s.hwnd, idHeight), itoa(d.PanelHeight))
	SetWindowText(GetDlgItem(s.hwnd, idStrikes), itoa(d.MaxStrikes))
	SetWindowText(GetDlgItem(s.hwnd, idOpacity), itoa(int(math.Round(d.Opacity*100))))
	SetWindowText(GetDlgItem(s.hwnd, idScale), itoa(int(math.Round(d.Scale*100))))
	SendMessage(GetDlgItem(s.hwnd, idTopmost), BM_SETCHECK, BST_CHECKED, 0)
	SendMessage(GetDlgItem(s.hwnd, idDark), BM_SETCHECK, BST_CHECKED, 0)
	SendMessage(GetDlgItem(s.hwnd, idHideSave), BM_SETCHECK, BST_CHECKED, 0)
}

// importText 让用户选一个 txt，把内容清洗后填进任务列表。
//
// 只填编辑框、不直接保存：导入之后用户往往还要删几行、
// 调整顺序，填进去让他自己按「保存」更符合预期。
func (s *settingsWin) importText() {
	path := pickTextFile(s.hwnd)
	if path == "" {
		logf("import: cancelled")
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		MessageBox(s.hwnd, "读取失败：\n"+toString(err), "悬浮清单", MB_OK|MB_ICONERROR)
		return
	}
	text := cleanImportedText(decodeTextFile(data))
	if strings.TrimSpace(text) == "" {
		MessageBox(s.hwnd, "这个文件里没有可用文本。", "悬浮清单", MB_OK|MB_ICONINFORMATION)
		return
	}

	// 和已有内容拼接，而不是覆盖 —— 用户可能是分几次导入的
	cur := GetWindowText(GetDlgItem(s.hwnd, idTasks))
	if strings.TrimSpace(cur) != "" {
		text = strings.TrimRight(cur, "\r\n") + "\r\n" + text
		text = cleanImportedText(text)
	}
	SetWindowText(GetDlgItem(s.hwnd, idTasks), text)
	n := len(parseTasks(text))
	logf("import: %s -> %d task(s)", path, n)
	s.toastOrBeep("已导入 " + itoa(n) + " 行，记得点保存")
}

// toastOrBeep 设置进程没有 overlay，不能弹 toast，改用标题栏反馈。
func (s *settingsWin) toastOrBeep(msg string) {
	SetWindowText(s.hwnd, "编辑悬浮清单 · "+msg)
}

// decodeTextFile 尽量正确地解码 txt。
//
// 中文 Windows 上记事本存出来的 txt 很可能是 GBK，
// 直接按 UTF-8 读会得到一串乱码（然后被用户当成「格式错乱」）。
// 这里先用严格 UTF-8 校验，失败再退 GBK。
func decodeTextFile(b []byte) string {
	// UTF-8 BOM
	if len(b) >= 3 && b[0] == 0xEF && b[1] == 0xBB && b[2] == 0xBF {
		return string(b[3:])
	}
	// UTF-16 LE/BE BOM
	if len(b) >= 2 && b[0] == 0xFF && b[1] == 0xFE {
		return decodeUTF16(b[2:], true)
	}
	if len(b) >= 2 && b[0] == 0xFE && b[1] == 0xFF {
		return decodeUTF16(b[2:], false)
	}
	if utf8.Valid(b) {
		return string(b)
	}
	// 不是合法 UTF-8，多半是 GBK
	if s, ok := decodeGBK(b); ok {
		return s
	}
	return string(b)
}

func decodeUTF16(b []byte, little bool) string {
	u := make([]uint16, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		if little {
			u = append(u, uint16(b[i])|uint16(b[i+1])<<8)
		} else {
			u = append(u, uint16(b[i])<<8|uint16(b[i+1]))
		}
	}
	return syscall.UTF16ToString(u)
}

// decodeGBK 用系统代码页 936 转码。
// 调 MultiByteToWideChar 比自己写 GBK 表靠谱得多，也省几百 KB。
func decodeGBK(b []byte) (string, bool) {
	if len(b) == 0 {
		return "", true
	}
	cp := codePageGBK
	n, _, _ := pMultiByteToWideChar.Call(uintptr(cp), 0,
		uintptr(unsafePointerOfBytes(&b[0])), uintptr(len(b)), 0, 0)
	if n == 0 {
		return "", false
	}
	buf := make([]uint16, n)
	pMultiByteToWideChar.Call(uintptr(cp), 0,
		uintptr(unsafePointerOfBytes(&b[0])), uintptr(len(b)),
		uintptr(unsafePointerOfU16(&buf[0])), uintptr(n))
	return syscall.UTF16ToString(buf), true
}

func (s *settingsWin) save() {
	cfg := s.store.Get()

	title := strings.TrimSpace(GetWindowText(GetDlgItem(s.hwnd, idTitle)))
	subtitle := strings.TrimSpace(GetWindowText(GetDlgItem(s.hwnd, idSubtitle)))
	tasks := parseTasks(GetWindowText(GetDlgItem(s.hwnd, idTasks)))
	level := strings.TrimSpace(GetWindowText(GetDlgItem(s.hwnd, idLevel)))
	subLevel := strings.TrimSpace(GetWindowText(GetDlgItem(s.hwnd, idSubLevel)))

	width := atoiDefault(GetWindowText(GetDlgItem(s.hwnd, idWidth)), cfg.Width)
	height := atoiDefault(GetWindowText(GetDlgItem(s.hwnd, idHeight)), cfg.PanelHeight)
	strikes := atoiDefault(GetWindowText(GetDlgItem(s.hwnd, idStrikes)), cfg.MaxStrikes)
	opacity := atoiDefault(GetWindowText(GetDlgItem(s.hwnd, idOpacity)), int(math.Round(cfg.Opacity*100)))
	zoom := atoiDefault(GetWindowText(GetDlgItem(s.hwnd, idScale)), int(math.Round(cfg.Scale*100)))
	topmost := SendMessage(GetDlgItem(s.hwnd, idTopmost), BM_GETCHECK, 0, 0) == BST_CHECKED
	dark := SendMessage(GetDlgItem(s.hwnd, idDark), BM_GETCHECK, 0, 0) == BST_CHECKED
	hideSave := SendMessage(GetDlgItem(s.hwnd, idHideSave), BM_GETCHECK, 0, 0) == BST_CHECKED

	if title == "" {
		title = "清单"
	}
	if len(tasks) == 0 {
		tasks = []Task{{Text: "新任务"}}
	}

	// 保留完成时间：设置窗口只编辑文本，勾选状态由「✔」前缀决定，
	// 但「最近三条删除线」要靠 DoneAt 排序，丢了就会退化成按行序。
	doneAt := make(map[string]int64, len(cfg.Tasks))
	for _, t := range cfg.Tasks {
		if t.Done && t.DoneAt > 0 {
			if _, dup := doneAt[t.Text]; !dup {
				doneAt[t.Text] = t.DoneAt
			}
		}
	}
	for i := range tasks {
		if tasks[i].Done {
			tasks[i].DoneAt = doneAt[tasks[i].Text]
		}
	}

	err := s.store.Update(func(c *Config) {
		c.Title = title
		c.Level = level
		c.Subtitle = subtitle
		c.SubLevel = subLevel
		c.Tasks = tasks
		c.Width = width
		c.PanelHeight = height
		c.MaxStrikes = strikes
		c.Opacity = float64(opacity) / 100
		c.Scale = float64(zoom) / 100
		c.Topmost = topmost
		c.Dark = dark
		c.HideAfterSave = hideSave
		c.HotkeyStrike = s.hotkey
	})
	if err != nil {
		logf("settings save failed: %v", err)
		MessageBox(s.hwnd, "保存失败：\n"+toString(err), "悬浮清单", MB_OK|MB_ICONERROR)
		return
	}
	logf("settings saved title=%q tasks=%d width=%d height=%d strikes=%d opacity=%d zoom=%d hotkey=%s hideAfterSave=%v",
		title, len(tasks), width, height, strikes, opacity, zoom, hotkeyString(s.hotkey), hideSave)

	// 通知面板进程重载配置（面板可能没在跑，失败也无所谓）
	if ph := FindWindow(panelClass); ph != 0 {
		PostMessage(ph, WM_RELOAD_CONFIG, 0, 0)
	}
	s.close()
}

func atoiDefault(v string, def int) int {
	v = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(v), "%"))
	if n, err := strconv.Atoi(v); err == nil {
		return n
	}
	return def
}
