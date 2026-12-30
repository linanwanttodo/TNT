// 路径守卫：把候选路径锚定到 root 上，拒绝逃出 root 的路径。
// 这是纯字符串判断，不跟随符号链接；
// 需要符号链接语义的调用方必须自行对结果再做文件系统检查。
//
// 来源：core/utils/pathGuard.ts
package utils

import (
	"fmt"
	"path/filepath"
	"strings"
)

// ResolveWithin 把 candidate 解析到 root 之下并拒绝落在 root 之外的路径。
func ResolveWithin(root, candidate string) (string, error) {
	resolvedRoot, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	resolved := candidate
	if !filepath.IsAbs(candidate) {
		resolved = filepath.Join(resolvedRoot, candidate)
	}
	resolved = filepath.Clean(resolved)

	rel, relErr := filepath.Rel(resolvedRoot, resolved)
	if relErr != nil || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return "", fmt.Errorf("Path %s is outside the allowed root %s", resolved, resolvedRoot)
	}
	return resolved, nil
}

// AssertWithin 与 ResolveWithin 相同，用于不需要返回路径的调用点。
func AssertWithin(root, candidate string) (string, error) {
	return ResolveWithin(root, candidate)
}
