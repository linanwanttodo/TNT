// 请求日志脱敏测试：敏感头、URL 查询参数与请求体字段。
//
// 来源：packages/fetch/src/fetch.redact.test.ts
package fetch

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestFetchRequestLoggingRedaction(t *testing.T) {
	t.Run("masks credential headers but keeps ordinary headers", func(t *testing.T) {
		masked := MaskSensitiveHeaders(map[string]string{
			"Authorization": "Bearer sk-secret-value",
			"x-api-key":     "key-123",
			"Cookie":        "session=abc",
			"Content-Type":  "application/json",
		})
		want := map[string]string{
			"Authorization": "[REDACTED]",
			"x-api-key":     "[REDACTED]",
			"Cookie":        "[REDACTED]",
			"Content-Type":  "application/json",
		}
		if len(masked) != len(want) {
			t.Fatalf("got %v", masked)
		}
		for k, v := range want {
			if masked[k] != v {
				t.Errorf("%s = %q, want %q", k, masked[k], v)
			}
		}
	})

	t.Run("masks credential query parameters in URLs", func(t *testing.T) {
		masked := MaskSensitiveURL("https://example.test/v1?api_key=secret-1&model=test&token=secret-2")
		if strings.Contains(masked, "secret-1") || strings.Contains(masked, "secret-2") {
			t.Errorf("secrets leaked: %s", masked)
		}
		if !strings.Contains(masked, "model=test") {
			t.Errorf("model param missing: %s", masked)
		}
	})

	t.Run("masks credential fields in request bodies", func(t *testing.T) {
		body, _ := json.Marshal(map[string]string{"api_key": "secret-1", "model": "x"})
		masked := MaskSensitiveBody(string(body))
		if !strings.Contains(masked, `"api_key":"[REDACTED]"`) {
			t.Errorf("api_key not masked: %s", masked)
		}
		if !strings.Contains(masked, `"model":"x"`) {
			t.Errorf("model lost: %s", masked)
		}
		if strings.Contains(MaskSensitiveBody("token=secret-2&model=x"), "secret-2") {
			t.Error("form token leaked")
		}
	})
}
