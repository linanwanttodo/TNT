// 仓库的各个 checkout 以及在其间移动：每个工具与系统消息都读取进程工作目录，
// 所以 checkout 不是标签，而是 agent 实际工作的位置。本模块像 git 一样读取该目录，并按需切换。
//
// 来源：extensions/cli/src/services/worktreeCatalog.ts
package services

import (
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

// ListCheckouts 返回进程所在仓库的每个 checkout；不在仓库里时为空。
func ListCheckouts() []utils.WorktreeInfo {
	cwd, err := os.Getwd()
	if err != nil {
		cwd = "."
	}
	return utils.ListWorktrees(cwd)
}

// CurrentCheckout 返回进程正站在其中的 checkout：目录包含它的那一个。
// 在 checkout 的子目录里同样属于它；不在仓库里返回 nil。
func CurrentCheckout() *utils.WorktreeInfo {
	cwd, err := os.Getwd()
	if err != nil {
		cwd = "."
	}
	here := coreutil.CanonicalPath(cwd)
	separator := string(os.PathSeparator)

	type candidate struct {
		checkout *utils.WorktreeInfo
		root     string
	}
	matches := []candidate{}
	checkouts := ListCheckouts()
	for i := range checkouts {
		root := coreutil.CanonicalPath(checkouts[i].Path)
		if root == "" {
			continue
		}
		// 最长匹配获胜：嵌套的 checkout 才是"更近"的工作位置。
		if here == root || strings.HasPrefix(here, root+separator) {
			matches = append(matches, candidate{checkout: &checkouts[i], root: root})
		}
	}
	if len(matches) == 0 {
		return nil
	}
	sort.SliceStable(matches, func(i, j int) bool { return len(matches[i].root) > len(matches[j].root) })
	return matches[0].checkout
}

// MoveToCheckout 把进程切到同一仓库的另一个 checkout，返回切换后的 checkout。
// 路径不是本仓库的 checkout 或目录无法进入时报错。
func MoveToCheckout(target string) (*utils.WorktreeInfo, error) {
	wanted := coreutil.CanonicalPath(target)
	checkouts := ListCheckouts()
	for i := range checkouts {
		if coreutil.CanonicalPath(checkouts[i].Path) == wanted {
			checkout := checkouts[i]
			if err := os.Chdir(checkout.Path); err != nil {
				return nil, fmt.Errorf("%s", i18n.T("services.cannotEnterWorktree", map[string]any{
					"path":    checkout.Path,
					"message": err.Error(),
				}))
			}
			return &checkout, nil
		}
	}
	return nil, fmt.Errorf("%s", i18n.T("services.noWorktreeAt", map[string]any{"path": target}))
}
