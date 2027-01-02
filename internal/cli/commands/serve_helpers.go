// serve 模式的装配辅助：会话生命周期 hook、首条提示排队判定、流式回调、
// 一轮对话入口、暂停、HTTP 防护（Origin/Host 守卫、令牌门、SSE、diff 路由）。
// TS 的 express 中间件在 Go 侧对应 net/http 的中间件与路由注册。
//
// 来源：extensions/cli/src/commands/serve.helpers.ts
package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/cli/agent"
	"github.com/linanwanttodo/TNT/internal/cli/memory"
	clisession "github.com/linanwanttodo/TNT/internal/cli/session"
	"github.com/linanwanttodo/TNT/internal/cli/subagent"
	"github.com/linanwanttodo/TNT/internal/cli/utils"
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/hooks"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/loop"
	coreproto "github.com/linanwanttodo/TNT/internal/core/protocol"
	coresession "github.com/linanwanttodo/TNT/internal/core/session"
	"github.com/linanwanttodo/TNT/internal/core/stream"
	coresubagent "github.com/linanwanttodo/TNT/internal/core/subagent"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
	coreutils "github.com/linanwanttodo/TNT/internal/core/utils"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

// ChatHistoryPort 对应 services.chatHistory 的最小端口。
//
// shortcut: internal/cli/services（batch 16/17）尚未落盘；由 serve 装配时注入，
// 未注入时按 TS 的 catch 分支记录错误而不改会话历史。
type ChatHistoryPort interface {
	GetHistory() ([]core.ChatHistoryItem, error)
	SetHistory(history []core.ChatHistoryItem) error
	AddSystemMessage(message string) error
	AddAssistantMessage(message string) error
}

// ChatHistory 是当前 serve 使用的历史服务端口；nil 表示未装配。
var ChatHistory ChatHistoryPort

// 以下是 hook/核心函数的测试替换点（TS 用 vi.mock 替换模块）。
var (
	servedFireSessionStart     = hooks.FireSessionStart
	servedFireSessionEnd       = hooks.FireSessionEnd
	servedFireUserPromptSubmit = hooks.FireUserPromptSubmit
	servedFireStop             = hooks.FireStop
	servedTakeSessionStartCtx  = hooks.TakeSessionStartContext
	servedRunAgentTurn         = coresession.RunAgentTurn
)

// PendingPermission 是等待用户批准的工具调用。
type PendingPermission struct {
	ToolName        string                   `json:"toolName"`
	ToolArgs        any                      `json:"toolArgs"`
	RequestID       string                   `json:"requestId"`
	Timestamp       int64                    `json:"timestamp"`
	ToolCallPreview []core.PermissionPreview `json:"toolCallPreview,omitempty"`
}

// ServerState 是 serve 进程的共享状态。
type ServerState struct {
	Session                core.Session
	Config                 any
	Model                  *schemas.ModelConfig
	IsProcessing           bool
	LastActivity           int64
	CurrentAbortController context.CancelFunc
	ServerRunning          bool
	PendingPermission      *PendingPermission
	SystemMessage          string
}

// ShouldQueueInitialPrompt 判断启动时是否把初始提示排队：只有全新会话才发，
// 已有非 system 消息（例如 resume 后）就跳过避免重放。
func ShouldQueueInitialPrompt(history []core.ChatHistoryItem, prompt *string) bool {
	if prompt == nil || *prompt == "" {
		return false
	}
	for _, item := range history {
		if !item.Hidden && item.Message.Role != "system" {
			return false
		}
	}
	return true
}

// RemovePartialAssistantMessage 中断后移除尾部空的 assistant 消息。
// 返回新的历史切片（Go 不能原地 pop 调用方的切片）。
func RemovePartialAssistantMessage(sessionHistory []core.ChatHistoryItem) []core.ChatHistoryItem {
	if ChatHistory != nil {
		if svcHistory, err := ChatHistory.GetHistory(); err == nil {
			if last := lastMessageContent(svcHistory); last != nil && last.Message.Role == "assistant" && contentText(last.Message.Content) == "" {
				_ = ChatHistory.SetHistory(svcHistory[:len(svcHistory)-1])
			}
			return sessionHistory
		}
	}
	if last := lastMessageContent(sessionHistory); last != nil && last.Message.Role == "assistant" && contentText(last.Message.Content) == "" {
		return sessionHistory[:len(sessionHistory)-1]
	}
	return sessionHistory
}

