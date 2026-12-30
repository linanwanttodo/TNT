// 把 ACP session/update 载荷映射为 TNT AgentEventInput 的纯函数。
// config_option_update 与 current_mode_update 不产生事件，而是作为内核状态字段返回；
// 其余未知更新类型都会产出一条 notice 指名类型，绝不静默丢弃（user_message_chunk 除外）。
// 输入是不可信的 agent 输出，所以这里做防御性校验。
// 来源：core/acp/updateMapping.ts
package acp

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/protocol"
)

// MappedSessionUpdate 是一次 session/update 的映射结果。
type MappedSessionUpdate struct {
	Events        []protocol.AgentEventInput
	ConfigOptions []AcpConfigOption
	CurrentModeID string
}

// ACPPlanToolCallID 是合成 Plan 卡片的固定工具调用 id（每轮一个）。
const ACPPlanToolCallID = "acp-plan"

func asRecord(value any) (map[string]any, bool) {
	record, ok := value.(map[string]any)
	return record, ok
}

func asSlice(value any) ([]any, bool) {
	slice, ok := value.([]any)
	return slice, ok
}

func asString(value any) (string, bool) {
	s, ok := value.(string)
	return s, ok
}

func asStringOr(value any) string {
	s, _ := value.(string)
	return s
}

func asStringPtr(value any) *string {
	if s, ok := value.(string); ok {
		return &s
	}
	return nil
}

func asNumber(value any) (float64, bool) {
	switch n := value.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	}
	return 0, false
}

func numberString(value any) string {
	if f, ok := asNumber(value); ok {
		return fmt.Sprintf("%v", f)
	}
	return fmt.Sprint(value)
}

func notice(message string) protocol.AgentEventInput {
	return protocol.AgentEventInput{Type: "notice", Message: message}
}

// ContentBlockText 返回内容块的文本；非文本块返回 nil。
func ContentBlockText(block any) *string {
	record, ok := asRecord(block)
	if !ok {
		return nil
	}
	if record["type"] == "text" {
		if text, ok := record["text"].(string); ok {
			return &text
		}
	}
	if record["type"] == "resource" {
		if resource, ok := asRecord(record["resource"]); ok {
			if text, ok := resource["text"].(string); ok {
				return &text
			}
		}
	}
	return nil
}

func contentBlockTypeName(block any) string {
	if record, ok := asRecord(block); ok {
		if t, ok := record["type"].(string); ok {
			return t
		}
	}
	return "unknown"
}

// ToolCallContentToText 把工具调用内容（文本 / diff / terminal）摊平成结果文本。
func ToolCallContentToText(content any) string {
	items, ok := asSlice(content)
	if !ok {
		return ""
	}
	parts := make([]string, 0, len(items))
	for _, item := range items {
		record, ok := asRecord(item)
		if !ok {
			continue
		}
		switch record["type"] {
		case "content":
			if text := ContentBlockText(record["content"]); text != nil {
				parts = append(parts, *text)
			} else {
				parts = append(parts, fmt.Sprintf("[%s content not rendered by TNT]", contentBlockTypeName(record["content"])))
			}
		case "diff":
			path := asStringOr(record["path"])
			if path == "" {
				path = "(unknown path)"
			}
			oldText, hasOld := asString(record["oldText"])
			newText := asStringOr(record["newText"])
			before := "(new file)"
			if hasOld {
				before = "--- before\n" + oldText
			}
			parts = append(parts, strings.Join([]string{
				"Diff: " + path,
				before,
				"+++ after\n" + newText,
			}, "\n"))
		case "terminal":
			parts = append(parts, fmt.Sprintf("[terminal output %s not captured: TNT does not implement ACP terminals]", asStringOr(record["terminalId"])))
		default:
			parts = append(parts, fmt.Sprintf("[unmapped tool content type: %s]", contentBlockTypeName(item)))
		}
	}
	return strings.Join(parts, "\n")
}

func rawOutputToText(rawOutput any) string {
	if rawOutput == nil {
		return ""
	}
	if s, ok := rawOutput.(string); ok {
		return s
	}
	b, err := json.MarshalIndent(rawOutput, "", "  ")
	if err == nil {
		return string(b)
	}
	return fmt.Sprint(rawOutput)
}

var toolStatusMap = map[string]protocol.ToolStatusName{
	"pending":     protocol.ToolStatusGenerated,
	"in_progress": protocol.ToolStatusCalling,
	"completed":   protocol.ToolStatusDone,
	"failed":      protocol.ToolStatusErrored,
}

