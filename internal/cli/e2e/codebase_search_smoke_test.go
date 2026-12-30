// 代码库检索冒烟测试：CLI 建索引、模型调用 CodebaseSearch、命中结果回到下一轮请求。
// 来源：extensions/cli/e2e/codebase-search-smoke.test.ts
package e2e

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

const embeddingDimensions = 384

// logDecisionPattern 预编译：从运行日志里挑出与索引决策相关的行。
var logDecisionPattern = regexp.MustCompile(`Not building indexes|asks for indexing|Unknown context provider|search failed|No matches|Indexed \d+ files|Starting file index|filesDiscovered|walk cancelled|indexing`)

func embeddingVector() []float64 {
	vector := make([]float64, embeddingDimensions)
	for i := range vector {
		vector[i] = 0.01
	}
	return vector
}

func writeSSEChunks(w http.ResponseWriter, chunks []any) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)
	for _, chunk := range chunks {
		raw, _ := json.Marshal(chunk)
		fmt.Fprintf(w, "data: %s\n\n", raw)
	}
	_, _ = w.Write([]byte("data: [DONE]\n\n"))
}

func readJSONBody(r *http.Request) map[string]any {
	raw, _ := io.ReadAll(r.Body)
	body := map[string]any{}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &body)
	}
	return body
}

// readRunLogs 读取 CLI 自身的 tnt.log 与 core 的 core.log：索引流水线的决策只写在后者。
func readRunLogs(testDir string) string {
	var chunks []string
	for _, name := range []string{"tnt.log", "core.log"} {
		content, err := os.ReadFile(filepath.Join(testDir, ".tnt", "logs", name))
		if err != nil {
			chunks = append(chunks, "# "+name+": absent\n")
			continue
		}
		chunks = append(chunks, string(content))
	}
	return strings.Join(chunks, "\n")
}

func describeLogDecisions(testDir string) string {
	log := readRunLogs(testDir)
	lines := strings.Split(log, "\n")
	var chosen []string
	for _, line := range lines {
		if logDecisionPattern.MatchString(line) {
			chosen = append(chosen, line)
		}
	}
	last := chosen
	if len(last) > 10 {
		last = last[len(last)-10:]
	}
	return fmt.Sprintf("decisions (%d of %d lines, tnt.log + core.log):\n%s", len(chosen), len(lines), strings.Join(last, "\n"))
}

func describeIndexDB(dbPath string) string {
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return fmt.Sprintf("index tables: unreadable (%v)", err)
	}
	defer db.Close()
	rows, err := db.Query("SELECT name FROM sqlite_master WHERE type = 'table'")
	if err != nil {
		return fmt.Sprintf("index tables: unreadable (%v)", err)
	}
	var tables []string
	for rows.Next() {
		var name string
		if scanErr := rows.Scan(&name); scanErr == nil {
			tables = append(tables, name)
		}
	}
	rows.Close()
	if len(tables) == 0 {
		return "index tables: (none)"
	}
	counts := make([]string, 0, len(tables))
	for _, table := range tables {
		var count int
		query := fmt.Sprintf(`SELECT COUNT(*) FROM %q`, table)
		if err := db.QueryRow(query).Scan(&count); err != nil {
			counts = append(counts, table+"=?")
			continue
		}
		counts = append(counts, fmt.Sprintf("%s=%d", table, count))
	}
	return "index tables: " + strings.Join(counts, ", ")
}

