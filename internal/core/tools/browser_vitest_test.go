// 文件用途：Browser 动作层测试（用假客户端驱动，不连接真实浏览器）。
//
// 来源：core/tools/browser.vitest.ts
package tools

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

type browserTestCall struct {
	method string
	params map[string]any
}

type browserTestClient struct {
	calls       []browserTestCall
	evaluations []any
	screenshot  string
}

func (c *browserTestClient) Send(method string, params map[string]any) (any, error) {
	c.calls = append(c.calls, browserTestCall{method: method, params: params})
	if method == "Runtime.evaluate" {
		var value any
		if len(c.evaluations) > 0 {
			value = c.evaluations[0]
			c.evaluations = c.evaluations[1:]
		}
		return map[string]any{"result": map[string]any{"value": value}}, nil
	}
	if method == "Page.captureScreenshot" {
		return map[string]any{"data": c.screenshot}, nil
	}
	return map[string]any{}, nil
}

func TestExecuteBrowserAction(t *testing.T) {
	t.Run("navigates to an http URL and reports where it landed", func(t *testing.T) {
		client := &browserTestClient{
			evaluations: []any{
				map[string]any{"title": "Example", "url": "https://example.com/"},
			},
		}
		result, err := ExecuteBrowserAction(client, BrowserActionArgs{Action: "navigate", URL: "https://example.com"})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(result, "https://example.com/") || !strings.Contains(result, "Example") {
			t.Fatalf("result = %q", result)
		}
		want := browserTestCall{method: "Page.navigate", params: map[string]any{"url": "https://example.com/"}}
		if !reflect.DeepEqual(client.calls[0], want) {
			t.Fatalf("call = %+v", client.calls[0])
		}
	})

	t.Run("refuses a non-http URL", func(t *testing.T) {
		client := &browserTestClient{}
		_, err := ExecuteBrowserAction(client, BrowserActionArgs{Action: "navigate", URL: "file:///etc/passwd"})
		if err == nil || !strings.Contains(err.Error(), "http or https") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("formats the visible text and links of a snapshot", func(t *testing.T) {
		client := &browserTestClient{
			evaluations: []any{
				map[string]any{
					"title": "Docs",
					"url":   "https://example.com/docs",
					"text":  "Hello world",
					"links": []any{map[string]any{"text": "More", "href": "https://example.com/more"}},
				},
			},
		}
		result, err := ExecuteBrowserAction(client, BrowserActionArgs{Action: "snapshot"})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		for _, want := range []string{"Page: Docs", "Hello world", "More https://example.com/more"} {
			if !strings.Contains(result, want) {
				t.Fatalf("result %q missing %q", result, want)
			}
		}
	})

	t.Run("clicks a matching element and refuses a missing one", func(t *testing.T) {
		found := &browserTestClient{
			evaluations: []any{map[string]any{"found": true, "text": "Submit"}},
		}
		result, err := ExecuteBrowserAction(found, BrowserActionArgs{Action: "click", Selector: "#go"})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(result, "Clicked #go (Submit)") {
			t.Fatalf("result = %q", result)
		}
		missing := &browserTestClient{
			evaluations: []any{map[string]any{"found": false}},
		}
		_, err = ExecuteBrowserAction(missing, BrowserActionArgs{Action: "click", Selector: "#gone"})
		if err == nil || !strings.Contains(err.Error(), "No element matches") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("types into the focused element and submits with Enter", func(t *testing.T) {
		client := &browserTestClient{evaluations: []any{true}}
		text := "hello"
		result, err := ExecuteBrowserAction(client, BrowserActionArgs{
			Action:   "type",
			Selector: "input",
			Text:     &text,
			Submit:   true,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(result, "Typed 5 character(s)") {
			t.Fatalf("result = %q", result)
		}
		methods := make([]string, 0, len(client.calls))
		for _, call := range client.calls {
			methods = append(methods, call.method)
		}
		wantMethods := []string{"Runtime.evaluate", "Input.insertText", "Input.dispatchKeyEvent", "Input.dispatchKeyEvent"}
		if !reflect.DeepEqual(methods, wantMethods) {
			t.Fatalf("methods = %v", methods)
		}
		if !reflect.DeepEqual(client.calls[1].params, map[string]any{"text": "hello"}) {
			t.Fatalf("insertText params = %+v", client.calls[1].params)
		}
	})

	t.Run("saves a screenshot inside the workspace and refuses an outside path", func(t *testing.T) {
		workspace := t.TempDir()
		realWorkspace, err := filepath.EvalSymlinks(workspace)
		if err != nil {
			t.Fatalf("eval symlinks: %v", err)
		}
		t.Chdir(realWorkspace)
		client := &browserTestClient{screenshot: base64.StdEncoding.EncodeToString([]byte("png-bytes"))}
		target := filepath.Join(realWorkspace, "shot.png")
		result, err := ExecuteBrowserAction(client, BrowserActionArgs{Action: "screenshot", Filepath: target})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(result, "Saved a screenshot") {
			t.Fatalf("result = %q", result)
		}
		data, err := os.ReadFile(target)
		if err != nil {
			t.Fatalf("read screenshot: %v", err)
		}
		if string(data) != "png-bytes" {
			t.Fatalf("content = %q", data)
		}
		_, err = ExecuteBrowserAction(client, BrowserActionArgs{Action: "screenshot", Filepath: "/tmp/outside.png"})
		if err == nil || !strings.Contains(err.Error(), "inside the workspace") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("refuses an unknown action", func(t *testing.T) {
		_, err := ExecuteBrowserAction(&browserTestClient{}, BrowserActionArgs{Action: "dance"})
		if err == nil || !strings.Contains(err.Error(), "Unknown browser action") {
			t.Fatalf("err = %v", err)
		}
	})
}