func toolNameOf(update map[string]any, knownToolNames map[string]string) string {
	toolCallID, hasToolCallID := asString(update["toolCallId"])
	if name, ok := asString(update["name"]); ok {
		return name
	}
	if title, ok := asString(update["title"]); ok {
		return title
	}
	if hasToolCallID && knownToolNames != nil {
		if known, ok := knownToolNames[toolCallID]; ok {
			return known
		}
	}
	if hasToolCallID {
		return toolCallID
	}
	return "tool"
}

func diffEditOf(update map[string]any, toolCallID string, toolName string) *protocol.AgentEditEvent {
	var meta map[string]any
	if outer, ok := asRecord(update["_meta"]); ok {
		if tnt, ok := asRecord(outer["tnt"]); ok {
			meta, _ = asRecord(tnt["edit"])
		}
	}
	var diff map[string]any
	if content, ok := asSlice(update["content"]); ok {
		for _, item := range content {
			record, ok := asRecord(item)
			if !ok || record["type"] != "diff" {
				continue
			}
			if _, ok := record["path"].(string); ok {
				diff = record
				break
			}
		}
	}
	if meta == nil && diff == nil {
		return nil
	}
	editID := ""
	if meta != nil {
		editID = asStringOr(meta["editId"])
	}
	if editID == "" {
		editID = toolCallID
	}
	path := ""
	if meta != nil {
		path = asStringOr(meta["path"])
	}
	if path == "" && diff != nil {
		path = asStringOr(diff["path"])
	}
	if editID == "" || path == "" {
		return nil
	}
	phase := ""
	if meta != nil {
		phase = asStringOr(meta["phase"])
	}
	var editSeq *int
	if meta != nil {
		if seq, ok := asNumber(meta["seq"]); ok {
			n := int(seq)
			editSeq = &n
		}
	}
	if phase != "begin" && phase != "segment" && phase != "end" {
		if diff != nil {
			phase = "end"
		} else {
			phase = "begin"
		}
	}
	edit := &protocol.AgentEditEvent{
		EditID: editID,
		Path:   path,
		Phase:  phase,
		Seq:    editSeq,
	}
	if meta != nil {
		if tool, ok := asString(meta["tool"]); ok {
			edit.ToolName = tool
		}
	}
	if edit.ToolName == "" {
		edit.ToolName = toolName
	}
	if diff != nil {
		oldText, hasOld := asString(diff["oldText"])
		if hasOld {
			edit.OldText = &oldText
		}
		edit.NewText = asStringOr(diff["newText"])
	}
	return edit
}

func mapToolCall(update map[string]any, knownToolNames map[string]string) []protocol.AgentEventInput {
	toolCallID := asStringOr(update["toolCallId"])
	toolName := toolNameOf(update, knownToolNames)
	startedEdit := diffEditOf(update, toolCallID, toolName)
	events := []protocol.AgentEventInput{{
		Type:       "tool.started",
		ToolCallID: toolCallID,
		ToolName:   toolName,
		Args:       update["rawInput"],
		Edit:       startedEdit,
	}}
	// 有些 agent 会用一条 update 宣告已经完成的调用。
	status, _ := asString(update["status"])
	if status == "completed" || status == "failed" {
		finishedEdit := diffEditOf(update, toolCallID, toolName)
		result := ToolCallContentToText(update["content"])
		if result == "" {
			result = rawOutputToText(update["rawOutput"])
		}
		events = append(events, protocol.AgentEventInput{
			Type:       "tool.finished",
			ToolCallID: toolCallID,
			ToolName:   toolName,
			Args:       update["rawInput"],
			Status:     toolStatusMap[status],
			Result:     result,
			Edit:       finishedEdit,
		})
	}
	return events
}

