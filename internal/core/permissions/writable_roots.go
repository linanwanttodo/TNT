// 沙箱可写根推导：工作区之外能被写入的目录来自 Write(...) 授权，
// 规则命中或一次写入被批准后扩张可写根并记审计。
package permissions

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/sandbox"
)

// WriteRootForPath 返回一次写入目标对应的可写根：目录取自身，文件取所在目录；
// 落在工作区内的目标不需要额外可写根。
func WriteRootForPath(boundary *WorkspaceBoundary, target string) (string, bool) {
	if boundary == nil {
		boundary = DefaultWorkspaceBoundary
	}
	trimmed := strings.TrimSpace(target)
	if trimmed == "" || strings.ContainsAny(trimmed, "*?") {
		return "", false
	}
	resolved := boundary.ResolvePath(trimmed)
	if resolved == "" || resolved == string(filepath.Separator) || boundary.IsWithin(resolved, "") {
		return "", false
	}
	root := resolved
	if info, err := os.Stat(resolved); err != nil || !info.IsDir() {
		root = filepath.Dir(resolved)
	}
	if root == "" || root == string(filepath.Separator) || boundary.IsWithin(root, "") {
		return "", false
	}
	return root, true
}

// WriteScopedRoots 从允许规则推导 Write(...) 授权覆盖的静态可写根（只取工作区之外的）。
func WriteScopedRoots(boundary *WorkspaceBoundary, policies []ToolPermissionPolicy) []string {
	if boundary == nil {
		boundary = DefaultWorkspaceBoundary
	}
	roots := []string{}
	for _, policy := range policies {
		if policy.Permission != PermissionAllow || policy.Tool != "Write" {
			continue
		}
		pattern, ok := stringArg(policy.ArgumentMatches, "filepath")
		if !ok {
			pattern, ok = stringArg(policy.ArgumentMatches, "file_path")
		}
		if !ok || strings.TrimSpace(pattern) == "" {
			continue
		}
		if root, ok := writeRootFromPattern(boundary, pattern); ok {
			roots = append(roots, root)
		}
	}
	return roots
}

// writeRootFromPattern 取路径模式里第一个通配符（或 ..）之前的静态前缀，解析后作为可写根。
func writeRootFromPattern(boundary *WorkspaceBoundary, pattern string) (string, bool) {
	posix := strings.ReplaceAll(strings.TrimSpace(pattern), "\\", "/")
	absolute := strings.HasPrefix(posix, "/")
	segments := []string{}
	for _, segment := range strings.Split(posix, "/") {
		if segment == "" || segment == "." {
			continue
		}
		if segment == ".." {
			if len(segments) > 0 && segments[len(segments)-1] != ".." {
				segments = segments[:len(segments)-1]
				continue
			}
			break
		}
		if strings.ContainsAny(segment, "*?") {
			break
		}
		segments = append(segments, segment)
	}
	if len(segments) == 0 {
		return "", false
	}
	prefix := strings.Join(segments, "/")
	if absolute {
		prefix = "/" + prefix
	}
	resolved := boundary.ResolvePath(prefix)
	if resolved == "" || boundary.IsWithin(resolved, "") {
		return "", false
	}
	return resolved, true
}

// ExpandWritableRoot 登记一个可写根并记审计；工作区内的根无需扩张。
func ExpandWritableRoot(sessionID string, boundary *WorkspaceBoundary, root, reason string) bool {
	if boundary == nil {
		boundary = DefaultWorkspaceBoundary
	}
	if root == "" || boundary.IsWithin(root, "") {
		return false
	}
	if !sandbox.AddWritableRoot(boundary.Root(), root) {
		return false
	}
	RecordWritableRootExpansion(sessionID, root, reason)
	return true
}