func describeRunArtifacts(testDir string) string {
	var parts []string
	indexDir := filepath.Join(testDir, ".tnt", "index")
	entries, err := os.ReadDir(indexDir)
	if err != nil {
		parts = append(parts, fmt.Sprintf("index dir: none (%v)", err))
	} else {
		names := make([]string, 0, len(entries))
		for _, entry := range entries {
			name := entry.Name()
			if entry.IsDir() {
				name += "/"
			}
			names = append(names, name)
		}
		parts = append(parts, "index dir: "+strings.Join(names, ", "))
	}
	parts = append(parts, describeIndexDB(filepath.Join(indexDir, "index.sqlite")))
	lancedb := filepath.Join(indexDir, "lancedb")
	if tables, err := os.ReadDir(lancedb); err != nil {
		parts = append(parts, "lancedb: absent")
	} else {
		names := make([]string, 0, len(tables))
		for _, table := range tables {
			names = append(names, table.Name())
		}
		if len(names) == 0 {
			parts = append(parts, "lancedb tables: (empty)")
		} else {
			parts = append(parts, "lancedb tables: "+strings.Join(names, ", "))
		}
	}
	return strings.Join(parts, "\n")
}

func TestCodebaseSearchSmoke(t *testing.T) {
	var (
		mu           sync.Mutex
		toolResult   *string
		chatRequests int
		requestPaths []string
	)
	ctx := createTestContext(t)

	mockServer := createMockLLMServer(t, MockLLMServerOptions{
		CustomHandler: func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			requestPaths = append(requestPaths, r.Method+" "+r.URL.RequestURI())
			mu.Unlock()

			if r.Method == http.MethodPost && r.URL.Path == "/embeddings" {
				body := readJSONBody(r)
				var inputs []any
				if list, ok := body["input"].([]any); ok {
					inputs = list
				} else {
					inputs = []any{body["input"]}
				}
				data := make([]map[string]any, 0, len(inputs))
				for index := range inputs {
					data = append(data, map[string]any{
						"object":    "embedding",
						"index":     index,
						"embedding": embeddingVector(),
					})
				}
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{
					"object": "list",
					"model":  body["model"],
					"data":   data,
					"usage":  map[string]any{"prompt_tokens": 1, "total_tokens": 1},
				})
				return
			}

			if r.Method == http.MethodPost && r.URL.Path == "/chat/completions" {
				body := readJSONBody(r)
				mu.Lock()
				chatRequests++
				mu.Unlock()

				// 标题调用不是流式的，也不能触发工具：否则会有第二次并发建索引与真实检索赛跑。
				if body["stream"] == false {
					w.Header().Set("Content-Type", "application/json")
					_ = json.NewEncoder(w).Encode(map[string]any{
						"choices": []any{map[string]any{
							"message":       map[string]any{"content": "title"},
							"finish_reason": "stop",
						}},
					})
					return
				}

				messages, _ := body["messages"].([]any)
				var toolMessages []map[string]any
				for _, raw := range messages {
					if message, ok := raw.(map[string]any); ok && message["role"] == "tool" {
						toolMessages = append(toolMessages, message)
					}
				}
				if len(toolMessages) > 0 {
					last := toolMessages[len(toolMessages)-1]
					content := fmt.Sprint(last["content"])
					mu.Lock()
					toolResult = &content
					mu.Unlock()
					writeSSEChunks(w, []any{
						map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"content": "Cited the search result."}}}},
						map[string]any{
							"choices": []any{map[string]any{"delta": map[string]any{}, "finish_reason": "stop"}},
							"usage":   map[string]any{"prompt_tokens": 10, "completion_tokens": 5},
						},
					})
					return
				}

				lastUser := ""
				for _, raw := range messages {
					message, ok := raw.(map[string]any)
					if !ok || isHarnessReminderMessage(message) || message["role"] != "user" {
						continue
					}
					lastUser = fmt.Sprint(message["content"])
				}
				if !strings.Contains(lastUser, "search the codebase") {
					writeSSEChunks(w, []any{
						map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"content": "title"}}}},
						map[string]any{"choices": []any{map[string]any{"delta": map[string]any{}, "finish_reason": "stop"}}},
					})
					return
				}

				writeSSEChunks(w, []any{
					map[string]any{"choices": []any{map[string]any{"delta": map[string]any{
						"tool_calls": []any{map[string]any{
							"index": 0, "id": "call_search", "type": "function",
							"function": map[string]any{"name": "CodebaseSearch"},
						}},
					}}}},
					map[string]any{"choices": []any{map[string]any{
						"delta": map[string]any{"tool_calls": []any{map[string]any{
							"index": 0,
							"function": map[string]any{
								"arguments": `{"query":"computeFibonacciSequence"}`,
							},
						}}},
						"finish_reason": "tool_calls",
					}}},
				})
				return
			}

			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("Not found"))
		},
	})

	configPath := filepath.Join(ctx.TestDir, "smoke-config.yaml")
	configContent := fmt.Sprintf(`name: Smoke
version: 0.0.1
schema: v1
models:
  - name: chat
    provider: openai
    model: gpt-4
    contextLength: 128000
%s
    apiBase: %s
    roles:
      - chat
  - name: embed
    provider: openai
    model: text-embedding-3-small
%s
    apiBase: %s
    roles:
      - embed
context:
  - provider: codebase
`, fixtureApiKeyLine("    ", fixtureKey("default")), mockServer.URL, fixtureApiKeyLine("    ", fixtureKey("default")), mockServer.URL)
	if err := os.WriteFile(configPath, []byte(configContent), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}
	ctx.ConfigPath = configPath

	// 检索服务读的是工作区全局目录里的 config.yaml，而不是 --config 参数。
	globalDir := filepath.Join(ctx.TestDir, ".tnt")
	if err := os.MkdirAll(globalDir, 0o755); err != nil {
		t.Fatalf("mkdir .tnt: %v", err)
	}
	if err := os.WriteFile(filepath.Join(globalDir, "config.yaml"), []byte(configContent), 0o644); err != nil {
		t.Fatalf("write global config: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(ctx.TestDir, "src"), 0o755); err != nil {
		t.Fatalf("mkdir src: %v", err)
	}
	if err := os.WriteFile(
		filepath.Join(ctx.TestDir, "src", "math.ts"),
		[]byte("export function computeFibonacciSequence(n: number): number {\n  return n;\n}\n"),
		0o644,
	); err != nil {
		t.Fatalf("write src/math.ts: %v", err)
	}

	// 索引流水线只在 debug 级别记录为什么没建索引，默认级别下失败会毫无线索。
	result := runCLI(t, ctx, CLIRunOptions{
		Args:    []string{"-p", "--config", configPath, "Please search the codebase for computeFibonacciSequence"},
		Env:     map[string]string{"TNT_LOG_LEVEL": "debug"},
		Timeout: 90 * time.Second,
	})

	mu.Lock()
	toolResultText := "<nil>"
	if toolResult != nil {
		toolResultText = fmt.Sprintf("%q", *toolResult)
	}
	chatCount := chatRequests
	paths := strings.Join(requestPaths, ", ")
	mu.Unlock()

	detail := strings.Join([]string{
		describeLogDecisions(ctx.TestDir),
		"tool result: " + toolResultText,
		"requests seen: " + paths,
		"stdout: " + sliceRunes(result.Stdout, 400),
		"stderr: " + tailRunes(result.Stderr, 300),
		describeRunArtifacts(ctx.TestDir),
	}, "\n")

	if result.ExitCode != 0 {
		t.Errorf("exit code = %d, want 0\n%s", result.ExitCode, detail)
	}
	if !strings.Contains(result.Stdout, "Cited the search result.") {
		t.Errorf("stdout missing final answer\n%s", detail)
	}
	if chatCount < 2 {
		t.Errorf("chat requests = %d, want >= 2\n%s", chatCount, detail)
	}
	if !strings.Contains(paths, "POST /embeddings") {
		t.Errorf("no embeddings request seen\n%s", detail)
	}
	mathPath := filepath.Join("src", "math.ts")
	if toolResult == nil || !strings.Contains(*toolResult, mathPath) {
		t.Errorf("tool result missing %q\n%s", mathPath, detail)
	}
	if toolResult == nil || !regexp.MustCompile(`:\d+:\d+`).MatchString(*toolResult) {
		t.Errorf("tool result missing line:col reference\n%s", detail)
	}
}