func lastMessageContent(history []core.ChatHistoryItem) *core.ChatHistoryItem {
	if len(history) == 0 {
		return nil
	}
	return &history[len(history)-1]
}

func contentText(content any) string {
	if text, ok := content.(string); ok {
		return text
	}
	return ""
}

// StartServedSession 宣布一个被托管的会话（SessionStart 属于进程而非单个请求）。
func StartServedSession(resumed bool, model string) {
	source := hooks.SessionStartSourceStartup
	if resumed {
		source = hooks.SessionStartSourceResume
	}
	servedFireSessionStart(context.Background(), source, model)
}

// EndServedSession 在退出时触发 SessionEnd。
func EndServedSession(reason string) {
	servedFireSessionEnd(context.Background(), hooks.SessionEndReason(reason))
}

// ServedPromptResult 是 PrepareServedPrompt 的结果。
type ServedPromptResult struct {
	Text        string
	Blocked     bool
	BlockReason string
}

// PrepareServedPrompt 生成模型看到的提示词：UserPromptSubmit hook 可阻止本轮或附加上下文，
// SessionStart 写下的注记只在第一条提示前导。
func PrepareServedPrompt(ctx context.Context, message string, model *schemas.ModelConfig) ServedPromptResult {
	if ctx == nil {
		ctx = context.Background()
	}
	promptHook := servedFireUserPromptSubmit(ctx, message)
	if promptHook.Blocked {
		return ServedPromptResult{Text: message, Blocked: true, BlockReason: promptHook.BlockReason}
	}
	notes := make([]string, 0, 5)
	if note := servedTakeSessionStartCtx(); note != "" {
		notes = append(notes, note)
	}
	if promptHook.AdditionalContext != "" {
		notes = append(notes, promptHook.AdditionalContext)
	}
	if note, ok := agent.DescribeChangedFiles(); ok && note != "" {
		notes = append(notes, note)
	}
	if note := subagent.RuntimeContextNote(subagent.RuntimeContextNoteInput{Model: model}); note != "" {
		notes = append(notes, note)
	}
	if note, ok := agent.TakeExplorationNote(); ok && note != "" {
		notes = append(notes, note)
	}
	return ServedPromptResult{
		Text:    coreutils.ComposeServedPrompt(message, notes),
		Blocked: false,
	}
}

// FinishServedTurn 表示一轮已产出回答（Stop 事件），并触发记忆整合。
func FinishServedTurn(lastAssistantMessage string) {
	servedFireStop(context.Background(), lastAssistantMessage)
	_ = memory.ConsolidateMemoryAfterTurn(context.Background())
}

// BuildServedStreamCallbacks 构建 HTTP serve 的流式回调：
// 权限请求落到 state.PendingPermission，系统提示写入历史。
func BuildServedStreamCallbacks(state *ServerState) *stream.StreamCallbacks {
	logAddSystemMessageFailure := func(err error, meta map[string]any) {
		coreutil.SessionLog.Error("Failed to add system message via ChatHistoryService", err, meta)
	}
	addSystemMessage := func(message string, meta map[string]any) {
		if ChatHistory == nil {
			logAddSystemMessageFailure(fmt.Errorf("chat history service is not available"), meta)
			return
		}
		if err := ChatHistory.AddSystemMessage(message); err != nil {
			logAddSystemMessageFailure(err, meta)
		}
	}

	return &stream.StreamCallbacks{
		OnContent:         func(string) {},
		OnContentComplete: func(string) {},
		OnToolStart:       func(string, any, string) {},
		OnToolResult:      func(string, string, core.ToolStatus, string, any) {},
		OnToolError:       func(string, string) {},
		OnToolPermissionRequest: func(
			toolName string,
			toolArgs any,
			requestID string,
			preview []core.PermissionPreview,
			_ *stream.ToolPermissionRequestDetails,
		) {
			state.PendingPermission = &PendingPermission{
				ToolName:        toolName,
				ToolArgs:        toolArgs,
				RequestID:       requestID,
				Timestamp:       time.Now().UnixMilli(),
				ToolCallPreview: preview,
			}
			addSystemMessage(i18n.T("serveCli.toolNeedsPermission", map[string]any{"tool": toolName}), map[string]any{
				"context":   "onToolPermissionRequest",
				"toolName":  toolName,
				"requestId": requestID,
			})
		},
		OnSystemMessage: func(message string) {
			addSystemMessage(message, map[string]any{"context": "onSystemMessage"})
		},
	}
}

