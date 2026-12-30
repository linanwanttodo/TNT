// ACP worker 子进程：每个会话一个进程，负责把 ACP 会话请求转成引擎回合，
// 并把引擎事件、权限请求、编辑分段与用量投影回客户端。
//
// 来源：extensions/cli/src/acp/worker.ts
package acp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/cli/protocol"
	"github.com/linanwanttodo/TNT/internal/core/attachments"
	"github.com/linanwanttodo/TNT/internal/core/edit/liveedit"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

// ACP 权限模式（与 acp/configOptions.ts 的 ACP_MODES 对齐）。
var acpModes = []map[string]any{
	{"id": "default", "name": "Ask"},
	{"id": "plan", "name": "Plan"},
	{"id": "auto", "name": "Auto"},
	{"id": "bypassPermissions", "name": "YOLO"},
}

var acpModeIDs = map[string]bool{"default": true, "plan": true, "auto": true, "bypassPermissions": true}

func acpModeState(mode string) map[string]any {
	current := "default"
	if acpModeIDs[mode] {
		current = mode
	}
	return map[string]any{"currentModeId": current, "availableModes": acpModes}
}

func acpParseModeID(value any) (string, error) {
	text, _ := value.(string)
	if acpModeIDs[text] {
		return text, nil
	}
	return "", acpInvalidParams(fmt.Sprintf("Unknown mode: %v", value))
}

// ACPContentBlock 是客户端 prompt 的一段内容。
type ACPContentBlock struct {
	Type     string         `json:"type"`
	Text     string         `json:"text,omitempty"`
	URI      string         `json:"uri,omitempty"`
	Data     string         `json:"data,omitempty"`
	MimeType string         `json:"mimeType,omitempty"`
	Resource map[string]any `json:"resource,omitempty"`
}

type workerPrompt struct {
	Content any
	Text    string
}

func textOfContent(content any) string {
	if text, ok := content.(string); ok {
		return text
	}
	list, ok := content.([]any)
	if !ok {
		return ""
	}
	var parts []string
	for _, item := range list {
		record, ok := item.(map[string]any)
		if !ok || record == nil {
			continue
		}
		kind, _ := record["type"].(string)
		var text string
		switch kind {
		case "text":
			text, _ = record["text"].(string)
		case "resource_link":
			text, _ = record["uri"].(string)
		case "resource":
			if resource, ok := record["resource"].(map[string]any); ok {
				text, _ = resource["text"].(string)
			}
		}
		if text != "" {
			parts = append(parts, text)
		}
	}
	return strings.Join(parts, "\n\n")
}

func audioFormat(mimeType string) (string, error) {
	mime := strings.ToLower(mimeType)
	if strings.Contains(mime, "wav") {
		return "wav", nil
	}
	if strings.Contains(mime, "mpeg") || strings.Contains(mime, "mp3") {
		return "mp3", nil
	}
	return "", acpInvalidParams("Unsupported audio MIME type: " + mimeType)
}

func promptContent(blocks []ACPContentBlock) (workerPrompt, error) {
	var parts []any
	var textParts []string
	for _, block := range blocks {
		switch block.Type {
		case "text":
			parts = append(parts, map[string]any{"type": "text", "text": block.Text})
			textParts = append(textParts, block.Text)
		case "resource_link":
			text := "@" + block.URI
			parts = append(parts, map[string]any{"type": "text", "text": text})
			textParts = append(textParts, text)
		case "resource":
			text := "@"
			if resourceText, ok := block.Resource["text"].(string); ok {
				text = resourceText
			} else if uri, ok := block.Resource["uri"].(string); ok {
				text = "@" + uri
			}
			parts = append(parts, map[string]any{"type": "text", "text": text})
			textParts = append(textParts, text)
		case "image":
			data, err := base64.StdEncoding.DecodeString(block.Data)
			var attachErr error
			var ref any
			if err == nil {
				ref, attachErr = attachments.PutAttachment(data, attachments.PutAttachmentOptions{Mime: block.MimeType})
			} else {
				attachErr = err
			}
			if attachErr != nil {
				text := "[Image not attached: " + attachErr.Error() + "]"
				parts = append(parts, map[string]any{"type": "text", "text": text})
				textParts = append(textParts, text)
			} else {
				parts = append(parts, map[string]any{"type": "attachment", "attachment": ref})
			}
		case "audio":
			format, err := audioFormat(block.MimeType)
			if err != nil {
				return workerPrompt{}, err
			}
			parts = append(parts, map[string]any{
				"type":  "audio",
				"audio": map[string]any{"data": block.Data, "format": format},
			})
		}
	}
	if len(parts) == 0 {
		return workerPrompt{}, acpInvalidParams("Prompt contains no content")
	}
	if len(parts) == 1 {
		if record, ok := parts[0].(map[string]any); ok && record["type"] == "text" {
			text := ""
			if len(textParts) > 0 {
				text = textParts[0]
			}
			return workerPrompt{Content: record["text"], Text: text}, nil
		}
	}
	return workerPrompt{Content: parts, Text: strings.Join(textParts, "\n\n")}, nil
}