func mapToolCallUpdate(update map[string]any, knownToolNames map[string]string) []protocol.AgentEventInput {
	toolCallID := asStringOr(update["toolCallId"])
	toolName := toolNameOf(update, knownToolNames)
	status, hasStatus := asString(update["status"])

	if !hasStatus {
		// 没有状态变化的纯内容进度更新。
		text := ToolCallContentToText(update["content"])
		if text == "" {
			return []protocol.AgentEventInput{}
		}
		return []protocol.AgentEventInput{{
			Type:       "tool.finished",
			ToolCallID: toolCallID,
			ToolName:   toolName,
			Args:       update["rawInput"],
			Status:     protocol.ToolStatusCalling,
			Result:     text,
		}}
	}

	mapped, ok := toolStatusMap[status]
	progressEdit := diffEditOf(update, toolCallID, toolName)
	if !ok {
		return []protocol.AgentEventInput{
			notice(fmt.Sprintf("ACP tool call %s reported unknown status \"%s\"; treating it as still running.", toolCallID, status)),
			{
				Type:       "tool.updated",
				ToolCallID: toolCallID,
				ToolName:   toolName,
				Status:     protocol.ToolStatusCalling,
				Edit:       progressEdit,
			},
		}
	}

	if mapped == protocol.ToolStatusDone || mapped == protocol.ToolStatusErrored {
		result := ToolCallContentToText(update["content"])
		if result == "" {
			result = rawOutputToText(update["rawOutput"])
		}
		return []protocol.AgentEventInput{{
			Type:       "tool.finished",
			ToolCallID: toolCallID,
			ToolName:   toolName,
			Args:       update["rawInput"],
			Status:     mapped,
			Result:     result,
			Edit:       progressEdit,
		}}
	}
	return []protocol.AgentEventInput{{
		Type:       "tool.updated",
		ToolCallID: toolCallID,
		ToolName:   toolName,
		Status:     mapped,
		Edit:       progressEdit,
	}}
}

func mapPlan(update map[string]any) []protocol.AgentEventInput {
	entries, isArray := asSlice(update["entries"])
	if !isArray {
		entries = []any{}
	}
	lines := make([]string, 0, len(entries))
	for _, entry := range entries {
		record, ok := asRecord(entry)
		if !ok {
			lines = append(lines, "- (malformed plan entry)")
			continue
		}
		mark := "[ ]"
		switch record["status"] {
		case "completed":
			mark = "[x]"
		case "in_progress":
			mark = "[~]"
		}
		line := mark + " " + asStringOr(record["content"])
		if priority, ok := asString(record["priority"]); ok && priority != "" {
			line += " (" + priority + ")"
		}
		lines = append(lines, line)
	}
	result := "(empty plan)"
	if len(lines) > 0 {
		result = strings.Join(lines, "\n")
	}
	args := map[string]any{"entries": entries}
	return []protocol.AgentEventInput{
		{
			Type:       "tool.started",
			ToolCallID: ACPPlanToolCallID,
			ToolName:   "Plan",
			Args:       args,
		},
		{
			Type:       "tool.finished",
			ToolCallID: ACPPlanToolCallID,
			ToolName:   "Plan",
			Args:       args,
			Status:     protocol.ToolStatusDone,
			Result:     result,
		},
	}
}

// NormalizeConfigOptions 校验并规范化 agent 提供的配置项列表。
func NormalizeConfigOptions(raw any) []AcpConfigOption {
	entries, ok := asSlice(raw)
	if !ok {
		return []AcpConfigOption{}
	}
	out := []AcpConfigOption{}
	for _, entry := range entries {
		record, ok := asRecord(entry)
		if !ok {
			continue
		}
		id := asStringOr(record["id"])
		name := asStringOr(record["name"])
		if id == "" || name == "" {
			continue
		}
		var category, description *string
		if s, ok := asString(record["category"]); ok {
			category = &s
		}
		if s, ok := asString(record["description"]); ok {
			description = &s
		}
		switch record["type"] {
		case "boolean":
			currentValue, ok := record["currentValue"].(bool)
			if !ok {
				continue
			}
			out = append(out, AcpConfigOption{
				Type:         "boolean",
				ID:           id,
				Name:         name,
				Category:     category,
				Description:  description,
				CurrentValue: currentValue,
			})
		case "select":
			currentValue, isString := asString(record["currentValue"])
			rawOptions, isArray := asSlice(record["options"])
			if !isString || !isArray {
				continue
			}
			options := []AcpConfigOptionEntry{}
			for _, option := range rawOptions {
				optionRecord, ok := asRecord(option)
				if !ok {
					continue
				}
				if inner, ok := asSlice(optionRecord["options"]); ok {
					// select 分组：{ group, name, options: [...] }
					group := asStringOr(optionRecord["group"])
					groupName := asStringOr(optionRecord["name"])
					if group == "" || groupName == "" {
						continue
					}
					values := []AcpConfigOptionValue{}
					for _, item := range inner {
						innerRecord, ok := asRecord(item)
						if !ok {
							continue
						}
						value, hasValue := asString(innerRecord["value"])
						innerName := asStringOr(innerRecord["name"])
						if !hasValue || innerName == "" {
							continue
						}
						var innerDescription *string
						if s, ok := asString(innerRecord["description"]); ok {
							innerDescription = &s
						}
						values = append(values, AcpConfigOptionValue{
							Value:       value,
							Name:        innerName,
							Description: innerDescription,
						})
					}
					options = append(options, AcpConfigOptionEntry{
						Group:   group,
						Name:    groupName,
						Options: values,
					})
				} else {
					value, hasValue := asString(optionRecord["value"])
					optionName := asStringOr(optionRecord["name"])
					if !hasValue || optionName == "" {
						continue
					}
					var optionDescription *string
					if s, ok := asString(optionRecord["description"]); ok {
						optionDescription = &s
					}
					options = append(options, AcpConfigOptionEntry{
						Value:       value,
						Name:        optionName,
						Description: optionDescription,
					})
				}
			}
			out = append(out, AcpConfigOption{
				Type:         "select",
				ID:           id,
				Name:         name,
				Category:     category,
				Description:  description,
				CurrentValue: currentValue,
				Options:      options,
			})
		}
	}
	return out
}

