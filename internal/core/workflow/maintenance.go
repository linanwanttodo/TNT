// 子代理会话保留期清理的低频触发器。workflow 运行会批量制造子会话，
// 所以运行结束是天然的清扫时机——用全局目录下的标记文件节流到每天一次，
// 且永不让清理失败影响触发它的运行。
//
// 来源：core/workflow/maintenance.ts
package workflow

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

// PruneTriggerDeps 是清理触发器的可注入依赖（测试用）。
type PruneTriggerDeps struct {
	Now        func() int64
	MarkerPath string
	Prune      func()
}

const pruneIntervalMs = 24 * 60 * 60 * 1000

// PruneSubagentSessionsHook 是子代理会话清理入口，由 session 批次接线注入；
// 未接线时为空操作，不阻断运行。
var PruneSubagentSessionsHook = func() {}

// MaybePruneSubagentSessions 节流地触发一次子代理会话清理；真正执行清扫时
// 返回 true。
func MaybePruneSubagentSessions(deps PruneTriggerDeps) bool {
	now := nowMs()
	if deps.Now != nil {
		now = deps.Now()
	}
	markerPath := deps.MarkerPath
	if markerPath == "" {
		markerPath = filepath.Join(util.GlobalDir(""), "workflows", ".last-subagent-prune")
	}
	if content, err := os.ReadFile(markerPath); err == nil {
		if last, parseErr := strconv.ParseInt(strings.TrimSpace(string(content)), 10, 64); parseErr == nil {
			if now-last < pruneIntervalMs {
				return false
			}
		}
	}
	// 先写标记再清扫：失败的清扫明天再试，而不是每次 workflow 运行都重试。
	if err := os.MkdirAll(filepath.Dir(markerPath), 0o755); err != nil {
		util.SessionLog.Warn("Subagent session prune failed:", map[string]any{"error": err.Error()})
		return false
	}
	if err := os.WriteFile(markerPath, []byte(strconv.FormatInt(now, 10)), 0o644); err != nil {
		util.SessionLog.Warn("Subagent session prune failed:", map[string]any{"error": err.Error()})
		return false
	}
	prune := deps.Prune
	if prune == nil {
		prune = PruneSubagentSessionsHook
	}
	func() {
		defer func() {
			if recovered := recover(); recovered != nil {
				util.SessionLog.Warn("Subagent session prune failed:", map[string]any{"error": recovered})
			}
		}()
		prune()
	}()
	return true
}
