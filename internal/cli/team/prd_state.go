// 文件用途：PRD 需求条目的确定性状态表（agent-discipline.md 8.8）。
// 状态由证据推导，绝不取自 agent 自己的措辞：表自上而下跑过某条需求的最新证据，
// 第一行命中的就是结果。
//
// SPEC-ONLY：本树里还没有 PRD 存储，运行期不会推导状态。状态表是未来 PRD
// 读取器必须满足的书面契约，测试是它的可执行形式；接入前要先补齐证据采集。
//
// 来源：extensions/cli/src/team/prdState.ts
package team

// PrdEvidence 是流程里的一条收口证据：dispatch 是主 agent 的派发记录；
// implementer 是实现者自报（自称完成不算证据）；tester 与 code-reviewer
// 是经过核对的报告，才算数；verification 是从验证者报告里抄下的结论行。
type PrdEvidence struct {
	Requirement string
	Kind        string
	Verdict     string
}

// 证据类型常量。
const (
	PrdKindDispatch     = "dispatch"
	PrdKindImplementer  = "implementer"
	PrdKindTester       = "tester"
	PrdKindCodeReviewer = "code-reviewer"
	PrdKindVerification = "verification"
)

// PRD 状态常量（中文状态词是契约的一部分，不能翻译）。
const (
	PrdStatusFailed      = "未通过"
	PrdStatusAccepted    = "已验收"
	PrdStatusImplemented = "已实现"
	PrdStatusDeveloping  = "开发中"
	PrdStatusPending     = "待开发"
)

// PrdStateRow 是状态表的一行：Status 与一条判定条件。
type PrdStateRow struct {
	Status  string
	Matches func(evidence []PrdEvidence) bool
}

// IllegalTransition 是不允许直接写入的状态迁移；只有带 bypass 记录才能绕开。
type IllegalTransition struct {
	From   string
	To     string
	Bypass string
}

// lastIndexOfKind 返回某种证据最后一次出现的位置；没有时返回 -1。
func lastIndexOfKind(entries []PrdEvidence, kind string) int {
	index := -1
	for i, entry := range entries {
		if entry.Kind == kind {
			index = i
		}
	}
	return index
}

// StateTable 是五行状态表，顺序即优先级，第一行命中者胜。
var StateTable = []PrdStateRow{
	{
		Status: PrdStatusFailed,
		Matches: func(entries []PrdEvidence) bool {
			lastVerification := lastIndexOfKind(entries, PrdKindVerification)
			if lastVerification < 0 {
				return false
			}
			verdict := entries[lastVerification].Verdict
			if verdict != "FAIL" && verdict != "PARTIAL" {
				return false
			}
			// 结论之后又恢复了工作（新派发、tester 通过）：回环规则让条目继续前进，不停在原地。
			for i := lastVerification + 1; i < len(entries); i++ {
				switch entries[i].Kind {
				case PrdKindDispatch, PrdKindTester, PrdKindCodeReviewer:
					return false
				}
			}
			return true
		},
	},
	{
		Status: PrdStatusAccepted,
		Matches: func(entries []PrdEvidence) bool {
			lastVerification := lastIndexOfKind(entries, PrdKindVerification)
			return lastVerification >= 0 && entries[lastVerification].Verdict == "PASS"
		},
	},
	{
		Status: PrdStatusImplemented,
		Matches: func(entries []PrdEvidence) bool {
			for _, entry := range entries {
				if entry.Kind == PrdKindTester || entry.Kind == PrdKindCodeReviewer {
					return true
				}
			}
			return false
		},
	},
	{
		Status: PrdStatusDeveloping,
		Matches: func(entries []PrdEvidence) bool {
			for _, entry := range entries {
				if entry.Kind == PrdKindDispatch {
					return true
				}
			}
			return false
		},
	},
	{
		Status:  PrdStatusPending,
		Matches: func([]PrdEvidence) bool { return true },
	},
}

// ILLEGAL_TRANSITIONS 的 Go 形态：已验收 -> 待开发必须先走 PRD 变更记录；
// 未通过 -> 开发中之所以合法，是因为证据里有新的 dispatch 记录（第 4 行优先于第 5 行）。
var IllegalTransitions = []IllegalTransition{
	{From: PrdStatusAccepted, To: PrdStatusPending, Bypass: "变更记录"},
}

// PrdStatusOf 推导某条需求的最新 PRD 状态。
func PrdStatusOf(requirement string, evidence []PrdEvidence) string {
	// 先过滤出该需求的证据，O(n)。
	entries := make([]PrdEvidence, 0, len(evidence))
	for _, entry := range evidence {
		if entry.Requirement == requirement {
			entries = append(entries, entry)
		}
	}
	for _, row := range StateTable {
		if row.Matches(entries) {
			return row.Status
		}
	}
	return PrdStatusPending
}
