// 把语言服务器返回的 URI（file:// 或自定义 scheme）转成可读路径。
//
// URI 自身的 path 是兜底而不是最后手段的 scheme 转储：`fileURLToPath` 对不在当前盘上的
// URI 会把它重定位到 `C:\`，临时工作区的服务器返回 `/workspace/src/a.ts` 会变成
// `..\..\workspace\src\a.ts` 这种打开不了的路径。转换结果不在工作区内时，服务器自己的
// 拼写才是诚实的。
//
// 来源：core/tools/lspLocations.ts
package tools

import (
	"net/url"
	"path/filepath"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

// DescribeLSPURI 返回 URI 的可读路径；空 URI 返回 "?"。
func DescribeLSPURI(uri string) string {
	if uri == "" {
		return "?"
	}
	if !strings.HasPrefix(uri, "file://") {
		return uri
	}

	if local := lspFileURIToRelPath(uri); local != "" {
		return util.ToDisplayPath(local)
	}

	parsed, err := url.Parse(uri)
	if err != nil {
		return uri
	}
	// 没有 host 时 pathname 就是服务器想表达的路径。
	if display := util.ToDisplayPath(parsed.EscapedPath()); display != "" {
		return display
	}
	return "/"
}

// lspFileURIToRelPath 把 file:// URI 转成相对当前工作区的路径；不在工作区内或
// 无法转换时返回空串。
func lspFileURIToRelPath(uri string) string {
	parsed, err := url.Parse(uri)
	if err != nil || parsed.Host != "" && parsed.Host != "localhost" {
		return ""
	}
	local := filepath.FromSlash(parsed.Path)
	relative, err := filepath.Rel(workspaceRoot(), local)
	if err != nil || relative == "" || strings.HasPrefix(relative, "..") {
		return ""
	}
	return relative
}
