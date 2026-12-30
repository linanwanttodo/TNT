// 外部内核会议成员：一个成员锁定一个内核，跨轮次复用同一持久 agent 会话。
// 正文/过程在协议边界隔离：agent_message_chunk 文本是进入房间的结论正文；
// 思考、工具调用、计划与命令输出只进成员过程日志，从不进入他人上下文。
// 文件访问按成员工作树（或未隔离时的共享工作区）做范围限制；权限问题转发给宿主表面，
// 没有宿主能回答时显式拒绝，绝不自动批准。
// 来源：core/meeting/node/acpMember.ts
package node

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/meeting"
)

// AcpMemberOptions 是外部成员会话选项。
type AcpMemberOptions struct {
	Kernel              KernelConfig
	Cwd                 string
	ScopeRoot           string
	InitializeTimeoutMs int
	// CreateClient 是测试缝隙：替换进程创建。
	CreateClient func(options AcpClientOptions) *AcpClient
}

const maxProcessLogChars = 32 * 1024

// AcpMemberSession 是一个外部 ACP 成员会话。
type AcpMemberSession struct {
	options AcpMemberOptions

	mu           sync.Mutex
	sessionEpoch int64
	client       *AcpClient
	sessionID    string
	connectingCh chan struct{}
	connectErr   error
	authMethods  []string

	// 每轮收集器，轮次开始时重置。
	bodyParts    []string
	processParts []string

	activeContext *meeting.MemberRunContext
	activeSignal  context.Context
}

// NewAcpMemberSession 创建外部成员会话。
func NewAcpMemberSession(options AcpMemberOptions) *AcpMemberSession {
	return &AcpMemberSession{options: options}
}

// KernelID 返回锁定内核 id。
func (s *AcpMemberSession) KernelID() string { return s.options.Kernel.ID }

// CurrentSessionID 返回当前 ACP 会话 id。
func (s *AcpMemberSession) CurrentSessionID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sessionID
}

// Dispose 断开当前 agent 连接并丢弃会话。
func (s *AcpMemberSession) Dispose() {
	s.mu.Lock()
	s.sessionEpoch++
	client := s.client
	s.client = nil
	s.sessionID = ""
	s.connectingCh = nil
	s.mu.Unlock()
	if client != nil {
		client.Dispose()
	}
}

func (s *AcpMemberSession) ensureSession() (*AcpClient, error) {
	s.mu.Lock()
	if s.client != nil && s.client.IsRunning() && s.sessionID != "" {
		client := s.client
		s.mu.Unlock()
		return client, nil
	}
	if s.connectingCh != nil {
		ch := s.connectingCh
		s.mu.Unlock()
		<-ch
		s.mu.Lock()
		client := s.client
		err := s.connectErr
		s.mu.Unlock()
		return client, err
	}
	ch := make(chan struct{})
	s.connectingCh = ch
	s.mu.Unlock()

	client, err := s.connect()

	s.mu.Lock()
	s.connectingCh = nil
	s.connectErr = err
	s.mu.Unlock()
	if err != nil {
		s.Dispose()
	}
	close(ch)
	return client, err
}

func (s *AcpMemberSession) connect() (*AcpClient, error) {
	kernel := s.options.Kernel
	create := s.options.CreateClient
	if create == nil {
		create = NewAcpClient
	}
	client := create(AcpClientOptions{
		Command:             kernel.Command,
		Args:                kernel.Args,
		Env:                 kernel.Env,
		Cwd:                 s.options.Cwd,
		InitializeTimeoutMs: s.options.InitializeTimeoutMs,
		OnNotification:      s.onNotification,
		OnRequest:           s.onRequest,
	})
	s.mu.Lock()
	s.client = client
	s.mu.Unlock()

	initialized, err := client.Connect()
	if err != nil {
		return nil, fmt.Errorf("External member kernel %q (%s) failed to start: %s", kernel.Name, kernel.ID, err.Error())
	}
	authMethods := []string{}
	if auth, ok := initialized["authMethods"].([]any); ok {
		for _, method := range auth {
			if record, ok := method.(map[string]any); ok {
				name := ""
				if s, ok := record["name"].(string); ok {
					name = s
				} else if s, ok := record["id"].(string); ok {
					name = s
				}
				if name != "" {
					authMethods = append(authMethods, name)
				}
			}
		}
	}
	s.mu.Lock()
	s.authMethods = authMethods
	s.mu.Unlock()

	result, err := client.Request("session/new", map[string]any{
		"cwd":        s.options.Cwd,
		"mcpServers": []any{},
	}, nil)
	if err != nil {
		authHint := ""
		if len(authMethods) > 0 {
			authHint = fmt.Sprintf(" The agent offers authentication (%s); log in with the agent's own tooling first, meeting members do not collect credentials.", strings.Join(authMethods, ", "))
		}
		return nil, fmt.Errorf("External member kernel %q (%s) could not open a session: %s.%s", kernel.Name, kernel.ID, err.Error(), authHint)
	}
	sessionID := ""
	if record, ok := result.(map[string]any); ok {
		sessionID, _ = record["sessionId"].(string)
	}
	if sessionID == "" {
		authHint := ""
		if len(authMethods) > 0 {
			authHint = fmt.Sprintf(" The agent offers authentication (%s); log in with the agent's own tooling first, meeting members do not collect credentials.", strings.Join(authMethods, ", "))
		}
		return nil, fmt.Errorf("External member kernel %q (%s) could not open a session: agent did not return a session id.%s", kernel.Name, kernel.ID, authHint)
	}
	s.mu.Lock()
	s.sessionID = sessionID
	s.mu.Unlock()
	return client, nil
}

