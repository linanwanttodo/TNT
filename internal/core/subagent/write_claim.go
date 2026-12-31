// 子 agent 写路径声明：启动前归一化 write_paths，运行时校验写目标是否落在声明内，
// 并行前检查声明是否重叠。
package subagent

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// ErrWriteOutsideClaim 表示写目标不在本次子运行的声明范围内。
var ErrWriteOutsideClaim = errors.New("write path is outside this sub-agent's declared write_paths")

// WritePathSet 是归一化后的写路径声明。WholeWorkspace 表示写者没有声明
// write_paths，因而占用整个工作区，只能与其他写者串行。
type WritePathSet struct {
	// Paths 是绝对、已清理、尽量解析符号链接后的路径。
	Paths []string
	// WholeWorkspace 声明整个工作区。
	WholeWorkspace bool
	// WorkspaceRoot 是 WholeWorkspace 声明使用的工作区根。
	WorkspaceRoot string
}

// Empty 表示没有声明任何写权限（只读）。
func (s WritePathSet) Empty() bool {
	return !s.WholeWorkspace && len(s.Paths) == 0
}

// Roots 返回用于约束写工具的根路径列表。
func (s WritePathSet) Roots() []string {
	if s.WholeWorkspace {
		if s.WorkspaceRoot == "" {
			return nil
		}
		return []string{s.WorkspaceRoot}
	}
	return append([]string(nil), s.Paths...)
}

// NormalizeWritePaths 校验并归一化声明的 write_paths：拒绝通配符、空项、
// 越出工作区的路径与符号链接逃逸。空列表返回空的声明（只读）。
func NormalizeWritePaths(workspaceRoot string, raw []string) (WritePathSet, error) {
	root, err := normalizeClaimRoot(workspaceRoot)
	if err != nil {
		return WritePathSet{}, err
	}
	if len(raw) == 0 {
		return WritePathSet{}, nil
	}
	out := WritePathSet{WorkspaceRoot: root}
	seen := map[string]bool{}
	for i, entry := range raw {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			return WritePathSet{}, fmt.Errorf("write_paths[%d]: path is required", i)
		}
		if strings.ContainsAny(entry, "*?[") {
			return WritePathSet{}, fmt.Errorf("write_paths[%d]: globs are not allowed (%q)", i, entry)
		}
		abs, err := resolveClaimPath(root, entry)
		if err != nil {
			return WritePathSet{}, fmt.Errorf("write_paths[%d]: %w", i, err)
		}
		if !PathWithin(root, abs) {
			return WritePathSet{}, fmt.Errorf("write_paths[%d]: path %q is outside the workspace", i, entry)
		}
		key := foldClaimPath(abs)
		if seen[key] {
			continue
		}
		seen[key] = true
		out.Paths = append(out.Paths, abs)
	}
	return out, nil
}

// WholeWorkspaceWriteClaim 为未声明 write_paths 的写者生成整个工作区的声明。
func WholeWorkspaceWriteClaim(workspaceRoot string) (WritePathSet, error) {
	root, err := normalizeClaimRoot(workspaceRoot)
	if err != nil {
		return WritePathSet{}, err
	}
	return WritePathSet{WholeWorkspace: true, WorkspaceRoot: root}, nil
}

// Overlaps 判断两个声明是否冲突（相同、父子关系，或大小写不敏感文件系统上等价）。
func (s WritePathSet) Overlaps(other WritePathSet) bool {
	if s.Empty() || other.Empty() {
		return false
	}
	if s.WholeWorkspace || other.WholeWorkspace {
		if s.WorkspaceRoot == "" || other.WorkspaceRoot == "" {
			return true
		}
		return PathWithin(s.WorkspaceRoot, other.WorkspaceRoot) ||
			PathWithin(other.WorkspaceRoot, s.WorkspaceRoot)
	}
	for _, a := range s.Paths {
		for _, b := range other.Paths {
			if PathWithin(a, b) || PathWithin(b, a) {
				return true
			}
		}
	}
	return false
}

