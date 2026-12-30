// 流式响应主路径测试：正文/推理通道、工具调用参数拼装、动态输出预算、
// 畸形分片容忍，以及工具调用预处理与执行。
//
// 来源：extensions/cli/src/stream/streamChatResponse.test.ts
package stream_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/engine"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	stream "github.com/linanwanttodo/TNT/internal/core/stream"
	"github.com/linanwanttodo/TNT/internal/core/tools"
	"github.com/linanwanttodo/TNT/internal/core/tools/selection"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

// testLlmApi 是捕获请求并按脚本回放分片的 BaseLlmApi 测试替身。
type testLlmApi struct {
	mu       sync.Mutex
	requests []apis.ChatCompletionCreateParams
	onChat   func(ctx context.Context, body apis.ChatCompletionCreateParams) apis.Stream[apis.ChatCompletionChunk]
}

func (a *testLlmApi) ChatCompletionStream(ctx context.Context, body apis.ChatCompletionCreateParams) apis.Stream[apis.ChatCompletionChunk] {
	a.mu.Lock()
	a.requests = append(a.requests, body)
	a.mu.Unlock()
	if a.onChat != nil {
		return a.onChat(ctx, body)
	}
	return apis.Stream[apis.ChatCompletionChunk]{Ch: make(chan apis.ChatCompletionChunk), Err: make(chan error, 1)}
}

func (a *testLlmApi) requestCount() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.requests)
}

func (a *testLlmApi) requestAt(index int) apis.ChatCompletionCreateParams {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.requests[index]
}

func (a *testLlmApi) ChatCompletionNonStream(context.Context, apis.ChatCompletionCreateParams) (*apis.ChatCompletion, error) {
	return nil, errors.New("not implemented")
}

func (a *testLlmApi) CompletionNonStream(context.Context, apis.CompletionCreateParams) (*apis.Completion, error) {
	return nil, errors.New("not implemented")
}

func (a *testLlmApi) CompletionStream(context.Context, apis.CompletionCreateParams) apis.Stream[apis.Completion] {
	ch := make(chan apis.Completion)
	close(ch)
	return apis.Stream[apis.Completion]{Ch: ch}
}

func (a *testLlmApi) FimStream(context.Context, apis.FimCreateParamsStreaming) apis.Stream[apis.ChatCompletionChunk] {
	ch := make(chan apis.ChatCompletionChunk)
	close(ch)
	return apis.Stream[apis.ChatCompletionChunk]{Ch: ch}
}

func (a *testLlmApi) Embed(context.Context, apis.EmbeddingCreateParams) (*apis.CreateEmbeddingResponse, error) {
	return nil, errors.New("not implemented")
}

func (a *testLlmApi) Rerank(context.Context, apis.RerankCreateParams) (*apis.CreateRerankResponse, error) {
	return nil, errors.New("not implemented")
}

func (a *testLlmApi) List(context.Context) ([]apis.Model, error) {
	return nil, errors.New("not implemented")
}

func testScriptedLLM(rounds ...[]apis.ChatCompletionChunk) *testLlmApi {
	var llm *testLlmApi
	llm = &testLlmApi{onChat: func(context.Context, apis.ChatCompletionCreateParams) apis.Stream[apis.ChatCompletionChunk] {
		index := llm.requestCount() - 1
		if index >= len(rounds) {
			index = len(rounds) - 1
		}
		return testStreamOf(rounds[index]...)
	}}
	return llm
}

func testMessagesText(messages []apis.ChatCompletionMessageParam) string {
	var builder strings.Builder
	for _, message := range messages {
		switch content := message.Content.(type) {
		case string:
			builder.WriteString(content)
		case []any:
			for _, part := range content {
				if m, ok := part.(map[string]any); ok {
					if text, ok := m["text"].(string); ok {
						builder.WriteString(text)
					}
				}
			}
		}
		builder.WriteString("\n")
	}
	return builder.String()
}

func testStreamOf(chunks ...apis.ChatCompletionChunk) apis.Stream[apis.ChatCompletionChunk] {
	ch := make(chan apis.ChatCompletionChunk, len(chunks))
	errCh := make(chan error, 1)
	for _, chunk := range chunks {
		ch <- chunk
	}
	close(ch)
	errCh <- nil
	return apis.Stream[apis.ChatCompletionChunk]{Ch: ch, Err: errCh}
}

func testDeltaChunk(delta apis.ChatCompletionDelta, finish *string) apis.ChatCompletionChunk {
	return apis.ChatCompletionChunk{
		ID:     "test",
		Object: "chat.completion.chunk",
		Model:  "test-model",
		Choices: []apis.ChatCompletionChunkChoice{{
			Delta:        delta,
			FinishReason: finish,
		}},
	}
}