// workerPromptRequest 是 runPromptRequest 的输入。
type workerPromptRequest struct {
	Params acpWorkerPromptParams `json:"-"`
	Client ACPClient
}

type acpWorkerPromptParams struct {
	SessionID string            `json:"sessionId"`
	Prompt    []ACPContentBlock `json:"prompt"`
}

// acpWorkerHooks 是 worker 需要的会话/服务接口。
// shortcut: core/session、core/services、core/hooks 等（batch 14/15/16）未落盘，
// 这里把依赖收成钩子；默认钩子返回 not-ported 错误，落盘后接入真实实现。
type acpWorkerHooks struct {
	EnsureBooted      func(state *acpWorkerState) error
	PrepareSession    func(state *acpWorkerState, kind, cwd string, mcpServers []ACPMcpServer, additionalDirectories []string, client ACPClient) error
	RunTurn           func(ctx context.Context, state *acpWorkerState, prompt workerPrompt, client ACPClient, onEvent func(protocol.AgentEvent)) (string, bool, *SessionUsageTotals, error)
	ReplayHistory     func(state *acpWorkerState, client ACPClient) error
	ConfigOptions     func(mode string) []any
	ApplyConfigOption func(configID string, value any, state *acpWorkerState) (string, error)
	SessionMeta       func(sessionID string) map[string]any
	Cleanup           func(state *acpWorkerState)
	LoadSessionExists func(sessionID string) bool
	GetSessionUsage   func() *SessionUsageTotals
	CountTokens       func() (used float64, limit float64)
	TitleSession      func(response string) error
}

type acpWorkerState struct {
	sessionID          string
	configPath         string
	booted             bool
	prepared           bool
	mcpInjected        bool
	mode               string
	clientCapabilities map[string]any
	activeCancel       context.CancelFunc
	promptInFlight     bool
	pendingCancel      bool
	updateChain        chan struct{}
	hooks              acpWorkerHooks
	mu                 sync.Mutex
}

func defaultAcpWorkerHooks() acpWorkerHooks {
	notPorted := errors.New("ACP worker session services are not ported yet")
	return acpWorkerHooks{
		EnsureBooted: func(state *acpWorkerState) error { return notPorted },
		PrepareSession: func(state *acpWorkerState, kind, cwd string, mcpServers []ACPMcpServer, additionalDirectories []string, client ACPClient) error {
			return notPorted
		},
		RunTurn: func(ctx context.Context, state *acpWorkerState, prompt workerPrompt, client ACPClient, onEvent func(protocol.AgentEvent)) (string, bool, *SessionUsageTotals, error) {
			return "", false, nil, notPorted
		},
		ReplayHistory:     func(state *acpWorkerState, client ACPClient) error { return nil },
		ConfigOptions:     func(mode string) []any { return []any{} },
		ApplyConfigOption: func(configID string, value any, state *acpWorkerState) (string, error) { return configID, notPorted },
		SessionMeta:       func(sessionID string) map[string]any { return nil },
		Cleanup:           func(state *acpWorkerState) {},
		LoadSessionExists: func(sessionID string) bool { return false },
		GetSessionUsage:   func() *SessionUsageTotals { return nil },
		CountTokens:       func() (float64, float64) { return 0, 0 },
		TitleSession:      func(response string) error { return nil },
	}
}

func (s *acpWorkerState) clientCapability(path ...string) bool {
	var current any = s.clientCapabilities
	for _, key := range path {
		record, ok := current.(map[string]any)
		if !ok {
			return false
		}
		current = record[key]
	}
	value, _ := current.(bool)
	return value
}

