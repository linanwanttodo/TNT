// 目录的唯一拼写：解析符号链接，让同一目录的多种写法可比。
//
// realpath 会跟随符号链接（macOS 的 /var → /private/var、Windows 的 8.3 短名），
// 直接比较原始拼写会把同一目录判成不同目录。无法解析（文件已删）时保留解析后的绝对路径，
// 调用方自己的存在性检查仍然有意义。
//
// 来源：core/util/canonicalPath.ts
package util

import "path/filepath"

// CanonicalPath 返回路径的真实拼写；解析失败时退回绝对路径。
func CanonicalPath(localPath string) string {
	resolved := localPath
	if abs, err := filepath.Abs(localPath); err == nil {
		resolved = abs
	}
	if real, err := filepath.EvalSymlinks(resolved); err == nil {
		return real
	}
	return resolved
}

// SameDirectory 判断两个路径是否指向同一目录，无论拼写如何。
func SameDirectory(a, b string) bool {
	return CanonicalPath(a) == CanonicalPath(b)
}