func testChunkWithFinish(content string, finish string) apis.ChatCompletionChunk {
	return testDeltaChunk(apis.ChatCompletionDelta{Content: &content}, &finish)
}

func testContentChunk(content string) apis.ChatCompletionChunk {
	role := "assistant"
	return apis.ChatCompletionChunk{
		ID:     "test",
		Object: "chat.completion.chunk",
		Model:  "test-model",
		Choices: []apis.ChatCompletionChunkChoice{{
			Delta: apis.ChatCompletionDelta{Role: role, Content: &content},
		}},
	}
}

func testReasoningChunk(reasoning string) apis.ChatCompletionChunk {
	return apis.ChatCompletionChunk{
		ID:     "test",
		Object: "chat.completion.chunk",
		Model:  "test-model",
		Choices: []apis.ChatCompletionChunkChoice{{
			Delta: apis.ChatCompletionDelta{ReasoningContent: &reasoning},
		}},
	}
}

func testToolCallChunk(id string, name *string, args *string) apis.ChatCompletionChunk {
	index := 0
	call := apis.ChatCompletionMessageToolCall{Type: "function"}
	if id != "" {
		call.ID = id
	}
	call.Index = &index
	if name != nil {
		call.Function.Name = *name
	}
	if args != nil {
		call.Function.Arguments = *args
	}
	return apis.ChatCompletionChunk{
		ID:     "test",
		Object: "chat.completion.chunk",
		Model:  "test-model",
		Choices: []apis.ChatCompletionChunkChoice{{
			Delta: apis.ChatCompletionDelta{ToolCalls: []apis.ChatCompletionMessageToolCall{call}},
		}},
	}
}

func testToolCallChunkWithIndex(index int, id string, name *string, args *string) apis.ChatCompletionChunk {
	call := apis.ChatCompletionMessageToolCall{Type: "function", Index: &index}
	if id != "" {
		call.ID = id
	}
	if name != nil {
		call.Function.Name = *name
	}
	if args != nil {
		call.Function.Arguments = *args
	}
	return apis.ChatCompletionChunk{
		ID:     "test",
		Object: "chat.completion.chunk",
		Model:  "test-model",
		Choices: []apis.ChatCompletionChunkChoice{{
			Delta: apis.ChatCompletionDelta{ToolCalls: []apis.ChatCompletionMessageToolCall{call}},
		}},
	}
}

func testModel(name string) schemas.ModelConfig {
	return schemas.ModelConfig{
		Name:          "test-model",
		Model:         name,
		Provider:      "test-provider",
		ContextLength: float64Ptr(200_000),
		MaxTokens:     float64Ptr(8192),
	}
}

func testUserHistory(content string) []core.ChatHistoryItem {
	return []core.ChatHistoryItem{
		{Message: core.ChatMessage{Role: "user", Content: content}},
	}
}

func testStr(value string) *string { return &value }

type numberLike float64

func valuesEqual(got, want any) bool {
	switch w := want.(type) {
	case numberLike:
		switch g := got.(type) {
		case int:
			return float64(g) == float64(w)
		case int64:
			return float64(g) == float64(w)
		case float64:
			return g == float64(w)
		case jsonNumber:
			return float64(g) == float64(w)
		}
		return false
	default:
		return got == want
	}
}

type jsonNumber float64

func setupTestToolSelection(t *testing.T, available ...tools.Tool) {
	t.Helper()
	prevAvailable := selection.AvailableToolsProvider
	prevState := selection.EnginePermissionStateProvider
	prevCheck := selection.CheckToolPermissionFn
	prevHook := stream.GetAllAvailableToolsHook
	t.Cleanup(func() {
		selection.AvailableToolsProvider = prevAvailable
		selection.EnginePermissionStateProvider = prevState
		selection.CheckToolPermissionFn = prevCheck
		stream.GetAllAvailableToolsHook = prevHook
	})
	selection.AvailableToolsProvider = func(bool, bool) []tools.Tool { return available }
	selection.EnginePermissionStateProvider = func() selection.EnginePermissionState {
		return selection.EnginePermissionState{
			Permissions: allowAllPermissions(),
			Mode:        permissions.PermissionModeDefault,
		}
	}
	selection.CheckToolPermissionFn = func(call permissions.ToolCallRequest, perms permissions.ToolPermissions) permissions.PermissionCheckResult {
		return permissions.CheckToolPermission(call, perms, permissions.CliPermissionCheckContext)
	}
	stream.GetAllAvailableToolsHook = func(context.Context, bool, bool) []tools.Tool { return available }
}

func testReadTool() tools.Tool {
	return tools.Tool{
		Name:        "Read",
		Description: "read a file",
		Parameters: tools.ToolParametersSchema{
			Type: "object",
			Properties: map[string]tools.ParameterSchema{
				"filepath":   {Type: "string"},
				"offset":     {Type: "number"},
				"limit":      {Type: "number"},
				"start_line": {Type: "number"},
			},
			Required: []string{"filepath"},
		},
	}
}

