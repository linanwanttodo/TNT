// TUIChat 端到端测试辅助：按 normal / remote 模式渲染、发消息、等状态。
//
// 来源：extensions/cli/test-utils/TUIChat.testHelper.ts
package test_utils

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/cli/ui"
)

// MockFileIndex 是共享的 FileIndex 替身，避免重复。
var MockFileIndex = map[string]any{
	"files": []any{
		map[string]any{"path": "README.md", "displayName": "README.md"},
		map[string]any{"path": "src/index.ts", "displayName": "src/index.ts"},
		map[string]any{"path": "package.json", "displayName": "package.json"},
	},
	"isIndexing": false,
	"error":      nil,
}

// RenderResult 对应 ink-testing-library 的 Instance。
type RenderResult interface {
	WriteKey(data string)
	LastFrame() (string, bool)
	Rerender(element any)
	Unmount()
}

// ChatTestMode 是 TUIChat.testHelper 自己的模式名（normal / remote / both）。
type ChatTestMode string

const (
	ChatTestModeNormal ChatTestMode = "normal"
	ChatTestModeRemote ChatTestMode = "remote"
	ChatTestModeBoth   ChatTestMode = "both"
)

// TestContext 是传给用例的上下文。
type TestContext struct {
	Mode         ChatTestMode
	RenderResult RenderResult
	Server       *MockRemoteServer
	RemoteURL    string
}

// TestOptions 是 RunTest 的选项。
type TestOptions struct {
	Mode        ChatTestMode
	ServerSetup func(server *MockRemoteServer)
	Props       ui.TUIChatProps
}

// RunTest 在指定模式下跑一个用例（Go 侧用 testing.T 子测试替代全局 describe/it）。
func RunTest(t *testing.T, name string, testFn func(t *testing.T, ctx *TestContext), options TestOptions) {
	mode := options.Mode
	if mode == "" {
		mode = ChatTestModeBoth
	}
	modes := []ChatTestMode{ChatTestModeNormal, ChatTestModeRemote}
	if mode != ChatTestModeBoth {
		modes = []ChatTestMode{mode}
	}
	for _, testMode := range modes {
		suffix := strings.ToUpper(string(testMode))
		t.Run("["+suffix+" MODE] "+name, func(t *testing.T) {
			if testMode == ChatTestModeRemote {
				server := NewMockRemoteServer(MockRemoteServerConfig{})
				port, err := server.Start(0)
				if err != nil {
					t.Fatalf("start mock remote server: %v", err)
				}
				remoteURL := fmt.Sprintf("http://localhost:%d", port)
				if options.ServerSetup != nil {
					options.ServerSetup(server)
				}
				props := options.Props
				props.RemoteURL = remoteURL
				model := ui.NewTUIChat(props)
				rendered := newModelRenderResult(model)
				defer func() {
					rendered.Unmount()
					_ = server.Stop()
				}()
				testFn(t, &TestContext{
					Mode:         ChatTestModeRemote,
					RenderResult: rendered,
					Server:       server,
					RemoteURL:    remoteURL,
				})
				return
			}

			props := options.Props
			model := ui.NewTUIChat(props)
			rendered := newModelRenderResult(model)
			defer rendered.Unmount()
			testFn(t, &TestContext{
				Mode:         ChatTestModeNormal,
				RenderResult: rendered,
			})
		})
	}
}

// modelRenderResult 把一个 TUIChat 模型包装成 RenderResult。
type modelRenderResult struct {
	model  *ui.TUIChat
	frames []string
}

func newModelRenderResult(model *ui.TUIChat) *modelRenderResult {
	return &modelRenderResult{model: model, frames: []string{model.View()}}
}

func (r *modelRenderResult) WriteKey(data string) {
	if r.model == nil {
		return
	}
	r.model.InputBuffer += data
	r.frames = append(r.frames, r.model.View())
}

func (r *modelRenderResult) LastFrame() (string, bool) {
	if len(r.frames) == 0 {
		return "", false
	}
	return r.frames[len(r.frames)-1], true
}

func (r *modelRenderResult) Rerender(element any) {
	if model, ok := element.(*ui.TUIChat); ok {
		r.model = model
		r.frames = append(r.frames, model.View())
	}
}

func (r *modelRenderResult) Unmount() {
	r.model = nil
}