// StreamServeResponse 跑一轮被 serve 的对话；一轮结束后清掉待处理权限。
func StreamServeResponse(ctx context.Context, state *ServerState, llmAPI apis.BaseLlmApi, turnBudgetLimits *loop.TurnBudgetLimits) string {
	callbacks := BuildServedStreamCallbacks(state)
	// 会话历史头部的系统提示由请求头重新注入，共享 helper 决定流看到什么。
	history := coresession.RequestHistory(state.Session.History)
	defer func() {
		state.PendingPermission = nil
	}()
	model := schemas.ModelConfig{}
	if state.Model != nil {
		model = *state.Model
	}
	response, _ := servedRunAgentTurn(coresession.AgentTurnOptions{
		ChatHistory:      history,
		Model:            model,
		LLMAPI:           llmAPI,
		Context:          ctx,
		Callbacks:        callbacks,
		TurnBudgetLimits: turnBudgetLimits,
	})
	return response
}

// TitleServeSessionIfUntitled 用首条助手回复给未命名会话起名；任何失败都不影响本轮。
func TitleServeSessionIfUntitled(session *core.Session, response string, llmAPI apis.BaseLlmApi, model any) (title *string) {
	defer func() {
		if recovered := recover(); recovered != nil {
			coreutil.SessionLog.Debug("Serve session title generation failed:", map[string]any{"error": fmt.Sprint(recovered)})
			title = nil
		}
	}()
	if strings.TrimSpace(response) == "" {
		return nil
	}
	return clisession.TitleSessionIfUntitled(context.Background(), clisession.TitleSessionOptions{
		Session:           session,
		AssistantResponse: response,
		LlmAPI:            llmAPI,
		Model:             model,
	})
}

// PauseServedRun 暂停被 serve 的运行：后台子代理会活过一轮，先全部停掉，
// 再中止进行中的处理。
func PauseServedRun(state *ServerState) (bool, string) {
	state.LastActivity = time.Now().UnixMilli()

	stoppedBackground := coresubagent.StopAllBackgroundSubagents()
	if !state.IsProcessing {
		if stoppedBackground > 0 {
			return true, i18n.T("serveCli.pausedRuns", map[string]any{"count": stoppedBackground})
		}
		return false, i18n.T("serveCli.nothingToPause", nil)
	}

	if state.CurrentAbortController != nil {
		state.CurrentAbortController()
	}
	state.IsProcessing = false
	return true, i18n.T("serveCli.agentPaused", nil)
}

var originSchemePattern = regexp.MustCompile(`(?i)^https?://`)

// AttachBrowserOriginGuard 包裹 handler，挡住浏览器发起的跨站/重绑定请求：
// 拒绝非本机 Origin 的写请求（除非操作者显式绑了非 loopback 地址），
// 并在绑定 loopback 时拒绝 Host 头不匹配的请求（DNS rebinding）。
func AttachBrowserOriginGuard(next http.Handler, port int, boundHost string) http.Handler {
	loopbackHosts := map[string]struct{}{
		fmt.Sprintf("127.0.0.1:%d", port): {},
		fmt.Sprintf("localhost:%d", port): {},
		fmt.Sprintf("[::1]:%d", port):     {},
	}
	loopback := IsLoopbackServeHost(boundHost)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if origin := r.Header.Get("Origin"); origin != "" {
			originHost := strings.ToLower(originSchemePattern.ReplaceAllString(origin, ""))
			if _, ok := loopbackHosts[originHost]; !ok {
				writeServedJSONError(w, http.StatusForbidden, i18n.T("serveCli.crossOriginRejected", nil))
				return
			}
		}
		if loopback {
			host := strings.ToLower(r.Host)
			if host != "" {
				if _, ok := loopbackHosts[host]; !ok {
					writeServedJSONError(w, http.StatusForbidden, i18n.T("serveCli.hostMismatch", nil))
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

func writeServedJSONError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
}

func writeServedJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

// IsLoopbackServeHost 报告 host 是否是 loopback 名字；空值算 loopback。
func IsLoopbackServeHost(host string) bool {
	if host == "" {
		return true
	}
	switch strings.ToLower(host) {
	case "127.0.0.1", "localhost", "::1":
		return true
	}
	return false
}

// ServeTokenRefusal 判断该 host/token 组合能否启动：nil 允许，非 nil 是拒绝文案。
// 非 loopback 且无 token 时强制要求令牌，因为服务能发布提示并批准工具权限。
func ServeTokenRefusal(boundHost string, token string) *string {
	if IsLoopbackServeHost(boundHost) {
		return nil
	}
	if token != "" {
		return nil
	}
	message := i18n.T("serve.tokenRequired", map[string]any{"host": boundHost})
	return &message
}

// ServeTokenGateHandler 返回令牌校验中间件：Bearer 头、cookie 或 ?token= 查询参数。
func ServeTokenGateHandler(token string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			presented, ok := utils.RequestToken(r)
			if !ok {
				if queryToken := r.URL.Query().Get("token"); queryToken != "" {
					presented, ok = queryToken, true
				}
			}
			if ok && utils.TokenEquals(presented, token) {
				next.ServeHTTP(w, r)
				return
			}
			writeServedJSONError(w, http.StatusUnauthorized, i18n.T("services.serveUnauthorized", nil))
		})
	}
}