func testProcessOptions(chunks ...apis.ChatCompletionChunk) stream.ProcessStreamingResponseOptions {
	llm := &testLlmApi{onChat: func(context.Context, apis.ChatCompletionCreateParams) apis.Stream[apis.ChatCompletionChunk] {
		return testStreamOf(chunks...)
	}}
	return stream.ProcessStreamingResponseOptions{
		ChatHistory:   testUserHistory("Test prompt"),
		Model:         testModel("test-model"),
		LlmAPI:        llm,
		SystemMessage: "You are a helpful assistant.",
	}
}

func TestProcessStreamingResponseKeepsReasoningSeparateFromAnswer(t *testing.T) {
	llm := &testLlmApi{onChat: func(context.Context, apis.ChatCompletionCreateParams) apis.Stream[apis.ChatCompletionChunk] {
		return testStreamOf(
			testReasoningChunk("checking the parser"),
			testReasoningChunk(" and the call sites"),
			testContentChunk("done"),
		)
	}}
	result, err := stream.ProcessStreamingResponse(context.Background(), stream.ProcessStreamingResponseOptions{
		ChatHistory:   testUserHistory("Test prompt"),
		Model:         testModel("test-model"),
		LlmAPI:        llm,
		SystemMessage: "You are a helpful assistant.",
	})
	if err != nil {
		t.Fatalf("process failed: %v", err)
	}
	if result.Content != "done" {
		t.Fatalf("content = %q", result.Content)
	}
	if result.Reasoning != "checking the parser and the call sites" {
		t.Fatalf("reasoning = %q", result.Reasoning)
	}
}

func TestProcessStreamingResponsePreservesContentAfterToolCalls(t *testing.T) {
	role := "Read"
	args := `{"filepath": "/README.md"}`
	result, err := stream.ProcessStreamingResponse(context.Background(), testProcessOptions(
		testContentChunk(""),
		testToolCallChunk("call_123", &role, &args),
		testContentChunk(""),
		testContentChunk("I'll read the README file for you."),
	))
	if err != nil {
		t.Fatalf("process failed: %v", err)
	}
	if result.Content != "I'll read the README file for you." {
		t.Fatalf("content = %q", result.Content)
	}
	if len(result.ToolCalls) != 1 {
		t.Fatalf("tool calls = %d, want 1", len(result.ToolCalls))
	}
	if result.FinalContent != "I'll read the README file for you." {
		t.Fatalf("finalContent = %q", result.FinalContent)
	}
}

func TestProcessStreamingResponseSendsDynamicallyReducedOutputBudget(t *testing.T) {
	model := schemas.ModelConfig{
		Name:     "test-model",
		Model:    "test-model",
		Provider: "test-provider",
		DefaultCompletionOptions: &schemas.CompletionOptions{
			ContextLength: float64Ptr(1000),
			MaxTokens:     float64Ptr(500),
		},
	}
	llm := &testLlmApi{onChat: func(context.Context, apis.ChatCompletionCreateParams) apis.Stream[apis.ChatCompletionChunk] {
		return testStreamOf(testContentChunk("ok"))
	}}
	_, err := stream.ProcessStreamingResponse(context.Background(), stream.ProcessStreamingResponseOptions{
		ChatHistory:   testUserHistory(strings.Repeat("x", 1800)),
		Model:         model,
		LlmAPI:        llm,
		SystemMessage: "",
	})
	if err != nil {
		t.Fatalf("process failed: %v", err)
	}
	if llm.requestCount() != 1 {
		t.Fatalf("request count = %d, want 1", llm.requestCount())
	}
	request := llm.requestAt(0)
	if request.MaxTokens == nil || *request.MaxTokens != 445 {
		got := 0
		if request.MaxTokens != nil {
			got = *request.MaxTokens
		}
		t.Fatalf("max_tokens = %d, want 445", got)
	}
}

func TestProcessStreamingResponsePreservesContentBeforeToolCalls(t *testing.T) {
	role := "search_code"
	args := `{"pattern": "test"}`
	result, err := stream.ProcessStreamingResponse(context.Background(), testProcessOptions(
		testContentChunk("Let me search for that. "),
		testToolCallChunk("call_123", &role, &args),
	))
	if err != nil {
		t.Fatalf("process failed: %v", err)
	}
	if result.Content != "Let me search for that. " {
		t.Fatalf("content = %q", result.Content)
	}
	if len(result.ToolCalls) != 1 {
		t.Fatalf("tool calls = %d, want 1", len(result.ToolCalls))
	}
	if result.FinalContent != "Let me search for that. " {
		t.Fatalf("finalContent = %q", result.FinalContent)
	}
}

