// 子代理裁决（verdict）：把“验证类”子代理的结论从正文里读出来，让调用方
// 可以直接分支判断，而不是重读整段叙述。
//
// 裁决行必须独立成行：前缀后恰好一个关键字。行内匹配会让
// “there is no VERDICT: PASS here” 这类句子也被判为结果，而报告里引用的
// 模板也会在第一行命中，所以取最后一条独立成行的裁决。
//
// 来源：core/subagent/verdict.ts
package subagent

import (
	"regexp"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/evidence"
	"github.com/linanwanttodo/TNT/internal/core/loop"
)

// SubAgentVerdict 是一次验证性委派的结果分类（由 report/executor 共用）。
type SubAgentVerdict string

const (
	VerdictPass    SubAgentVerdict = "pass"
	VerdictFail    SubAgentVerdict = "fail"
	VerdictPartial SubAgentVerdict = "partial"
)

// verdictLine 对应 TS 的 /^[ \t]*VERDICT:[ \t]*(PASS|FAIL|PARTIAL)[ \t]*$/gim。
var verdictLine = regexp.MustCompile(`(?im)^[ \t]*VERDICT:[ \t]*(PASS|FAIL|PARTIAL)[ \t]*$`)

// ParseVerdict 返回报告里最后一条独立成行的裁决；没有时 ok 为 false。
func ParseVerdict(report string) (SubAgentVerdict, bool) {
	verdict := SubAgentVerdict("")
	found := false
	for _, match := range verdictLine.FindAllStringSubmatch(report, -1) {
		verdict = SubAgentVerdict(strings.ToLower(match[1]))
		found = true
	}
	return verdict, found
}

// VerdictAdjudication 是宿主账本对子代理自称结论的裁决：模型写下的 VERDICT 行
// 只是声明，宿主回执给出能背书的结论。
type VerdictAdjudication struct {
	Verdict         SubAgentVerdict
	Claimed         SubAgentVerdict
	Overridden      bool
	FalseCompletion bool
	Gaps            []evidence.Gap
}

// AdjudicateVerdict 用宿主回执复核报告中自称的 VERDICT 行。
// 声称 PASS 而宿主账本判定未完成或失败时降级：失败降为 fail，欠验证降为 partial，
// 并计入 false_completions（账本的 Adjudicate 会 +1）。
func AdjudicateVerdict(report string, ledger *evidence.Ledger) (VerdictAdjudication, bool) {
	claimed, ok := ParseVerdict(report)
	if !ok {
		return VerdictAdjudication{}, false
	}
	return AdjudicateClaimedVerdict(claimed, ledger), true
}

// AdjudicateClaimedVerdict 用宿主回执复核调用方给出的结论，
// 与文本 VERDICT 行走同一套降级规则。
func AdjudicateClaimedVerdict(claimed SubAgentVerdict, ledger *evidence.Ledger) VerdictAdjudication {
	if ledger == nil {
		ledger = evidence.NewLedger()
	}
	result := ledger.Adjudicate(evidence.Claim{Completed: claimed == VerdictPass})
	out := VerdictAdjudication{Verdict: claimed, Claimed: claimed, Gaps: result.Gaps}
	if claimed == VerdictPass {
		switch result.Verdict {
		case evidence.VerdictFailed:
			out.Verdict = VerdictFail
		case evidence.VerdictCompleted, evidence.VerdictNone:
		default:
			out.Verdict = VerdictPartial
		}
		if out.Verdict != claimed {
			out.Overridden = true
			out.FalseCompletion = true
		}
	}
	return out
}

// LedgerFromHistory 把子转录里的工具调用与结果还原成宿主回执账本。
// 失败的工具结果与带非零退出的命令都保留，只有宿主判定通过的命令才算证明。
func LedgerFromHistory(history []core.ChatHistoryItem) *evidence.Ledger {
	ledger := evidence.NewLedger()
	for _, item := range history {
		for i := range item.ToolCallStates {
			state := item.ToolCallStates[i]
			name := strings.TrimSpace(state.ToolCall.Function.Name)
			if name == "" {
				continue
			}
			command, filePath := "", ""
			if args, ok := state.ParsedArgs.(map[string]any); ok {
				command, _ = args["command"].(string)
				filePath, _ = args["file_path"].(string)
				if filePath == "" {
					filePath, _ = args["path"].(string)
				}
			}
			output := toolOutputText(state.Output)
			receipt := evidence.Receipt{
				ToolName:    name,
				Success:     state.Status != "errored",
				OutputBytes: len(output),
			}
			if name == "Bash" && strings.TrimSpace(command) != "" {
				receipt.Command = strings.TrimSpace(command)
				kind := loop.CommandResultFor(&output, nil).Kind
				receipt.Success = receipt.Success && kind == loop.CommandResultPass
				receipt.Verification = evidence.VerificationPassed
				if kind == loop.CommandResultFail {
					receipt.Verification = evidence.VerificationFailed
				}
			}
			if loop.IsProjectEditTool(name) && receipt.Success {
				receipt.Mutation = true
				receipt.Write = true
				if strings.TrimSpace(filePath) != "" {
					receipt.Paths = []string{strings.TrimSpace(filePath)}
				}
			}
			ledger.Record(receipt)
		}
	}
	return ledger
}

func toolOutputText(output []core.ContextItem) string {
	var parts []string
	for _, item := range output {
		if text := strings.TrimSpace(item.Content); text != "" {
			parts = append(parts, text)
		}
	}
	return strings.Join(parts, "\n")
}
