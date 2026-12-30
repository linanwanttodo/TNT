// 会话打开时的检索预热：只有本工作区配置了 codebase 上下文提供者，才在延迟后用
// 文件数上限启动一次后台建索引，让第一次代码提问不必等。TNT_WARM_RETRIEVAL=0 或
// TNT_AUTO_INDEX=off 关掉它；/index 仍然可以按需建索引。
//
// 来源：core/retrieval/warmup.ts
package retrieval

import (
	"context"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/llm"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// DefaultAutoIndexDelayMS 是自动建索引的等待时间，让打开项目保持瞬时。
const DefaultAutoIndexDelayMS = 1_500

// DefaultAutoIndexMaxFiles 以上的工作区留给手动 /index。
const DefaultAutoIndexMaxFiles = 5_000

// shortcut: core/ssh/session（batch 12）尚未落盘；默认按非 SSH 会话处理。
var IsSshSessionHook = func() bool { return false }

// parseDelayMs 按 TS 的 Number.parseInt(value, 10) 语义解析延迟：
// 只认开头的整数部分，非法或负数回退默认值。
func parseDelayMs(value *string) int {
	if value == nil || *value == "" {
		return DefaultAutoIndexDelayMS
	}
	text := strings.TrimSpace(*value)
	digits := ""
	sign := ""
	for i, r := range text {
		if i == 0 && (r == '+' || r == '-') {
			sign = string(r)
			continue
		}
		if r < '0' || r > '9' {
			break
		}
		digits += string(r)
	}
	if digits == "" {
		return DefaultAutoIndexDelayMS
	}
	parsed, err := strconv.Atoi(sign + digits)
	if err != nil || parsed < 0 {
		return DefaultAutoIndexDelayMS
	}
	return parsed
}

// SelectsCodebaseProvider 报告本工作区加载的配置是否选择了 codebase 上下文提供者。
//
// 索引器会给它指向的任何工作区写全局目录，所以没配 codebase 上下文的会话不该有东西
// 被替它写出来：这次遍历只由明确要求它的会话买单。
func SelectsCodebaseProvider(ctx context.Context, workspaceDir string) bool {
	workspace := util.LocalPathToUri(util.CanonicalPath(workspaceDir))
	configHandler := config.NewConfigHandler(
		util.NewFileSystemIde(workspace, "cli"),
		&llm.LLMLogger{},
	)
	result := configHandler.LoadConfig(ctx)
	if result.Config == nil {
		return false
	}
	for _, provider := range result.Config.ContextProviders {
		if provider != nil && provider.Description().Title == "codebase" {
			return true
		}
	}
	return false
}

// WarmRetrieval 在会话打开时启动 codebase 索引，而不是等第一次问代码的那一轮才建。
//
// startIndexing 就是 /index 跑的那次后台构建：它在遍历落定前就返回，期间到达的检索会
// 加入这次构建，第二次调用也是加入而不是再起一次。TNT_WARM_RETRIEVAL=0（或
// TNT_AUTO_INDEX=off）关掉它；上面的配置检查保证了一个只为问一句话而打开的仓库不会长出索引。
//
// 构建会延迟（TNT_AUTO_INDEX_DELAY_MS，默认 1.5s）并限制在 TNT_AUTO_INDEX_MAX_FILES
// 个文件以内（默认 5000），让大仓库既不拖慢启动也不在打开时把磁盘写满；/index 仍然可以按需建。
//
// 返回值表示是否安排了构建，调用方（和测试）据此区分跳过的预热和正在跑的预热。
func WarmRetrieval(ctx context.Context, workspaceDir string) bool {
	if workspaceDir == "" {
		workspaceDir = util.WorkspaceRoot(ctx)
	}
	if IsSshSessionHook() {
		return false
	}
	if os.Getenv("TNT_WARM_RETRIEVAL") == "0" ||
		os.Getenv("TNT_AUTO_INDEX") == "0" ||
		os.Getenv("TNT_AUTO_INDEX") == "off" {
		return false
	}
	if !SelectsCodebaseProvider(ctx, workspaceDir) {
		return false
	}

	maxFiles := util.ParseEnvNumber(os.Getenv("TNT_AUTO_INDEX_MAX_FILES"), DefaultAutoIndexMaxFiles)
	delayMs := parseDelayMs(envString("TNT_AUTO_INDEX_DELAY_MS"))
	start := func() {
		service := GetRetrievalService(ctx, workspaceDir)
		service.StartIndexing(ctx, UpdateOptions{MaxFiles: &maxFiles})
	}
	if delayMs > 0 {
		time.AfterFunc(time.Duration(delayMs)*time.Millisecond, start)
	} else {
		start()
	}
	return true
}

// envString 读取环境变量；未设置时返回 nil（对应 TS 的 undefined）。
func envString(key string) *string {
	value, ok := os.LookupEnv(key)
	if !ok {
		return nil
	}
	return &value
}