func TestProcessStreamingResponseHandlesFragmentedToolArgumentsFromLogs(t *testing.T) {
	name := "Read"
	empty := ""
	fragments := []string{`{"filepath`, `": "/Use`, `rs/nate/gh/`, `tnt`, `/cli/README`, `.md"}`}
	chunks := []apis.ChatCompletionChunk{
		testContentChunk(""),
		testToolCallChunk("toolu_vrtx_01Jj9m9VbtwVZwcU6A311g6A", &name, &empty),
	}
	for _, fragment := range fragments {
		frag := fragment
		chunks = append(chunks, testToolCallChunk("toolu_vrtx_01Jj9m9VbtwVZwcU6A311g6A", nil, &frag))
	}
	chunks = append(chunks, testContentChunk(""), testContentChunk("I'll read the README file for you."))

	result, err := stream.ProcessStreamingResponse(context.Background(), testProcessOptions(chunks...))
	if err != nil {
		t.Fatalf("process failed: %v", err)
	}
	if result.Content != "I'll read the README file for you." {
		t.Fatalf("content = %q", result.Content)
	}
	if result.FinalContent != "I'll read the README file for you." {
		t.Fatalf("finalContent = %q", result.FinalContent)
	}
	if len(result.ToolCalls) != 1 {
		t.Fatalf("tool calls = %d, want 1", len(result.ToolCalls))
	}
	call := result.ToolCalls[0]
	if call.Name != "Read" {
		t.Fatalf("tool name = %q", call.Name)
	}
	if call.ArgumentsStr != `{"filepath": "/Users/nate/gh/tnt/cli/README.md"}` {
		t.Fatalf("arguments = %q", call.ArgumentsStr)
	}
}

func TestProcessStreamingResponseContentWorksWithoutToolCalls(t *testing.T) {
	result, err := stream.ProcessStreamingResponse(context.Background(), testProcessOptions(
		testContentChunk("Hello "),
		testContentChunk("world!"),
	))
	if err != nil {
		t.Fatalf("process failed: %v", err)
	}
	if result.Content != "Hello world!" {
		t.Fatalf("content = %q", result.Content)
	}
	if len(result.ToolCalls) != 0 {
		t.Fatalf("tool calls = %d, want 0", len(result.ToolCalls))
	}
	if result.FinalContent != "Hello world!" {
		t.Fatalf("finalContent = %q", result.FinalContent)
	}
}

func TestProcessStreamingResponseHandlesProviderToolIDOnlyOnFirstChunk(t *testing.T) {
	name := "Read"
	empty := ""
	args := `{"filepath": "/Users/nate/gh/tnt/cli/README.md"}`
	content := "I'll read the README.md file for you and then say hello!"
	result, err := stream.ProcessStreamingResponse(context.Background(), testProcessOptions(
		testContentChunk(content),
		testToolCallChunkWithIndex(0, "toolu_vrtx_01ULx6UjdJ7B7bjf5WPHTXGz", &name, &empty),
		testToolCallChunkWithIndex(0, "", nil, &args),
	))
	if err != nil {
		t.Fatalf("process failed: %v", err)
	}
	if result.Content != content || result.FinalContent != content {
		t.Fatalf("content/final mismatch: %q/%q", result.Content, result.FinalContent)
	}
	if len(result.ToolCalls) != 1 || result.ToolCalls[0].Name != "Read" || result.ToolCalls[0].ArgumentsStr != args {
		t.Fatalf("tool calls = %#v", result.ToolCalls)
	}
}

func TestProcessStreamingResponseHandlesFragmentedIndexToolArguments(t *testing.T) {
	name := "Read"
	empty := ""
	fragments := []string{`{"filepa`, `th"`, `: `, `"/U`, `sers/nate/gh`, `/tnt/cli`, `/READ`, `ME.m`, `d"}`}
	chunks := []apis.ChatCompletionChunk{
		testContentChunk("I'll read the README.md file for you and then say hello!"),
		testToolCallChunkWithIndex(0, "toolu_vrtx_01ULx6UjdJ7B7bjf5WPHTXGz", &name, &empty),
	}
	for _, fragment := range fragments {
		frag := fragment
		chunks = append(chunks, testToolCallChunkWithIndex(0, "", nil, &frag))
	}
	result, err := stream.ProcessStreamingResponse(context.Background(), testProcessOptions(chunks...))
	if err != nil {
		t.Fatalf("process failed: %v", err)
	}
	want := "I'll read the README.md file for you and then say hello!"
	if result.FinalContent != want {
		t.Fatalf("finalContent = %q", result.FinalContent)
	}
	if len(result.ToolCalls) != 1 || result.ToolCalls[0].ArgumentsStr != `{"filepath": "/Users/nate/gh/tnt/cli/README.md"}` {
		t.Fatalf("tool calls = %#v", result.ToolCalls)
	}
}

