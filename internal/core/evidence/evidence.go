// 宿主证据账本：宿主记录工具/测试/检查的回执（Receipt），
// 模型声明完成时以账本裁决；模型声明只能补充，不能覆盖宿主回执。
//
// 结构分三层：证据账本、裁决与完成声明。
// 只保留 TNT 当前需要的最小集合——回执、账本、模型声明（Claim）、裁决（Result）与虚假完成计数。
package evidence

import (
	"fmt"
	"strings"
	"sync"
)

// 验证分类：宿主对一条带命令的回执的定性。
// 空串表示宿主未分类，此时按工具调用本身是否成功判断。
const (
	VerificationNotVerification = "not_verification"
	VerificationNotRun          = "not_run"
	VerificationPassed          = "passed"
	VerificationFailed          = "failed"
	VerificationInconclusive    = "inconclusive"
)

// Receipt 是宿主记录的一次工具调用回执；它只由宿主写入，不进提示词。
type Receipt struct {
	ToolName     string   `json:"tool_name"`
	Success      bool     `json:"success"`
	Command      string   `json:"command,omitempty"`
	ExitCode     *int     `json:"exit_code,omitempty"`
	Paths        []string `json:"paths,omitempty"`
	Read         bool     `json:"read,omitempty"`
	Write        bool     `json:"write,omitempty"`
	Mutation     bool     `json:"mutation,omitempty"`
	OutputBytes  int      `json:"output_bytes,omitempty"`
	Verification string   `json:"verification,omitempty"`
}

// Ledger 是一轮内的宿主回执账本，同时累计被宿主拒绝的模型完成声明次数。
type Ledger struct {
	mu               sync.Mutex
	receipts         []Receipt
	falseCompletions int
}

// NewLedger 创建空账本。
func NewLedger() *Ledger { return &Ledger{} }

// Record 追加一条回执；失败的回执也保留在账本里用于审计，
// 但只有成功且通过宿主分类的验证才会被判定为证明。
func (l *Ledger) Record(r Receipt) {
	if l == nil {
		return
	}
	r.ToolName = strings.TrimSpace(r.ToolName)
	r.Command = strings.TrimSpace(r.Command)
	l.mu.Lock()
	defer l.mu.Unlock()
	l.receipts = append(l.receipts, r)
}

// Receipts 返回账本里全部回执的副本。
func (l *Ledger) Receipts() []Receipt {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]Receipt{}, l.receipts...)
}

// Len 返回回执条数。
func (l *Ledger) Len() int {
	if l == nil {
		return 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.receipts)
}

// Reset 清空回执（每轮开始时调用）。
func (l *Ledger) Reset() {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.receipts = nil
}

