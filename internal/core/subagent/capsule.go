// ContextCapsule：记录子运行继承的上下文面与哈希身份。
// 默认只带 profile 体、任务、工作区与依赖结果，不继承父会话的 AGENTS/memory。
package subagent

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
)

// ContextCapsule 描述一次子运行拿到的上下文来源，不嵌入提示词本身。
type ContextCapsule struct {
	WorkspaceRoot      string   `json:"workspaceRoot,omitempty"`
	SystemPromptSource string   `json:"systemPromptSource,omitempty"`
	SystemPromptHash   string   `json:"systemPromptHash,omitempty"`
	ToolScope          []string `json:"toolScope,omitempty"`
	Model              string   `json:"model,omitempty"`
	Effort             string   `json:"effort,omitempty"`
	ParentSession      string   `json:"parentSession,omitempty"`
	ParentToolCallID   string   `json:"parentToolCallId,omitempty"`
	ResumedFrom        string   `json:"resumedFrom,omitempty"`
	UpstreamFrom       []string `json:"upstreamFrom,omitempty"`
}

// NewContextCapsule 组装一次运行的上下文胶囊；片段集合会排序以保证哈希稳定。
func NewContextCapsule(workspaceRoot, systemPromptSource, systemPrompt, model, effort, parentSession, parentToolCallID string, toolScope, upstreamFrom []string) ContextCapsule {
	scope := append([]string(nil), toolScope...)
	slices.Sort(scope)
	upstream := append([]string(nil), upstreamFrom...)
	slices.Sort(upstream)
	return ContextCapsule{
		WorkspaceRoot:      strings.TrimSpace(workspaceRoot),
		SystemPromptSource: strings.TrimSpace(systemPromptSource),
		SystemPromptHash:   hashCapsuleText(systemPrompt),
		ToolScope:          scope,
		Model:              strings.TrimSpace(model),
		Effort:             strings.TrimSpace(effort),
		ParentSession:      strings.TrimSpace(parentSession),
		ParentToolCallID:   strings.TrimSpace(parentToolCallID),
		UpstreamFrom:       upstream,
	}
}

// SystemPromptSourceName 把运行类型/名称映射为胶囊里的提示词来源标签。
func SystemPromptSourceName(kind, name string) string {
	kind = strings.TrimSpace(kind)
	name = strings.TrimSpace(name)
	if kind == "skill" && name != "" {
		return "profile:" + name
	}
	return kind
}

// Hash 返回胶囊的稳定内容哈希，用来判断恢复的运行是否面对相同的继承面。
func (c ContextCapsule) Hash() string {
	normalized := c
	if len(normalized.ToolScope) == 0 {
		normalized.ToolScope = nil
	}
	if len(normalized.UpstreamFrom) == 0 {
		normalized.UpstreamFrom = nil
	}
	data, err := json.Marshal(normalized)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func hashCapsuleText(text string) string {
	if text == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}
