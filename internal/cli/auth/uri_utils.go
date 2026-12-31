// Package auth 提供 CLI 认证配置用到的 URI 转换工具。
// 来源：extensions/cli/src/auth/uriUtils.ts
package auth

import (
	"net/url"
	"path/filepath"
	"runtime"
	"strings"
)

// PathToURI 把本地路径转成 file:// URI（先规范化路径，相对路径按当前目录解析）。
func PathToURI(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	// Node 的 pathToFileURL 在 Windows 上把盘符写成 C:/...；ToSlash 保持一致。
	abs = filepath.ToSlash(abs)
	if strings.HasPrefix(abs, "//") {
		// UNC 路径 //server/share/file -> file://server/share/file
		host, rest, _ := strings.Cut(strings.TrimPrefix(abs, "//"), "/")
		u := url.URL{Scheme: "file", Host: host, Path: "/" + rest}
		return u.String()
	}
	// Windows 盘符路径需要前置斜杠，才能生成 file:///C:/... 形式。
	if len(abs) >= 2 && abs[1] == ':' {
		abs = "/" + abs
	}
	u := url.URL{Scheme: "file", Path: abs}
	return u.String()
}

// SlugToURI 把 slug 编码成 slug:// URI。
func SlugToURI(slug string) string {
	return "slug://" + slug
}

// URIToPath 把 file:// URI 还原成本地路径；非 file URI 或解析失败返回 nil。
func URIToPath(uri string) *string {
	if !strings.HasPrefix(uri, "file://") {
		return nil
	}
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "file" {
		return nil
	}
	// Node 的 fileURLToPath 在 Unix 上拒绝带 host 的 file URI（UNC 仅 Windows 有效）。
	if u.Host != "" && u.Host != "localhost" {
		if runtime.GOOS != "windows" {
			return nil
		}
		// Windows 上把 host 视为 UNC 服务器名。
		p := "/" + u.Host + u.Path
		if decoded, err := url.PathUnescape(p); err == nil {
			p = decoded
		}
		out := filepath.FromSlash(p)
		return &out
	}
	p := u.Path
	if p == "" {
		return nil
	}
	if decoded, err := url.PathUnescape(p); err == nil {
		p = decoded
	}
	if runtime.GOOS == "windows" {
		// Windows 上只接受 /C:/... 形式，缺少盘符的路径与 Node 一样视为非法。
		if len(p) >= 4 && p[0] == '/' && p[2] == ':' && p[3] == '/' {
			p = p[1:]
		} else {
			return nil
		}
	}
	p = filepath.FromSlash(p)
	return &p
}

// URIToSlug 从 slug:// URI 取出 slug；不是 slug URI 时返回 nil。
func URIToSlug(uri string) *string {
	if !strings.HasPrefix(uri, "slug://") {
		return nil
	}
	slug := uri[len("slug://"):]
	return &slug
}
