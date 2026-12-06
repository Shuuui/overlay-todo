package main

// 日志：
//   suspension.log —— 常驻运行日志（启动、交互、退出原因），用于排查「跑一会儿就没了」。
//   suspension-error-<时间>.log —— 崩溃日志（panic / 启动失败），保证异常必有落地线索。
// 两者都优先写在 exe 同目录，不可写时退回 %TEMP%。

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"sync"
	"time"
)

var (
	logMu   sync.Mutex
	logFile *os.File
	verbose bool // --log 时输出高频细节（每帧上传、像素统计）
)

func initLog() {
	var cands []string
	if exe, err := os.Executable(); err == nil {
		cands = append(cands, filepath.Join(filepath.Dir(exe), "suspension.log"))
	}
	cands = append(cands, filepath.Join(os.TempDir(), "suspension.log"))

	for _, p := range cands {
		// 超过 256KB 就重开一个，避免无限增长
		if fi, err := os.Stat(p); err == nil && fi.Size() > 256*1024 {
			_ = os.Remove(p)
		}
		f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
		if err != nil {
			continue
		}
		logFile = f
		break
	}
	logf("=== start pid=%d args=%q ===", os.Getpid(), os.Args[1:])
}

// logf 始终写入运行日志。
func logf(format string, args ...any) {
	if logFile == nil {
		return
	}
	logMu.Lock()
	defer logMu.Unlock()
	fmt.Fprintf(logFile, "%s %s\n", time.Now().Format("01-02 15:04:05.000"), fmt.Sprintf(format, args...))
	_ = logFile.Sync()
}

// vlogf 只在 --log 下写入（高频、体积大）。
func vlogf(format string, args ...any) {
	if !verbose {
		return
	}
	logf(format, args...)
}

// debugf 保留原名，等价于 logf。
func debugf(format string, args ...any) { logf(format, args...) }

// guarded 包住窗口过程（syscall.NewCallback 注册的回调）。
//
// 这一点非常关键：窗口过程由 Windows 在 Go 运行时自己的 goroutine 上回调，
// 一旦里面发生 panic，main() 里的 defer recover() 根本拦不到，
// 进程会被运行时直接杀掉（exit 2）——GUI 子系统没有 stderr，
// 于是既不写 suspension.log、也不留 WER 事件，用户看到的就是「闪退且毫无痕迹」。
// 用 recover 兜住之后，异常一定会落进崩溃日志，且窗口还能继续响应。
func guarded(name string, fn func() uintptr) (ret uintptr) {
	defer func() {
		if r := recover(); r != nil {
			writeCrashLog(name + " panic: " + fmt.Sprint(r) + "\n\n" + string(debug.Stack()))
			logf("%s PANIC: %v (window kept alive)", name, r)
			ret = 0
		}
	}()
	return fn()
}

var crashOnce sync.Once

// crashOnce 只允许写一份崩溃日志，但窗口过程可能连续 panic 多次，
// 这里额外给每次 panic 追加到运行日志，便于看出是哪个回调出的问题。

// writeCrashLog 把崩溃信息写到 exe 同目录（不可写时退回 %TEMP%），返回实际路径。
func writeCrashLog(msg string) string {
	path := ""
	crashOnce.Do(func() {
		name := fmt.Sprintf("suspension-error-%s.log", time.Now().Format("20060102-150405"))
		var candidates []string
		if exe, err := os.Executable(); err == nil {
			candidates = append(candidates, filepath.Join(filepath.Dir(exe), name))
		}
		candidates = append(candidates, filepath.Join(os.TempDir(), name))
		for _, p := range candidates {
			f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
			if err != nil {
				continue
			}
			fmt.Fprintf(f, "%s\n%s\n", time.Now().Format(time.RFC3339), msg)
			f.Close()
			path = p
			break
		}
		logf("crash log written to %s", path)
	})
	return path
}
