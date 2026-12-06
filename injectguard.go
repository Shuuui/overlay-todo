package main

// 反注入加固：阻断第三方覆盖层（overlay）注入本进程。
//
// ── 为什么需要它 ──────────────────────────────────────────────
// 本机装着「游戏加加」(GamePP)。它会给任何**成为前台窗口**的进程注入
// GPP64.dll 来画自己的覆盖层（能在我们进程的 stderr 里看到它的
// "GAMEPP-IPC-OVERLAY" 命名信号量日志）。而 GPP64.dll 3.7.57.625 在
// 访问违例 0xc0000005 上崩溃，错误偏移固定 0x9e956 —— 崩溃发生在
// **我们的进程里**，Go 的 recover() 与窗口过程的 guarded() 完全拦不到，
// 于是用户看到的就是「设置窗口/右键菜单一闪就消失，任何日志都没有」。
//
// Windows 事件日志里的成对记录（GPP64.dll 0xc0000005 + ntdll.dll
// 0xc0000005 偏移 0x1a12d）就是这条路径的铁证。
//
// ── 做法 ────────────────────────────────────────────────────
// 两道 Windows 官方的进程缓解策略：
//
//  1. ProcessExtensionPointDisablePolicy —— 禁止 AppInit_DLLs / 全局钩子
//     这类扩展点把 DLL 塞进本进程。这条对输入法安全，但对 GamePP 无效
//     （实测它绕过扩展点，直接手动映射 DLL），所以只作为基础加固。
//
//  2. ProcessSignaturePolicy(MicrosoftSignedOnly) —— 本进程之后只允许加载
//     微软签名的 DLL。这条**实测能挡住 GPP64.dll**（连点右键 8 次不再崩，
//     事件日志零新增）。
//
// 第 2 条有代价：它会同样挡住第三方输入法。本机默认输入法是微信输入法
// （system32\wetype_tip.dll，腾讯签名），启用后设置窗口里就打不了中文。
// 所以第 2 条**只在检测到「游戏加加」正在运行时才启用** —— 只有这种
// 情况下才真的需要它，其余时候保持输入法完全正常。
//
// 策略是进程级、不可撤销的，所以留了 --no-inject-guard 作为排查开关。

const (
	// PROCESS_MITIGATION_POLICY 枚举（processthreadsapi.h）
	processExtensionPointDisablePolicy = 6
	processSignaturePolicy             = 8

	// PROCESS_MITIGATION_EXTENSION_POINT_DISABLE_POLICY.Flags 的位
	flagDisableExtensionPoints = 1

	// PROCESS_MITIGATION_BINARY_SIGNATURE_POLICY.Flags 的位
	flagMicrosoftSignedOnly = 1
)

// setMitigation 调用 SetProcessMitigationPolicy。这些策略的入参都是一个
// 4 字节的 Flags 位域，所以直接传 &flags。
func setMitigation(policy int32, flags uint32) bool {
	r, _, _ := pSetProcessMitigationPolicy.Call(
		uintptr(policy), uintptr(unsafePointerOf(&flags)), 4)
	return r != 0
}

// applyInjectionGuard 在创建任何窗口之前调用。
func applyInjectionGuard() bool {
	if hasArg("--no-inject-guard") {
		logf("injection guard: disabled by --no-inject-guard")
		return false
	}
	ok := setMitigation(processExtensionPointDisablePolicy, flagDisableExtensionPoints)
	logf("injection guard: extensionPointDisable=%v", ok)

	// 只有在「游戏加加」确实在跑的时候才上强策略，否则会连带
	// 禁掉用户自己的输入法（本机是微信输入法，非微软签名）。
	if !processRunning("GamePP.exe") {
		logf("injection guard: GamePP not running, signature policy skipped (IME stays working)")
		return ok
	}

	// 强策略只拦「新的」模块加载，所以先把输入法 DLL 抢先进来，
	// 否则设置窗口里就打不了中文了。
	n, failed := preloadInputMethodDlls()
	logf("injection guard: preloaded %d IME dll(s), failed=%v, wetype=%v",
		n, failed, GetModuleHandleByName("wetype_tip.dll") != 0)

	ok2 := setMitigation(processSignaturePolicy, flagMicrosoftSignedOnly)
	logf("injection guard: GamePP detected -> microsoftSignedOnly=%v", ok2)
	return ok || ok2
}

// gamePPInjected 检查本进程里是否已经有 GamePP 的覆盖层 DLL。
// 有的话说明加固没赶在注入之前生效，应该明确告诉用户去加排除名单。
func gamePPInjected() bool {
	for _, name := range []string{"GPP64.dll", "GPP32.dll", "GamePP.dll"} {
		if GetModuleHandleByName(name) != 0 {
			return true
		}
	}
	return false
}