// NormalizeModes 校验 agent 提供的模式状态。
func NormalizeModes(raw any) *AcpModes {
	record, ok := asRecord(raw)
	if !ok {
		return nil
	}
	currentModeID := asStringOr(record["currentModeId"])
	rawModes, isArray := asSlice(record["availableModes"])
	if currentModeID == "" || !isArray {
		return nil
	}
	availableModes := []AcpMode{}
	for _, mode := range rawModes {
		modeRecord, ok := asRecord(mode)
		if !ok {
			continue
		}
		id := asStringOr(modeRecord["id"])
		name := asStringOr(modeRecord["name"])
		if id == "" || name == "" {
			continue
		}
		var description *string
		if s, ok := asString(modeRecord["description"]); ok {
			description = &s
		}
		availableModes = append(availableModes, AcpMode{ID: id, Name: name, Description: description})
	}
	return &AcpModes{CurrentModeID: currentModeID, AvailableModes: availableModes}
}

func mapTextChunk(update map[string]any, kind string) MappedSessionUpdate {
	text := ContentBlockText(update["content"])
	if text != nil {
		eventType := "content.delta"
		if kind == "thought" {
			eventType = "reasoning.delta"
		}
		return MappedSessionUpdate{Events: []protocol.AgentEventInput{{Type: eventType, Delta: *text}}}
	}
	return MappedSessionUpdate{Events: []protocol.AgentEventInput{
		notice(fmt.Sprintf("Agent sent a non-text %s block (%s) that TNT does not render yet.", kind, contentBlockTypeName(update["content"]))),
	}}
}

func mapCurrentModeUpdate(update map[string]any) MappedSessionUpdate {
	if currentModeID, ok := asString(update["currentModeId"]); ok && currentModeID != "" {
		return MappedSessionUpdate{Events: []protocol.AgentEventInput{}, CurrentModeID: currentModeID}
	}
	return MappedSessionUpdate{Events: []protocol.AgentEventInput{
		notice("ACP current_mode_update carried no mode id; ignored."),
	}}
}

func mapAvailableCommandsUpdate(update map[string]any) MappedSessionUpdate {
	commands, ok := asSlice(update["availableCommands"])
	if !ok {
		commands = []any{}
	}
	names := []string{}
	for _, command := range commands {
		if record, ok := asRecord(command); ok {
			if name, ok := asString(record["name"]); ok {
				names = append(names, "/"+name)
			}
		}
	}
	message := "Agent reported no available commands."
	if len(names) > 0 {
		message = "Agent commands available: " + strings.Join(names, ", ")
	}
	return MappedSessionUpdate{Events: []protocol.AgentEventInput{notice(message)}}
}

func mapUsageUpdate(update map[string]any) MappedSessionUpdate {
	used, hasUsed := asNumber(update["used"])
	size, hasSize := asNumber(update["size"])
	cost := ""
	if costRecord, ok := asRecord(update["cost"]); ok {
		amount, hasAmount := asNumber(costRecord["amount"])
		currency, hasCurrency := asString(costRecord["currency"])
		if hasAmount && hasCurrency {
			cost = fmt.Sprintf(", cost %s %s", numberString(amount), currency)
		}
	}
	message := "Agent reported context usage" + cost + "."
	if hasUsed && hasSize {
		message = fmt.Sprintf("Context usage: %s/%s tokens%s.", numberString(used), numberString(size), cost)
	}
	return MappedSessionUpdate{Events: []protocol.AgentEventInput{notice(message)}}
}

func mapSessionInfoUpdate(update map[string]any) MappedSessionUpdate {
	title := asStringOr(update["title"])
	updatedAt := asStringOr(update["updatedAt"])
	message := "Session info updated"
	if title != "" {
		message += fmt.Sprintf(": \"%s\"", title)
	}
	if updatedAt != "" {
		message += fmt.Sprintf(" (updated %s)", updatedAt)
	}
	message += "."
	return MappedSessionUpdate{Events: []protocol.AgentEventInput{notice(message)}}
}

