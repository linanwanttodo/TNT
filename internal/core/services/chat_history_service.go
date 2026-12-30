// 聊天历史服务：作为会话历史的唯一真源，提供不可变更新、工具状态更新、
// 压缩视图、撤销/重做与持久化；与 Transcript 的稳定消息 id 协作。
//
// 来源：core/services/ChatHistoryService.ts
package services

import (
	"encoding/json"
	"strings"
	"sync"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/session"
	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/core/utils"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

// ChatHistoryState 是聊天历史服务状态。
type ChatHistoryState struct {
	History         []core.ChatHistoryItem `json:"history"`
	CompactionIndex *int                   `json:"compactionIndex"`
	SessionID       string                 `json:"sessionId"`
	IsRemoteMode    bool                   `json:"isRemoteMode"`
}

const maxUndoSteps = 20

// ChatHistoryService 管理聊天历史。
type ChatHistoryService struct {
	BaseService[ChatHistoryState]
	mu         sync.Mutex
	past       [][]core.ChatHistoryItem
	future     [][]core.ChatHistoryItem
	transcript *session.Transcript
}

// NewChatHistoryService 创建聊天历史服务。
func NewChatHistoryService() *ChatHistoryService {
	service := &ChatHistoryService{transcript: session.NewTranscript()}
	service.InitBase("ChatHistoryService", ChatHistoryState{
		History:         []core.ChatHistoryItem{},
		CompactionIndex: nil,
		SessionID:       "",
		IsRemoteMode:    false,
	})
	return service
}

func snapshotExcludingStaged(transcript *session.Transcript) []core.ChatHistoryItem {
	include := false
	return transcript.Snapshot(session.SnapshotOptions{IncludeStaged: &include})
}

func snapshotIncludingStaged(transcript *session.Transcript) []core.ChatHistoryItem {
	include := true
	return transcript.Snapshot(session.SnapshotOptions{IncludeStaged: &include})
}

func (s *ChatHistoryService) setHistoryInternal(history []core.ChatHistoryItem, recordUndo bool, compactionIndex *int, persist bool) {
	s.transcript.Replace(history, "sync")
	s.commitState(snapshotExcludingStaged(s.transcript), recordUndo, compactionIndex, persist)
}

func (s *ChatHistoryService) commitState(history []core.ChatHistoryItem, recordUndo bool, compactionIndex *int, persist bool) {
	state := s.CurrentState()
	if recordUndo {
		s.mu.Lock()
		s.past = append(s.past, append([]core.ChatHistoryItem{}, state.History...))
		if len(s.past) > maxUndoSteps {
			s.past = s.past[1:]
		}
		s.future = nil
		s.mu.Unlock()
	}
	resolved := compactionIndex
	if resolved == nil {
		found := findCompactionIndex(history)
		resolved = found
		if found == nil {
			// TS 区分 undefined 与 null：显式 null 不重新查找。Go 用 nil 表示未传时重新查找，
			// compact/clear 通过显式 compactionIndex 传入。
			resolved = found
		}
	}
	next := ChatHistoryState{
		History:         append([]core.ChatHistoryItem{}, history...),
		CompactionIndex: resolved,
		SessionID:       state.SessionID,
		IsRemoteMode:    state.IsRemoteMode,
	}
	s.SetCurrentState(next)
	if resolved != nil {
		s.transcript.MarkCompaction(*resolved)
	}
	if !state.IsRemoteMode && persist {
		session.UpdateSessionHistory(history)
	}
}

func findCompactionIndex(history []core.ChatHistoryItem) *int {
	for index := range history {
		if history[index].ConversationSummary != "" {
			value := index
			return &value
		}
	}
	return nil
}

func (s *ChatHistoryService) commitPendingStage() {
	if len(s.transcript.StagedSnapshot()) > 0 {
		s.transcript.CommitStaged()
	}
}

// Initialize 初始化服务；传入会话时载入其历史。
func (s *ChatHistoryService) Initialize(sessionData *core.Session, isRemoteMode bool) ChatHistoryState {
	var sessionID string
	var history []core.ChatHistoryItem
	if sessionData != nil {
		sessionID = sessionData.SessionID
		history = sessionData.History
		if history == nil {
			history = []core.ChatHistoryItem{}
		}
		s.transcript.Replace(history, "load")
		state := ChatHistoryState{
			History:         history,
			CompactionIndex: findCompactionIndex(history),
			SessionID:       sessionID,
			IsRemoteMode:    isRemoteMode,
		}
		s.SetCurrentState(state)
		s.MarkInitialized(true)
		return state
	}
	s.transcript.Replace([]core.ChatHistoryItem{}, "load")
	state := ChatHistoryState{History: []core.ChatHistoryItem{}, CompactionIndex: nil, SessionID: "", IsRemoteMode: isRemoteMode}
	s.SetCurrentState(state)
	s.MarkInitialized(true)
	return state
}

// DoInitialize 是 Initialize 的别名，保持接口一致。
func (s *ChatHistoryService) DoInitialize(sessionData *core.Session, isRemoteMode bool) ChatHistoryState {
	return s.Initialize(sessionData, isRemoteMode)
}

// AddUserMessage 添加一条用户消息。
func (s *ChatHistoryService) AddUserMessage(content core.MessageContent, contextItems []core.ContextItemWithID) core.ChatHistoryItem {
	s.commitPendingStage()
	if contextItems == nil {
		contextItems = []core.ContextItemWithID{}
	}
	newMessage := util.CreateHistoryItem(core.ChatMessage{Role: "user", Content: content}, contextItems)
	s.transcript.Append(newMessage)
	s.commitState(snapshotExcludingStaged(s.transcript), true, nil, true)
	return newMessage
}

// AddAssistantMessage 添加一条助手消息（可带工具调用、用量与思考）。
func (s *ChatHistoryService) AddAssistantMessage(content string, toolCalls []any, usage any, reasoning string) core.ChatHistoryItem {
	s.commitPendingStage()
	message := core.ChatMessage{Role: "assistant", Content: content}
	var toolCallStates []core.ToolCallState
	if len(toolCalls) > 0 {
		toolCallStates = make([]core.ToolCallState, 0, len(toolCalls))
		for _, rawCall := range toolCalls {
			callMap := toolCallToMap(rawCall)
			toolCallStates = append(toolCallStates, buildToolCallState(callMap))
		}
		message.ToolCalls = toolCallsDelta(toolCalls)
	}
	if usage != nil {
		if parsed := usageValue(usage); parsed != nil {
			message.Usage = parsed
		}
	}
	newMessage := util.CreateHistoryItem(message, []core.ContextItemWithID{}, toolCallStates)
	if strings.TrimSpace(reasoning) != "" {
		completed := utils.CompletedReasoning(reasoning, nowMillis())
		newMessage.Reasoning = &completed
	}
	if len(toolCallStates) > 0 {
		s.transcript.Stage([]core.ChatHistoryItem{newMessage})
		s.commitState(snapshotIncludingStaged(s.transcript), true, nil, true)
	} else {
		s.transcript.Append(newMessage)
		s.commitState(snapshotExcludingStaged(s.transcript), true, nil, true)
	}
	return newMessage
}

// usageValue 把流层/适配器给的用量形状转成会话消息里的 *core.Usage。
func usageValue(raw any) *core.Usage {
	switch value := raw.(type) {
	case *core.Usage:
		return value
	case core.Usage:
		copied := value
		return &copied
	case *apis.CompletionUsage:
		if value == nil {
			return nil
		}
		return usageValue(*value)
	case apis.CompletionUsage:
		out := &core.Usage{CompletionTokens: value.CompletionTokens, PromptTokens: value.PromptTokens}
		if value.PromptTokensDetails != nil {
			out.PromptTokensDetails = &core.PromptTokensDetail{
				CachedTokens:     value.PromptTokensDetails.CachedTokens,
				CacheWriteTokens: value.PromptTokensDetails.CacheWriteTokens,
				AudioTokens:      value.PromptTokensDetails.AudioTokens,
			}
		}
		if value.CompletionTokensDetails != nil {
			out.CompletionTokensDetails = &core.CompletionTokensDetail{
				AcceptedPredictionTokens: value.CompletionTokensDetails.AcceptedPredictionTokens,
				ReasoningTokens:          value.CompletionTokensDetails.ReasoningTokens,
				AudioTokens:              value.CompletionTokensDetails.AudioTokens,
			}
		}
		return out
	}
	return nil
}

func nowMillis() int64 {
	return nowTimeUnixMilli()
}

func toolCallToMap(raw any) map[string]any {
	if m, ok := raw.(map[string]any); ok {
		return m
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		return map[string]any{}
	}
	var parsed map[string]any
	_ = json.Unmarshal(encoded, &parsed)
	return parsed
}

func buildToolCallState(tc map[string]any) core.ToolCallState {
	id, _ := tc["id"].(string)
	name := ""
	rawArgStr := "{}"
	if function, ok := tc["function"].(map[string]any); ok {
		if functionName, ok := function["name"].(string); ok {
			name = functionName
		}
		if arguments, ok := function["arguments"].(string); ok {
			rawArgStr = arguments
		}
	}
	if fallbackName, ok := tc["name"].(string); ok && name == "" {
		name = fallbackName
	}
	if stringArgs, ok := tc["arguments"].(string); ok {
		rawArgStr = stringArgs
	} else if args, exists := tc["arguments"]; exists && args != nil {
		encoded, _ := json.Marshal(args)
		rawArgStr = string(encoded)
	} else if function, ok := tc["function"].(map[string]any); ok {
		if arguments, exists := function["arguments"]; exists && arguments != nil {
			encoded, _ := json.Marshal(arguments)
			rawArgStr = string(encoded)
		}
	}
	var parsedArgs any = map[string]any{}
	if args, ok := tc["arguments"].(map[string]any); ok && args != nil {
		parsedArgs = args
	} else {
		var decoded any
		if err := json.Unmarshal([]byte(rawArgStr), &decoded); err == nil {
			parsedArgs = decoded
		}
	}
	return core.ToolCallState{
		ToolCallID: id,
		ToolCall: core.ToolCall{
			ID:   id,
			Type: "function",
			Function: core.ToolCallFunction{
				Name:      name,
				Arguments: rawArgStr,
			},
		},
		Status:     "generated",
		ParsedArgs: parsedArgs,
	}
}

func toolCallsDelta(toolCalls []any) []core.ToolCallDelta {
	result := make([]core.ToolCallDelta, 0, len(toolCalls))
	for _, raw := range toolCalls {
		call := toolCallToMap(raw)
		id, _ := call["id"].(string)
		name := ""
		arguments := "{}"
		if function, ok := call["function"].(map[string]any); ok {
			name, _ = function["name"].(string)
			if text, ok := function["arguments"].(string); ok {
				arguments = text
			}
		}
		if name == "" {
			name, _ = call["name"].(string)
		}
		if text, ok := call["arguments"].(string); ok {
			arguments = text
		}
		result = append(result, core.ToolCallDelta{
			ID:   id,
			Type: "function",
			Function: &core.ToolCallFunction{
				Name:      name,
				Arguments: arguments,
			},
		})
	}
	return result
}

// AddSystemMessage 添加一条系统消息。
func (s *ChatHistoryService) AddSystemMessage(content string) core.ChatHistoryItem {
	s.commitPendingStage()
	newMessage := util.CreateHistoryItem(core.ChatMessage{Role: "system", Content: content}, []core.ContextItemWithID{})
	s.transcript.Append(newMessage)
	s.commitState(snapshotExcludingStaged(s.transcript), true, nil, true)
	return newMessage
}

// AddHistoryItem 添加通用历史条目。
func (s *ChatHistoryService) AddHistoryItem(item core.ChatHistoryItem) core.ChatHistoryItem {
	s.commitPendingStage()
	s.transcript.Append(item)
	s.commitState(snapshotExcludingStaged(s.transcript), true, nil, true)
	return item
}

// UpdateToolCallState 更新消息内的工具调用状态。
func (s *ChatHistoryService) UpdateToolCallState(messageIndex int, toolCallID string, updates map[string]any) {
	state := s.CurrentState()
	if messageIndex < 0 || messageIndex >= len(state.History) {
		util.GetLogger().Warn("No tool call states found at message index", map[string]any{"messageIndex": messageIndex, "toolCallId": toolCallID})
		return
	}
	newHistory := append([]core.ChatHistoryItem{}, state.History...)
	message := newHistory[messageIndex]
	if len(message.ToolCallStates) == 0 {
		util.GetLogger().Warn("No tool call states found at message index", map[string]any{"messageIndex": messageIndex, "toolCallId": toolCallID})
		return
	}
	found := false
	states := make([]core.ToolCallState, len(message.ToolCallStates))
	copy(states, message.ToolCallStates)
	for index := range states {
		if states[index].ToolCallID != toolCallID {
			continue
		}
		found = true
		if status, ok := updates["status"].(string); ok {
			states[index].Status = status
		}
		if output, ok := updates["output"].([]core.ContextItem); ok {
			states[index].Output = output
		}
		if outputRaw, ok := updates["output"].([]any); ok {
			converted := make([]core.ContextItem, 0, len(outputRaw))
			for _, item := range outputRaw {
				encoded, _ := json.Marshal(item)
				var contextItem core.ContextItem
				if json.Unmarshal(encoded, &contextItem) == nil {
					converted = append(converted, contextItem)
				}
			}
			states[index].Output = converted
		}
	}
	if !found {
		available := make([]string, 0, len(message.ToolCallStates))
		for _, ts := range message.ToolCallStates {
			available = append(available, ts.ToolCallID)
		}
		util.GetLogger().Warn("Tool call state not found", map[string]any{"messageIndex": messageIndex, "toolCallId": toolCallID, "availableIds": available})
		return
	}
	message.ToolCallStates = states
	newHistory[messageIndex] = message
	s.setHistoryInternal(newHistory, true, nil, true)
}

// AddToolResult 添加工具结果：脱敏后写入匹配的工具状态。
func (s *ChatHistoryService) AddToolResult(toolCallID, result string, status string) {
	safeResult := util.RedactToolResultForModel(result, "")
	s.transcript.CommitStaged()
	if status == "" {
		status = "done"
	}
	state := s.CurrentState()
	targetIndex := -1
	for i := len(state.History) - 1; i >= 0; i-- {
		item := state.History[i]
		if item.Message.Role != "assistant" || len(item.ToolCallStates) == 0 {
			continue
		}
		for _, ts := range item.ToolCallStates {
			if ts.ToolCallID == toolCallID {
				targetIndex = i
				break
			}
		}
		if targetIndex >= 0 {
			break
		}
	}
	if targetIndex >= 0 {
		s.UpdateToolCallState(targetIndex, toolCallID, map[string]any{
			"status": status,
			"output": []core.ContextItem{{
				Content:     safeResult,
				Name:        "Tool Result",
				Description: "Tool execution result",
			}},
		})
		return
	}
	util.GetLogger().Warn("Could not find message for tool result", map[string]any{"toolCallId": toolCallID})
}

// UpdateToolStatus 更新工具调用状态。
func (s *ChatHistoryService) UpdateToolStatus(toolCallID, status string) {
	state := s.CurrentState()
	targetIndex := -1
	for i := len(state.History) - 1; i >= 0; i-- {
		item := state.History[i]
		if item.Message.Role != "assistant" || len(item.ToolCallStates) == 0 {
			continue
		}
		for _, ts := range item.ToolCallStates {
			if ts.ToolCallID == toolCallID {
				targetIndex = i
				break
			}
		}
		if targetIndex >= 0 {
			break
		}
	}
	if targetIndex >= 0 {
		s.UpdateToolCallState(targetIndex, toolCallID, map[string]any{"status": status})
		return
	}
	util.GetLogger().Warn("Could not find message for tool status update", map[string]any{"toolCallId": toolCallID, "status": status})
}

// Compact 以压缩后的历史替换当前视图并标记压缩边界。
func (s *ChatHistoryService) Compact(newHistory []core.ChatHistoryItem, compactionIndex int) {
	s.transcript.Replace(newHistory, "compaction")
	s.transcript.MarkCompaction(compactionIndex)
	index := compactionIndex
	s.commitState(snapshotExcludingStaged(s.transcript), true, &index, true)
}

// Clear 清空历史。
func (s *ChatHistoryService) Clear() {
	s.transcript.Replace([]core.ChatHistoryItem{}, "rewind")
	// 显式 nil 表示清空压缩标记；直接写状态而不重新查找。
	state := s.CurrentState()
	if true {
		s.mu.Lock()
		s.past = append(s.past, append([]core.ChatHistoryItem{}, state.History...))
		if len(s.past) > maxUndoSteps {
			s.past = s.past[1:]
		}
		s.future = nil
		s.mu.Unlock()
	}
	next := ChatHistoryState{History: []core.ChatHistoryItem{}, CompactionIndex: nil, SessionID: state.SessionID, IsRemoteMode: state.IsRemoteMode}
	s.SetCurrentState(next)
	if !state.IsRemoteMode {
		session.UpdateSessionHistory([]core.ChatHistoryItem{})
	}
}

// LoadSession 载入指定会话历史。
func (s *ChatHistoryService) LoadSession(sessionID string) {
	loaded := session.LoadSessionByID(sessionID)
	if loaded == nil {
		util.GetLogger().Warn("Session not found", map[string]any{"sessionId": sessionID})
		return
	}
	s.transcript.Replace(loaded.History, "load")
	s.commitState(snapshotExcludingStaged(s.transcript), false, nil, true)
	state := s.CurrentState()
	state.SessionID = loaded.SessionID
	s.SetCurrentState(state)
}

// GetHistory 返回历史副本。
func (s *ChatHistoryService) GetHistory() []core.ChatHistoryItem {
	return append([]core.ChatHistoryItem{}, s.CurrentState().History...)
}

// GetHistoryForLLM 返回考虑压缩边界后的历史。
func (s *ChatHistoryService) GetHistoryForLLM(compactionIndex *int) []core.ChatHistoryItem {
	state := s.CurrentState()
	index := compactionIndex
	if index == nil {
		index = state.CompactionIndex
	}
	full := state.History
	if index == nil || *index >= len(full) {
		return s.GetHistory()
	}
	var systemMessage *core.ChatHistoryItem
	if len(full) > 0 && full[0].Message.Role == "system" {
		copied := full[0]
		systemMessage = &copied
	}
	messages := append([]core.ChatHistoryItem{}, full[*index:]...)
	if systemMessage != nil && *index > 0 {
		result := make([]core.ChatHistoryItem, 0, len(messages)+1)
		result = append(result, *systemMessage)
		result = append(result, messages...)
		return result
	}
	return messages
}

// SetHistory 设置整份历史。
func (s *ChatHistoryService) SetHistory(history []core.ChatHistoryItem) {
	s.setHistoryInternal(history, true, nil, true)
}

// GetMessageID 返回消息在转录中的稳定 id。
func (s *ChatHistoryService) GetMessageID(item core.ChatHistoryItem) *session.MessageID {
	return s.transcript.GetMessageID(item)
}

// GetMessageIDs 返回转录顺序的消息 id（不含暂存）。
func (s *ChatHistoryService) GetMessageIDs() []session.MessageID {
	entries := s.transcript.EntriesSnapshot()
	ids := make([]session.MessageID, 0, len(entries))
	for _, entry := range entries {
		ids = append(ids, entry.ID)
	}
	return ids
}

// CommitStagedBatch 关闭暂存的助手/工具批，不再等待结果。
func (s *ChatHistoryService) CommitStagedBatch() {
	s.transcript.CommitStaged()
	s.commitState(snapshotExcludingStaged(s.transcript), true, nil, true)
}

// DiscardStagedBatch 丢弃回合失败前未返回工具的暂存批。
func (s *ChatHistoryService) DiscardStagedBatch() {
	s.transcript.DiscardStaged()
	s.commitState(snapshotExcludingStaged(s.transcript), true, nil, true)
}

// GetCompactionMarkIndex 返回压缩视图保留的第一条消息索引。
func (s *ChatHistoryService) GetCompactionMarkIndex() *int {
	return s.transcript.GetCompactionIndex()
}

// SetCompactionIndex 更新压缩索引。
func (s *ChatHistoryService) SetCompactionIndex(index *int) {
	state := s.CurrentState()
	state.CompactionIndex = index
	s.SetCurrentState(state)
}

// CanUndo 判断是否可撤销。
func (s *ChatHistoryService) CanUndo() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.past) > 0
}

