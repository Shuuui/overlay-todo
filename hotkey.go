package main

// 全局快捷键。
//
// 需求：一个「快速划线」的全局快捷键，并且用户可以自己改。
//
// 实现要点：
//   - RegisterHotKey 挂在面板窗口上，系统直接往面板投 WM_HOTKEY，
//     不需要键盘钩子（钩子既要 DLL 又要注入，风险大得多）；
//   - 快捷键编码成 mods<<16 | vk 存进配置，这样一个整数就够；
//   - MOD_NOREPEAT 避免按住不放时连续划线；
//   - 注册失败（被别的程序占了）只提示、不崩。

import (
	"fmt"
	"strings"
)

const (
	hotkeyIDStrike = 1
	hotkeyIDOpen   = 2

	// VK 常量（只列录制/显示要用到的）
	vkBack    = 0x08
	vkTab     = 0x09
	vkReturn  = 0x0D
	vkEscape  = 0x1B
	vkSpace   = 0x20
	vkPrior   = 0x21
	vkNext    = 0x22
	vkEnd     = 0x23
	vkHome    = 0x24
	vkLeft    = 0x25
	vkUp      = 0x26
	vkRight   = 0x27
	vkDown    = 0x28
	vkInsert  = 0x2D
	vkDelete  = 0x2E
	vkShift   = 0x10
	vkControl = 0x11
	vkMenu    = 0x12
	vkF1      = 0x70
	vkF24     = 0x87
)

// hotkeyCode 把修饰键与虚拟键码打包。
func hotkeyCode(mods uint32, vk uint32) uint32 {
	return (mods&0xffff)<<16 | (vk & 0xffff)
}

func hotkeyMods(code uint32) uint32 { return (code >> 16) & 0xffff }
func hotkeyVK(code uint32) uint32   { return code & 0xffff }

// hotkeyString 生成「Ctrl+Alt+D」这样的可读形式。
func hotkeyString(code uint32) string {
	if code == 0 {
		return "未设置"
	}
	mods := hotkeyMods(code)
	vk := hotkeyVK(code)
	var parts []string
	if mods&MOD_CONTROL != 0 {
		parts = append(parts, "Ctrl")
	}
	if mods&MOD_ALT != 0 {
		parts = append(parts, "Alt")
	}
	if mods&MOD_SHIFT != 0 {
		parts = append(parts, "Shift")
	}
	parts = append(parts, vkName(vk))
	return strings.Join(parts, "+")
}

func vkName(vk uint32) string {
	switch {
	case vk >= 0x41 && vk <= 0x5A: // A-Z
		return string(rune('A' + vk - 0x41))
	case vk >= 0x30 && vk <= 0x39: // 0-9
		return string(rune('0' + vk - 0x30))
	case vk >= vkF1 && vk <= vkF24:
		return fmt.Sprintf("F%d", vk-vkF1+1)
	}
	switch vk {
	case vkBack:
		return "Backspace"
	case vkTab:
		return "Tab"
	case vkReturn:
		return "Enter"
	case vkEscape:
		return "Esc"
	case vkSpace:
		return "Space"
	case vkPrior:
		return "PageUp"
	case vkNext:
		return "PageDown"
	case vkEnd:
		return "End"
	case vkHome:
		return "Home"
	case vkLeft:
		return "Left"
	case vkUp:
		return "Up"
	case vkRight:
		return "Right"
	case vkDown:
		return "Down"
	case vkInsert:
		return "Insert"
	case vkDelete:
		return "Delete"
	}
	return fmt.Sprintf("VK%02X", vk)
}

// registerHotkeys 按当前配置重新注册全部快捷键。
// 每次都先注销，避免改完快捷键后旧的那个还生效。
func (o *overlay) registerHotkeys() {
	if o.hwnd == 0 {
		return
	}
	UnregisterHotKey(o.hwnd, hotkeyIDStrike)
	UnregisterHotKey(o.hwnd, hotkeyIDOpen)

	cfg := o.store.Get()

	if code := cfg.HotkeyStrike; code != 0 {
		ok := RegisterHotKey(o.hwnd, hotkeyIDStrike,
			hotkeyMods(code)|MOD_NOREPEAT, hotkeyVK(code))
		logf("hotkey strike %s registered=%v", hotkeyString(code), ok)
		if !ok {
			o.toast("快捷键 " + hotkeyString(code) + " 被占用，换一个试试")
		}
	}
	if code := cfg.HotkeyOpen; code != 0 {
		ok := RegisterHotKey(o.hwnd, hotkeyIDOpen,
			hotkeyMods(code)|MOD_NOREPEAT, hotkeyVK(code))
		logf("hotkey open %s registered=%v", hotkeyString(code), ok)
	}
}

func (o *overlay) unregisterHotkeys() {
	if o.hwnd == 0 {
		return
	}
	UnregisterHotKey(o.hwnd, hotkeyIDStrike)
	UnregisterHotKey(o.hwnd, hotkeyIDOpen)
}

// handleHotkey 处理 WM_HOTKEY。
func (o *overlay) handleHotkey(id uint32) {
	switch id {
	case hotkeyIDStrike:
		o.strikeNext()
	case hotkeyIDOpen:
		openSettings(o)
	}
}

// strikeNext 把「第一条还没完成的任务」划掉。
//
// 之所以是「第一条未完成」而不是「当前悬停的那条」：
// 全局快捷键按下时鼠标通常不在面板上，用光标位置判断没有意义；
// 清单本来就是从上往下推进的，划掉最上面那条未完成项正符合使用节奏。
func (o *overlay) strikeNext() {
	cfg := o.store.Get()
	for i, t := range cfg.Tasks {
		if !t.Done {
			o.toggleRow(i)
			return
		}
	}
	o.toast("全部已完成")
}