// RunTestSuite 在指定模式下跑一组用例。
// TS 版用覆盖全局 describe/runTest 做模式注入；Go 侧直接按模式把 suite 跑一遍。
func RunTestSuite(t *testing.T, suiteName string, suiteFn func(t *testing.T, mode ChatTestMode), defaultOptions TestOptions) {
	mode := defaultOptions.Mode
	if mode == "" || mode == ChatTestModeBoth {
		for _, each := range []ChatTestMode{ChatTestModeNormal, ChatTestModeRemote} {
			t.Run(suiteName+" ["+strings.ToUpper(string(each))+" MODE]", func(t *testing.T) {
				suiteFn(t, each)
			})
		}
		return
	}
	t.Run(suiteName+" ["+strings.ToUpper(string(mode))+" MODE]", func(t *testing.T) {
		suiteFn(t, mode)
	})
}

// WaitForServerState 等待远端服务状态满足 predicate。
func WaitForServerState(server *MockRemoteServer, predicate func(state map[string]any) bool, timeoutMs int) error {
	if timeoutMs == 0 {
		timeoutMs = 5000
	}
	start := time.Now()
	for time.Since(start) < time.Duration(timeoutMs)*time.Millisecond {
		state := map[string]any{"messages": server.GetMessages()}
		if predicate(state) {
			return nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	state := map[string]any{"messages": server.GetMessages()}
	encoded, _ := json.Marshal(state)
	return fmt.Errorf("Timeout waiting for server state: %s", string(encoded))
}

// SendMessage 模拟用户输入并发送一条消息。
func SendMessage(ctx *TestContext, message string, waitTimeMs int) {
	if waitTimeMs == 0 {
		waitTimeMs = 100
	}
	ctx.RenderResult.WriteKey(message)
	ctx.RenderResult.WriteKey("\r")

	if ctx.Mode == ChatTestModeRemote && ctx.Server != nil {
		err := WaitForServerState(ctx.Server, func(state map[string]any) bool {
			messages, _ := state["messages"].([]map[string]any)
			for _, msg := range messages {
				if msg["content"] == message && msg["role"] == "user" {
					return true
				}
			}
			return false
		}, 2000)
		if err != nil {
			// 等待失败也继续：服务器可能只是慢。
			fmt.Println("Warning: Message might not have been processed by server:", err)
		}
		// 多等一会儿让 UI 轮询更新（略大于轮询间隔）。
		time.Sleep(600 * time.Millisecond)
	}

	time.Sleep(time.Duration(waitTimeMs) * time.Millisecond)
}

// WaitForNextRender 等一轮渲染完成，避免在 React 渲染前读 lastFrame。
func WaitForNextRender() {
	time.Sleep(500 * time.Millisecond)
}

// ExpectRemoteMode 断言帧里有远端模式标识。
func ExpectRemoteMode(t *testing.T, frame string, ok bool) {
	t.Helper()
	if !ok {
		t.Fatal("Frame is undefined")
	}
	if !strings.Contains(frame, "◉") {
		t.Fatalf("frame missing ◉: %q", frame)
	}
	if !strings.Contains(frame, "Remote Mode") {
		t.Fatalf("frame missing Remote Mode: %q", frame)
	}
}

// ExpectNormalMode 断言帧里有普通模式标识。
func ExpectNormalMode(t *testing.T, frame string, ok bool) {
	t.Helper()
	if !ok {
		t.Fatal("Frame is undefined")
	}
	if !strings.Contains(frame, ">") {
		t.Fatalf("frame missing >: %q", frame)
	}
	if !strings.Contains(frame, "TNT") {
		t.Fatalf("frame missing TNT: %q", frame)
	}
}

// WaitForCondition 等待条件为真，超时静默返回（与 TS waitForCondition 一致）。
func WaitForCondition(conditionFn func() bool, timeoutMs int, intervalMs int) {
	if timeoutMs == 0 {
		timeoutMs = 2000
	}
	if intervalMs == 0 {
		intervalMs = 50
	}
	start := time.Now()
	for time.Since(start) < time.Duration(timeoutMs)*time.Millisecond {
		if conditionFn() {
			return
		}
		time.Sleep(time.Duration(intervalMs) * time.Millisecond)
	}
}

// WaitForPromptReady 等提示符出现再让出一轮，保证按键落在已挂载的树上。
//
// 刚渲染的树可能在安装按键处理的 effect 运行前先画出欢迎屏；这时立刻写 Esc
// 在负载下会丢输入。
func WaitForPromptReady(lastFrame func() (string, bool)) {
	WaitForCondition(func() bool {
		frame, ok := lastFrame()
		return ok && strings.Contains(frame, "Ask anything")
	}, 0, 0)
	time.Sleep(10 * time.Millisecond)
}
