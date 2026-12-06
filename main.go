package main

// 程序入口。默认只跑一个进程，直接显示面板（runPanel）。
//
//	suspension.exe              → 显示悬浮窗（默认）
//	suspension.exe --supervise  → 可选的看护者（supervisor.go），负责崩溃后自动拉起
//
// 为什么默认不再是看护者：看护者每次启动都要 exec 自己的 exe，
// 这种「程序拉起自己」的行为最容易被安全软件（火绒 HIPS 等）判成可疑，
// 反而让双击更容易被拦。默认单进程最不容易惹麻烦；
// 需要自动重启时再加 --supervise。
//
// 面板侧另有针对「静默退出」的加固：
//  1) 外部发来的 WM_CLOSE 一律无视，面板保持可见（旧版会让 DefWindowProc
//     销毁窗口 -> PostQuitMessage -> 消息循环退出 -> 进程静默消失且无日志）。
//  2) 消息循环意外退出时自动重建窗口继续运行。
//  3) 全程写 suspension.log，能看清启动、交互与每一次退出原因。

import (
	"os"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"time"
	"unsafe"
)

func main() {
	initLog()

	defer func() {
		if r := recover(); r != nil {
			p := writeCrashLog("panic: " + toString(r) + "\n" + string(debug.Stack()))
			logf("PANIC: %v", r)
			MessageBox(0, "程序遇到错误并已退出。\n\n日志："+p, "悬浮清单", MB_OK|MB_ICONERROR)
		}
	}()

	runtime.LockOSThread()

	SetProcessDPIAware()

	// 诊断日志（--log / --selftest 时输出高频细节）
	if hasArg("--log") || hasArg("--selftest") {
		verbose = true
	}

	// 调试工具：先于单实例检查处理，避免被互斥体挡住
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "--shot":
			runShot(os.Args[2:])
			return
		case "--render":
			out := "preview.png"
			if len(os.Args) > 2 {
				out = os.Args[2]
			}
			savePreview(LoadStore().Get(), out)
			return
		case "--probe":
			if len(os.Args) > 3 {
				px, _ := strconv.Atoi(os.Args[2])
				py, _ := strconv.Atoi(os.Args[3])
				println("class at", px, py, "=", windowClassAt(int32(px), int32(py)))
			}
			return
		case "--sendmsg":
			// 测试辅助：--sendmsg <窗口类名> <消息号> [wParam] [lParam]
			if len(os.Args) > 3 {
				h := FindWindow(os.Args[2])
				mv, _ := strconv.ParseUint(os.Args[3], 0, 32)
				var wp, lp uint64
				if len(os.Args) > 4 {
					wp, _ = strconv.ParseUint(os.Args[4], 0, 32)
				}
				if len(os.Args) > 5 {
					lp, _ = strconv.ParseUint(os.Args[5], 0, 32)
				}
				ok := PostMessage(h, uint32(mv), uintptr(wp), uintptr(lp))
				println("hwnd", uintptr(h), "posted", uint32(mv), "w", wp, "l", lp, "ok", ok)
			}
			return
		case "--sendmsgchild":
			// 测试辅助：给子控件发消息 --sendmsgchild <父窗口类名> <控件ID> <消息号> [wParam] [lParam]
			// （--sendmsg 只能找顶层窗口，点不到 EDIT 这类子控件）
			if len(os.Args) > 4 {
				parent := FindWindow(os.Args[2])
				id, _ := strconv.Atoi(os.Args[3])
				child := GetDlgItem(parent, int32(id))
				mv, _ := strconv.ParseUint(os.Args[4], 0, 32)
				var wp, lp uint64
				if len(os.Args) > 5 {
					wp, _ = strconv.ParseUint(os.Args[5], 0, 32)
				}
				if len(os.Args) > 6 {
					lp, _ = strconv.ParseUint(os.Args[6], 0, 32)
				}
				ok := PostMessage(child, uint32(mv), uintptr(wp), uintptr(lp))
				println("parent", uintptr(parent), "child", uintptr(child), "posted", uint32(mv), "w", wp, "l", lp, "ok", ok)
			}
			return
		case "--rclick":
			// 测试辅助：--rclick <x> <y> 在屏幕坐标处模拟一次真实右键
			if len(os.Args) > 3 {
				px, _ := strconv.Atoi(os.Args[2])
				py, _ := strconv.Atoi(os.Args[3])
				RightClickAt(px, py)
				println("rclick at", px, py)
			}
			return
		case "--settext":
			// 测试辅助：--settext <父窗口类名> <控件ID> <文本>
			if len(os.Args) > 4 {
				parent := FindWindow(os.Args[2])
				id, _ := strconv.Atoi(os.Args[3])
				child := GetDlgItem(parent, int32(id))
				SetWindowText(child, os.Args[4])
				println("settext parent", uintptr(parent), "child", uintptr(child))
			}
			return
		case "--gettext":
			// 测试辅助：--gettext <父窗口类名> <控件ID>
			if len(os.Args) > 3 {
				parent := FindWindow(os.Args[2])
				id, _ := strconv.Atoi(os.Args[3])
				child := GetDlgItem(parent, int32(id))
				println("gettext parent", uintptr(parent), "child", uintptr(child), "=", GetWindowText(child))
			}
			return
		case "--getsel":
			// 测试辅助：--getsel <父窗口类名> <控件ID> 打印当前选区
			if len(os.Args) > 3 {
				parent := FindWindow(os.Args[2])
				id, _ := strconv.Atoi(os.Args[3])
				child := GetDlgItem(parent, int32(id))
				var a, b uint32
				SendMessage(child, EM_GETSEL,
					uintptr(unsafe.Pointer(&a)), uintptr(unsafe.Pointer(&b)))
				println("getsel", a, b, "textlen", GetWindowTextLength(child))
			}
			return
		case "--keycombo":
			// 测试辅助：--keycombo <vk十六进制> [ctrl|alt|shift ...] 真实注入一次组合键
			if len(os.Args) > 2 {
				vk, _ := strconv.ParseInt(os.Args[2], 0, 32)
				var mods []int32
				for _, a := range os.Args[3:] {
					switch strings.ToLower(a) {
					case "ctrl":
						mods = append(mods, 0x11)
					case "alt":
						mods = append(mods, 0x12)
					case "shift":
						mods = append(mods, 0x10)
					}
				}
				for _, m := range mods {
					KeybdEvent(m, false)
					time.Sleep(40 * time.Millisecond)
				}
				KeybdEvent(int32(vk), false)
				time.Sleep(40 * time.Millisecond)
				KeybdEvent(int32(vk), true)
				time.Sleep(40 * time.Millisecond)
				for i := len(mods) - 1; i >= 0; i-- {
					KeybdEvent(mods[i], true)
					time.Sleep(30 * time.Millisecond)
				}
				println("keycombo sent vk", vk)
			}
			return
		case "--importfile":
			// 测试辅助：--importfile <路径> 走一遍「读文件 → 解码 → 清洗」
			if len(os.Args) > 2 {
				data, err := os.ReadFile(os.Args[2])
				if err != nil {
					println("read err", err.Error())
					return
				}
				println("bytes", len(data))
				s := cleanImportedText(decodeTextFile(data))
				lines := strings.Split(s, "\n")
				println("lines", len(lines))
				for i, ln := range lines {
					if i >= 6 {
						println("...")
						break
					}
					println(i, "=["+ln+"]")
				}
			}
			return
		case "--setclip":
			// 测试辅助：--setclip <文本> 把文本写进剪贴板
			if len(os.Args) > 2 {
				ok := writeClipboardText(os.Args[2])
				println("setclip ok", ok)
			}
			return
		case "--cleantest":
			// 测试辅助：读剪贴板 → 清洗 → 打印（用于验证 cleanImportedText）
			s, ok := readClipboardText()
			println("read ok", ok, "len", len(s))
			s = cleanImportedText(s)
			println("clean len", len(s))
			for i, line := range strings.Split(s, "\n") {
				println("line", i, "=["+line+"]", "bytes", len(line))
			}
			return
		case "--info":
			wa := primaryWorkArea()
			println("screen", GetSystemMetrics(SM_CXSCREEN), "x", GetSystemMetrics(SM_CYSCREEN))
			println("work", wa.Left, wa.Top, wa.Right, wa.Bottom)
			println("dpi", int(GetDeviceCaps(GetDC(0), LOGPIXELSX)))
			println("class@100,100", windowClassAt(100, 100))
			return
		case "--dblclick":
			// 测试辅助：--dblclick <x> <y> 在屏幕坐标处模拟一次真实双击
			if len(os.Args) > 3 {
				px, _ := strconv.Atoi(os.Args[2])
				py, _ := strconv.Atoi(os.Args[3])
				DoubleClickAt(px, py)
				println("dblclick at", px, py)
			}
			return
		case "--click":
			// 测试辅助：--click <x> <y> 把光标移过去并模拟一次左键单击
			if len(os.Args) > 3 {
				px, _ := strconv.Atoi(os.Args[2])
				py, _ := strconv.Atoi(os.Args[3])
				ClickAt(px, py)
				println("click at", px, py)
			}
			return
		case "--where":
			// 诊断：报告窗口的实际位置/可见性/样式，以及它中心点处最上层的窗口类名。
			// --where [类名] 默认查面板，传 --where SuspensionSettings 可查设置窗口。
			cls := panelClass
			if len(os.Args) > 2 {
				cls = os.Args[2]
			}
			h := FindWindow(cls)
			if h == 0 {
				println(cls, "not found")
				return
			}
			println("class", cls)
			var r RECT
			GetWindowRect(h, &r)
			println("hwnd", uintptr(h), "rect", r.Left, r.Top, r.Right, r.Bottom)
			println("visible", IsWindowVisible(h))
			println("style", GetWindowLongPtr(h, -16), "exstyle", GetWindowLongPtr(h, -20))
			cx := (r.Left + r.Right) / 2
			cy := (r.Top + r.Bottom) / 2
			println("class at center", cx, cy, "=", windowClassAt(cx, cy))
			// 实验：从另一个进程强制置顶，看是否生效
			ok := SetWindowPos(h, HWND_TOPMOST, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_NOACTIVATE|SWP_FRAMECHANGED)
			ex3 := GetWindowLongPtr(h, GWL_EXSTYLE)
			println("force topmost ok", ok, "exstyle", ex3, "bit", ex3&WS_EX_TOPMOST != 0)
			println("class at center after", cx, cy, "=", windowClassAt(cx, cy))
			return
		}
	}

	if len(os.Args) > 1 && os.Args[1] == "--supervise" {
		// 可选角色：看护者。它自己不开窗口，只负责拉起并守护面板进程。
		runSupervisor()
		return
	}

	if len(os.Args) > 1 && os.Args[1] == "--settings-win" {
		// 独立设置进程：只负责设置窗口，不碰面板。
		os.Exit(runSettingsProcess())
		return
	}

	// 默认角色（也是 --panel 角色）：直接显示面板。
	os.Exit(runPanel())
}