func (s *AcpMemberSession) appendBody(text string) {
	s.mu.Lock()
	s.bodyParts = append(s.bodyParts, text)
	s.mu.Unlock()
}

func (s *AcpMemberSession) appendProcess(text string) {
	s.mu.Lock()
	s.processParts = append(s.processParts, text)
	s.mu.Unlock()
}

func (s *AcpMemberSession) onNotification(method string, params any) {
	if method != "session/update" {
		return
	}
	paramRecord, ok := params.(map[string]any)
	if !ok {
		return
	}
	update, ok := paramRecord["update"].(map[string]any)
	if !ok {
		return
	}
	sessionUpdate, _ := update["sessionUpdate"].(string)
	if sessionUpdate == "" {
		return
	}
	switch sessionUpdate {
	case "agent_message_chunk":
		if content, ok := update["content"].(map[string]any); ok {
			if content["type"] == "text" {
				if text, ok := content["text"].(string); ok && text != "" {
					s.appendBody(text)
				}
			}
		}
	case "agent_thought_chunk":
		if content, ok := update["content"].(map[string]any); ok {
			if text, ok := content["text"].(string); ok && text != "" {
				s.appendProcess("[thought] " + text)
			}
		}
	case "tool_call", "tool_call_update":
		name := ""
		if title, ok := update["title"].(string); ok {
			name = title
		} else if toolCallID, ok := update["toolCallId"].(string); ok {
			name = toolCallID
		} else {
			name = "tool"
		}
		status, _ := update["status"].(string)
		s.appendProcess(strings.TrimSpace(fmt.Sprintf("[tool] %s %s", name, status)))
	case "plan":
		s.appendProcess("[plan updated]")
	default:
		s.appendProcess("[" + sessionUpdate + "]")
	}
}

func anyToString(value any) string {
	if value == nil {
		return ""
	}
	if s, ok := value.(string); ok {
		return s
	}
	return fmt.Sprint(value)
}

func optionalNumber(value any) *int {
	switch v := value.(type) {
	case float64:
		n := int(v)
		return &n
	case int:
		n := v
		return &n
	case int64:
		n := int(v)
		return &n
	case json.Number:
		i, err := v.Int64()
		if err == nil {
			n := int(i)
			return &n
		}
	}
	return nil
}