func TestProcessStreamingResponseHandlesChunkWithEmptyChoices(t *testing.T) {
	malformed := apis.ChatCompletionChunk{
		Object:  "chat.completion.chunk",
		Model:   "claude-sonnet-4-20250514",
		Choices: []apis.ChatCompletionChunkChoice{},
		Usage: &apis.CompletionUsage{
			CompletionTokens: 96,
			PromptTokens:     711,
			TotalTokens:      807,
			PromptTokensDetails: &apis.PromptTokensDetails{
				CachedTokens: 3353,
			},
		},
	}
	chunks := []apis.ChatCompletionChunk{malformed, testContentChunk("Hello "), testContentChunk("world!")}
	llm := &testLlmApi{onChat: func(context.Context, apis.ChatCompletionCreateParams) apis.Stream[apis.ChatCompletionChunk] {
		return testStreamOf(chunks...)
	}}
	options := stream.ProcessStreamingResponseOptions{
		ChatHistory:   testUserHistory("Test prompt"),
		Model:         testModel("test-model"),
		LlmAPI:        llm,
		SystemMessage: "You are a helpful assistant.",
	}
	result, err := stream.ProcessStreamingResponse(context.Background(), options)
	if err != nil {
		t.Fatalf("first process failed: %v", err)
	}
	if result.Content != "Hello world!" {
		t.Fatalf("content = %q", result.Content)
	}
	result, err = stream.ProcessStreamingResponse(context.Background(), options)
	if err != nil {
		t.Fatalf("second process failed: %v", err)
	}
	if result.Content != "Hello world!" || len(result.ToolCalls) != 0 || result.FinalContent != "Hello world!" {
		t.Fatalf("result = %#v", result)
	}
}

// 工具预处理与执行与 TS 测试共享的最小宿主端口。
type testChatHistory struct {
	mu      sync.Mutex
	history []core.ChatHistoryItem
	ready   bool
}

func (h *testChatHistory) IsReady() bool { return h.ready }
func (h *testChatHistory) GetHistory() []core.ChatHistoryItem {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]core.ChatHistoryItem{}, h.history...)
}
func (h *testChatHistory) GetHistoryForLLM(*int) []core.ChatHistoryItem { return h.GetHistory() }
func (h *testChatHistory) AddUserMessage(content core.MessageContent, _ ...any) core.ChatHistoryItem {
	h.mu.Lock()
	defer h.mu.Unlock()
	item := core.ChatHistoryItem{Message: core.ChatMessage{Role: "user", Content: content}}
	h.history = append(h.history, item)
	return item
}
func (h *testChatHistory) AddAssistantMessage(content string, toolCalls any, usage any, reasoning string) core.ChatHistoryItem {
	h.mu.Lock()
	defer h.mu.Unlock()
	item := core.ChatHistoryItem{Message: core.ChatMessage{Role: "assistant", Content: content}}
	switch calls := toolCalls.(type) {
	case []core.ToolCallDelta:
		item.Message.ToolCalls = calls
	case []core.ToolCall:
		for _, call := range calls {
			item.Message.ToolCalls = append(item.Message.ToolCalls, core.ToolCallDelta{
				ID:       call.ID,
				Type:     call.Type,
				Function: &call.Function,
			})
		}
	}
	if usageValue, ok := usage.(core.Usage); ok {
		item.Message.Usage = &usageValue
	}
	if reasoning != "" {
		completed := core.Reasoning{Text: reasoning}
		item.Reasoning = &completed
	}
	h.history = append(h.history, item)
	return item
}
func (h *testChatHistory) AddToolResult(toolCallID string, result string, status string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for i := len(h.history) - 1; i >= 0; i-- {
		if h.history[i].Message.Role != "assistant" {
			continue
		}
		h.history[i].ToolCallStates = append(h.history[i].ToolCallStates, core.ToolCallState{
			ToolCallID: toolCallID,
			Status:     status,
			Output:     []core.ContextItem{{Content: result, Name: "Tool Result"}},
		})
		return
	}
}
func (h *testChatHistory) AddHistoryItem(item core.ChatHistoryItem) core.ChatHistoryItem {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.history = append(h.history, item)
	return item
}
func (h *testChatHistory) SetHistory(history []core.ChatHistoryItem) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.history = history
}
func (h *testChatHistory) UpdateToolStatus(string, string) {}
func (h *testChatHistory) GetSessionID() string            { return "" }

type testToolPermissions struct {
	state    engine.ToolPermissionsState
	headless bool
}

