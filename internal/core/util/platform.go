// 平台词汇表：把 OS 名或浏览器平台字符串归类为 mac/linux/windows/unknown，
// 并提供各平台一致的快捷键标签。
//
// 来源：core/util/platform.ts
package util

import "strings"

// Platform 是跨界面共享的平台分类。
type Platform string

const (
	PlatformMac     Platform = "mac"
	PlatformLinux   Platform = "linux"
	PlatformWindows Platform = "windows"
	PlatformUnknown Platform = "unknown"
)

// PlatformFromString 归类原始平台字符串；精确 OS 名优先
// （"darwin" 含 "win" 但不是 Windows）。
func PlatformFromString(value string) Platform {
	normalized := strings.ToLower(value)
	switch normalized {
	case "darwin":
		return PlatformMac
	case "linux":
		return PlatformLinux
	case "win32":
		return PlatformWindows
	}
	if strings.Contains(normalized, "mac") {
		return PlatformMac
	}
	if strings.Contains(normalized, "linux") {
		return PlatformLinux
	}
	if strings.Contains(normalized, "win") {
		return PlatformWindows
	}
	return PlatformUnknown
}

// MetaKeyLabel 返回 Command 键的符号标签。
func MetaKeyLabel(platform Platform) string {
	if platform == PlatformMac {
		return "⌘"
	}
	return "Ctrl"
}

// MetaKeyName 返回 Command 键的名称。
func MetaKeyName(platform Platform) string {
	if platform == PlatformMac {
		return "Cmd"
	}
	return "Ctrl"
}

// AltKeyLabel 返回 Option/Alt 键的符号标签。
func AltKeyLabel(platform Platform) string {
	if platform == PlatformMac {
		return "⌥"
	}
	return "Alt"
}
