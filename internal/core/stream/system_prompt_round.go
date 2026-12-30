// 系统提示词每轮状态机：策略选择由 systemPromptPolicy 决定，本文件维护跨轮状态
// （请求实际发送的 system 字段、其后追加的历史更新、下一轮比较的上一版提示词）。
//
// 来源：core/stream/systemPromptRound.ts
package stream

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

// SystemPromptRoundState 是跨轮持有的系统提示词状态（原地变更，生命周期为整个会话序列）。
type SystemPromptRoundState struct {
	// Previous 是上一轮比较用的文本；首轮为 nil。
	Previous *string
	// Request 是请求持续发送的 system 字段，由最近一次重写设定。
	Request *string
	// Updates 是自上次重写以来追加到历史里的更新。
	Updates []string
	// UpdateAnchors 与 Updates 平行，记录各更新产生时的历史长度。
	// 缺省（nil）表示从未记录，更新停留在末尾。
	UpdateAnchors []int
	// Sections 是按 section 的重新注入规划状态。
	Sections *SectionBaselineState
}

// TAIL_ANCHOR 是未知锚点的位置：历史末尾。
const TAIL_ANCHOR = math.MaxInt

// AppendSystemPromptUpdates 记录更新及其产生时的历史位置。
func AppendSystemPromptUpdates(state *SystemPromptRoundState, texts []string, historyLength int) {
	if len(texts) == 0 {
		return
	}
	anchors := make([]int, 0, len(state.Updates)+len(texts))
	for i := range state.Updates {
		anchor := TAIL_ANCHOR
		if i < len(state.UpdateAnchors) {
			anchor = state.UpdateAnchors[i]
		}
		anchors = append(anchors, anchor)
	}
	state.Updates = append(state.Updates, texts...)
	for range texts {
		anchors = append(anchors, historyLength)
	}
	state.UpdateAnchors = anchors
}

// ReanchorSystemPromptUpdates 把已有更新重新指向重写后的历史末尾（压缩后使用）。
func ReanchorSystemPromptUpdates(state *SystemPromptRoundState, historyLength int) {
	if len(state.Updates) == 0 {
		return
	}
	anchors := make([]int, len(state.Updates))
	for i := range anchors {
		anchors[i] = historyLength
	}
	state.UpdateAnchors = anchors
}

// AdvanceSystemPromptInput 是推进一轮系统提示词的输入。
type AdvanceSystemPromptInput struct {
	State                   *SystemPromptRoundState
	Next                    string
	ModelName               string
	SupportsInHistoryUpdate *bool
	CarriesInHistory        bool
	// HistoryLength 是下一条更新应处的历史位置；nil 表示放在末尾。
	HistoryLength *int
}

// AdvancedSystemPrompt 是推进结果。
type AdvancedSystemPrompt struct {
	// SystemMessage 是本请求作为 system 字段发送的文本。
	SystemMessage string
	// Action 是策略动作。
	Action SystemPromptAction
	// Warnings 是供调用方记录到日志的警告。
	Warnings []string
}