func (p *testToolPermissions) IsHeadless() bool                      { return p.headless }
func (p *testToolPermissions) GetState() engine.ToolPermissionsState { return p.state }
func (p *testToolPermissions) GetCurrentMode() permissions.PermissionMode {
	return p.state.CurrentMode
}
func (p *testToolPermissions) RefreshFromEngine() {}
func (p *testToolPermissions) SwitchMode(mode permissions.PermissionMode) {
	p.state.CurrentMode = mode
}

type testSystemMessage struct {
	text     string
	sections []engine.SystemMessageSection
}

func (s *testSystemMessage) GetSystemMessage(string) (string, error) { return s.text, nil }
func (s *testSystemMessage) GetSystemMessageSections(string) ([]engine.SystemMessageSection, error) {
	return s.sections, nil
}

type testModelPort struct {
	state engine.ModelState
}

func (p *testModelPort) GetState() engine.ModelState { return p.state }

type testSessionPort struct {
	id             string
	conversationID string
	promptCacheKey string
	mu             sync.Mutex
	history        []core.ChatHistoryItem
	generation     int
}

func (s *testSessionPort) SessionID() string      { return s.id }
func (s *testSessionPort) ConversationID() string { return s.conversationID }
func (s *testSessionPort) PromptCacheKey() string { return s.promptCacheKey }
func (s *testSessionPort) Current() engine.SessionState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return engine.SessionState{History: append([]core.ChatHistoryItem{}, s.history...)}
}
func (s *testSessionPort) HistoryGeneration() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.generation
}
func (s *testSessionPort) ReplaceHistoryIfGeneration(generation int, history []core.ChatHistoryItem) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.generation != generation {
		return false
	}
	s.history = history
	s.generation++
	return true
}
func (s *testSessionPort) TrackUsage(float64, any, any, bool, any) {}

func TestProcessStreamingResponsePreprocessStreamedToolCallsValid(t *testing.T) {
	prev := stream.GetAllAvailableToolsHook
	t.Cleanup(func() { stream.GetAllAvailableToolsHook = prev })
	stream.GetAllAvailableToolsHook = func(context.Context, bool, bool) []tools.Tool {
		return []tools.Tool{testReadTool()}
	}

	call := tools.ToolCall{
		ID:           "call_123",
		Name:         "Read",
		Arguments:    map[string]any{"filepath": "/path/to/file.txt"},
		ArgumentsStr: `{"filepath": "/path/to/file.txt"}`,
	}
	result := stream.PreprocessStreamedToolCalls(context.Background(), true, []tools.ToolCall{call}, nil, true)
	if len(result.PreprocessedCalls) != 1 || len(result.ErrorChatEntries) != 0 {
		t.Fatalf("result = %#v", result)
	}
	if result.PreprocessedCalls[0].Name != "Read" || result.PreprocessedCalls[0].Tool.Name != "Read" {
		t.Fatalf("preprocessed = %#v", result.PreprocessedCalls[0])
	}
}

func TestProcessStreamingResponsePreprocessFixesKnownAliasesAndNumericStrings(t *testing.T) {
	prev := stream.GetAllAvailableToolsHook
	t.Cleanup(func() { stream.GetAllAvailableToolsHook = prev })
	stream.GetAllAvailableToolsHook = func(context.Context, bool, bool) []tools.Tool {
		return []tools.Tool{testReadTool()}
	}

	cases := []struct {
		name     string
		call     tools.ToolCall
		expected map[string]any
	}{
		{
			name: "numeric string",
			call: tools.ToolCall{
				ID: "call_repair", Name: "Read",
				Arguments:    map[string]any{"filepath": "/tmp/tnt-repair-test.txt", "start_line": "1"},
				ArgumentsStr: `{"filepath":"/tmp/tnt-repair-test.txt","start_line":"1"}`,
			},
			expected: map[string]any{"filepath": "/tmp/tnt-repair-test.txt", "start_line": numberLike(1)},
		},
		{
			name: "known alias",
			call: tools.ToolCall{
				ID: "call_alias", Name: "Read",
				Arguments:    map[string]any{"file_path": "src/a.ts"},
				ArgumentsStr: `{"file_path":"src/a.ts"}`,
			},
			expected: map[string]any{"filepath": "src/a.ts"},
		},
		{
			name: "read range",
			call: tools.ToolCall{
				ID: "call_range", Name: "Read",
				Arguments:    map[string]any{"file_path": "src/a.ts", "offset": 9, "limit": 20},
				ArgumentsStr: `{"file_path":"src/a.ts","offset":9,"limit":20}`,
			},
			expected: map[string]any{"filepath": "src/a.ts", "offset": numberLike(9), "limit": numberLike(20)},
		},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			result := stream.PreprocessStreamedToolCalls(context.Background(), true, []tools.ToolCall{tt.call}, nil, true)
			if len(result.ErrorChatEntries) != 0 || len(result.PreprocessedCalls) != 1 {
				t.Fatalf("result = %#v", result)
			}
			got, _ := result.PreprocessedCalls[0].Arguments.(map[string]any)
			for key, want := range tt.expected {
				if !valuesEqual(got[key], want) {
					t.Fatalf("argument %s = %#v, want %#v", key, got[key], want)
				}
			}
		})
	}
}

