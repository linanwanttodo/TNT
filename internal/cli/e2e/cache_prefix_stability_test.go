// 缓存前缀稳定性端到端测试：同一会话相邻两轮请求的 messages/tools/model 必须逐字节一致。
// 来源：extensions/cli/e2e/cache-prefix-stability.test.ts
package e2e

import (
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"regexp"
	"sync"
	"testing"
)

var volatileClockPattern = regexp.MustCompile(`(Today's date: )\d{4}-\d{2}-\d{2}|(Local time: )\d{4}-\d{2}-\d{2} \d{2}:\d{2}`)

func normalizeVolatileClock(raw string) string {
	return volatileClockPattern.ReplaceAllString(raw, "${1}${2}<clock>")
}

type cacheCapturedRequest struct {
	url  string
	body map[string]any
}

func TestCachePrefixStability(t *testing.T) {
	var (
		mu       sync.Mutex
		captured []cacheCapturedRequest
	)
	scriptedProvider := func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		body := map[string]any{}
		if len(raw) > 0 {
			_ = json.Unmarshal(raw, &body)
		}
		mu.Lock()
		captured = append(captured, cacheCapturedRequest{url: r.URL.RequestURI(), body: body})
		turnsAlready := 0
		for _, entry := range captured {
			if entry.body["stream"] != false {
				turnsAlready++
			}
		}
		mu.Unlock()

		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		w.WriteHeader(http.StatusOK)

		// 会话标题调用是唯一的非流式请求。
		if body["stream"] == false {
			_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"A title\"}}]}\n\n"))
			_, _ = w.Write([]byte("data: [DONE]\n\n"))
			return
		}
		if turnsAlready == 1 {
			_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"call_list\",\"type\":\"function\",\"function\":{\"name\":\"List\"}}]},\"index\":0}]}\n\n"))
			_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"function\":{\"arguments\":\"{\\\"path\\\":\\\".\\\"}\"}}]},\"index\":0}]}\n\n"))
		} else {
			_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"done\"}}]}\n\n"))
		}
		_, _ = w.Write([]byte("data: {\"usage\":{\"prompt_tokens\":100,\"completion_tokens\":5,\"total_tokens\":105}}\n\n"))
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
	}

	streamingTurns := func() []cacheCapturedRequest {
		mu.Lock()
		defer mu.Unlock()
		var out []cacheCapturedRequest
		for _, entry := range captured {
			if entry.body["stream"] != false {
				out = append(out, entry)
			}
		}
		return out
	}
	snapshot := func() []cacheCapturedRequest {
		mu.Lock()
		defer mu.Unlock()
		return append([]cacheCapturedRequest(nil), captured...)
	}

	expectSameJSON := func(t *testing.T, previous, current any) {
		t.Helper()
		prevJSON, err := json.Marshal(previous)
		if err != nil {
			t.Fatalf("marshal previous: %v", err)
		}
		curJSON, err := json.Marshal(current)
		if err != nil {
			t.Fatalf("marshal current: %v", err)
		}
		if normalizeVolatileClock(string(prevJSON)) != normalizeVolatileClock(string(curJSON)) {
			t.Errorf("JSON differs:\nprevious: %s\ncurrent: %s", prevJSON, curJSON)
		}
	}

	t.Run("sends each round as the previous one plus an extension", func(t *testing.T) {
		mu.Lock()
		captured = nil
		mu.Unlock()
		ctx := createTestContext(t)
		setupMockLLMTest(t, ctx, MockLLMServerOptions{CustomHandler: scriptedProvider})

		result := runCLI(t, ctx, CLIRunOptions{
			Args: []string{"-p", "--config", ctx.ConfigPath, "List this directory"},
			Env: map[string]string{
				"TNT_TEST_SESSION_ID": "cache-guard-session",
				"TNT_GLOBAL_DIR":      filepath.Join(ctx.TestDir, ".tnt"),
			},
			Timeout: 25_000_000_000,
		})
		if result.ExitCode != 0 {
			t.Fatalf("exit code = %d, want 0; stderr=%q", result.ExitCode, result.Stderr)
		}
		turns := streamingTurns()
		if len(turns) < 2 {
			t.Fatalf("streaming turns = %d, want at least 2", len(turns))
		}
		first, second := turns[0].body, turns[1].body
		firstMessages, _ := first["messages"].([]any)
		secondMessages, _ := second["messages"].([]any)
		if len(secondMessages) <= len(firstMessages) {
			t.Fatalf("second messages length = %d, want > %d", len(secondMessages), len(firstMessages))
		}
		expectSameJSON(t, firstMessages, secondMessages[:len(firstMessages)])
		expectSameJSON(t, first["tools"], second["tools"])
		expectSameJSON(t, first["model"], second["model"])
	})

	t.Run("keeps the prefix across a resume, which is where drift shows up", func(t *testing.T) {
		mu.Lock()
		captured = nil
		mu.Unlock()
		ctx := createTestContext(t)
		setupMockLLMTest(t, ctx, MockLLMServerOptions{CustomHandler: scriptedProvider})
		env := map[string]string{
			"TNT_TEST_SESSION_ID": "cache-guard-session",
			"TNT_GLOBAL_DIR":      filepath.Join(ctx.TestDir, ".tnt"),
		}

		firstRun := runCLI(t, ctx, CLIRunOptions{
			Args:    []string{"-p", "--config", ctx.ConfigPath, "List this directory"},
			Env:     env,
			Timeout: 25_000_000_000,
		})
		if firstRun.ExitCode != 0 {
			t.Fatalf("first run exit code = %d, want 0; stderr=%q", firstRun.ExitCode, firstRun.Stderr)
		}
		firstTurn := streamingTurns()[0].body
		capturedBeforeResume := len(snapshot())

		resumed := runCLI(t, ctx, CLIRunOptions{
			Args:    []string{"-p", "--resume", "--config", ctx.ConfigPath, "anything else?"},
			Env:     env,
			Timeout: 25_000_000_000,
		})
		if resumed.ExitCode != 0 {
			t.Fatalf("resumed exit code = %d, want 0; stderr=%q", resumed.ExitCode, resumed.Stderr)
		}

		afterResume := snapshot()[capturedBeforeResume:]
		var resumedTurn map[string]any
		for _, entry := range afterResume {
			if entry.body["stream"] != false {
				resumedTurn = entry.body
				break
			}
		}
		if resumedTurn == nil {
			t.Fatal("no resumed streaming turn was sent")
		}
		firstMessages, _ := firstTurn["messages"].([]any)
		resumedMessages, _ := resumedTurn["messages"].([]any)
		if len(resumedMessages) < len(firstMessages) {
			t.Fatalf("resumed messages length = %d, want >= %d", len(resumedMessages), len(firstMessages))
		}
		expectSameJSON(t, firstMessages, resumedMessages[:len(firstMessages)])
		expectSameJSON(t, firstTurn["tools"], resumedTurn["tools"])
	})
}
