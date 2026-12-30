// Hook 事件的能力面（facet）定义：每个事件属于哪几类扩展点，独立于由谁触发。
// 插件、技能与 hook 过去是添加同一类东西（提示词、工具声明、守卫）的三种方式；
// 这张表让新入口必须说明它扩展的是哪个 facet，而不是再加第四种机制。
//
// 来源：extensions/cli/src/hooks/facets.ts
package hooks

import corehooks "github.com/linanwanttodo/TNT/internal/core/hooks"

// HookFacet 是 hook 可以贡献的能力类别。
type HookFacet string

const (
	HookFacetPrompt       HookFacet = "prompt"
	HookFacetTool         HookFacet = "tool"
	HookFacetGuard        HookFacet = "guard"
	HookFacetSession      HookFacet = "session"
	HookFacetNotification HookFacet = "notification"
)

// HookEventFacets 声明每个事件所属的 facet 列表。
var HookEventFacets = map[corehooks.HookEventName][]HookFacet{
	"PreToolUse":         {HookFacetTool, HookFacetGuard},
	"PostToolUse":        {HookFacetTool},
	"PostToolUseFailure": {HookFacetTool},
	"PermissionRequest":  {HookFacetTool, HookFacetGuard},
	"UserPromptSubmit":   {HookFacetPrompt},
	"SessionStart":       {HookFacetSession, HookFacetPrompt},
	"SessionEnd":         {HookFacetSession},
	"Stop":               {HookFacetSession},
	"Notification":       {HookFacetNotification},
	"SubagentStart":      {HookFacetSession},
	"SubagentStop":       {HookFacetSession},
	"TaskCreated":        {HookFacetSession},
	"TaskCompleted":      {HookFacetSession},
	"TeammateIdle":       {HookFacetSession, HookFacetNotification},
	"PreCompact":         {HookFacetPrompt, HookFacetSession},
	"ConfigChange":       {HookFacetSession},
	"WorktreeCreate":     {HookFacetSession},
	"WorktreeRemove":     {HookFacetSession},
}

// FacetsForHookEvent 返回事件对应的 facet 列表。
func FacetsForHookEvent(event corehooks.HookEventName) []HookFacet {
	return HookEventFacets[event]
}