// AdvanceSystemPrompt 推进一轮系统提示词状态。
func AdvanceSystemPrompt(input AdvanceSystemPromptInput) AdvancedSystemPrompt {
	state := input.State
	decision := DecideSystemPrompt(SystemPromptDecisionInput{
		Previous:                state.Previous,
		Next:                    input.Next,
		SupportsInHistoryUpdate: input.SupportsInHistoryUpdate,
		CarriesInHistory:        &input.CarriesInHistory,
		StartsSeries:            state.Previous == nil,
	})

	warnings := []string{}

	if decision.Action == SystemPromptActionAppend && decision.AppendedPrompt != "" {
		if decision.ForcesUnsupportedDialect {
			warnings = append(warnings, fmt.Sprintf(
				"Appending the changed system prompt for %s: this endpoint is not known to carry a second system message, so the update may be dropped by the provider.",
				input.ModelName,
			))
		}
		// 传入新切片而非就地 push：上一请求记住的头部必须仍描述它实际发送的更新。
		historyLength := TAIL_ANCHOR
		if input.HistoryLength != nil {
			historyLength = *input.HistoryLength
		}
		AppendSystemPromptUpdates(state, []string{decision.AppendedPrompt}, historyLength)
	} else if decision.Action == SystemPromptActionRewrite {
		state.Updates = []string{}
		if state.UpdateAnchors != nil {
			state.UpdateAnchors = []int{}
		}
		next := input.Next
		state.Request = &next
		previous := ""
		if state.Previous != nil {
			previous = *state.Previous
		}
		if moved := describeSystemMessageTextChange(previous, next); moved != "" {
			warnings = append(warnings, fmt.Sprintf("System prompt rewritten, cached tokens rebilled: %s", moved))
		}
	}

	previous := input.Next
	state.Previous = &previous

	systemMessage := input.Next
	if state.Request != nil {
		systemMessage = *state.Request
	}
	return AdvancedSystemPrompt{
		SystemMessage: systemMessage,
		Action:        decision.Action,
		Warnings:      warnings,
	}
}

type systemSectionMarker struct {
	Name   string
	Marker string
}

var systemSectionMarkers = []systemSectionMarker{
	{Name: "planMode", Marker: `<context name="planMode">`},
	{Name: "promptProfile", Marker: `<context name="profile">`},
	{Name: "headless", Marker: "IMPORTANT: You are running in headless mode"},
	{Name: "jsonOutput", Marker: "IMPORTANT: You are operating in JSON output mode"},
	{Name: "outputStyle", Marker: `<context name="outputStyle"`},
	{Name: "userRules", Marker: `<context name="userRules">`},
	{Name: "environment", Marker: "Here is useful information about the environment you are running in:"},
}

type systemMessageSectionPart struct {
	Name string
	Text string
}

// splitSystemMessageBySections 把前缀按公告标记切回各 section，保持文档顺序。
func splitSystemMessageBySections(text string) []systemMessageSectionPart {
	type foundMarker struct {
		name   string
		marker string
		at     int
	}
	found := make([]foundMarker, 0, len(systemSectionMarkers))
	for _, entry := range systemSectionMarkers {
		at := strings.Index(text, entry.Marker)
		if at >= 0 {
			found = append(found, foundMarker{name: entry.Name, marker: entry.Marker, at: at})
		}
	}
	sort.SliceStable(found, func(i, j int) bool { return found[i].at < found[j].at })

	base := text
	if len(found) > 0 {
		base = text[:found[0].at]
	}
	parts := make([]systemMessageSectionPart, 0, len(found)+1)
	parts = append(parts, systemMessageSectionPart{Name: "base", Text: base})
	for i, entry := range found {
		end := len(text)
		if i+1 < len(found) {
			end = found[i+1].at
		}
		parts = append(parts, systemMessageSectionPart{Name: entry.name, Text: text[entry.at:end]})
	}
	return parts
}

// describeSystemMessageTextChange 按文档顺序列出两次前缀构建之间发生变化的 section。
func describeSystemMessageTextChange(previous string, current string) string {
	if previous == current {
		return ""
	}
	before := splitSystemMessageBySections(previous)
	after := splitSystemMessageBySections(current)
	beforeMap := make(map[string]string, len(before))
	for _, part := range before {
		beforeMap[part.Name] = part.Text
	}
	afterNames := make(map[string]bool, len(after))
	moved := []string{}

	for _, part := range after {
		afterNames[part.Name] = true
		was, ok := beforeMap[part.Name]
		if !ok {
			moved = append(moved, part.Name+" added")
		} else if strings.TrimSpace(was) != strings.TrimSpace(part.Text) {
			moved = append(moved, part.Name+" rewritten")
		}
	}
	for _, part := range before {
		if !afterNames[part.Name] {
			moved = append(moved, part.Name+" dropped")
		}
	}
	return strings.Join(moved, "; ")
}
