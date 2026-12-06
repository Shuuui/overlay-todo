package main

// 守护进程：用户双击 suspension.exe 时，本进程是一个极小的看护者，
// 真正画面板的是它启动的子进程（suspension.exe --panel）。
//
// 为什么需要它：访问违例（0xc0000005）这类原生崩溃发生在 Go 运行时之外，
// recover() 抓不到，进程会直接消失、来不及写任何日志 —— 这正是用户看到的
// 「打开过一会闪退」。唯一可靠的办法是让另一个进程发现它没了并重新拉起来。
//
// 规则：
//   - 子进程退出码为 0  → 用户主动退出（托盘/菜单/单实例提示），看护者也退出。
//   - 子进程退出码非 0  → 异常终止，等 1.5 秒后重启。
//   - 2 分钟内重启超过 3 次 → 判定为持续性故障，停下来提示用户，避免无限重启。
//   - 看护者自身不建窗口、不占托盘，只在任务管理器里多出一个小进程。

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
)

const (
	maxRestarts   = 3
	restartWindow = 2 * time.Minute
	restartDelay  = 1500 * time.Millisecond
)

// runSupervisor 启动子进程并守护它。返回值即进程退出码来源。
func runSupervisor() {
	exe, err := os.Executable()
	if err != nil {
		exe = os.Args[0]
	}
	exe, _ = filepath.Abs(exe)

	// 把用户传进来的其余参数透传给面板子进程（如 --settings / --selftest），
	// 否则 supervision 会把它们吞掉，双击带参数启动就会「什么也没发生」。
	childArgs := []string{"--panel"}
	childArgs = append(childArgs, os.Args[1:]...)

	var restarts []time.Time
	first := true

	for {
		cmd := exec.Command(exe, childArgs...)
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		cmd.Stdout = nil
		cmd.Stderr = nil
		cmd.Stdin = nil
		if err := cmd.Start(); err != nil {
			logf("supervisor: failed to start panel: %v", err)
			writeCrashLog("supervisor: failed to start panel: " + err.Error())
			MessageBox(0, "无法启动悬浮窗进程。\n\n请把 suspension.exe 与其余文件放在同一个目录。",
				"悬浮清单", MB_OK|MB_ICONERROR)
			return
		}
		if first {
			logf("supervisor: panel started pid=%d", cmd.Process.Pid)
			first = false
		} else {
			logf("supervisor: panel restarted pid=%d", cmd.Process.Pid)
		}

		err = cmd.Wait()
		code := exitCodeOf(err)
		logf("supervisor: panel exited err=%v code=%d", err, code)

		if code == 0 {
			// 用户主动退出
			logf("supervisor: clean exit, stopping")
			return
		}

		now := time.Now()
		kept := restarts[:0]
		for _, t := range restarts {
			if now.Sub(t) < restartWindow {
				kept = append(kept, t)
			}
		}
		restarts = append(kept, now)
		if len(restarts) > maxRestarts {
			logf("supervisor: too many crashes (%d in %v), giving up", len(restarts), restartWindow)
			writeCrashLog("panel crashed repeatedly; last exit code " + itoa(code) + ". See suspension.log for details.")
			MessageBox(0, "悬浮清单在短时间内多次异常退出，已停止自动重启。\n\n"+
				"常见原因：游戏加速/画面增强类软件（如游戏加加、MSI Afterburner）\n"+
				"往本程序里注入模块导致冲突。可以尝试退出这类软件后再启动。\n\n"+
				"详细日志见程序目录下的 suspension.log。",
				"悬浮清单", MB_OK|MB_ICONWARNING|MB_TOPMOST|MB_SETFOREGROUND)
			return
		}

		logf("supervisor: restarting in %v (crash #%d)", restartDelay, len(restarts))
		time.Sleep(restartDelay)
	}
}

// exitCodeOf 从 Wait 的错误里取出退出码。
func exitCodeOf(err error) int {
	if err == nil {
		return 0
	}
	if ee, ok := err.(*exec.ExitError); ok {
		if ws, ok := ee.Sys().(syscall.WaitStatus); ok {
			return ws.ExitStatus()
		}
	}
	return -1
}
