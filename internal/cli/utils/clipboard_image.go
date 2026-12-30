// 从系统剪贴板读取图片（Wayland 的 wl-paste、X11 的 xclip、WSL/macOS/Windows 的脚本通道）。
// Linux 优先 wl-paste，再 xclip，最后原生 X11 助手；输出 MIME 类型按文件头嗅探并校验支持范围。
//
// 来源：extensions/cli/src/utils/clipboardImage.ts
package utils

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
)

// ClipboardImage 是剪贴板图片的原始字节与归一化 MIME 类型。
type ClipboardImage struct {
	Bytes    []byte
	MimeType string
}

// ClipboardReadOptions 是剪贴板图片读取/探测的可选参数。
type ClipboardReadOptions struct {
	Env      map[string]string
	Platform string
}

// 测试可替换的外部调用钩子：执行剪贴板命令、读取原生图片助手。
var (
	clipboardRunCommand   = RunClipboardCommand
	clipboardNativeReader = GetNativeClipboardImage
)

var supportedImageMimeTypes = []string{
	"image/png",
	"image/jpeg",
	"image/webp",
	"image/gif",
}

// PowerShell 保存剪贴板图片的脚本。目标路径通过环境变量 TNT_CLIPBOARD_PATH 传入，
// 脚本本身是常量，路径始终是数据。
const powershellSaveScript = "Add-Type -AssemblyName System.Windows.Forms; " +
	"Add-Type -AssemblyName System.Drawing; " +
	"$path = $env:TNT_CLIPBOARD_PATH; " +
	"$img = [System.Windows.Forms.Clipboard]::GetImage(); " +
	"if ($img) { $img.Save($path, [System.Drawing.Imaging.ImageFormat]::Png); Write-Output 'ok' } else { Write-Output 'empty' }"

// AppleScript 把剪贴板图片写到文件的脚本；目标路径通过 argv 传入。
const applescriptSaveScript = "on run argv\n" +
	"set the clipboard to (the clipboard as «class PNGf»)\n" +
	"set png_data to (the clipboard as «class PNGf»)\n" +
	"set file_ref to open for access (item 1 of argv) with write permission\n" +
	"write png_data to file_ref\n" +
	"close access file_ref\n" +
	"end run"

func baseMimeType(mimeType string) string {
	base, _, _ := strings.Cut(mimeType, ";")
	return strings.ToLower(strings.TrimSpace(base))
}

func isWaylandSession(env map[string]string) bool {
	return env["WAYLAND_DISPLAY"] != "" || env["XDG_SESSION_TYPE"] == "wayland"
}

func isWSL(env map[string]string) bool {
	return env["WSL_DISTRO_NAME"] != "" || env["WSL_INTEROP"] != ""
}

func isSupportedImageMimeType(mimeType string) bool {
	base := baseMimeType(mimeType)
	for _, candidate := range supportedImageMimeTypes {
		if candidate == base {
			return true
		}
	}
	return false
}

func selectPreferredImageMimeType(mimeTypes []string) string {
	type normalizedType struct {
		raw  string
		base string
	}
	normalized := make([]normalizedType, 0, len(mimeTypes))
	for _, entry := range mimeTypes {
		trimmed := strings.TrimSpace(entry)
		if trimmed == "" {
			continue
		}
		normalized = append(normalized, normalizedType{raw: trimmed, base: baseMimeType(trimmed)})
	}
	for _, preferred := range supportedImageMimeTypes {
		for _, candidate := range normalized {
			if candidate.base == preferred {
				return candidate.raw
			}
		}
	}
	return ""
}

func detectImageMimeType(bytes []byte) string {
	if len(bytes) >= 3 && bytes[0] == 0xff && bytes[1] == 0xd8 {
		return "image/jpeg"
	}
	if len(bytes) >= 8 && bytes[0] == 0x89 && bytes[1] == 0x50 && bytes[2] == 0x4e && bytes[3] == 0x47 {
		return "image/png"
	}
	if len(bytes) >= 6 {
		header := string(bytes[:6])
		if header == "GIF87a" || header == "GIF89a" {
			return "image/gif"
		}
	}
	if len(bytes) >= 12 && string(bytes[:4]) == "RIFF" && string(bytes[8:12]) == "WEBP" {
		return "image/webp"
	}
	return "application/octet-stream"
}

// splitTypes 拆分剪贴板返回的 MIME 类型列表；ok=false 表示命令未成功（TS 的 undefined）。
func splitTypes(output []byte, ok bool) ([]string, bool) {
	if !ok {
		return nil, false
	}
	lines := strings.Split(strings.ReplaceAll(string(output), "\r\n", "\n"), "\n")
	types := make([]string, 0, len(lines))
	for _, line := range lines {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			types = append(types, trimmed)
		}
	}
	return types, true
}

