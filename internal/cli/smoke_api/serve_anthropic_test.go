// 冒烟：serve 模式经 HTTP 收一条消息并把回答写进 /state。未设 ANTHROPIC_API_KEY 时跳过
// （对应 TS 的 describe.skipIf）。
//
// 来源：extensions/cli/smoke-api/serve-anthropic.test.ts
package smoke_api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

func TestSmokeServeAnthropic(t *testing.T) {
	apiKey := os.Getenv("ANTHROPIC_API_KEY")
	if apiKey == "" {
		t.Skip("ANTHROPIC_API_KEY is not set; live Anthropic smoke test skipped")
	}
	ctx, err := CreateSmokeContext()
	if err != nil {
		t.Fatal(err)
	}
	defer CleanupSmokeContext(ctx)
	if _, err := WriteAnthropicConfig(&ctx, apiKey); err != nil {
		t.Fatal(err)
	}

	const port = "18321"
	baseURL := "http://127.0.0.1:" + port
	proc, err := SpawnServe(ctx, []string{"--port", port, "--config", ctx.ConfigPath}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ShutdownServe(proc, baseURL) })

	if _, err := WaitForPattern(proc, "Server started", 30*time.Second); err != nil {
		t.Fatal(err)
	}

	payload, _ := json.Marshal(map[string]any{
		"message": "Reply with exactly the word 'hello' and nothing else.",
	})
	res, err := http.Post(baseURL+"/message", "application/json", bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("POST /message status = %d, want 200", res.StatusCode)
	}

	state, err := PollUntilIdle(baseURL, 60*time.Second, time.Second)
	if err != nil {
		t.Fatal(err)
	}

	assistantItems := []map[string]any{}
	session, _ := state["session"].(map[string]any)
	history, _ := session["history"].([]any)
	for _, raw := range history {
		item, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		message, ok := item["message"].(map[string]any)
		if ok && message["role"] == "assistant" {
			assistantItems = append(assistantItems, message)
		}
	}
	if len(assistantItems) == 0 {
		t.Fatal("no assistant message in /state history")
	}
	last := assistantItems[len(assistantItems)-1]
	content := ""
	switch value := last["content"].(type) {
	case string:
		content = value
	case []any:
		var parts strings.Builder
		for _, raw := range value {
			part, ok := raw.(map[string]any)
			if ok && part["type"] == "text" {
				if text, ok := part["text"].(string); ok {
					parts.WriteString(text)
				}
			}
		}
		content = parts.String()
	}
	if !strings.Contains(strings.ToLower(content), "hello") {
		t.Errorf("assistant content = %q, want it to contain hello", content)
	}

	exitRes, err := http.Post(baseURL+"/exit", "application/json", bytes.NewReader([]byte("{}")))
	if err != nil {
		t.Fatal(err)
	}
	exitRes.Body.Close()
	if exitRes.StatusCode != http.StatusOK {
		t.Errorf("POST /exit status = %d, want 200", exitRes.StatusCode)
	}
}
