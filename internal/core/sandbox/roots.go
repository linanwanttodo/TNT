// 可写根登记：随 Write(...) 授权扩张出的工作区外可写根，按工作区登记，
// 运行时策略读取它并绑定进 bubblewrap 参数。
package sandbox

import (
	"path/filepath"
	"strings"
	"sync"
)

var (
	writableRootsMu sync.Mutex
	writableRoots   = map[string][]string{}
)

// canonicalPath 把路径归一化为真实绝对路径，避免符号链接（/var 与 /private/var）
// 和 Windows 8.3 短路径让同一目录对不上同一个登记键。
func canonicalPath(path string) string {
	abs, err := filepath.Abs(path)
	if err == nil {
		path = abs
	}
	path = filepath.Clean(path)
	tail := ""
	for current := path; ; {
		if real, err := filepath.EvalSymlinks(current); err == nil {
			if tail != "" {
				return filepath.Join(real, tail)
			}
			return filepath.Clean(real)
		}
		parent := filepath.Dir(current)
		if parent == current {
			return path
		}
		tail = filepath.Join(filepath.Base(current), tail)
		current = parent
	}
}

// AddWritableRoot 登记一个工作区外的可写根；已覆盖或工作区内时返回 false。
// 更宽的根会替换掉它覆盖的窄根。
func AddWritableRoot(workspace, root string) bool {
	if strings.TrimSpace(workspace) == "" || strings.TrimSpace(root) == "" {
		return false
	}
	ws := canonicalPath(workspace)
	cleaned := canonicalPath(root)
	if cleaned == ws || strings.HasPrefix(cleaned, ws+string(filepath.Separator)) {
		return false
	}
	writableRootsMu.Lock()
	defer writableRootsMu.Unlock()
	kept := make([]string, 0, len(writableRoots[ws])+1)
	for _, existing := range writableRoots[ws] {
		if cleaned == existing || strings.HasPrefix(cleaned, existing+string(filepath.Separator)) {
			return false
		}
		if strings.HasPrefix(existing, cleaned+string(filepath.Separator)) {
			continue
		}
		kept = append(kept, existing)
	}
	writableRoots[ws] = append(kept, cleaned)
	return true
}

// DynamicWritableRoots 返回工作区下已登记的额外可写根（按登记顺序）。
func DynamicWritableRoots(workspace string) []string {
	if strings.TrimSpace(workspace) == "" {
		return nil
	}
	ws := canonicalPath(workspace)
	writableRootsMu.Lock()
	defer writableRootsMu.Unlock()
	if len(writableRoots[ws]) == 0 {
		return nil
	}
	return append([]string(nil), writableRoots[ws]...)
}

// ResetWritableRoots 清空某个工作区的登记（测试用）。
func ResetWritableRoots(workspace string) {
	if strings.TrimSpace(workspace) == "" {
		return
	}
	writableRootsMu.Lock()
	defer writableRootsMu.Unlock()
	delete(writableRoots, canonicalPath(workspace))
}