func (s *acpWorkerState) queueUpdate(client ACPClient, update map[string]any) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := SendUpdate(client, s.sessionID, update); err != nil {
			_ = err
		}
	}()
	s.updateChain = done
}

func (s *acpWorkerState) awaitUpdates() {
	for s.updateChain != nil {
		<-s.updateChain
		s.updateChain = nil
	}
}

var dataURLImage = regexp.MustCompile(`(?s)^data:([^;]+);base64,(.*)$`)

func userContentBlocks(content any) []map[string]any {
	if text, ok := content.(string); ok {
		if text == "" {
			return nil
		}
		return []map[string]any{{"type": "text", "text": text}}
	}
	list, ok := content.([]any)
	if !ok {
		return nil
	}
	var blocks []map[string]any
	for _, item := range list {
		part, ok := item.(map[string]any)
		if !ok {
			continue
		}
		kind, _ := part["type"].(string)
		switch kind {
		case "text":
			text, _ := part["text"].(string)
			blocks = append(blocks, map[string]any{"type": "text", "text": text})
		case "imageUrl":
			imageURL, _ := part["imageUrl"].(map[string]any)
			url, _ := imageURL["url"].(string)
			if match := dataURLImage.FindStringSubmatch(url); match != nil {
				blocks = append(blocks, map[string]any{"type": "image", "mimeType": match[1], "data": match[2]})
			}
		case "attachment":
			attach, _ := part["attachment"].(map[string]any)
			label := "[File]"
			name, _ := attach["name"].(string)
			if kindValue, _ := attach["kind"].(string); kindValue == "image" {
				label = "[Image"
				if name != "" {
					label += ": " + name
				}
				label += "]"
			} else {
				label = "[File"
				if name != "" {
					label += ": " + name
				}
				label += "]"
			}
			blocks = append(blocks, map[string]any{"type": "text", "text": label})
		case "audio":
			audio, _ := part["audio"].(map[string]any)
			format, _ := audio["format"].(string)
			data, _ := audio["data"].(string)
			blocks = append(blocks, map[string]any{"type": "audio", "mimeType": "audio/" + format, "data": data})
		}
	}
	return blocks
}

