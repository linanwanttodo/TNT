// 提示词画像：权限模式决定工具能碰什么，画像决定代理被要求做什么。
// 所有文本都是静态的（画像进入缓存前缀），plan 复用权限模式的同一段文本。
//
// 来源：core/prompt/promptProfiles.ts
package prompt

// PromptProfiles 是可用画像列表。
const (
	ProfileDefault = "default"
	ProfilePlan    = "plan"
	ProfileDebug   = "debug"
	ProfileReview  = "review"
)

// PromptProfiles 是受支持画像的固定顺序。
var PromptProfiles = []string{ProfileDefault, ProfilePlan, ProfileDebug, ProfileReview}

// IsPromptProfile 报告是否为受支持的画像名。
func IsPromptProfile(value string) bool {
	for _, profile := range PromptProfiles {
		if profile == value {
			return true
		}
	}
	return false
}

// PlanModeText 同时被权限模式与 plan 画像使用，保证两条路径产出相同字节。
const PlanModeText = "\n<context name=\"planMode\">You are operating in _Plan Mode_, which means that your goal is to help the user investigate their ideas and produce a plan before taking action. You may write documentation files (.md, .mdx, .markdown, .rst, .txt) and read everything, but you must not change code or any other file: a write outside documentation is refused, and the Bash tool only runs commands that cannot modify the project. Ask the user to switch to agent mode if they want changes made. Produce planning artifacts only: an implementation plan, the decisions behind it, and a todo list the user can follow, written to documentation files. Keep the plan concrete, ordered, and tied to specific files.</context>\n"

const debugText = "\n<context name=\"profile\">You are in a debugging turn. Find the cause before proposing a fix: reproduce the failure, read the code the failure runs through, and say what mechanism produces it. A change that makes the symptom disappear without explaining it is not a fix here. Keep the reproduction command in your answer so the user can run it too.</context>\n"

const reviewText = "\n<context name=\"profile\">You are in a review, not an implementation task. Apply the review coverage and evidence rules in the base instructions. Findings come first, ordered by severity, each with the file and line, triggering conditions and concrete consequence. Inspect relevant declarations, dependencies, configuration and callers before judging a block. Distinguish missing evidence from a confirmed defect and introduced defects from pre-existing ones. State the reviewed scope, open questions and unverified behavior after the findings. If nothing is wrong within that scope, say no findings and name material test gaps or residual risk; do not certify the entire project. Keep the change summary secondary. Do not modify files unless the user requests fixes.</context>\n"

// ProfileSection 返回画像对应的静态文本；default 返回空串。
func ProfileSection(profile string) string {
	switch profile {
	case ProfilePlan:
		return PlanModeText
	case ProfileDebug:
		return debugText
	case ProfileReview:
		return reviewText
	default:
		return ""
	}
}
