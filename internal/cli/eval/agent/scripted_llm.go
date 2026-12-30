// 一个按固定脚本演助手回合的 chat-completions 端点。
//
// 目的是确定性的传输层：每个任务是基准选好的一串工具调用和回答，所以失败只说明引擎丢了
// 调用、拒绝了该跑的调用或丢了参数，而不是模型今天心血来潮。真实模型的轨道以后可以坐在同一
// 个 harness 上。
//
// 来源：extensions/cli/eval/agent/scriptedLlm.ts
package agent

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"regexp"
	"sync"
)

// ScriptedRequest 是脚本端点收到的一次请求。
type ScriptedRequest struct {
	Body any
	// Streaming 表示这是主流式回合；会话标题的调用不是流式的。
	Streaming bool
}

// ScriptedLlm 是脚本化模型端点。
type ScriptedLlm struct {
	URL        string
	mu         sync.Mutex
	requests   []ScriptedRequest
	exhausted  bool
	server     *http.Server
	listenAddr net.Listener
}

// Requests 返回已收到的请求副本。
func (l *ScriptedLlm) Requests() []ScriptedRequest {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]ScriptedRequest{}, l.requests...)
}

// Exhausted 报告引擎是否要了脚本里没有的一轮。
func (l *ScriptedLlm) Exhausted() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.exhausted
}

// Close 关闭端点。
func (l *ScriptedLlm) Close() {
	if l.server != nil {
		_ = l.server.Close()
	}
	if l.listenAddr != nil {
		_ = l.listenAddr.Close()
	}
}

// ScriptedCallID 是 harness 用来找这一调用工具结果的 id。
func ScriptedCallID(turnIndex, callIndex int) string {
	return fmt.Sprintf("call_%d_%d", turnIndex, callIndex)
}

var whitespaceRuns = regexp.MustCompile(`\s+`)

func writeEvent(w io.Writer, payload any) {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return
	}
	fmt.Fprintf(w, "data: %s\n\n", encoded)
}

// writeText 把回答按空白切成增量，模拟真实流式输出。
func writeText(w io.Writer, text string) {
	emit := func(chunk string) {
		if chunk == "" {
			return
		}
		writeEvent(w, map[string]any{
			"choices": []any{map[string]any{"index": 0, "delta": map[string]any{"content": chunk}}},
		})
	}
	position := 0
	for _, bounds := range whitespaceRuns.FindAllStringIndex(text, -1) {
		if bounds[0] > position {
			emit(text[position:bounds[0]])
		}
		emit(text[bounds[0]:bounds[1]])
		position = bounds[1]
	}
	if position < len(text) {
		emit(text[position:])
	}
}

func writeToolCalls(w io.Writer, turnIndex int, toolCalls []ScriptedToolCall) {
	for callIndex, call := range toolCalls {
		id := ScriptedCallID(turnIndex, callIndex)
		// OpenAI 先流 name 与 id、再流 arguments，正是 CLI 聚合器期望的形状。
		writeEvent(w, map[string]any{
			"choices": []any{map[string]any{
				"index": 0,
				"delta": map[string]any{
					"tool_calls": []any{map[string]any{
						"index": callIndex,
						"id":    id,
						"type":  "function",
						"function": map[string]any{
							"name":      call.Name,
							"arguments": "",
						},
					}},
				},
			}},
		})
		arguments, _ := json.Marshal(call.Arguments)
		writeEvent(w, map[string]any{
			"choices": []any{map[string]any{
				"index": 0,
				"delta": map[string]any{
					"tool_calls": []any{map[string]any{
						"index": callIndex,
						"function": map[string]any{
							"arguments": string(arguments),
						},
					}},
				},
			}},
		})
	}
}

// CreateScriptedLlm 启动脚本端点。turns 按顺序对每次流式 chat completion 播放；非流式的
// 会话标题调用单独回答，因此从不消耗脚本回合。
func CreateScriptedLlm(turns []ScriptedTurn) (*ScriptedLlm, error) {
	llm := &ScriptedLlm{}
	mainTurn := 0

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(res http.ResponseWriter, req *http.Request) {
		if req.Method == http.MethodOptions {
			res.WriteHeader(http.StatusOK)
			return
		}
		if req.Method != http.MethodPost || req.URL.Path != "/chat/completions" {
			res.Header().Set("Content-Type", "application/json")
			res.WriteHeader(http.StatusNotFound)
			_, _ = res.Write([]byte(`{"error":"Not found"}`))
			return
		}
		body, err := io.ReadAll(req.Body)
		if err != nil {
			res.WriteHeader(http.StatusInternalServerError)
			return
		}
		var parsed any
		if err := json.Unmarshal(body, &parsed); err != nil {
			parsed = nil
		}
		streaming := true
		if object, ok := parsed.(map[string]any); ok {
			if value, exists := object["stream"]; exists && value == false {
				streaming = false
			}
		}

		llm.mu.Lock()
		llm.requests = append(llm.requests, ScriptedRequest{Body: parsed, Streaming: streaming})
		if !streaming {
			llm.mu.Unlock()
			// 标题请求：普通补全，绝不占用脚本回合。
			res.Header().Set("Content-Type", "application/json")
			encoded, _ := json.Marshal(map[string]any{
				"choices": []any{map[string]any{
					"index":         0,
					"message":       map[string]any{"role": "assistant", "content": "Session title"},
					"finish_reason": "stop",
				}},
			})
			_, _ = res.Write(encoded)
			return
		}

		var turn ScriptedTurn
		if mainTurn < len(turns) {
			turn = turns[mainTurn]
		} else {
			// 用文字回答而不是沉默，CLI 循环才会结束而不是跑到步数上限；harness 会报 exhausted。
			llm.exhausted = true
			turn = ScriptedTurn{Text: "Script exhausted before the run finished."}
		}
		turnIndex := mainTurn
		mainTurn++
		llm.mu.Unlock()

		res.Header().Set("Content-Type", "text/event-stream")
		res.Header().Set("Cache-Control", "no-cache")
		res.Header().Set("Connection", "keep-alive")
		res.WriteHeader(http.StatusOK)
		if turn.Text != "" {
			writeText(res, turn.Text)
		}
		if len(turn.ToolCalls) > 0 {
			writeToolCalls(res, turnIndex, turn.ToolCalls)
		}
		_, _ = res.Write([]byte("data: [DONE]\n\n"))
		if flusher, ok := res.(http.Flusher); ok {
			flusher.Flush()
		}
	})

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	llm.listenAddr = listener
	llm.server = &http.Server{Handler: mux, IdleTimeout: 0}
	go func() { _ = llm.server.Serve(listener) }()

	llm.URL = "http://" + listener.Addr().String()
	return llm, nil
}
