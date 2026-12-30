// 文件用途：GenerateImage 测试：默认关闭、端点解析、工具面开关、图像生成请求与落盘、失败文案。
//
// 来源：extensions/cli/src/tools/generateImage.test.ts
package tools_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/engine"
	"github.com/linanwanttodo/TNT/internal/core/tools"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

func t247ImageServices() *engine.EngineServices {
	return &engine.EngineServices{
		Model: t247ModelPort{state: engine.ModelState{Model: &utils.ModelConfig{Name: "test-model"}}},
		MCP:   t247McpPort{},
	}
}

type t247McpPort struct{}

func (t247McpPort) RunTool(context.Context, string, map[string]any, string) (any, error) {
	return nil, nil
}
func (t247McpPort) GetState() any { return nil }

func t247Response(status int, body string, headers map[string]string) *http.Response {
	response := &http.Response{
		StatusCode: status,
		Status:     http.StatusText(status),
		Header:     http.Header{},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
	for key, value := range headers {
		response.Header.Set(key, value)
	}
	return response
}

func TestT247ImageGenerationConfiguration(t *testing.T) {
	t.Run("is disabled by default", func(t *testing.T) {
		t.Setenv("TNT_IMAGE_GENERATION", "")
		if tools.IsImageGenerationEnabled() {
			t.Fatal("image generation should be disabled by default")
		}
	})

	t.Run("reuses an OpenAI-compatible chat endpoint and key", func(t *testing.T) {
		endpoint := tools.ResolveImageEndpoint(func(string) string { return "" }, &tools.ImageModelConfig{
			Provider: "openai",
			APIBase:  "https://api.openai.com/v1/",
			APIKey:   "k",
		})
		if endpoint.APIBase != "https://api.openai.com/v1" || endpoint.APIKey != "k" || endpoint.Model != "gpt-image-1" {
			t.Fatalf("endpoint = %#v", endpoint)
		}
	})

	t.Run("keeps an explicit image base's key separate from the chat key", func(t *testing.T) {
		endpoint := tools.ResolveImageEndpoint(func(name string) string {
			if name == "TNT_IMAGE_API_BASE" {
				return "http://localhost:9000/v1/"
			}
			return ""
		}, &tools.ImageModelConfig{
			Provider: "openai",
			APIBase:  "https://api.openai.com/v1",
			APIKey:   "chat-key",
		})
		if endpoint.APIBase != "http://localhost:9000/v1" {
			t.Fatalf("apiBase = %q", endpoint.APIBase)
		}
		if endpoint.APIKey != "" {
			t.Fatalf("apiKey = %q, want empty", endpoint.APIKey)
		}
	})
}

func TestT247GenerateImage(t *testing.T) {
	originalFetch := tools.GenerateImageDeps.FetchFn
	originalModelState := tools.GenerateImageDeps.ModelState
	t.Cleanup(func() {
		tools.GenerateImageDeps.FetchFn = originalFetch
		tools.GenerateImageDeps.ModelState = originalModelState
	})

	t.Run("stays out of the offered tools until the opt-in is set", func(t *testing.T) {
		services := t247ImageServices()
		t.Setenv("TNT_IMAGE_GENERATION", "")
		off := engine.RunWithEngineServicesResult(context.Background(), services, func(ctx context.Context) []string {
			list, err := tools.GetAllAvailableTools(ctx, false, true)
			if err != nil {
				t.Fatalf("GetAllAvailableTools: %v", err)
			}
			names := []string{}
			for _, tool := range list {
				names = append(names, tool.Name)
			}
			return names
		})
		for _, name := range off {
			if name == "GenerateImage" {
				t.Fatalf("GenerateImage offered while disabled: %v", off)
			}
		}
		t.Setenv("TNT_IMAGE_GENERATION", "1")
		on := engine.RunWithEngineServicesResult(context.Background(), services, func(ctx context.Context) []string {
			list, err := tools.GetAllAvailableTools(ctx, false, true)
			if err != nil {
				t.Fatalf("GetAllAvailableTools: %v", err)
			}
			names := []string{}
			for _, tool := range list {
				names = append(names, tool.Name)
			}
			return names
		})
		found := false
		for _, name := range on {
			if name == "GenerateImage" {
				found = true
			}
		}
		if !found {
			t.Fatalf("GenerateImage not offered when enabled: %v", on)
		}
	})

	t.Run("refuses to run while disabled", func(t *testing.T) {
		t.Setenv("TNT_IMAGE_GENERATION", "")
		result, err := tools.GenerateImageTool.Run(map[string]any{"prompt": "a red cube"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(tools.ToolResultContent(result), "disabled") {
			t.Fatalf("result = %q", tools.ToolResultContent(result))
		}
	})

	t.Run("calls the images endpoint and returns the image inline", func(t *testing.T) {
		t.Setenv("TNT_IMAGE_GENERATION", "1")
		t.Setenv("TNT_IMAGE_API_BASE", "https://example.test/v1")
		t.Setenv("TNT_IMAGE_API_KEY", "secret")
		t.Setenv("TNT_IMAGE_MODEL", "dall-e-3")
		png, _ := hexDecode247("89504e470d0a1a0a")
		type call struct {
			url  string
			auth string
			body map[string]any
		}
		calls := []call{}
		tools.GenerateImageDeps.FetchFn = func(ctx context.Context, request *http.Request) (*http.Response, error) {
			raw, _ := io.ReadAll(request.Body)
			var body map[string]any
			_ = json.Unmarshal(raw, &body)
			calls = append(calls, call{url: request.URL.String(), auth: request.Header.Get("Authorization"), body: body})
			payload, _ := json.Marshal(map[string]any{
				"data": []any{map[string]any{"b64_json": base64.StdEncoding.EncodeToString(png)}},
			})
			return t247Response(200, string(payload), map[string]string{"Content-Type": "application/json"}), nil
		}

		result, err := tools.GenerateImageTool.Run(map[string]any{"prompt": "a red cube"}, &tools.ToolRunContext{Signal: context.Background()})
		if err != nil {
			t.Fatal(err)
		}
		if len(calls) != 1 {
			t.Fatalf("calls = %d, want 1", len(calls))
		}
		if calls[0].url != "https://example.test/v1/images/generations" {
			t.Fatalf("url = %q", calls[0].url)
		}
		if calls[0].auth != "Bearer secret" {
			t.Fatalf("auth = %q", calls[0].auth)
		}
		if calls[0].body["model"] != "dall-e-3" || calls[0].body["prompt"] != "a red cube" || calls[0].body["n"] != float64(1) {
			t.Fatalf("body = %#v", calls[0].body)
		}
		structured, ok := result.(tools.ToolResult)
		if !ok {
			t.Fatalf("result type = %T", result)
		}
		if len(structured.Images) != 1 || structured.Images[0].MimeType != "image/png" || structured.Images[0].Data != base64.StdEncoding.EncodeToString(png) {
			t.Fatalf("images = %#v", structured.Images)
		}
	})

	t.Run("downloads a url response and writes the requested workspace file", func(t *testing.T) {
		t.Setenv("TNT_IMAGE_GENERATION", "1")
		t.Setenv("TNT_IMAGE_API_BASE", "https://example.test/v1")
		dir := t.TempDir()
		t.Chdir(dir)
		png, _ := hexDecode247("89504e470d0a1a0a")
		callCount := 0
		tools.GenerateImageDeps.FetchFn = func(ctx context.Context, request *http.Request) (*http.Response, error) {
			callCount++
			if strings.HasSuffix(request.URL.String(), "/images/generations") {
				payload, _ := json.Marshal(map[string]any{
					"data": []any{map[string]any{"url": "https://cdn.example.test/x.png"}},
				})
				return t247Response(200, string(payload), map[string]string{"Content-Type": "application/json"}), nil
			}
			return t247Response(200, string(png), nil), nil
		}

		result, err := tools.GenerateImageTool.Run(map[string]any{"prompt": "a cat", "filepath": "out/cat.png"}, &tools.ToolRunContext{Signal: context.Background()})
		if err != nil {
			t.Fatal(err)
		}
		if callCount != 2 {
			t.Fatalf("calls = %d, want 2", callCount)
		}
		content := strings.ReplaceAll(tools.ToolResultContent(result), "\\", "/")
		if !strings.Contains(content, "saved to out/cat.png") {
			t.Fatalf("content = %q", content)
		}
		written, err := os.ReadFile(filepath.Join(dir, "out", "cat.png"))
		if err != nil {
			t.Fatal(err)
		}
		if string(written) != string(png) {
			t.Fatalf("written bytes differ")
		}
	})

	t.Run("reports a failed endpoint clearly", func(t *testing.T) {
		t.Setenv("TNT_IMAGE_GENERATION", "1")
		t.Setenv("TNT_IMAGE_API_BASE", "https://example.test/v1")
		tools.GenerateImageDeps.FetchFn = func(ctx context.Context, request *http.Request) (*http.Response, error) {
			return t247Response(404, "model not found", nil), nil
		}
		result, err := tools.GenerateImageTool.Run(map[string]any{"prompt": "a cat"}, &tools.ToolRunContext{Signal: context.Background()})
		if err != nil {
			t.Fatal(err)
		}
		text := tools.ToolResultContent(result)
		if !strings.Contains(text, "image generation failed (404)") || !strings.Contains(text, "model not found") {
			t.Fatalf("result = %q", text)
		}
	})
}

func hexDecode247(text string) ([]byte, error) {
	out := make([]byte, len(text)/2)
	for i := 0; i < len(out); i++ {
		high := hexValue247(text[i*2])
		low := hexValue247(text[i*2+1])
		out[i] = byte(high<<4 | low)
	}
	return out, nil
}

func hexValue247(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	case c >= 'A' && c <= 'F':
		return int(c-'A') + 10
	}
	return 0
}

func t247ModelConfigPtr(name string) *utils.ModelConfig {
	return &utils.ModelConfig{Name: name}
}
