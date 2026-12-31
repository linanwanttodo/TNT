// 隔离会议成员的写入范围闸门：成员只能触碰工作树内的路径。
// 校验刻意偏执：.. 逃逸、外部绝对路径、指向外部的符号链接祖先、悬空符号链接、
// .git 内部路径全部拒绝（路径来自外部 agent）。
// 来源：core/meeting/node/scope.ts
package node

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// ScopeViolation 是路径越界错误。
type ScopeViolation struct {
	Message string
}

func (e *ScopeViolation) Error() string { return e.Message }

// ScopeOptions 是范围检查选项。
type ScopeOptions struct {
	Write bool
}

func isInside(root, candidate string) bool {
	relative, err := filepath.Rel(root, candidate)
	if err != nil {
		return false
	}
	return relative == "" || (!strings.HasPrefix(relative, "..") && !filepath.IsAbs(relative))
}

// canonicalizeExisting 解析路径中已存在前缀的符号链接与短名，保留尚不存在的后缀。
func canonicalizeExisting(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	parent := filepath.Dir(path)
	if parent == path {
		return path
	}
	return filepath.Join(canonicalizeExisting(parent), filepath.Base(path))
}

// AssertPathInScope 解析 target（绝对路径，或相对 root）并返回应使用的绝对路径；
// 越界时返回 *ScopeViolation。写入时逐段检查父链，防止符号链接目录把写操作偷运出去。
// isDriveRootedPath 判断 Windows 风格的无盘符根路径（以 / 或 \ 开头）。
func isDriveRootedPath(target string) bool {
	return runtime.GOOS == "windows" && (strings.HasPrefix(target, "/") || strings.HasPrefix(target, `\`))
}

func AssertPathInScope(root, target string, options ScopeOptions) (string, error) {
	if target == "" || strings.Contains(target, "\x00") {
		return "", &ScopeViolation{Message: "Empty or invalid path."}
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	var absolute string
	if filepath.IsAbs(target) || isDriveRootedPath(target) {
		// Windows 上 "/tmp/x" 没有盘符，IsAbs 为 false，但意图是当前盘根路径。
		absolute = target
		if abs, err := filepath.Abs(absolute); err == nil {
			absolute = abs
		}
		absolute = filepath.Clean(absolute)
	} else {
		absolute = filepath.Clean(filepath.Join(realRoot, target))
	}

	// Windows 临时目录常用 8.3 短名（RUNNER~1），先解析已存在前缀再与 realRoot 比较。
	canonical := canonicalizeExisting(absolute)
	relative, err := filepath.Rel(realRoot, canonical)
	if err != nil || strings.HasPrefix(relative, "..") || filepath.IsAbs(relative) {
		return "", &ScopeViolation{Message: fmt.Sprintf("Path %s is outside the member worktree %s.", target, realRoot)}
	}
	segments := []string{}
	for _, segment := range strings.Split(relative, string(filepath.Separator)) {
		if segment != "" {
			segments = append(segments, segment)
		}
	}
	for _, segment := range segments {
		if strings.ToLower(segment) == ".git" {
			return "", &ScopeViolation{Message: fmt.Sprintf("Path %s touches .git internals.", target)}
		}
	}

	// 沿已存在前缀逐段检查：路径上每个符号链接都必须解析回工作树内；
	// 悬空符号链接直接拒绝，因为创建其目标会落在它指向的位置。
	current := realRoot
	for index, segment := range segments {
		current = filepath.Join(current, segment)
		stat, err := os.Lstat(current)
		if err != nil {
			break // 尚不存在；剩余路径位于已检查的祖先之下。
		}
		if stat.Mode()&os.ModeSymlink != 0 {
			resolved, err := filepath.EvalSymlinks(current)
			if err != nil {
				return "", &ScopeViolation{Message: fmt.Sprintf("Path %s goes through a dangling symlink at %s.", target, current)}
			}
			if !isInside(realRoot, resolved) {
				return "", &ScopeViolation{Message: fmt.Sprintf("Path %s escapes the member worktree through symlink %s -> %s.", target, current, resolved)}
			}
			if options.Write && index == len(segments)-1 {
				// 通过末段符号链接写入会以另一个名字改其目标；拒绝以保 diff 真实。
				return "", &ScopeViolation{Message: fmt.Sprintf("Refusing to write through symlink %s.", current)}
			}
			current = resolved
		}
	}
	return absolute, nil
}