func mapNoticeUpdate(update map[string]any) MappedSessionUpdate {
	severity := asStringOr(update["severity"])
	if severity == "" {
		severity = "info"
	}
	title := asStringOr(update["title"])
	description := asStringOr(update["description"])
	message := fmt.Sprintf("[%s] %s", severity, title)
	if description != "" {
		message += ": " + description
	}
	return MappedSessionUpdate{Events: []protocol.AgentEventInput{notice(message)}}
}

func mapCompactionUpdate(update map[string]any) MappedSessionUpdate {
	status := asStringOr(update["status"])
	if status == "" {
		status = "unknown"
	}
	events := []protocol.AgentEventInput{}
	switch status {
	case "in_progress":
		events = append(events, protocol.AgentEventInput{Type: "compaction.started"})
	case "completed":
		events = append(events, protocol.AgentEventInput{Type: "compaction.finished"})
	default:
		events = append(events, notice(fmt.Sprintf("Agent compaction %s.", status)))
	}
	if summary, ok := asSlice(update["summary"]); ok {
		texts := []string{}
		for _, block := range summary {
			if text := ContentBlockText(block); text != nil {
				texts = append(texts, *text)
			}
		}
		if joined := strings.Join(texts, "\n"); joined != "" {
			events = append(events, notice("Compaction summary: "+joined))
		}
	}
	if errText, ok := asString(update["error"]); ok && errText != "" {
		events = append(events, notice("Compaction error: "+errText))
	}
	return MappedSessionUpdate{Events: events}
}

func mapCompactionSummaryChunk(update map[string]any) MappedSessionUpdate {
	text := ContentBlockText(update["content"])
	message := fmt.Sprintf("Agent sent a non-text compaction summary block (%s).", contentBlockTypeName(update["content"]))
	if text != nil {
		message = "Compaction summary: " + *text
	}
	return MappedSessionUpdate{Events: []protocol.AgentEventInput{notice(message)}}
}

// MapSessionUpdate 映射一条 ACP session/update 载荷。
// knownToolNames 提供从早先 tool_call 学到的工具名，因为 tool_call_update 可能缺少 name/title。
func MapSessionUpdate(update any, knownToolNames map[string]string) MappedSessionUpdate {
	record, ok := asRecord(update)
	if !ok {
		return MappedSessionUpdate{Events: []protocol.AgentEventInput{notice("Received a malformed ACP session update; ignored.")}}
	}
	sessionUpdate, ok := asString(record["sessionUpdate"])
	if !ok {
		return MappedSessionUpdate{Events: []protocol.AgentEventInput{notice("Received a malformed ACP session update; ignored.")}}
	}

	switch sessionUpdate {
	case "user_message_chunk":
		// GUI 已经本地显示用户消息；再回显 agent 的副本会重复。
		return MappedSessionUpdate{Events: []protocol.AgentEventInput{}}

	case "agent_message_chunk":
		return mapTextChunk(record, "content")

	case "agent_thought_chunk":
		return mapTextChunk(record, "thought")

	case "tool_call":
		return MappedSessionUpdate{Events: mapToolCall(record, knownToolNames)}

	case "tool_call_update":
		return MappedSessionUpdate{Events: mapToolCallUpdate(record, knownToolNames)}

	case "plan":
		return MappedSessionUpdate{Events: mapPlan(record)}

	case "config_option_update":
		// 内核状态而非转录事件：宿主以 acp/kernelStateChanged 转发给 GUI。
		return MappedSessionUpdate{
			Events:        []protocol.AgentEventInput{},
			ConfigOptions: NormalizeConfigOptions(record["configOptions"]),
		}

	case "current_mode_update":
		return mapCurrentModeUpdate(record)

	case "available_commands_update":
		return mapAvailableCommandsUpdate(record)

	case "usage_update":
		return mapUsageUpdate(record)

	case "session_info_update":
		return mapSessionInfoUpdate(record)

	case "notice":
		return mapNoticeUpdate(record)

	case "compaction_update":
		return mapCompactionUpdate(record)

	case "compaction_summary_chunk":
		return mapCompactionSummaryChunk(record)

	default:
		return MappedSessionUpdate{Events: []protocol.AgentEventInput{
			notice(fmt.Sprintf("Unmapped ACP session update type: \"%s\".", sessionUpdate)),
		}}
	}
}