func (s *AcpMemberSession) onRequest(method string, params any) (any, error) {
	scopeRoot := s.options.ScopeRoot
	if scopeRoot == "" {
		scopeRoot = s.options.Cwd
	}
	record, _ := params.(map[string]any)
	if record == nil {
		record = map[string]any{}
	}
	switch method {
	case "fs/read_text_file":
		filePath, err := s.scopedPath(scopeRoot, record["path"], false)
		if err != nil {
			return nil, err
		}
		data, err := os.ReadFile(filePath)
		if err != nil {
			return nil, err
		}
		content := string(data)
		line := optionalNumber(record["line"])
		limit := optionalNumber(record["limit"])
		if line == nil && limit == nil {
			return map[string]any{"content": content}, nil
		}
		lines := strings.Split(content, "\n")
		start := 0
		if line != nil {
			start = *line - 1
		}
		if start < 0 {
			start = 0
		}
		if start > len(lines) {
			start = len(lines)
		}
		end := len(lines)
		if limit != nil {
			end = start + *limit
			if end > len(lines) {
				end = len(lines)
			}
		}
		return map[string]any{"content": strings.Join(lines[start:end], "\n")}, nil
	case "fs/write_text_file":
		filePath, err := s.scopedPath(scopeRoot, record["path"], true)
		if err != nil {
			return nil, err
		}
		content, ok := record["content"].(string)
		if !ok {
			return nil, &AcpRpcError{Message: "fs/write_text_file needs string content.", Code: JSONRPCInvalidParams}
		}
		realRoot, err := filepath.EvalSymlinks(scopeRoot)
		if err != nil {
			return nil, err
		}
		if err := os.MkdirAll(realRoot, 0o755); err != nil {
			return nil, err
		}
		if err := os.MkdirAll(filepath.Dir(filePath), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(filePath, []byte(content), 0o666); err != nil {
			return nil, err
		}
		s.appendProcess(fmt.Sprintf("[fs] wrote %s", anyToString(record["path"])))
		return nil, nil
	case "session/request_permission":
		toolCall, _ := record["toolCall"].(map[string]any)
		rawOptions, _ := record["options"].([]any)
		options := []meeting.PermissionOption{}
		for _, option := range rawOptions {
			entry, _ := option.(map[string]any)
			if entry == nil {
				entry = map[string]any{}
			}
			id := anyToString(entry["optionId"])
			if id == "" {
				continue
			}
			labelValue := entry["name"]
			if labelValue == nil {
				labelValue = entry["optionId"]
			}
			optionEntry := meeting.PermissionOption{
				ID:    id,
				Label: anyToString(labelValue),
			}
			if kind, ok := entry["kind"].(string); ok {
				optionEntry.Kind = kind
			}
			options = append(options, optionEntry)
		}
		s.mu.Lock()
		activeContext := s.activeContext
		activeSignal := s.activeSignal
		s.mu.Unlock()
		if activeContext == nil {
			return map[string]any{"outcome": map[string]any{"outcome": "cancelled"}}, nil
		}
		detailValue := any("tool call")
		if toolCall != nil {
			if title, ok := toolCall["title"]; ok && title != nil {
				detailValue = title
			} else if kind, ok := toolCall["kind"]; ok && kind != nil {
				detailValue = kind
			}
		}
		chosen := activeContext.RequestPermission(meeting.MeetingPermissionAsk{
			Title:   fmt.Sprintf("External member %s asks permission", s.options.Kernel.Name),
			Detail:  anyToString(detailValue),
			Options: options,
		})
		if chosen == nil || *chosen == "" || (activeSignal != nil && activeSignal.Err() != nil) {
			s.appendProcess("[permission] denied by host")
			return map[string]any{"outcome": map[string]any{"outcome": "cancelled"}}, nil
		}
		s.appendProcess("[permission] host chose " + *chosen)
		return map[string]any{"outcome": map[string]any{"outcome": "selected", "optionId": *chosen}}, nil
	default:
		return nil, &AcpRpcError{
			Message: fmt.Sprintf("Meeting host does not serve %s (terminals are not offered to meeting members).", method),
			Code:    JSONRPCMethodNotFound,
		}
	}
}

func (s *AcpMemberSession) scopedPath(root string, rawPath any, write bool) (string, error) {
	pathString, ok := rawPath.(string)
	if !ok || pathString == "" {
		return "", &AcpRpcError{Message: "A file path is required.", Code: JSONRPCInvalidParams}
	}
	resolved, err := AssertPathInScope(root, pathString, ScopeOptions{Write: write})
	if err != nil {
		var violation *ScopeViolation
		if errors.As(err, &violation) {
			s.appendProcess(fmt.Sprintf("[scope] refused %s: %s", pathString, violation.Message))
			return "", &AcpRpcError{Message: violation.Message, Code: JSONRPCPermissionDenied}
		}
		return "", err
	}
	return resolved, nil
}

// Run 在锁定会话上执行一轮提示。
func (s *AcpMemberSession) Run(ctx context.Context, member meeting.MeetingMember, prompt string, runCtx *meeting.MemberRunContext) (meeting.MemberRunResult, error) {
	kernel := s.options.Kernel
	if member.KernelID != "" && member.KernelID != kernel.ID {
		return meeting.MemberRunResult{}, fmt.Errorf("Member %s is locked to kernel %q and cannot run on %q.", member.Name, member.KernelID, kernel.ID)
	}
	if ctx.Err() != nil {
		return meeting.MemberRunResult{}, fmt.Errorf("meeting member %s stopped before starting", member.Name)
	}
	client, err := s.ensureSession()
	if err != nil {
		return meeting.MemberRunResult{}, err
	}

	s.mu.Lock()
	epoch := s.sessionEpoch
	s.bodyParts = []string{}
	s.processParts = []string{}
	s.activeContext = runCtx
	s.activeSignal = ctx
	sessionID := s.sessionID
	s.mu.Unlock()

	stopWatcher := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			client.Notify("session/cancel", map[string]any{"sessionId": sessionID})
			// 给 agent 一点收尾时间，然后切断进程，防止无视 cancel 的成员拖住房间；
			// 下一轮会重连新会话。
			time.AfterFunc(1500*time.Millisecond, func() {
				s.mu.Lock()
				sameEpoch := s.sessionEpoch == epoch
				s.mu.Unlock()
				if sameEpoch {
					s.Dispose()
				}
			})
		case <-stopWatcher:
		}
	}()

	timeout := 0
	result, requestErr := client.Request("session/prompt", map[string]any{
		"sessionId": s.sessionIDValue(),
		"prompt":    []any{map[string]any{"type": "text", "text": prompt}},
	}, &timeout)

	close(stopWatcher)
	s.mu.Lock()
	s.activeContext = nil
	s.activeSignal = nil
	bodyParts := append([]string(nil), s.bodyParts...)
	processParts := append([]string(nil), s.processParts...)
	s.mu.Unlock()

	if requestErr != nil {
		if ctx.Err() != nil {
			return meeting.MemberRunResult{}, fmt.Errorf("meeting member %s stopped", member.Name)
		}
		// 已死的会话不能下一轮复用。
		if !client.IsRunning() {
			s.Dispose()
		}
		if strings.Contains(requestErr.Error(), kernel.Name) {
			return meeting.MemberRunResult{}, requestErr
		}
		return meeting.MemberRunResult{}, fmt.Errorf("External member %s (%s) failed: %s", member.Name, kernel.Name, requestErr.Error())
	}
	if ctx.Err() != nil {
		return meeting.MemberRunResult{}, fmt.Errorf("meeting member %s stopped", member.Name)
	}
	body := strings.TrimSpace(strings.Join(bodyParts, ""))
	if body == "" {
		stopReason := "unknown"
		if record, ok := result.(map[string]any); ok {
			if s, ok := record["stopReason"].(string); ok && s != "" {
				stopReason = s
			}
		}
		return meeting.MemberRunResult{}, fmt.Errorf("External member %s (%s) returned no conclusion body (stop reason: %s). Nothing was synced to the room.", member.Name, kernel.Name, stopReason)
	}
	tokens := 0
	if record, ok := result.(map[string]any); ok {
		if usage, ok := record["usage"].(map[string]any); ok {
			if total := optionalNumber(usage["totalTokens"]); total != nil {
				tokens = *total
			} else {
				input := 0
				output := 0
				if n := optionalNumber(usage["inputTokens"]); n != nil {
					input = *n
				}
				if n := optionalNumber(usage["outputTokens"]); n != nil {
					output = *n
				}
				if input+output > 0 {
					tokens = input + output
				}
			}
		}
	}
	processLog := strings.Join(processParts, "\n")
	if runes := []rune(processLog); len(runes) > maxProcessLogChars {
		processLog = string(runes[len(runes)-maxProcessLogChars:])
	}
	runResult := meeting.MemberRunResult{
		Body:      body,
		SessionID: s.sessionIDValue(),
	}
	if tokens > 0 {
		runResult.Usage = &meeting.MemberUsage{Tokens: tokens}
	}
	if processLog != "" {
		runResult.ProcessLog = processLog
	}
	return runResult, nil
}

func (s *AcpMemberSession) sessionIDValue() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sessionID
}

// CreateAcpMemberRunner 把持久外部会话适配成房间的 MemberRunner。
func CreateAcpMemberRunner(session *AcpMemberSession) meeting.MemberRunner {
	return func(ctx context.Context, member meeting.MeetingMember, prompt string, runCtx *meeting.MemberRunContext) (meeting.MemberRunResult, error) {
		return session.Run(ctx, member, prompt, runCtx)
	}
}
