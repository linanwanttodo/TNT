// 会议房间契约：各表面（面板、CLI、测试）共用。
// 成员是完整 agent 会话，房间只在成员之间同步结论正文；工具操作与命令输出留在成员自己的会话（process）。
// 来源：core/meeting/types.ts
package meeting

import (
	"context"
	"regexp"
	"strconv"
	"sync"
	"unicode/utf8"
)

// MeetingPhase 是会议阶段。
type MeetingPhase string

const (
	MeetingPhaseIdle      MeetingPhase = "idle"
	MeetingPhaseBroadcast MeetingPhase = "broadcast"
	MeetingPhaseReport    MeetingPhase = "report"
	MeetingPhaseReview    MeetingPhase = "review"
	MeetingPhaseSummary   MeetingPhase = "summary"
	MeetingPhaseStopped   MeetingPhase = "stopped"
	MeetingPhaseDone      MeetingPhase = "done"
)

// MemberStatus 是成员状态。
type MemberStatus string

const (
	MemberStatusIdle     MemberStatus = "idle"
	MemberStatusWorking  MemberStatus = "working"
	MemberStatusReported MemberStatus = "reported"
	MemberStatusFailed   MemberStatus = "failed"
	MemberStatusStopped  MemberStatus = "stopped"
)

// MemberKind 是成员类型。
type MemberKind string

const (
	MemberKindNative MemberKind = "native"
	MemberKindACP    MemberKind = "acp"
)

// MeetingMember 是一个会议成员。
type MeetingMember struct {
	ID           string       `json:"id"`
	Name         string       `json:"name"`
	Role         string       `json:"role"`
	Status       MemberStatus `json:"status"`
	SessionID    string       `json:"sessionId,omitempty"`
	RoundsSpoken int          `json:"roundsSpoken"`
	Kind         MemberKind   `json:"kind,omitempty"`
	KernelID     string       `json:"kernelId,omitempty"`
	KernelName   string       `json:"kernelName,omitempty"`
	WorktreePath string       `json:"worktreePath,omitempty"`
	Branch       string       `json:"branch,omitempty"`
	Failure      string       `json:"failure,omitempty"`
}

// MeetingMessage 是房间消息（结论正文）。
type MeetingMessage struct {
	ID       string       `json:"id"`
	Round    int          `json:"round"`
	Phase    MeetingPhase `json:"phase"`
	AuthorID string       `json:"authorId"`
	Body     string       `json:"body"`
	Mentions []string     `json:"mentions"`
	TS       int64        `json:"ts"`
}

// MeetingBoard 是共享看板。
type MeetingBoard struct {
	Goal      string   `json:"goal"`
	Findings  []string `json:"findings"`
	Decisions []string `json:"decisions"`
	Todos     []string `json:"todos"`
}

// MeetingBudget 是会议预算。
type MeetingBudget struct {
	MaxRounds   int      `json:"maxRounds"`
	MaxUsd      *float64 `json:"maxUsd,omitempty"`
	MaxTokens   *int     `json:"maxTokens,omitempty"`
	SpentUsd    float64  `json:"spentUsd"`
	SpentTokens int      `json:"spentTokens"`
}

// MemberUsage 是成员本轮消耗。
type MemberUsage struct {
	Tokens int     `json:"tokens,omitempty"`
	USD    float64 `json:"usd,omitempty"`
}

// MemberRunResult 是成员运行结果。
type MemberRunResult struct {
	Body       string       `json:"body"`
	SessionID  string       `json:"sessionId,omitempty"`
	Usage      *MemberUsage `json:"usage,omitempty"`
	ProcessLog string       `json:"processLog,omitempty"`
}

// PermissionOption 是成员权限问题的一个选项。
type PermissionOption struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Kind  string `json:"kind,omitempty"`
}

// MeetingPermissionRequest 是成员向宿主发起的权限问题。
type MeetingPermissionRequest struct {
	ID       string             `json:"id"`
	MemberID string             `json:"memberId"`
	Title    string             `json:"title"`
	Detail   string             `json:"detail,omitempty"`
	Options  []PermissionOption `json:"options"`
}

// MeetingPermissionAsk 是成员传给宿主的原始问题。
type MeetingPermissionAsk struct {
	Title   string
	Detail  string
	Options []PermissionOption
}

// MemberRunContext 是宿主注入给成员运行时的上下文能力。
// RequestPermission 返回选中的选项 id；nil 表示宿主拒绝/取消或运行被中止。
type MemberRunContext struct {
	RequestPermission func(request MeetingPermissionAsk) *string
}

// MemberRunner 是宿主提供的成员执行器。
type MemberRunner func(ctx context.Context, member MeetingMember, prompt string, runCtx *MemberRunContext) (MemberRunResult, error)