// ValidateNonOverlappingWriteClaims 在声明之间存在重叠时返回错误。
func ValidateNonOverlappingWriteClaims(claims []WritePathSet) error {
	for i := range claims {
		if claims[i].Empty() {
			continue
		}
		for j := i + 1; j < len(claims); j++ {
			if claims[j].Empty() {
				continue
			}
			if claims[i].Overlaps(claims[j]) {
				return fmt.Errorf("write path conflict between task %d and task %d", i+1, j+1)
			}
		}
	}
	return nil
}

// AllowsPath 判断 target 是否落在声明范围内；空声明不允许任何写入。
func (s WritePathSet) AllowsPath(target string) bool {
	if s.Empty() {
		return false
	}
	abs, err := resolveClaimRealPath(target)
	if err != nil {
		return false
	}
	if s.WholeWorkspace {
		if s.WorkspaceRoot == "" {
			return true
		}
		return PathWithin(s.WorkspaceRoot, abs)
	}
	for _, root := range s.Paths {
		if PathWithin(root, abs) {
			return true
		}
	}
	return false
}

type writeClaimContextKey struct{}

// WithSubagentWriteClaim 把写路径声明放进子运行上下文，供写工具校验。
func WithSubagentWriteClaim(ctx context.Context, claim WritePathSet) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, writeClaimContextKey{}, claim)
}

// SubagentWriteClaim 返回子运行上下文里的写路径声明；不在子运行内时返回 nil。
func SubagentWriteClaim(ctx context.Context) *WritePathSet {
	if ctx == nil {
		return nil
	}
	claim, ok := ctx.Value(writeClaimContextKey{}).(WritePathSet)
	if !ok {
		return nil
	}
	return &claim
}

// AuthorizeWritePath 校验写目标：不在子运行内时放行，在子运行内时拒绝声明外路径。
func AuthorizeWritePath(ctx context.Context, target string) error {
	claim := SubagentWriteClaim(ctx)
	if claim == nil {
		return nil
	}
	if !claim.AllowsPath(target) {
		return fmt.Errorf("%w: %s", ErrWriteOutsideClaim, target)
	}
	return nil
}

// PathWithin 判断 path 是 root 本身或其子路径，大小写不敏感文件系统上折叠大小写。
func PathWithin(root, path string) bool {
	if root == "" || path == "" {
		return false
	}
	if foldClaimPaths() {
		root = strings.ToLower(root)
		path = strings.ToLower(path)
	}
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

func normalizeClaimRoot(root string) (string, error) {
	root = strings.TrimSpace(root)
	if root == "" {
		return "", fmt.Errorf("workspace root is required for write_paths")
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return "", fmt.Errorf("resolve workspace root: %w", err)
	}
	abs = filepath.Clean(abs)
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return abs, nil
	}
	return real, nil
}

func resolveClaimPath(workspaceRoot, raw string) (string, error) {
	path := raw
	if !filepath.IsAbs(path) {
		path = filepath.Join(workspaceRoot, path)
	}
	return resolveClaimRealPath(path)
}

// resolveClaimRealPath 解析最深的已存在祖先，让尚不存在的文件声明也无法经符号链接父目录逃逸。
func resolveClaimRealPath(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	abs = filepath.Clean(abs)
	tail := ""
	cur := abs
	for {
		if real, err := filepath.EvalSymlinks(cur); err == nil {
			return filepath.Join(real, tail), nil
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return abs, nil
		}
		if info, err := os.Lstat(cur); err == nil && info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("cannot resolve symlink path %q", path)
		}
		tail = filepath.Join(filepath.Base(cur), tail)
		cur = parent
	}
}

func foldClaimPath(path string) string {
	if foldClaimPaths() {
		return strings.ToLower(path)
	}
	return path
}

func foldClaimPaths() bool {
	return runtime.GOOS == "windows" || runtime.GOOS == "darwin"
}