// runSettingsProcess 是独立设置窗口进程的主体。
// 与面板进程完全隔离：这个进程里出任何问题都不会影响悬浮窗。
func runSettingsProcess() int {
	const ERROR_ALREADY_EXISTS = 183

	// 单实例：避免连点两下弹出两个设置窗口
	if m, err := CreateMutex("SuspensionSettings_9F2A"); m == 0 || err == ERROR_ALREADY_EXISTS {
		if h := FindWindow(settingsClass); h != 0 {
			ShowWindow(h, SW_SHOWNORMAL)
			SetForegroundWindow(h)
		}
		logf("settings already running, exiting")
		return 0
	}

	InitCommonControls(ICC_BAR_CLASSES)

	// 反注入加固：必须在创建窗口、成为前台窗口之前完成，
	// 否则「游戏加加」式的覆盖层会抢先注入并可能在它的代码里崩溃。
	applyInjectionGuard()

	store := LoadStore()
	logf("settings process start pid=%d path=%s", os.Getpid(), store.Path())

	if !createSettingsWindow(store) {
		p := writeCrashLog("settings window create failed")
		MessageBox(0, "无法创建设置窗口。\n日志："+p, "悬浮清单", MB_OK|MB_ICONERROR)
		return 1
	}

	for {
		var m msg
		r := GetMessage(&m, 0, 0, 0)
		if r == 0 || r == -1 {
			logf("settings message loop exit r=%d", r)
			break
		}
		if currentSettings != nil && IsDialogMessage(currentSettings.hwnd, &m) {
			continue
		}
		TranslateMessage(&m)
		DispatchMessage(&m)
	}
	logf("settings process exit")
	return 0
}