// MeetingSnapshot 是房间完整快照。
type MeetingSnapshot struct {
	Topic    string           `json:"topic"`
	Phase    MeetingPhase     `json:"phase"`
	Round    int              `json:"round"`
	Members  []MeetingMember  `json:"members"`
	Messages []MeetingMessage `json:"messages"`
	Board    MeetingBoard     `json:"board"`
	Budget   MeetingBudget    `json:"budget"`
}

// MeetingEvent 是房间事件（联合展平）。
type MeetingEvent struct {
	Type      string                    `json:"type"`
	Message   *MeetingMessage           `json:"message,omitempty"`
	Member    *MeetingMember            `json:"member,omitempty"`
	Board     *MeetingBoard             `json:"board,omitempty"`
	Phase     MeetingPhase              `json:"phase,omitempty"`
	Round     int                       `json:"round,omitempty"`
	Budget    *MeetingBudget            `json:"budget,omitempty"`
	Request   *MeetingPermissionRequest `json:"request,omitempty"`
	RequestID string                    `json:"requestId,omitempty"`
	OptionID  *string                   `json:"optionId"`
}

// MaxBodyBytes 是同步正文的字节上限。
const MaxBodyBytes = 16 * 1024

// CapBody 按字节上限截断正文，切口落在字符边界上。
func CapBody(body string) string {
	if len(body) <= MaxBodyBytes {
		return body
	}
	// 切在多字节字符边界，避免保留文本以半个字符的替换字形结尾。
	end := MaxBodyBytes
	if end < len(body) && body[end]&0xc0 == 0x80 {
		for end > 0 && body[end]&0xc0 == 0x80 {
			end--
		}
	}
	cut := body[:end]
	return cut + "\n[body truncated at " + strconv.Itoa(MaxBodyBytes) + " bytes; full text stays in the member session]"
}

var mentionPatternCache sync.Map // map[string]*regexp.Regexp

func compileMention(name string) *regexp.Regexp {
	if cached, ok := mentionPatternCache.Load(name); ok {
		return cached.(*regexp.Regexp)
	}
	re := regexp.MustCompile("(?i)@" + regexp.QuoteMeta(name))
	actual, _ := mentionPatternCache.LoadOrStore(name, re)
	return actual.(*regexp.Regexp)
}

// ParseMentions 按成员名解析 @name 提及，返回成员 id 列表。
// 等价于 /@<name>(?![\w-])/i 的 test：匹配后一个字符不能是单词字符或 '-'。
func ParseMentions(text string, members []MeetingMember) []string {
	found := []string{}
	for _, member := range members {
		re := compileMention(member.Name)
		matched := false
		for _, loc := range re.FindAllStringIndex(text, -1) {
			end := loc[1]
			if end >= len(text) {
				matched = true
				break
			}
			r, _ := utf8.DecodeRuneInString(text[end:])
			if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-') {
				matched = true
				break
			}
		}
		if matched {
			found = append(found, member.ID)
		}
	}
	return found
}

// MeetingKernelView 是展示给表面的外部内核视图（永不带 env）。
type MeetingKernelView struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Command   string   `json:"command"`
	Args      []string `json:"args"`
	Installed bool     `json:"installed"`
	Source    string   `json:"source,omitempty"`
}

// MeetingMemberSpec 是创建会议的成员规格。
type MeetingMemberSpec struct {
	Kind     MemberKind `json:"kind"`
	Role     string     `json:"role"`
	Name     string     `json:"name,omitempty"`
	KernelID string     `json:"kernelId,omitempty"`
}

// MeetingCreateRequest 是创建会议请求。
type MeetingCreateRequest struct {
	Topic     string              `json:"topic"`
	Members   []MeetingMemberSpec `json:"members"`
	MaxRounds *int                `json:"maxRounds,omitempty"`
	MaxUsd    *float64            `json:"maxUsd,omitempty"`
	MaxTokens *int                `json:"maxTokens,omitempty"`
	Isolate   *bool               `json:"isolate,omitempty"`
}

// MeetingMergePlanView 是合并计划视图。
type MeetingMergePlanView struct {
	MemberID     string   `json:"memberId"`
	Branch       string   `json:"branch"`
	ChangedFiles []string `json:"changedFiles"`
	DiffStat     string   `json:"diffStat"`
	Conflicts    []string `json:"conflicts"`
	Empty        bool     `json:"empty"`
}

// MeetingHostState 是会议宿主状态。
type MeetingHostState struct {
	Snapshot           *MeetingSnapshot           `json:"snapshot"`
	PendingPermissions []MeetingPermissionRequest `json:"pendingPermissions"`
	Kernels            []MeetingKernelView        `json:"kernels"`
	KernelErrors       []string                   `json:"kernelErrors"`
	IsolationNote      string                     `json:"isolationNote,omitempty"`
	Running            bool                       `json:"running"`
}
