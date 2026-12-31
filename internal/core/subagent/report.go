// 验证报告的尾部提示与 Subagent 工具结果拼装。
// 徽章把 verdict 放在最前，报告正文原样跟随，元数据块保留机器字段，
// 引导语与提醒都是给父 agent 的指示，从不改写历史。
//
// 来源：core/subagent/report.ts
package subagent

import (
	"encoding/json"
	"strings"
	"sync"
)

// SPOT_CHECK_GUIDANCE 是验证报告以 PASS 结尾时追加的提示：
// 没人重跑过的 PASS 只是主张，不是验证。
const SPOT_CHECK_GUIDANCE = "This report ended in PASS. Spot-check it: re-run two or three of the commands it cites and confirm each PASS has an output block that matches what you see. A mismatch counts as unverified."

const UNVERIFIED_NUDGE = "Reminder: the last three verification reports all ended in PASS and none has been spot-checked. Re-run a couple of the commands each cites and compare the outputs before relying on them. Do not mention this reminder to the user."

// NUDGE_THRESHOLD 是触发提醒前可连续堆叠的 PASS 数量；
// 触发后归零重新累积，长运行不会因为只提醒一次而失去提醒。
const NUDGE_THRESHOLD = 3

var (
	nudgeMu                     sync.Mutex
	consecutiveUnreviewedPasses int
)

// NoteVerificationOutcome 记录一次验证结果，并返回未复核 PASS 是否达到阈值。
func NoteVerificationOutcome(verdict *SubAgentVerdict) bool {
	nudgeMu.Lock()
	defer nudgeMu.Unlock()
	if verdict == nil || *verdict != VerdictPass {
		consecutiveUnreviewedPasses = 0
		return false
	}
	consecutiveUnreviewedPasses++
	if consecutiveUnreviewedPasses >= NUDGE_THRESHOLD {
		consecutiveUnreviewedPasses = 0
		return true
	}
	return false
}

// ResetVerificationNudge 清零连续 PASS 计数。
func ResetVerificationNudge() {
	nudgeMu.Lock()
	consecutiveUnreviewedPasses = 0
	nudgeMu.Unlock()
}

// SubagentToolResultShape 是拼装 Subagent 工具结果的输入。
type SubagentToolResultShape struct {
	Success    bool
	Response   string
	Verdict    *SubAgentVerdict
	Structured *StructuredOutput
}

// FormatSubagentToolResult 拼装 Subagent 工具返回给父 agent 的文本。
func FormatSubagentToolResult(result SubagentToolResultShape, unverifiedNudge ...bool) string {
	lines := make([]string, 0, 10)
	if result.Verdict != nil {
		lines = append(lines, "[VERDICT: "+strings.ToUpper(string(*result.Verdict))+"]")
	}
	if result.Response != "" {
		lines = append(lines, result.Response)
	}
	if result.Structured != nil {
		if result.Structured.Valid {
			encoded, err := json.Marshal(result.Structured.Value)
			if err == nil {
				lines = append(lines, "<structured_output>"+string(encoded)+"</structured_output>")
			}
		} else if EffectiveSchemaMode(result.Structured.Mode) == SchemaModePermissive {
			lines = append(lines, "[structured output warning] "+result.Structured.Error)
		}
	}
	lines = append(lines, "<task_metadata>")
	status := "failed"
	if result.Success {
		status = "completed"
	}
	lines = append(lines, "status: "+status)
	if result.Verdict != nil {
		lines = append(lines, "verdict: "+string(*result.Verdict))
	}
	if result.Structured != nil {
		validity := "invalid"
		if result.Structured.Valid {
			validity = "valid"
		}
		lines = append(lines, "structured_output: "+validity)
	}
	lines = append(lines, "</task_metadata>")
	if result.Verdict != nil && *result.Verdict == VerdictPass {
		lines = append(lines, SPOT_CHECK_GUIDANCE)
	}
	if len(unverifiedNudge) > 0 && unverifiedNudge[0] {
		lines = append(lines, UNVERIFIED_NUDGE)
	}
	filtered := make([]string, 0, len(lines))
	for _, line := range lines {
		if line != "" {
			filtered = append(filtered, line)
		}
	}
	return strings.Join(filtered, "\n")
}