// RegisterServeTokenGate 把令牌门套在整个 handler 之前。
func RegisterServeTokenGate(next http.Handler, token string) http.Handler {
	return ServeTokenGateHandler(token)(next)
}

// RegisterSseEventRoute 注册 GET /events：把引擎事件契约以 SSE 推送。
func RegisterSseEventRoute(mux *http.ServeMux, state *ServerState) {
	mux.HandleFunc("/events", func(w http.ResponseWriter, r *http.Request) {
		state.LastActivity = time.Now().UnixMilli()

		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}

		var writeMu sync.Mutex
		writeLine := func(text string) {
			writeMu.Lock()
			_, _ = w.Write([]byte(text))
			writeMu.Unlock()
			if flusher, ok := w.(http.Flusher); ok {
				flusher.Flush()
			}
		}

		unsubscribe := coreproto.SubscribeAgentEvents(func(event coreproto.AgentEvent) {
			encoded, err := json.Marshal(event)
			if err != nil {
				return
			}
			writeLine("event: " + event.Type + "\n")
			writeLine("data: " + string(encoded) + "\n\n")
		}, state.Session.SessionID)

		done := make(chan struct{})
		go func() {
			ticker := time.NewTicker(15 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-done:
					return
				case <-ticker.C:
					writeLine(": keep-alive\n\n")
				}
			}
		}()

		<-r.Context().Done()
		close(done)
		unsubscribe()
	})
}

// RegisterDiffRoute 注册 GET /diff：返回当前仓库相对 main 的 diff。
func RegisterDiffRoute(mux *http.ServeMux, state *ServerState) {
	mux.HandleFunc("/diff", func(w http.ResponseWriter, r *http.Request) {
		state.LastActivity = time.Now().UnixMilli()

		diffResult, err := coreutils.GetGitDiffSnapshot(r.Context())
		if err != nil {
			coreutil.SessionLog.Error("Git diff error: "+coreutils.FormatError(err), err)
			writeServedJSON(w, http.StatusInternalServerError, map[string]any{
				"error": i18n.T("serveCli.gitDiffFailed", map[string]any{"message": coreutils.FormatError(err)}),
				"diff":  "",
			})
			return
		}
		if !diffResult.RepoFound {
			writeServedJSON(w, http.StatusNotFound, map[string]any{
				"error": i18n.T("serveCli.notGitRepo", nil),
				"diff":  "",
			})
			return
		}
		writeServedJSON(w, http.StatusOK, map[string]any{"diff": diffResult.Diff})
	})
}

// CheckAgentComplete 判断对话是否已完成：最后一条是 assistant 且没有工具调用。
func CheckAgentComplete(history []core.ChatHistoryItem) bool {
	if len(history) == 0 {
		return false
	}
	last := history[len(history)-1]
	if last.Message.Role != "assistant" {
		return false
	}
	return len(last.Message.ToolCalls) == 0
}

// AttachBindErrorHandler 返回监听失败处理器：打印地址与原因后退出 1。
// TS 里挂在 server.on("error")；Go 的 http.Server 没有事件，调用方把 ListenAndServe 的错误传进来。
func AttachBindErrorHandler(host string, port int) func(error) {
	return func(err error) {
		fmt.Fprintln(os.Stderr, i18n.T("serve.bindFailed", map[string]any{
			"host":    host,
			"port":    port,
			"message": coreutils.FormatError(err),
		}))
		os.Exit(1)
	}
}
