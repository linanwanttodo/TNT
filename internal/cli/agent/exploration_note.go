// 每个会话只在第一条提示前注入一次探索提示。大仓库会烧掉主模型窗口，
// 把探索交给只读 explore 子代理并附上本地仓库地图，省掉每轮重新发现目录树。
// 两者都来自本地文件，永不来自远端代码索引。
//
// 来源：extensions/cli/src/agent/explorationNote.ts
package agent

import (
	"context"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

var injectedScopes = map[string]struct{}{}

// largeWorkspace 记住上一次的大小判断结果，避免每次构建提示词都遍历一次目录。
var largeWorkspace struct {
	root  string
	valid bool
	value bool
}

func isLargeWorkspaceCached(root string) bool {
	if largeWorkspace.valid && largeWorkspace.root == root {
		return largeWorkspace.value
	}
	value := IsLargeWorkspace(root)
	largeWorkspace = struct {
		root  string
		valid bool
		value bool
	}{root: root, valid: true, value: value}
	return value
}

// ForgetExplorationNote 是测试接缝：同进程里的恢复会话从干净状态开始。
func ForgetExplorationNote() {
	injectedScopes = map[string]struct{}{}
	largeWorkspace.valid = false
	largeWorkspace.root = ""
	largeWorkspace.value = false
}

// noteScope 是提示注入的作用域；CLI 每进程服务一个工作区。
func noteScope() string {
	return util.WorkspaceRoot(context.Background())
}

// PeekExplorationNote 返回本次会话尚未注入的探索提示；不需要时返回空串与 false。
func PeekExplorationNote() (string, bool) {
	if _, injected := injectedScopes[noteScope()]; injected {
		return "", false
	}
	root := util.WorkspaceRoot(context.Background())
	if !isLargeWorkspaceCached(root) {
		return "", false
	}
	rendered := LocalRepoMap(root).Map
	return strings.Join([]string{
		"Exploration context (local only, shown once per session):",
		`For questions about where code lives, how it fits together, or which files are involved, delegate first to the read-only explore subagent. It keeps raw search output in its own window and returns only an evidence-backed map; read that map here, not a pile of grep results. A cheaper model is used when one is configured with roles: ["search"].`,
		"Local repository map:",
		rendered,
	}, "\n"), true
}

// TakeExplorationNote 每个会话只取一次：之后的提示不再携带额外的地图字节。
func TakeExplorationNote() (string, bool) {
	note, ok := PeekExplorationNote()
	if !ok {
		return "", false
	}
	injectedScopes[noteScope()] = struct{}{}
	return note, true
}
