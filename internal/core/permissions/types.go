// 权限模式与策略结构的唯一来源：模式枚举、策略表、工具调用请求与判定结果。
//
// 来源：core/permissions/types.ts
package permissions

// PermissionPolicy 是一条策略给出的裁决。
type PermissionPolicy string

const (
	PermissionAllow   PermissionPolicy = "allow"
	PermissionAsk     PermissionPolicy = "ask"
	PermissionExclude PermissionPolicy = "exclude"
)

// PermissionMode 是运行时的权限模式。
type PermissionMode string

const (
	PermissionModeDefault           PermissionMode = "default"
	PermissionModePlan              PermissionMode = "plan"
	PermissionModeAuto              PermissionMode = "auto"
	PermissionModeBypassPermissions PermissionMode = "bypassPermissions"
	PermissionModeDontAsk           PermissionMode = "dontAsk"
)

// PermissionModes 是 --permission-mode 与 settings defaultMode 接受的全部值。
var PermissionModes = []PermissionMode{
	PermissionModeDefault,
	PermissionModePlan,
	PermissionModeAuto,
	PermissionModeBypassPermissions,
	PermissionModeDontAsk,
}

// permissionModeAliases 是四种交互模式的用户别名。
var permissionModeAliases = map[string]PermissionMode{
	"ask":         PermissionModeDefault,
	"yolo":        PermissionModeBypassPermissions,
	"acceptEdits": PermissionModeDefault,
}

// GUIPermissionModes 是图形界面展示的模式；dontAsk 只在 CLI/ACP 出现。
var GUIPermissionModes = []PermissionMode{
	PermissionModeAuto,
	PermissionModeDefault,
	PermissionModePlan,
	PermissionModeBypassPermissions,
}

// PermissionModeCycle 是所有界面循环切换模式时的顺序。
var PermissionModeCycle = []PermissionMode{
	PermissionModeDefault,
	PermissionModePlan,
	PermissionModeAuto,
	PermissionModeBypassPermissions,
}

// NormalizePermissionMode 把外部值规范化为合法模式；未知值返回 nil。
func NormalizePermissionMode(value any) *PermissionMode {
	text, ok := value.(string)
	if !ok {
		return nil
	}
	for _, mode := range PermissionModes {
		if string(mode) == text {
			m := mode
			return &m
		}
	}
	if alias, ok := permissionModeAliases[text]; ok {
		m := alias
		return &m
	}
	return nil
}

// IsPermissionMode 报告值是否为合法权限模式。
func IsPermissionMode(value any) bool {
	return NormalizePermissionMode(value) != nil
}

// AbsolutePolicyModes 是使用自身策略表替换配置层的模式；default 与 auto 保留用户规则。
var AbsolutePolicyModes = []PermissionMode{
	PermissionModePlan,
	PermissionModeBypassPermissions,
	PermissionModeDontAsk,
}

// IsAbsolutePolicyMode 报告模式是否使用绝对策略表。
func IsAbsolutePolicyMode(mode PermissionMode) bool {
	for _, m := range AbsolutePolicyModes {
		if m == mode {
			return true
		}
	}
	return false
}

// ToolCallPreview 是工具在权限提示前渲染的预览片段。
type ToolCallPreview struct {
	Type        string  `json:"type"`
	Content     string  `json:"content"`
	Color       *string `json:"color,omitempty"`
	PaddingLeft *int    `json:"paddingLeft,omitempty"`
}

// ToolPermissionPolicy 是一条权限规则。
type ToolPermissionPolicy struct {
	Tool             string           `json:"tool"`
	Permission       PermissionPolicy `json:"permission"`
	ArgumentMatches  map[string]any   `json:"argumentMatches,omitempty"`
	Subject          string           `json:"subject,omitempty"`
	SubjectPattern   string           `json:"subjectPattern,omitempty"`
	ReadOnlyOnly     bool             `json:"readOnlyOnly,omitempty"`
	ReadOnlyAllow    bool             `json:"readOnlyAllow,omitempty"`
	DocsOnly         bool             `json:"docsOnly,omitempty"`
	WorkspaceOnly    bool             `json:"workspaceOnly,omitempty"`
	AllowUnsafeCalls bool             `json:"allowUnsafeCalls,omitempty"`
	// Justification 是规则作者写下的理由，命中时作为判定说明回给模型。
	Justification string `json:"justification,omitempty"`
}

// ToolPermissions 是按顺序求值的策略列表，首个匹配生效。
type ToolPermissions struct {
	Policies []ToolPermissionPolicy `json:"policies"`
}

// AdvertiseBasis 是宣告工具列表时使用的权限基准，与执行权限分离。
type AdvertiseBasis struct {
	Permissions ToolPermissions `json:"permissions"`
	IsHeadless  bool            `json:"isHeadless"`
	Mode        PermissionMode  `json:"mode"`
}

// ToolPolicyVerdict 是工具动态策略判定的词汇表。
type ToolPolicyVerdict string

const (
	ToolPolicyAllowedWithoutPermission ToolPolicyVerdict = "allowedWithoutPermission"
	ToolPolicyAllowedWithPermission    ToolPolicyVerdict = "allowedWithPermission"
	ToolPolicyDisabled                 ToolPolicyVerdict = "disabled"
)

// PermissionToolInfo 是宿主注入的工具信息。
type PermissionToolInfo struct {
	Readonly *bool `json:"readonly,omitempty"`
	// EvaluateToolCallPolicy 对调用做动态策略判定；nil 表示无动态评估。
	EvaluateToolCallPolicy func(basePolicy ToolPolicyVerdict, args map[string]any) ToolPolicyVerdict
}

// ToolCallRequest 是一次待检查的工具调用。
type ToolCallRequest struct {
	Name             string              `json:"name"`
	Arguments        map[string]any      `json:"arguments"`
	Tool             *PermissionToolInfo `json:"-"`
	Preview          []ToolCallPreview   `json:"preview,omitempty"`
	ToolCallID       string              `json:"toolCallId,omitempty"`
	EscalationReason string              `json:"escalationReason,omitempty"`
}

// PermissionCheckResult 是一次权限检查的结果。
type PermissionCheckResult struct {
	Permission    PermissionPolicy      `json:"permission"`
	MatchedPolicy *ToolPermissionPolicy `json:"matchedPolicy,omitempty"`
	Reason        string                `json:"reason,omitempty"`
}

// PermissionDecision 是人类一次提示的回答。
type PermissionDecision string

const (
	PermissionDecisionOnce     PermissionDecision = "once"
	PermissionDecisionSession  PermissionDecision = "session"
	PermissionDecisionAlways   PermissionDecision = "always"
	PermissionDecisionDeny     PermissionDecision = "deny"
	PermissionDecisionDenyStop PermissionDecision = "denyStop"
)

// PermissionRequestResult 是权限提示的最终结果。
type PermissionRequestResult struct {
	Decision   PermissionDecision `json:"decision,omitempty"`
	Approved   bool               `json:"approved"`
	Remember   bool               `json:"remember,omitempty"`
	TimedOut   bool               `json:"timedOut,omitempty"`
	Aborted    bool               `json:"aborted,omitempty"`
	StopStream bool               `json:"stopStream,omitempty"`
}
