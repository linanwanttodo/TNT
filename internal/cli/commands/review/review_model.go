// 评审运行在哪个模型上：未指定时用会话模型；指定了但配置里没有时回退会话模型
// 并记一条警告（名字写错不能直接终止评审）。
//
// 来源：extensions/cli/src/commands/review/reviewModel.ts
package review

import (
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas"
)

// ReadyModelState 是已经确认带 model 与 llmApi 的模型状态。
type ReadyModelState struct {
	Model  *schemas.ModelConfig
	LlmAPI any
}

func isReady(state *ReadyModelState) bool {
	return state != nil && state.Model != nil && state.LlmAPI != nil
}

// FindModelByName 对应 ModelService.findModelByName。
//
// shortcut: core/services/ModelService 尚未落盘；装配层注入真实查找，默认找不到。
var FindModelByName = func(session ReadyModelState, name string) *ReadyModelState {
	return nil
}

// reviewModelWarn 是 logger.warn 的测试替换点。
var reviewModelWarn = func(message string, meta map[string]any) {
	coreutil.SessionLog.Warn(message, meta)
}

// ResolveReviewModelState 决定评审用哪个模型；requested 为空表示没指定。
func ResolveReviewModelState(session ReadyModelState, requested string) ReadyModelState {
	if requested == "" {
		return session
	}
	named := FindModelByName(session, requested)
	if isReady(named) {
		return *named
	}
	reviewModelWarn(
		`Review model "`+requested+`" not found; using the session model`,
		map[string]any{"requested": requested},
	)
	return session
}