// 以下 readVia* 返回值语义：ok=false 表示通道不可用（TS undefined），
// ok=true 且 image=nil 表示通道应答但没有图片（TS null）。

func readViaWlPaste() (*ClipboardImage, bool) {
	output, ran := clipboardRunCommand("wl-paste", []string{"--list-types"}, ClipboardCommandOptions{TimeoutMs: 1000})
	types, defined := splitTypes(output, ran)
	if !defined {
		return nil, false
	}

	mimeType := selectPreferredImageMimeType(types)
	if mimeType == "" {
		return nil, true
	}

	bytes, ok := clipboardRunCommand("wl-paste", []string{"--type", mimeType, "--no-newline"}, ClipboardCommandOptions{TimeoutMs: 5000})
	if !ok {
		return nil, false
	}
	if len(bytes) == 0 {
		return nil, true
	}
	return &ClipboardImage{Bytes: bytes, MimeType: baseMimeType(mimeType)}, true
}

func readViaXclip() (*ClipboardImage, bool) {
	output, ran := clipboardRunCommand(
		"xclip",
		[]string{"-selection", "clipboard", "-t", "TARGETS", "-o"},
		ClipboardCommandOptions{TimeoutMs: 1000},
	)
	types, defined := splitTypes(output, ran)
	if !defined {
		return nil, false
	}

	mimeType := selectPreferredImageMimeType(types)
	if mimeType == "" {
		return nil, true
	}

	bytes, ok := clipboardRunCommand(
		"xclip",
		[]string{"-selection", "clipboard", "-t", mimeType, "-o"},
		ClipboardCommandOptions{TimeoutMs: 5000},
	)
	if !ok {
		return nil, false
	}
	if len(bytes) == 0 {
		return nil, true
	}
	return &ClipboardImage{Bytes: bytes, MimeType: baseMimeType(mimeType)}, true
}

func readViaPowerShell() (*ClipboardImage, bool) {
	tmpFile := filepath.Join(os.TempDir(), "tnt-wsl-clip-"+uuid.NewString()+".png")
	defer os.Remove(tmpFile)

	winPath, ok := clipboardRunCommand("wslpath", []string{"-w", tmpFile}, ClipboardCommandOptions{TimeoutMs: 1000})
	if !ok {
		return nil, false
	}
	psPath := strings.TrimSpace(string(winPath))
	if psPath == "" {
		return nil, true
	}

	result, ok := clipboardRunCommand(
		"powershell.exe",
		[]string{"-NoProfile", "-Command", powershellSaveScript},
		ClipboardCommandOptions{TimeoutMs: 5000, Env: map[string]string{"TNT_CLIPBOARD_PATH": psPath}},
	)
	if !ok {
		return nil, false
	}
	if strings.TrimSpace(string(result)) != "ok" {
		return nil, true
	}
	bytes, err := os.ReadFile(tmpFile)
	if err != nil || len(bytes) == 0 {
		return nil, true
	}
	return &ClipboardImage{Bytes: bytes, MimeType: "image/png"}, true
}

func readViaMacOS() (*ClipboardImage, bool) {
	tmpFile := filepath.Join(os.TempDir(), "tnt-macos-clip-"+uuid.NewString()+".png")
	defer os.Remove(tmpFile)

	_, ok := clipboardRunCommand("osascript", []string{"-e", applescriptSaveScript, tmpFile}, ClipboardCommandOptions{TimeoutMs: 5000})
	if !ok {
		return nil, false
	}
	bytes, err := os.ReadFile(tmpFile)
	if err != nil || len(bytes) == 0 {
		return nil, true
	}
	return &ClipboardImage{Bytes: bytes, MimeType: "image/png"}, true
}

func readViaWindows() (*ClipboardImage, bool) {
	tmpFile := filepath.Join(os.TempDir(), "tnt-win-clip-"+uuid.NewString()+".png")
	defer os.Remove(tmpFile)

	result, ok := clipboardRunCommand(
		"powershell.exe",
		[]string{"-NoProfile", "-Command", powershellSaveScript},
		ClipboardCommandOptions{TimeoutMs: 5000, Env: map[string]string{"TNT_CLIPBOARD_PATH": tmpFile}},
	)
	if !ok {
		return nil, false
	}
	if strings.TrimSpace(string(result)) != "ok" {
		return nil, true
	}
	bytes, err := os.ReadFile(tmpFile)
	if err != nil || len(bytes) == 0 {
		return nil, true
	}
	return &ClipboardImage{Bytes: bytes, MimeType: "image/png"}, true
}

func readViaNative() (*ClipboardImage, bool) {
	bytes, ok := clipboardNativeReader()
	if !ok || len(bytes) == 0 {
		return nil, false
	}
	return &ClipboardImage{Bytes: bytes, MimeType: detectImageMimeType(bytes)}, true
}