// FalseCompletions 返回模型声明完成但被宿主拒绝的累计次数。
func (l *Ledger) FalseCompletions() int {
	if l == nil {
		return 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.falseCompletions
}

// HasMutations 报告账本里是否有成功的改动回执。
func (l *Ledger) HasMutations() bool {
	for _, r := range l.Receipts() {
		if r.Success && (r.Mutation || r.Write) {
			return true
		}
	}
	return false
}

// Claim 是模型对自己这一轮工作的声明；它是裁决里唯一由模型书写的部分，
// 只能补充账本，不能推翻账本。
type Claim struct {
	Completed  bool     `json:"completed,omitempty"`
	Verified   []string `json:"verified,omitempty"`
	Unverified []string `json:"unverified,omitempty"`
	Risks      []string `json:"risks,omitempty"`
}

// Empty 报告模型是否什么都没声明。
func (c Claim) Empty() bool {
	return !c.Completed && len(c.Verified) == 0 && len(c.Unverified) == 0 && len(c.Risks) == 0
}

// Verdict 是宿主对一轮是否完成的裁决。
type Verdict string

const (
	// VerdictNone 表示既没有改动也没有声明：没有可裁决的产出。
	VerdictNone       Verdict = "none"
	VerdictCompleted  Verdict = "completed"
	VerdictIncomplete Verdict = "incomplete"
	VerdictFailed     Verdict = "failed"
)

// 缺口种类：宿主拒绝把某项呈现为已验证的原因。
const (
	GapUnbackedClaim      = "unbacked_claim"
	GapFailedVerification = "failed_verification"
	GapUnverifiedChange   = "unverified_change"
)

// Gap 是一条未兑现的事项。
type Gap struct {
	Kind   string `json:"kind"`
	Detail string `json:"detail,omitempty"`
}

// Result 是裁决结果；可直接序列化进日志与报告。
type Result struct {
	Verdict         Verdict `json:"verdict"`
	Claimed         bool    `json:"claimed,omitempty"`
	Overridden      bool    `json:"overridden,omitempty"`
	FalseCompletion bool    `json:"false_completion,omitempty"`
	Gaps            []Gap   `json:"gaps,omitempty"`
	Claim           Claim   `json:"claim,omitempty"`
}

// Summary 是日志与报告用的一行摘要。
func (r Result) Summary() string {
	return fmt.Sprintf("verdict=%s claimed=%t overridden=%t false_completion=%t gaps=%d",
		r.Verdict, r.Claimed, r.Overridden, r.FalseCompletion, len(r.Gaps))
}

type verificationRun struct {
	index      int
	passed     bool
	classified bool
}

// normalizeCommand 折叠空白，让同一命令的写法差异不改变身份。
func normalizeCommand(command string) string {
	return strings.Join(strings.Fields(command), " ")
}

// CommandMatches 报告模型声称验证过的命令与实际运行的命令是否是同一条。
func CommandMatches(claimed, ran string) bool {
	claimed = normalizeCommand(claimed)
	return claimed != "" && claimed == normalizeCommand(ran)
}

// Evaluate 只看账本与模型的声明给出裁决：同样的输入得到同样的结果，
// 模型的 Completed 只有宿主同意时才成为 Completed 的裁决。
func Evaluate(l *Ledger, claim Claim) Result {
	receipts := l.Receipts()
	lastMutation := -1
	for i, r := range receipts {
		if r.Success && (r.Mutation || r.Write) {
			lastMutation = i
		}
	}
	result := Result{Claimed: claim.Completed, Claim: claim}

	// 每条验证命令只看最后一次运行；宿主分类优先，未分类时按调用是否成功。
	runs := map[string]verificationRun{}
	var order []string
	for i, r := range receipts {
		command := normalizeCommand(r.Command)
		if command == "" {
			continue
		}
		prev, seen := runs[command]
		if !seen {
			order = append(order, command)
		}
		switch r.Verification {
		case VerificationPassed:
			prev = verificationRun{index: i, passed: true, classified: true}
		case VerificationFailed:
			prev = verificationRun{index: i, passed: false, classified: true}
		case "":
			prev = verificationRun{index: i, passed: r.Success, classified: true}
		default:
			// 未运行或不可读的状态既不证明也不否定，不覆盖上一次可读结果。
			if !seen {
				prev = verificationRun{index: i, classified: false}
			}
		}
		runs[command] = prev
	}

	proven, failed := false, false
	for _, command := range order {
		run := runs[command]
		if !run.classified || run.index <= lastMutation {
			continue
		}
		if run.passed {
			proven = true
			continue
		}
		failed = true
		result.Gaps = append(result.Gaps, Gap{Kind: GapFailedVerification, Detail: command})
	}

	// 模型声称验证过的命令必须在最新改动之后有成功回执。
	for _, command := range claim.Verified {
		key := normalizeCommand(command)
		run, ok := runs[key]
		switch {
		case !ok:
			result.Gaps = append(result.Gaps, Gap{Kind: GapUnbackedClaim, Detail: command + " — 声称已验证，但账本里没有运行回执"})
		case !run.classified:
			result.Gaps = append(result.Gaps, Gap{Kind: GapUnbackedClaim, Detail: command + " — 声称已验证，但最近一次运行没有给出结果"})
		case !run.passed:
			result.Gaps = append(result.Gaps, Gap{Kind: GapUnbackedClaim, Detail: command + " — 声称已验证，但最近一次运行失败"})
		case run.index < lastMutation:
			result.Gaps = append(result.Gaps, Gap{Kind: GapUnbackedClaim, Detail: command + " — 声称已验证，但它在最新改动之前运行"})
		}
	}

	if lastMutation >= 0 && !proven && !failed {
		result.Gaps = append(result.Gaps, Gap{Kind: GapUnverifiedChange, Detail: "改过文件后没有通过的验证回执"})
	}

	switch {
	case failed:
		result.Verdict = VerdictFailed
	case len(result.Gaps) > 0:
		result.Verdict = VerdictIncomplete
	case lastMutation >= 0 || claim.Completed:
		result.Verdict = VerdictCompleted
	case claim.Empty() && len(order) == 0:
		result.Verdict = VerdictNone
	default:
		result.Verdict = VerdictCompleted
	}

	// 模型声明完成只在宿主同意时生效；被拒的声明记为虚假完成。
	if claim.Completed && result.Verdict != VerdictCompleted {
		result.Overridden = true
		result.FalseCompletion = true
	}
	return result
}

// Adjudicate 在 Evaluate 之上累计虚假完成次数：模型声明完成而宿主拒绝时 +1。
func (l *Ledger) Adjudicate(claim Claim) Result {
	result := Evaluate(l, claim)
	if result.FalseCompletion && l != nil {
		l.mu.Lock()
		l.falseCompletions++
		l.mu.Unlock()
	}
	return result
}