// runPanel 是真正显示悬浮窗的进程主体，返回进程退出码。
func runPanel() int {
	// 单实例：用命名互斥体。注意 CreateMutexW 在「已存在」时也会返回有效句柄，
	// 只有 last error 为 ERROR_ALREADY_EXISTS(183) 才代表已有实例。
	const ERROR_ALREADY_EXISTS = 183
	mutex, mutexErr := CreateMutex("SuspensionOverlay_9F2A")
	if mutex == 0 {
		p := writeCrashLog("CreateMutex failed")
		MessageBox(0, "无法创建互斥体，程序无法启动。\n日志："+p, "悬浮清单", MB_OK|MB_ICONERROR)
		return 1
	}
	logf("mutex=%d err=%d", uintptr(mutex), mutexErr)
	if mutexErr == ERROR_ALREADY_EXISTS {
		// 已有实例在跑：把 --settings 请求转发过去；否则明确提示，绝不静默退出。
		existing := FindWindow(panelClass)
		logf("already running, existing hwnd=%d", uintptr(existing))
		forwardSettings := false
		for _, a := range os.Args {
			if a == "--settings" {
				forwardSettings = true
			}
		}
		if existing != 0 && forwardSettings {
			PostMessage(existing, WM_OPEN_SETTINGS, 0, 0)
			return 0
		}
		MessageBox(0, "悬浮清单已经在运行了。\n\n请看屏幕右上角的面板，\n或任务栏右下角的托盘图标。",
			"悬浮清单", MB_OK|MB_ICONINFORMATION|MB_TOPMOST|MB_SETFOREGROUND)
		return 0
	}

	InitCommonControls(ICC_BAR_CLASSES)
	logf("common controls ok")

	// 反注入加固：必须在创建窗口、成为前台窗口之前完成，
	// 否则「游戏加加」式的覆盖层会抢先注入并可能在它的代码里崩溃。
	applyInjectionGuard()

	store := LoadStore()
	logf("store loaded path=%s tasks=%d", store.Path(), len(store.Get().Tasks))

	o := newOverlay(store)
	logf("overlay allocated")

	inst := GetModuleHandle()
	logf("hinstance=%d", uintptr(inst))

	if !o.create(inst) {
		p := writeCrashLog("CreateWindowEx failed")
		MessageBox(0, "创建悬浮窗失败。\n日志："+p, "悬浮清单", MB_OK|MB_ICONERROR)
		return 1
	}
	logf("created, hwnd=%d", uintptr(o.hwnd))
	o.bind()
	o.addTray()
	logf("tray added")
	o.show(true)
	logf("shown visible=%v", IsWindowVisible(o.hwnd))
	o.registerHotkeys()

	for _, a := range os.Args {
		if a == "--selftest" {
			runSelfTest(o)
			return 0
		}
	}
	for _, a := range os.Args {
		if a == "--settings" {
			openSettings(o)
		}
	}

	// 启动确认气泡：双击后如果只看到这个气泡没了、面板也不见，
	// 才能确认是「面板被盖住」而不是「程序没起来」。
	// 自检模式下不弹，避免干扰截图。
	if !hasArg("--selftest") {
		o.toast("悬浮清单已启动")
		// Windows 11 会把新图标塞进任务栏的「^」溢出区里，
		// 用户很容易以为没有托盘入口；弹一次气泡告诉他图标在哪。
		trayBalloon("悬浮清单已启动",
			"图标在任务栏右下角（可能被折叠在 ^ 里）。\r\n单击图标 = 打开设置，右键 = 显示/隐藏/退出。")
	}

	// 主循环：意外退出时自动重建，只有用户主动退出才真正结束进程。
	logf("entering message loop")
	for {
		var m msg
		r := GetMessage(&m, 0, 0, 0)
		if r == 0 || r == -1 {
			logf("message loop exit r=%d msg=0x%04X quitRequested=%v", r, m.message, o.quitRequested)
			if o.quitRequested {
				break
			}
			// 非主动退出（窗口被别人销毁 / 收到 WM_QUIT）：重建窗口继续跑，
			// 避免用户看到「面板突然消失」。
			o.hwnd = 0
			o.resetMemDC()
			time.Sleep(300 * time.Millisecond)
			if !o.create(inst) {
				p := writeCrashLog("recreate window failed after unexpected loop exit")
				logf("recreate failed")
				MessageBox(0, "悬浮窗意外关闭且无法重建。\n日志："+p, "悬浮清单", MB_OK|MB_ICONERROR)
				return 1
			}
			o.bind()
			o.addTray()
			o.show(true)
			o.registerHotkeys()
			logf("recreated after unexpected exit, hwnd=%d", uintptr(o.hwnd))
			continue
		}
		TranslateMessage(&m)
		DispatchMessage(&m)
	}

	logf("clean shutdown")
	destroyToast()
	return 0
}

func toString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case error:
		return x.Error()
	default:
		return "unknown error"
	}
}

// hasArg 判断命令行里是否出现过某个开关（不看位置）。
func hasArg(name string) bool {
	for _, a := range os.Args {
		if a == name {
			return true
		}
	}
	return false
}
