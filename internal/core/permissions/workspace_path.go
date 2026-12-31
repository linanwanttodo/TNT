// 工作区边界：路径解析、符号链接跟随与附件目录判定，是写入/读取权限的根基。
//
// 来源：core/permissions/workspacePath.ts
package permissions

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

// ErrPathOutsideRoot 表示路径逃出允许的根目录。
var ErrPathOutsideRoot = errors.New("path is outside the allowed root")

// resolveWithin 把 candidate 解析到 root 之下，拒绝落在 root 之外的路径。
// 纯字符串判断，不跟随符号链接。
func resolveWithin(root, candidate string) (string, error) {
	resolvedRoot, err := filepath.Abs(root)
	if err != nil {
		resolvedRoot = root
	}
	resolvedRoot = filepath.Clean(resolvedRoot)
	resolved := resolvePathFrom(resolvedRoot, candidate)
	rel, relErr := filepath.Rel(resolvedRoot, resolved)
	if relErr != nil || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return "", errors.New("Path " + resolved + " is outside the allowed root " + resolvedRoot)
	}
	return resolved, nil
}

// resolvePathFrom 等价于 path.resolve(base, target)：绝对 target 直接采用。
func resolvePathFrom(base, target string) string {
	if filepath.IsAbs(target) {
		return filepath.Clean(target)
	}
	// Windows 上以 / 或 \ 开头的路径没有盘符、IsAbs 为 false，但语义是当前盘根路径。
	if runtime.GOOS == "windows" && (strings.HasPrefix(target, "/") || strings.HasPrefix(target, `\`)) {
		if abs, err := filepath.Abs(filepath.Clean(target)); err == nil {
			return abs
		}
	}
	return filepath.Clean(filepath.Join(base, target))
}

// resolveExistingPrefix 解析可能尚不存在的路径：尽量跟随符号链接，
// 悬空链接按链接处理，尚未创建的文件按真实父目录度量。
func resolveExistingPrefix(target string, depth int) string {
	var missing []string
	cursor := target
	for {
		var info os.FileInfo
		var statErr error
		info, statErr = os.Lstat(cursor)
		if statErr == nil && info != nil {
			if info.Mode()&os.ModeSymlink != 0 && depth < 40 {
				if linkTarget, err := os.Readlink(cursor); err == nil {
					resolvedLink := resolvePathFrom(filepath.Dir(cursor), linkTarget)
					next := append([]string{resolvedLink}, missing...)
					return resolveExistingPrefix(filepath.Join(next...), depth+1)
				}
				return cursor
			}
			if real, err := filepath.EvalSymlinks(cursor); err == nil {
				return filepath.Join(append([]string{real}, missing...)...)
			}
			return filepath.Join(append([]string{cursor}, missing...)...)
		}
		parent := filepath.Dir(cursor)
		if parent == cursor {
			return filepath.Join(append([]string{cursor}, missing...)...)
		}
		missing = append([]string{filepath.Base(cursor)}, missing...)
		cursor = parent
	}
}

// WorkspaceBoundary 是一次运行所属的工作区，以实例承载以便并发会话不共享根目录。
type WorkspaceBoundary struct {
	mu              sync.RWMutex
	rootProvider    func() string
	additionalRoots []string
}

// NewWorkspaceBoundary 用固定根目录创建边界。
func NewWorkspaceBoundary(root string) *WorkspaceBoundary {
	return &WorkspaceBoundary{rootProvider: func() string { return root }}
}

// NewWorkspaceBoundaryWithProvider 用每次调用求值的根目录提供者创建边界。
func NewWorkspaceBoundaryWithProvider(provider func() string) *WorkspaceBoundary {
	if provider == nil {
		provider = func() string {
			if cwd, err := os.Getwd(); err == nil {
				return cwd
			}
			return "."
		}
	}
	return &WorkspaceBoundary{rootProvider: provider}
}

// Root 返回工作区真实根目录；目录已删除时回退到原字符串。
func (b *WorkspaceBoundary) Root() string {
	b.mu.RLock()
	provider := b.rootProvider
	b.mu.RUnlock()
	if provider == nil {
		return "."
	}
	raw := provider()
	if real, err := filepath.EvalSymlinks(raw); err == nil {
		return real
	}
	return raw
}

// SetAdditionalDirectories 设置宿主额外授予的绝对根目录（ACP）。
func (b *WorkspaceBoundary) SetAdditionalDirectories(directories []string) {
	resolved := make([]string, 0, len(directories))
	for _, directory := range directories {
		abs, err := filepath.Abs(directory)
		if err != nil {
			abs = directory
		}
		resolved = append(resolved, resolveExistingPrefix(abs, 0))
	}
	b.mu.Lock()
	b.additionalRoots = resolved
	b.mu.Unlock()
}

// AdditionalDirectories 返回额外根目录副本。
func (b *WorkspaceBoundary) AdditionalDirectories() []string {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return append([]string(nil), b.additionalRoots...)
}

// Roots 返回主根目录加额外根目录。
func (b *WorkspaceBoundary) Roots() []string {
	return append([]string{b.Root()}, b.AdditionalDirectories()...)
}

// IsWithin 报告路径是否落在工作区内；不可用的路径一律按外部处理。
func (b *WorkspaceBoundary) IsWithin(filePath any, root string) bool {
	text, ok := filePath.(string)
	if !ok || strings.TrimSpace(text) == "" {
		return false
	}
	base := root
	if base == "" {
		base = b.Root()
	}
	resolved := resolveExistingPrefix(resolvePathFrom(base, text), 0)
	var roots []string
	if root != "" {
		roots = []string{root}
	} else {
		roots = b.Roots()
	}
	for _, candidate := range roots {
		// 根目录也要解析到真实路径，否则 Windows 8.3 短路径（RUNNER~1）与解析后的长路径对不上。
		candidate = resolveExistingPrefix(candidate, 0)
		within := resolved == candidate || strings.HasPrefix(resolved, candidate+string(filepath.Separator))
		if !within && runtime.GOOS == "windows" {
			lowerResolved := strings.ToLower(resolved)
			lowerCandidate := strings.ToLower(candidate)
			within = lowerResolved == lowerCandidate || strings.HasPrefix(lowerResolved, lowerCandidate+string(filepath.Separator))
		}
		if within {
			return true
		}
	}
	return false
}

// ResolvePath 返回路径的真实位置：相对路径按主根目录解析，`..` 折叠，尽量跟随符号链接。
func (b *WorkspaceBoundary) ResolvePath(filePath string) string {
	return resolveExistingPrefix(resolvePathFrom(b.Root(), filePath), 0)
}

// RelativePaths 返回解析后路径相对每个根目录的 POSIX 形式，按长度升序排列。
func (b *WorkspaceBoundary) RelativePaths(filePath string) []string {
	resolved := b.ResolvePath(filePath)
	roots := b.Roots()
	forms := make([]string, 0, len(roots))
	for _, root := range roots {
		rel, err := filepath.Rel(root, resolved)
		if err != nil {
			rel = resolved
		}
		forms = append(forms, filepath.ToSlash(rel))
	}
	sort.SliceStable(forms, func(i, j int) bool { return len(forms[i]) < len(forms[j]) })
	return forms
}

// ResolveWithinWorkspace 用字符串守卫把模型给出的路径解析到某个根目录下；不匹配返回 nil。
func (b *WorkspaceBoundary) ResolveWithinWorkspace(filePath string) *string {
	for _, root := range b.Roots() {
		if resolved, err := resolveWithin(root, filePath); err == nil {
			return &resolved
		}
	}
	return nil
}

// DefaultWorkspaceBoundary 是单会话进程的进程级边界。
// shortcut: Go 侧没有隐式 async 工作区作用域，这里回退到进程 cwd；需要上下文的调用方自行构造 WorkspaceBoundary。
var DefaultWorkspaceBoundary = NewWorkspaceBoundaryWithProvider(func() string {
	return util.WorkspaceRoot(context.Background())
})

// WorkspaceRoot 返回默认边界的根目录。
func WorkspaceRoot() string {
	return DefaultWorkspaceBoundary.Root()
}

// SetAdditionalWorkspaceDirectories 设置默认边界的额外目录。
func SetAdditionalWorkspaceDirectories(directories []string) {
	DefaultWorkspaceBoundary.SetAdditionalDirectories(directories)
}

// AdditionalWorkspaceDirectories 返回默认边界的额外目录。
func AdditionalWorkspaceDirectories() []string {
	return DefaultWorkspaceBoundary.AdditionalDirectories()
}

// IsWithinWorkspace 用默认边界判断路径是否在工作区内。
func IsWithinWorkspace(filePath any, root string) bool {
	return DefaultWorkspaceBoundary.IsWithin(filePath, root)
}

// ResolveWithinWorkspace 用默认边界解析路径。
func ResolveWithinWorkspace(filePath string) *string {
	return DefaultWorkspaceBoundary.ResolveWithinWorkspace(filePath)
}

// attachmentsRoot 返回附件存储根目录：TNT_ATTACHMENTS_DIR → TNT_GLOBAL_DIR/attachments → ~/.tnt/attachments。
func attachmentsRoot() string {
	absOrCwd := func(value string) string {
		if filepath.IsAbs(value) {
			return value
		}
		if cwd, err := os.Getwd(); err == nil {
			return resolvePathFrom(cwd, value)
		}
		return value
	}
	if override := os.Getenv("TNT_ATTACHMENTS_DIR"); override != "" {
		return absOrCwd(override)
	}
	base := ""
	if globalDir := os.Getenv("TNT_GLOBAL_DIR"); globalDir != "" {
		base = absOrCwd(globalDir)
	} else if home, err := os.UserHomeDir(); err == nil {
		base = filepath.Join(home, ".tnt")
	}
	return filepath.Join(base, "attachments")
}

// IsWithinAttachmentsDir 报告路径是否落在附件存储中，符号链接按实际落点判定。
func IsWithinAttachmentsDir(filePath any, boundary *WorkspaceBoundary) bool {
	text, ok := filePath.(string)
	if !ok || strings.TrimSpace(text) == "" {
		return false
	}
	if boundary == nil {
		boundary = DefaultWorkspaceBoundary
	}
	expanded := text
	if text == "~" || strings.HasPrefix(text, "~/") {
		home, err := os.UserHomeDir()
		if err == nil {
			if text == "~" {
				expanded = home
			} else {
				expanded = filepath.Join(home, text[2:])
			}
		}
	}
	root := resolveExistingPrefix(attachmentsRoot(), 0)
	resolved := resolveExistingPrefix(resolvePathFrom(boundary.Root(), expanded), 0)
	return resolved == root || strings.HasPrefix(resolved, root+string(filepath.Separator))
}
