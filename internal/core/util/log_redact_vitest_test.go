// 日志脱敏测试：凭据文本、敏感键递归遮盖与写入文件后的内容检查。
// 来源：core/util/log.redact.vitest.ts
package util

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLogRedactionText(t *testing.T) {
	t.Run("masks credential-shaped text but keeps ordinary content", func(t *testing.T) {
		text := RedactSensitiveText("Authorization: Bearer abcdefgh1234; key sk-live-abcdefgh; model gpt-4")
		if !strings.Contains(text, "Authorization: Bearer [REDACTED]") {
			t.Errorf("bearer not redacted: %q", text)
		}
		if !strings.Contains(text, "[REDACTED]") {
			t.Errorf("missing redaction marker: %q", text)
		}
		if !strings.Contains(text, "model gpt-4") {
			t.Errorf("ordinary content lost: %q", text)
		}
		if strings.Contains(text, "sk-live-abcdefgh") {
			t.Errorf("sk key leaked: %q", text)
		}
	})

	t.Run("keeps ordinary prose while masking header-shaped tokens", func(t *testing.T) {
		if got := RedactSensitiveText("Basic usage of the tool"); got != "Basic usage of the tool" {
			t.Errorf("ordinary Basic got redacted: %q", got)
		}
		if got := RedactSensitiveText("task-list-abcdefgh"); got != "task-list-abcdefgh" {
			t.Errorf("ordinary token got redacted: %q", got)
		}
		if got := RedactSensitiveText("Token 1234567890abcdef"); got != "Token [REDACTED]" {
			t.Errorf("Token header = %q, want Token [REDACTED]", got)
		}
		if got := RedactSensitiveText("Basic dXNlcjpwYXNzMTIzNA=="); got != "Basic [REDACTED]" {
			t.Errorf("Basic header = %q, want Basic [REDACTED]", got)
		}
	})
}

func TestLogRedactionValues(t *testing.T) {
	input := map[string]any{
		"apiKey":  "secret",
		"nested":  map[string]any{"password": "pw", "name": "ok", "token": "t"},
		"headers": map[string]any{"Authorization": "Bearer xyz"},
		"list":    []any{"sk-live-abcdefgh", "plain"},
	}
	redacted, ok := RedactSensitiveValue(input).(map[string]any)
	if !ok {
		t.Fatalf("expected map, got %T", RedactSensitiveValue(input))
	}
	if redacted["apiKey"] != "[REDACTED]" {
		t.Errorf("apiKey = %v", redacted["apiKey"])
	}
	nested := redacted["nested"].(map[string]any)
	if nested["password"] != "[REDACTED]" || nested["token"] != "[REDACTED]" || nested["name"] != "ok" {
		t.Errorf("nested = %#v", nested)
	}
	headers := redacted["headers"].(map[string]any)
	if headers["Authorization"] != "[REDACTED]" {
		t.Errorf("headers = %#v", headers)
	}
	list := redacted["list"].([]any)
	if list[0] != "[REDACTED]" || list[1] != "plain" {
		t.Errorf("list = %#v", list)
	}
}

func TestLogRedactionWritesRedactedFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", home)

	logger := NewSessionLogger()
	logger.Info("request with Bearer abcdefgh1234", map[string]any{
		"apiKey": "top-secret-key",
		"url":    "https://example.test/v1?api_key=query-secret&model=x",
	})
	logFile := filepath.Join(home, "logs", "tnt.log")
	deadline := time.Now().Add(2 * time.Second)
	for {
		if _, err := os.Stat(logFile); err == nil {
			break
		}
		if time.Now().After(deadline) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	logger.Close()

	contents, err := os.ReadFile(logFile)
	if err != nil {
		t.Fatalf("read log: %v", err)
	}
	text := string(contents)
	for _, secret := range []string{"top-secret-key", "query-secret", "abcdefgh1234"} {
		if strings.Contains(text, secret) {
			t.Errorf("log leaked %q: %s", secret, text)
		}
	}
	if !strings.Contains(text, "[REDACTED]") {
		t.Errorf("log missing [REDACTED]: %s", text)
	}
}