// CanRedo 判断是否可重做。
func (s *ChatHistoryService) CanRedo() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.future) > 0
}

// Undo 撤销一步历史。
func (s *ChatHistoryService) Undo() {
	if !s.CanUndo() {
		return
	}
	s.mu.Lock()
	prev := s.past[len(s.past)-1]
	s.past = s.past[:len(s.past)-1]
	s.future = append(s.future, append([]core.ChatHistoryItem{}, s.CurrentState().History...))
	s.mu.Unlock()
	s.setHistoryInternal(prev, false, nil, true)
}

// Redo 重做一步历史。
func (s *ChatHistoryService) Redo() {
	if !s.CanRedo() {
		return
	}
	s.mu.Lock()
	next := s.future[len(s.future)-1]
	s.future = s.future[:len(s.future)-1]
	s.past = append(s.past, append([]core.ChatHistoryItem{}, s.CurrentState().History...))
	s.mu.Unlock()
	s.setHistoryInternal(next, false, nil, true)
}

// GetSessionID 返回当前会话 id。
func (s *ChatHistoryService) GetSessionID() string {
	return s.CurrentState().SessionID
}

// IsRemoteMode 返回是否远端模式。
func (s *ChatHistoryService) IsRemoteMode() bool {
	return s.CurrentState().IsRemoteMode
}

// SetRemoteMode 设置远端模式。
func (s *ChatHistoryService) SetRemoteMode(isRemote bool) {
	state := s.CurrentState()
	state.IsRemoteMode = isRemote
	s.SetCurrentState(state)
}

// GetState 返回带独立历史副本的快照。
func (s *ChatHistoryService) GetState() ChatHistoryState {
	state := s.CurrentState()
	state.History = append([]core.ChatHistoryItem{}, state.History...)
	return state
}