func replayHistory(client ACPClient, sessionID string, history []map[string]any) error {
	for _, item := range history {
		if hidden, _ := item["hidden"].(bool); hidden {
			continue
		}
		message, _ := item["message"].(map[string]any)
		role, _ := message["role"].(string)
		if role == "user" {
			for _, block := range userContentBlocks(message["content"]) {
				if err := SendUpdate(client, sessionID, map[string]any{
					"sessionUpdate": "user_message_chunk",
					"content":       block,
				}); err != nil {
					return err
				}
			}
		}
		if role == "assistant" {
			text := textOfContent(message["content"])
			if text != "" {
				if err := SendUpdate(client, sessionID, map[string]any{
					"sessionUpdate": "agent_message_chunk",
					"content":       map[string]any{"type": "text", "text": text},
				}); err != nil {
					return err
				}
			}
			states, _ := item["toolCallStates"].([]any)
			for _, rawState := range states {
				state, _ := rawState.(map[string]any)
				toolCallID, _ := state["toolCallId"].(string)
				var outputs []string
				if outputEntries, ok := state["output"].([]any); ok {
					for _, entry := range outputEntries {
						if record, ok := entry.(map[string]any); ok {
							outputs = append(outputs, fmt.Sprintf("%v", record["content"]))
						}
					}
				}
				var content any
				if output := strings.Join(outputs, "\n"); output != "" {
					content = []any{map[string]any{"type": "content", "content": map[string]any{"type": "text", "text": output}}}
				}
				status := "in_progress"
				switch state["status"] {
				case "done":
					status = "completed"
				case "errored", "canceled":
					status = "failed"
				}
				if err := SendUpdate(client, sessionID, map[string]any{
					"sessionUpdate": "tool_call",
					"toolCallId":    toolCallID,
					"title":         ToolTitle(toolCallID, map[string]any{}),
					"name":          toolCallID,
					"kind":          "other",
					"status":        status,
					"content":       content,
				}); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

type editSegment struct {
	editID   string
	path     string
	oldText  *string
	newText  string
	toolName string
}

type editSegmentQueue struct {
	mu               sync.Mutex
	queueUpdate      func(map[string]any)
	segmentSnapshots map[string]*string
	pending          map[string]editSegment
	timer            *time.Timer
}

func createEditSegmentQueue(queueUpdate func(map[string]any)) *editSegmentQueue {
	return &editSegmentQueue{
		queueUpdate:      queueUpdate,
		segmentSnapshots: map[string]*string{},
		pending:          map[string]editSegment{},
	}
}

func (q *editSegmentQueue) flush() {
	q.mu.Lock()
	if q.timer != nil {
		q.timer.Stop()
		q.timer = nil
	}
	segments := make([]editSegment, 0, len(q.pending))
	for _, segment := range q.pending {
		segments = append(segments, segment)
	}
	q.pending = map[string]editSegment{}
	q.mu.Unlock()
	for _, segment := range segments {
		q.queueUpdate(EditSegmentUpdate(EditSegmentOptions{
			EditID: segment.editID, Path: segment.path, OldText: segment.oldText,
			NewText: segment.newText, ToolName: segment.toolName,
		}))
	}
}

func (q *editSegmentQueue) queueSegment(toolCallID, toolName, argumentsStr string) {
	if !liveedit.IsLiveEditTool(toolName) {
		return
	}
	cwd, _ := os.Getwd()
	for _, target := range liveedit.ExtractToolTargets(toolName, argumentsStr) {
		filePath := target.Path
		if !filepath.IsAbs(filePath) {
			filePath = filepath.Join(cwd, filePath)
		}
		key := toolCallID + "\x00" + filePath
		q.mu.Lock()
		snapshot, ok := q.segmentSnapshots[key]
		if !ok {
			if data, err := os.ReadFile(filePath); err == nil {
				text := string(data)
				snapshot = &text
			} else {
				snapshot = nil
			}
			q.segmentSnapshots[key] = snapshot
		}
		original := ""
		if snapshot != nil {
			original = *snapshot
		}
		desired := target.Content(original)
		if desired == nil {
			q.mu.Unlock()
			continue
		}
		q.pending[key] = editSegment{
			editID: toolCallID, path: filePath, oldText: snapshot,
			newText: *desired, toolName: toolName,
		}
		if q.timer == nil {
			q.timer = time.AfterFunc(40*time.Millisecond, q.flush)
		}
		q.mu.Unlock()
	}
}

func (s *acpWorkerState) runPromptRequest(ctx context.Context, params acpWorkerPromptParams, client ACPClient) (map[string]any, error) {
	s.pendingCancel = false
	prompt, err := promptContent(params.Prompt)
	if err != nil {
		return nil, err
	}
	_ = prompt
	// 钩子负责启动真实回合；这里按事件映射并把用量与 stopReason 组装成 ACP 响应。
	aborted := false
	stopReason := "end_turn"
	editSnapshots := map[string]*EditSnapshot{}
	queue := createEditSegmentQueue(func(update map[string]any) {
		if err := SendUpdate(client, s.sessionID, update); err != nil {
			_ = err
		}
	})
	response, interrupted, usage, runErr := s.hooks.RunTurn(ctx, s, prompt, client, func(event protocol.AgentEvent) {
		if event.Type == "tool.finished" {
			queue.flush()
		}
		update := EventToUpdate(event, UpdateOptions{
			Notices:       s.clientCapability("session", "notices"),
			Compaction:    s.clientCapability("session", "compaction"),
			EditSnapshots: editSnapshots,
		})
		if update != nil {
			queue.queueUpdate(update)
		}
		if event.Type == "tool.finished" && event.ToolName == "Todo" && event.Result != "" {
			if plan := PlanUpdateFromTodoResult(event.Result); plan != nil {
				queue.queueUpdate(plan)
			}
		}
	})
	if runErr != nil {
		if ctx.Err() != nil {
			stopReason = "cancelled"
		} else {
			return nil, acpInternalError(runErr.Error())
		}
	}
	s.awaitUpdates()
	queue.flush()
	if interrupted {
		aborted = true
	}
	if usage == nil {
		usage = s.hooks.GetSessionUsage()
	}
	var sessionUsage SessionUsageTotals
	if usage != nil {
		sessionUsage = *usage
	}
	used, limit := s.hooks.CountTokens()
	if update := UsageUpdate(used, limit, sessionUsage.TotalCost, &sessionUsage); update != nil {
		_ = SendUpdate(client, s.sessionID, update)
	}
	if !aborted && response != "" {
		_ = s.hooks.TitleSession(response)
	}
	if aborted && stopReason == "end_turn" {
		stopReason = "cancelled"
	}
	payload := ACPUsagePayload(sessionUsage)
	return map[string]any{
		"stopReason": stopReason,
		"usage":      payload,
		"_meta": map[string]any{
			"tnt": map[string]any{
				"usage": payload,
				"cost": map[string]any{
					"amount":           sessionUsage.TotalCost,
					"currency":         "USD",
					"unpricedRequests": sessionUsage.UnpricedRequests,
				},
			},
		},
	}, nil
}

// AcpWorker 是 ACP worker 进程。
type AcpWorker struct {
	state *acpWorkerState
	app   *ACPApp
}

// NewAcpWorker 创建 worker。
func NewAcpWorker(hooks *acpWorkerHooks) *AcpWorker {
	resolved := defaultAcpWorkerHooks()
	if hooks != nil {
		resolved = *hooks
	}
	worker := &AcpWorker{state: &acpWorkerState{mode: "default", hooks: resolved}}
	worker.app = NewACPApp("tnt-worker")
	worker.register()
	return worker
}

func (w *AcpWorker) register() {
	state := w.state
	app := w.app
	app.OnRequest(acpMethodInitialize, func(ctx context.Context, raw json.RawMessage) (any, error) {
		params := decodeParams(raw)
		if caps, ok := params["clientCapabilities"].(map[string]any); ok {
			state.clientCapabilities = caps
		}
		return map[string]any{
			"protocolVersion": acpProtocolVersion,
			"agentInfo": map[string]any{
				"name": "tnt", "title": "TNT CLI", "version": "",
			},
			"authMethods": []any{},
			"agentCapabilities": map[string]any{
				"loadSession": true,
				"promptCapabilities": map[string]any{
					"image": true, "audio": true, "embeddedContext": true,
				},
			},
		}, nil
	})
	app.OnRequest(acpMethodAuthenticate, func(ctx context.Context, raw json.RawMessage) (any, error) {
		return map[string]any{}, nil
	})
	openSession := func(kind string, params map[string]any, client ACPClient) (any, error) {
		cwd := stringParam(params, "cwd")
		mcpServers := mcpServersParam(params, "mcpServers")
		additionalDirectories := stringSliceParam(params, "additionalDirectories")
		if err := state.hooks.PrepareSession(state, kind, cwd, mcpServers, additionalDirectories, client); err != nil {
			return nil, err
		}
		return map[string]any{
			"sessionId":     state.sessionID,
			"modes":         acpModeState(state.mode),
			"configOptions": state.hooks.ConfigOptions(state.mode),
		}, nil
	}
	app.OnRequest(acpMethodSessionNew, func(ctx context.Context, raw json.RawMessage) (any, error) {
		return openSession("new", decodeParams(raw), currentClient)
	})
	app.OnRequest(acpMethodSessionResume, func(ctx context.Context, raw json.RawMessage) (any, error) {
		return openSession("resume", decodeParams(raw), currentClient)
	})
	app.OnRequest(acpMethodSessionLoad, func(ctx context.Context, raw json.RawMessage) (any, error) {
		params := decodeParams(raw)
		cwd := stringParam(params, "cwd")
		mcpServers := mcpServersParam(params, "mcpServers")
		additionalDirectories := stringSliceParam(params, "additionalDirectories")
		if err := state.hooks.PrepareSession(state, "load", cwd, mcpServers, additionalDirectories, currentClient); err != nil {
			return nil, err
		}
		_ = state.hooks.ReplayHistory(state, currentClient)
		return map[string]any{
			"modes":         acpModeState(state.mode),
			"configOptions": state.hooks.ConfigOptions(state.mode),
		}, nil
	})
	app.OnNotification(acpMethodSessionCancel, func(ctx context.Context, raw json.RawMessage) {
		state.mu.Lock()
		cancel := state.activeCancel
		if cancel == nil {
			state.pendingCancel = true
		}
		state.mu.Unlock()
		if cancel != nil {
			cancel()
		}
	})
	app.OnRequest(acpMethodSessionPrompt, func(ctx context.Context, raw json.RawMessage) (any, error) {
		if !state.prepared {
			return nil, acpInvalidParams("Open a session before prompting")
		}
		state.mu.Lock()
		if state.activeCancel != nil || state.promptInFlight {
			state.mu.Unlock()
			return nil, acpInvalidParams("Session already has an active prompt")
		}
		state.promptInFlight = true
		state.mu.Unlock()
		defer func() {
			state.mu.Lock()
			state.promptInFlight = false
			state.pendingCancel = false
			state.mu.Unlock()
		}()
		var params acpWorkerPromptParams
		if err := json.Unmarshal(raw, &params); err != nil {
			return nil, acpInvalidParams("Invalid prompt params")
		}
		return state.runPromptRequest(ctx, params, currentClient)
	})
	app.OnRequest(acpMethodSessionSetMode, func(ctx context.Context, raw json.RawMessage) (any, error) {
		params := decodeParams(raw)
		mode, err := acpParseModeID(params["modeId"])
		if err != nil {
			return nil, err
		}
		state.mode = mode
		_ = SendUpdate(currentClient, state.sessionID, map[string]any{
			"sessionUpdate": "current_mode_update", "currentModeId": mode,
		})
		options := state.hooks.ConfigOptions(state.mode)
		_ = SendUpdate(currentClient, state.sessionID, map[string]any{
			"sessionUpdate": "config_option_update", "configOptions": options,
		})
		return map[string]any{}, nil
	})
	app.OnRequest(acpMethodSessionSetConfigOption, func(ctx context.Context, raw json.RawMessage) (any, error) {
		params := decodeParams(raw)
		configID := stringParam(params, "configId")
		mode, err := state.hooks.ApplyConfigOption(configID, params["value"], state)
		if err != nil {
			return nil, err
		}
		state.mode = mode
		if configID == "mode" {
			_ = SendUpdate(currentClient, state.sessionID, map[string]any{
				"sessionUpdate": "current_mode_update", "currentModeId": mode,
			})
		}
		options := state.hooks.ConfigOptions(state.mode)
		_ = SendUpdate(currentClient, state.sessionID, map[string]any{
			"sessionUpdate": "config_option_update", "configOptions": options,
		})
		return map[string]any{"configOptions": options}, nil
	})
	app.OnRequest(acpMethodSessionList, func(ctx context.Context, raw json.RawMessage) (any, error) {
		meta := state.hooks.SessionMeta(state.sessionID)
		if meta == nil {
			return map[string]any{"sessions": []any{}}, nil
		}
		return map[string]any{"sessions": []any{meta}}, nil
	})
	app.OnRequest(acpMethodSessionClose, func(ctx context.Context, raw json.RawMessage) (any, error) {
		state.cancelActive()
		state.hooks.Cleanup(state)
		return map[string]any{}, nil
	})
	app.OnRequest(acpMethodSessionDelete, func(ctx context.Context, raw json.RawMessage) (any, error) {
		state.cancelActive()
		state.hooks.Cleanup(state)
		return map[string]any{}, nil
	})
}

var currentClient ACPClient

func (s *acpWorkerState) cancelActive() {
	s.mu.Lock()
	cancel := s.activeCancel
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// Serve 在流上运行 worker 直到连接关闭。
func (w *AcpWorker) Serve(stream *ACPStream) {
	connection := w.app.Connect(stream)
	currentClient = connection
	<-connection.Closed()
	w.state.cancelActive()
	if w.state.hooks.Cleanup != nil {
		w.state.hooks.Cleanup(w.state)
	}
}

// RunAcpWorker 运行 ACP worker 子进程。
func RunAcpWorker(sessionID, configPath, sessionCwd string) error {
	utilConfigureLogHeadless()
	if sessionID == "" {
		fmt.Fprintln(os.Stderr, "tnt --acp-worker requires --session-id")
		return errors.New("missing session id")
	}
	if err := assertACPSessionID(sessionID); err != nil {
		fmt.Fprintf(os.Stderr, "Invalid ACP session id: %s\n", sessionID)
		return err
	}
	if sessionCwd != "" {
		absolute, _ := filepath.Abs(sessionCwd)
		if err := os.Chdir(absolute); err != nil {
			fmt.Fprintf(os.Stderr, "Could not enter ACP session cwd %s: %s\n", sessionCwd, err.Error())
			return err
		}
	}
	worker := NewAcpWorker(nil)
	worker.state.sessionID = sessionID
	worker.state.configPath = configPath
	worker.Serve(CreateStdioStream())
	return nil
}

func utilConfigureLogHeadless() {
	// logger.configureHeadlessMode 在本仓库 util.SessionLog 上的等价调用由 util 负责；此处仅占位。
}

var _ = i18n.T
