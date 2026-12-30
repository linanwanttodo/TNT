// 平台原生剪贴板图片助手。TS 通过 Node-API 加载预编译的 .node 插件（X11 / macOS / Win32）。
//
// 来源：extensions/cli/src/utils/nativeClipboard.ts
//
// Go 无法加载 Node-API 的 .node 插件，仓库也没有无依赖的原生图片剪贴板实现，因此这里保留
// 同样的“可用则返回图片字节”接口并始终报告不可用；剪贴板链上 wl-paste / xclip / pngpaste /
// PowerShell 等命令实现会兜底。
// shortcut: 未移植 .node 原生插件的读图能力；需要原生 X11/Win32/macOS 读图时再补 cgo 或纯 Go 实现
package utils

// GetNativeClipboardImage 返回剪贴板图片的原始字节；ok=false 表示不可用或没有图片。
func GetNativeClipboardImage() ([]byte, bool) {
	return nil, false
}