func TestProcessStreamingResponsePreprocessBadCallExplainsToolWantedSchema(t *testing.T) {
	prev := stream.GetAllAvailableToolsHook
	t.Cleanup(func() { stream.GetAllAvailableToolsHook = prev })
	stream.GetAllAvailableToolsHook = func(context.Context, bool, bool) []tools.Tool {
		return []tools.Tool{testReadTool()}
	}

	var started []string
	var errorsSeen []string
	result := stream.PreprocessStreamedToolCalls(context.Background(), true, []tools.ToolCall{{
		ID: "call_456", Name: "Read",
		Arguments:    map[string]any{"fliepath": "src/a.ts"},
		ArgumentsStr: `{"fliepath":"src/a.ts"}`,
	}}, &stream.StreamCallbacks{
		OnToolStart: func(name string, _ any, _ string) { started = append(started, name) },
		OnToolError: func(text, _ string) { errorsSeen = append(errorsSeen, text) },
	}, true)
	if len(result.PreprocessedCalls) != 0 || len(result.ErrorChatEntries) != 1 {
		t.Fatalf("result = %#v", result)
	}
	content := ""
	switch c := result.ErrorChatEntries[0].Content.(type) {
	case string:
		content = c
	case []any:
		for _, part := range c {
			if m, ok := part.(map[string]any); ok {
				if text, ok := m["text"].(string); ok {
					content += text
				}
			}
		}
	}
	for _, want := range []string{`"filepath": required by this tool and not sent`, `"filepath": string`} {
		if !strings.Contains(content, want) {
			t.Fatalf("content = %q, want %q", content, want)
		}
	}
	if len(started) != 1 || started[0] != "Read" {
		t.Fatalf("onToolStart = %#v", started)
	}
	if len(errorsSeen) != 1 || !strings.Contains(errorsSeen[0], "Invalid arguments for tool") {
		t.Fatalf("onToolError = %#v", errorsSeen)
	}
}

func TestProcessStreamingResponsePreprocessToolNotFound(t *testing.T) {
	prev := stream.GetAllAvailableToolsHook
	t.Cleanup(func() { stream.GetAllAvailableToolsHook = prev })
	stream.GetAllAvailableToolsHook = func(context.Context, bool, bool) []tools.Tool { return nil }

	result := stream.PreprocessStreamedToolCalls(context.Background(), true, []tools.ToolCall{{
		ID: "call_789", Name: "nonexistent_tool",
		Arguments:    map[string]any{"some": "arg"},
		ArgumentsStr: `{"some": "arg"}`,
	}}, nil, true)
	if len(result.PreprocessedCalls) != 0 || len(result.ErrorChatEntries) != 1 {
		t.Fatalf("result = %#v", result)
	}
	content, _ := result.ErrorChatEntries[0].Content.(string)
	if !strings.Contains(content, "Tool nonexistent_tool not found") {
		t.Fatalf("content = %q", content)
	}
}

func TestExecuteStreamedToolCallsExecutesAllowedCall(t *testing.T) {
	prev := stream.GetAllAvailableToolsHook
	t.Cleanup(func() { stream.GetAllAvailableToolsHook = prev })
	tool := testReadTool()
	tool.Run = func(args map[string]any, _ *tools.ToolRunContext) (tools.ToolRunResult, error) {
		return "Tool execution successful", nil
	}
	prevPreHook := stream.FirePreToolUseHook
	stream.FirePreToolUseHook = func(_ context.Context, _ string, args any, _ string, _ context.Context) stream.PreToolUseHookResult {
		return stream.PreToolUseHookResult{UpdatedInput: args.(map[string]any)}
	}
	t.Cleanup(func() { stream.FirePreToolUseHook = prevPreHook })
	stream.GetAllAvailableToolsHook = func(context.Context, bool, bool) []tools.Tool {
		return []tools.Tool{tool}
	}
	var starts []string
	var results []string
	result := stream.ExecuteStreamedToolCalls(context.Background(), []tools.PreprocessedToolCall{{
		ToolCall: tools.ToolCall{
			ID:           "call_123",
			Name:         "Read",
			Arguments:    map[string]any{"filepath": "/test.txt"},
			ArgumentsStr: `{"filepath": "/test.txt"}`,
		},
		Tool: tool,
	}}, &stream.StreamCallbacks{
		OnToolStart: func(name string, _ any, _ string) { starts = append(starts, name) },
		OnToolResult: func(result, _ string, _ core.ToolStatus, _ string, _ any) {
			results = append(results, result)
		},
	}, true, nil, &stream.ToolExecutionOptions{
		Permissions: &permissions.ToolPermissions{
			Policies: []permissions.ToolPermissionPolicy{{Tool: "*", Permission: permissions.PermissionAllow}},
		},
	})
	if len(result.ChatHistoryEntries) != 1 {
		t.Fatalf("history entries = %d, want 1", len(result.ChatHistoryEntries))
	}
	if len(starts) != 1 || starts[0] != "Read" {
		t.Fatalf("onToolStart = %#v", starts)
	}
	if len(results) != 1 || results[0] != "Tool execution successful" {
		t.Fatalf("onToolResult = %#v; entries = %#v", results, result.ChatHistoryEntries)
	}
}

