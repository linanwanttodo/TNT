// 本地路径与 file:// URI 互转（仅可在 core 内部使用）。
//
// 来源：core/util/pathToUri.ts
package util

import (
	"fmt"
	"net/url"
	"path/filepath"
	"runtime"
	"strings"
)

// LocalPathToUri 把本地绝对路径转成 file:/// URI；已是 file:// 时原样返回并警告。
func LocalPathToUri(path string) string {
	if strings.HasPrefix(path, "file://") {
		fmt.Println("localPathToUri: path already starts with file://")
		return path
	}
	absolute := path
	if !filepath.IsAbs(absolute) {
		if resolved, err := filepath.Abs(absolute); err == nil {
			absolute = resolved
		}
	}
	if runtime.GOOS == "windows" {
		if strings.HasPrefix(absolute, `\\`) {
			// UNC 路径走 file://host/share 形式。
			trimmed := strings.TrimPrefix(absolute, `\\`)
			parts := strings.SplitN(trimmed, `\`, 2)
			u := url.URL{Scheme: "file", Host: parts[0]}
			if len(parts) > 1 {
				u.Path = "/" + filepath.ToSlash(parts[1])
			}
			return u.String()
		}
		slashed := filepath.ToSlash(absolute)
		if len(slashed) >= 2 && slashed[1] == ':' {
			u := url.URL{Scheme: "file", Path: "/" + slashed}
			return u.String()
		}
	}
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(absolute)}
	return u.String()
}

// LocalPathOrUriToPath 把 file:// URI 转回本地路径；不是 file URI 或解析失败时原样返回。
func LocalPathOrUriToPath(localPathOrUri string) string {
	if !strings.HasPrefix(localPathOrUri, "file://") {
		return localPathOrUri
	}
	// 部分调用方用 Windows 反斜杠拼 URI（file://C:\...），先换成斜杠再解析。
	if strings.Contains(localPathOrUri, "\\") {
		localPathOrUri = strings.ReplaceAll(localPathOrUri, "\\", "/")
	}
	parsed, err := url.Parse(localPathOrUri)
	if err != nil {
		return localPathOrUri
	}
	if parsed.Scheme != "file" {
		return localPathOrUri
	}
	converted, err := fileURLToPath(parsed)
	if err != nil {
		return localPathOrUri
	}
	return converted
}

// fileURLToPath 把已解析的 file URL 转成本机路径，按平台处理盘符与前导斜杠。
func fileURLToPath(parsed *url.URL) (string, error) {
	if parsed.Scheme != "file" {
		return "", fmt.Errorf("not a file URL: %s", parsed.String())
	}
	path := parsed.Path
	if unescaped, err := url.PathUnescape(path); err == nil {
		path = unescaped
	}
	if parsed.Host != "" && parsed.Host != "localhost" {
		if runtime.GOOS == "windows" {
			// 部分调用方用 url.URL{Path: "C:/..."} 生成 file://C:/...，此时 host 其实是盘符。
			if len(parsed.Host) == 2 && parsed.Host[1] == ':' {
				return filepath.FromSlash(parsed.Host + path), nil
			}
			return `\\` + parsed.Host + strings.ReplaceAll(path, "/", `\`), nil
		}
		return "", fmt.Errorf("unsupported file host: %s", parsed.Host)
	}
	if runtime.GOOS == "windows" {
		// Windows: /C:/x -> C:\x
		trimmed := strings.TrimPrefix(path, "/")
		if len(trimmed) >= 2 && trimmed[1] == ':' {
			return filepath.FromSlash(trimmed), nil
		}
		return filepath.FromSlash(path), nil
	}
	return path, nil
}
