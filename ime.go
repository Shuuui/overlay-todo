package main

// 输入法 DLL 预加载。
//
// 背景：反注入加固里最有效的一道是 ProcessSignaturePolicy(MicrosoftSignedOnly)，
// 它只允许本进程继续加载「微软签名」的 DLL。这一道能把「游戏加加」的
// GPP64.dll 挡在门外（实测有效），但它不区分敌我 —— 同样会挡住第三方
// 输入法（本机是微信输入法 system32\wetype_tip.dll，腾讯签名）。
//
// 该策略只拦「新的」模块加载，已经在本进程里的模块不受影响。所以在设置
// 策略之前，先把系统里注册的中文输入法 DLL 全部 LoadLibrary 一遍，
// 之后输入法自己再引用时就是已加载状态，可以正常打字。
//
// 输入法 DLL 的注册位置（任选其一，各家实现不同）：
//   HKLM\SOFTWARE\Microsoft\CTF\TIP\{CLSID}\InprocServer32   (默认值 = DLL 路径)
//   HKLM\SOFTWARE\Classes\CLSID\{CLSID}\InprocServer32       (默认值 = DLL 路径)
// 所以先枚举 CTF\TIP 下的 CLSID，再逐个去这两处取路径。

import (
	"os"
	"strings"
	"syscall"
	"unsafe"
)

var (
	advapi32            = syscall.NewLazyDLL("advapi32.dll")
	pRegOpenKeyExW      = advapi32.NewProc("RegOpenKeyExW")
	pRegEnumKeyExW      = advapi32.NewProc("RegEnumKeyExW")
	pRegQueryValueExW   = advapi32.NewProc("RegQueryValueExW")
	pRegCloseKey        = advapi32.NewProc("RegCloseKey")
	pLoadLibraryW       = kernel32.NewProc("LoadLibraryW")
)

const (
	hkeyCurrentUser  = 0x80000001
	hkeyLocalMachine = 0x80000002
	keyRead          = 0x00020019
	regSz            = 1
)

type hkey uintptr

func regOpen(root uintptr, sub string) hkey {
	var out uintptr
	r, _, _ := pRegOpenKeyExW.Call(root,
		uintptr(unsafe.Pointer(utf16p(sub))), 0, keyRead,
		uintptr(unsafe.Pointer(&out)))
	if r != 0 {
		return 0
	}
	return hkey(out)
}

func (k hkey) close() {
	if k != 0 {
		pRegCloseKey.Call(uintptr(k))
	}
}

// subkeys 返回该键下所有子键名。
func (k hkey) subkeys() []string {
	var out []string
	buf := make([]uint16, 256)
	for i := uint32(0); ; i++ {
		n := uint32(len(buf))
		r, _, _ := pRegEnumKeyExW.Call(uintptr(k), uintptr(i),
			uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n)),
			0, 0, 0, 0)
		if r != 0 {
			break
		}
		out = append(out, syscall.UTF16ToString(buf[:n]))
	}
	return out
}

// str 读一个 REG_SZ 值。
func (k hkey) str(name string) string {
	var typ uint32
	buf := make([]uint16, 512)
	n := uint32(len(buf) * 2)
	r, _, _ := pRegQueryValueExW.Call(uintptr(k),
		uintptr(unsafe.Pointer(utf16p(name))), 0,
		uintptr(unsafe.Pointer(&typ)),
		uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n)))
	if r != 0 || typ != regSz || n < 2 {
		return ""
	}
	return syscall.UTF16ToString(buf[:n/2])
}

// preloadInputMethodDlls 把已注册的输入法 DLL 抢先加载进本进程，
// 返回成功加载的数量与其中失败的路径（用于日志）。
func preloadInputMethodDlls() (int, []string) {
	var clsids []string
	seen := map[string]bool{}
	for _, root := range []uintptr{hkeyLocalMachine, hkeyCurrentUser} {
		k := regOpen(root, `SOFTWARE\Microsoft\CTF\TIP`)
		if k == 0 {
			continue
		}
		for _, c := range k.subkeys() {
			if !strings.HasPrefix(c, "{") || seen[c] {
				continue
			}
			seen[c] = true
			clsids = append(clsids, c)
		}
		k.close()
	}

	loaded := 0
	var failed []string
	done := map[string]bool{}
	for _, c := range clsids {
		var dll string
		for _, base := range []string{
			`SOFTWARE\Microsoft\CTF\TIP\` + c + `\InprocServer32`,
			`SOFTWARE\Classes\CLSID\` + c + `\InprocServer32`,
		} {
			for _, root := range []uintptr{hkeyLocalMachine, hkeyCurrentUser} {
				k := regOpen(root, base)
				if k == 0 {
					continue
				}
				if dll == "" {
					dll = k.str("")
				}
				k.close()
			}
			if dll != "" {
				break
			}
		}
		if dll == "" || done[strings.ToLower(dll)] {
			continue
		}
		done[strings.ToLower(dll)] = true
		if _, err := os.Stat(dll); err != nil {
			continue
		}
		h, _, _ := pLoadLibraryW.Call(uintptr(unsafe.Pointer(utf16p(dll))))
		if h != 0 {
			loaded++
		} else {
			failed = append(failed, dll)
		}
	}
	return loaded, failed
}