func TestExecuteStreamedToolCallsHandlesPermissionDenial(t *testing.T) {
	tool := testReadTool()
	tool.Run = func(map[string]any, *tools.ToolRunContext) (tools.ToolRunResult, error) {
		return "should not run", nil
	}
	prevPreHook := stream.FirePreToolUseHook
	stream.FirePreToolUseHook = func(_ context.Context, _ string, args any, _ string, _ context.Context) stream.PreToolUseHookResult {
		return stream.PreToolUseHookResult{UpdatedInput: args.(map[string]any)}
	}
	t.Cleanup(func() { stream.FirePreToolUseHook = prevPreHook })

	makeCall := func(id string) tools.PreprocessedToolCall {
		return tools.PreprocessedToolCall{
			ToolCall: tools.ToolCall{
				ID:           id,
				Name:         "Read",
				Arguments:    map[string]any{"filepath": "/test.txt"},
				ArgumentsStr: `{"filepath": "/test.txt"}`,
			},
			Tool: tool,
		}
	}
	results := map[string]core.ToolStatus{}
	result := stream.ExecuteStreamedToolCalls(context.Background(), []tools.PreprocessedToolCall{makeCall("call_456"), makeCall("call_457")}, &stream.StreamCallbacks{
		OnToolPermissionRequest: func(string, any, string, []core.PermissionPreview, *stream.ToolPermissionRequestDetails) {},
		OnToolResult: func(_ string, _ string, status core.ToolStatus, id string, _ any) {
			results[id] = status
		},
	}, false, nil, &stream.ToolExecutionOptions{Permissions: ptrPermissions(askAllPermissions())})
	if !result.HasRejection || len(result.ChatHistoryEntries) != 2 {
		t.Fatalf("result = %#v", result)
	}
	for _, entry := range result.ChatHistoryEntries {
		if entry.Status != "canceled" || entry.Content != "Permission denied by user" {
			t.Fatalf("entry = %#v", entry)
		}
	}
	if results["call_456"] != "canceled" {
		t.Fatalf("onToolResult statuses = %#v", results)
	}
}

func TestExecuteStreamedToolCallsHandlesExecutionError(t *testing.T) {
	tool := testReadTool()
	tool.Run = func(map[string]any, *tools.ToolRunContext) (tools.ToolRunResult, error) {
		return nil, errors.New("Execution failed")
	}
	prevPreHook := stream.FirePreToolUseHook
	stream.FirePreToolUseHook = func(_ context.Context, _ string, args any, _ string, _ context.Context) stream.PreToolUseHookResult {
		return stream.PreToolUseHookResult{UpdatedInput: args.(map[string]any)}
	}
	t.Cleanup(func() { stream.FirePreToolUseHook = prevPreHook })

	var errorsSeen []string
	result := stream.ExecuteStreamedToolCalls(context.Background(), []tools.PreprocessedToolCall{{
		ToolCall: tools.ToolCall{
			ID:           "call_789",
			Name:         "Read",
			Arguments:    map[string]any{"filepath": "/test.txt"},
			ArgumentsStr: `{"filepath": "/test.txt"}`,
		},
		Tool: tool,
	}}, &stream.StreamCallbacks{
		OnToolError: func(text, _ string) { errorsSeen = append(errorsSeen, text) },
	}, true, nil, &stream.ToolExecutionOptions{Permissions: ptrPermissions(allowAllPermissions())})
	if len(result.ChatHistoryEntries) != 1 {
		t.Fatalf("entries = %#v", result.ChatHistoryEntries)
	}
	entry := result.ChatHistoryEntries[0]
	if entry.Status != "errored" || !strings.Contains(entry.Content.(string), "Error executing tool Read") ||
		!strings.Contains(entry.Content.(string), "Execution failed") {
		t.Fatalf("entry = %#v", entry)
	}
	if len(errorsSeen) != 1 || !strings.Contains(errorsSeen[0], "Error executing tool Read: Execution failed") {
		t.Fatalf("onToolError = %#v", errorsSeen)
	}
}