// ReadClipboardImage 读取剪贴板图片；没有可读图片时返回 nil。
func ReadClipboardImage(options ClipboardReadOptions) *ClipboardImage {
	env := resolveEnv(options.Env)
	platform := resolvePlatform(options.Platform)

	var image *ClipboardImage
	defined := false

	if platform == "linux" {
		wsl := isWSL(env)
		if isWaylandSession(env) || wsl {
			image, defined = readViaWlPaste()
		}
		if !defined {
			image, defined = readViaXclip()
		}
		if image == nil && wsl {
			// TS 的 (await readViaPowerShell()) ?? image：只有脚本通道给出结果时才覆盖。
			if alt, altOK := readViaPowerShell(); altOK {
				image, defined = alt, true
			}
		}
		if !defined {
			image, defined = readViaNative()
		}
	} else if platform == "darwin" {
		image, defined = readViaMacOS()
		if !defined {
			image, defined = readViaNative()
		}
	} else if isWindowsPlatform(platform) {
		image, defined = readViaWindows()
		if !defined {
			image, defined = readViaNative()
		}
	}

	if image == nil {
		return nil
	}
	if !isSupportedImageMimeType(image.MimeType) {
		coreutil.Logger.Debug("Clipboard image has an unsupported MIME type", "mimeType", image.MimeType)
		return nil
	}
	return image
}

func clipboardTypes(env map[string]string) ([]string, bool) {
	// 辅助命令名与参数都是常量，环境只决定先试哪一个。
	if isWaylandSession(env) || isWSL(env) {
		output, ran := clipboardRunCommand("wl-paste", []string{"--list-types"}, ClipboardCommandOptions{TimeoutMs: 1000})
		if types, defined := splitTypes(output, ran); defined {
			return types, true
		}
	}

	output, ran := clipboardRunCommand(
		"xclip",
		[]string{"-selection", "clipboard", "-t", "TARGETS", "-o"},
		ClipboardCommandOptions{TimeoutMs: 1000},
	)
	return splitTypes(output, ran)
}

var (
	nativeStatusMu       sync.Mutex
	nativeStatusCached   bool
	nativeStatusAt       time.Time
	nativeStatusHasImage bool
)

func nativeHasImage() bool {
	now := time.Now()
	nativeStatusMu.Lock()
	if nativeStatusCached && now.Sub(nativeStatusAt) < 5*time.Second {
		hasImage := nativeStatusHasImage
		nativeStatusMu.Unlock()
		return hasImage
	}
	nativeStatusMu.Unlock()

	image, ok := clipboardNativeReader()
	hasImage := ok && len(image) > 0

	nativeStatusMu.Lock()
	nativeStatusCached = true
	nativeStatusAt = now
	nativeStatusHasImage = hasImage
	nativeStatusMu.Unlock()
	return hasImage
}

// resetNativeStatusCache 供测试在用例之间清空原生探测缓存。
func resetNativeStatusCache() {
	nativeStatusMu.Lock()
	nativeStatusCached = false
	nativeStatusAt = time.Time{}
	nativeStatusHasImage = false
	nativeStatusMu.Unlock()
}

// ClipboardHasImage 是输入框使用的廉价状态探测；完整读图在粘贴时发生。
func ClipboardHasImage(options ClipboardReadOptions) bool {
	env := resolveEnv(options.Env)
	platform := resolvePlatform(options.Platform)

	if platform == "linux" {
		if types, defined := clipboardTypes(env); defined {
			for _, entry := range types {
				if isSupportedImageMimeType(entry) {
					return true
				}
			}
			return false
		}
		return nativeHasImage()
	}

	if platform == "darwin" {
		info, ok := clipboardRunCommand("osascript", []string{"-e", "clipboard info"}, ClipboardCommandOptions{TimeoutMs: 1000})
		if ok {
			text := string(info)
			return strings.Contains(text, "«class PNGf»") || strings.Contains(text, "«class TIFF»") || strings.Contains(text, "picture")
		}
		return nativeHasImage()
	}

	if isWindowsPlatform(platform) {
		count, ok := clipboardRunCommand(
			"powershell.exe",
			[]string{"-NoProfile", "-Command", "Get-Clipboard -Format Image | Measure-Object | Select-Object -ExpandProperty Count"},
			ClipboardCommandOptions{TimeoutMs: 1000},
		)
		if ok {
			parsed := strings.TrimSpace(string(count))
			value := 0
			for _, ch := range parsed {
				if ch < '0' || ch > '9' {
					value = 0
					break
				}
				value = value*10 + int(ch-'0')
			}
			return value > 0
		}
		return nativeHasImage()
	}

	return false
}
