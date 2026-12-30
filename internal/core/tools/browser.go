// 文件用途：Browser 工具：通过用户已启动的浏览器调试端口执行 navigate / snapshot /
// click / type / screenshot。
//
// 来源：core/tools/browser.ts
package tools

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

const (
	browserMaxTextChars = 8_000
	browserMaxLinks     = 25
)

// BrowserActionArgs 是 Browser 工具的参数。
type BrowserActionArgs struct {
	Action   string
	URL      string
	Selector string
	Text     *string
	Submit   bool
	Filepath string
}

type browserPageState struct {
	Title string `json:"title"`
	URL   string `json:"url"`
	Text  string `json:"text"`
	Links []struct {
		Text string `json:"text"`
		Href string `json:"href"`
	} `json:"links"`
}

const browserSnapshotScript = `(() => ({
  title: document.title,
  url: location.href,
  text: (document.body?.innerText ?? "").slice(0, 8000),
  links: [...document.querySelectorAll("a[href]")].slice(0, 50).map((a) => ({
    text: (a.innerText ?? "").trim().slice(0, 120),
    href: a.href,
  })),
}))()`

func browserRequireText(value string, field string) (string, error) {
	if strings.TrimSpace(value) == "" {
		return "", util.NewTntError(util.TntErrorReasonUnspecified, fmt.Sprintf("Browser %s is required for this action.", field))
	}
	return value, nil
}

func browserEvaluate(client BrowserClient, expression string) (any, error) {
	response, err := client.Send("Runtime.evaluate", map[string]any{
		"expression":    expression,
		"returnByValue": true,
		"awaitPromise":  true,
	})
	if err != nil {
		return nil, err
	}
	record, ok := response.(map[string]any)
	if !ok {
		return nil, nil
	}
	result, ok := record["result"].(map[string]any)
	if !ok {
		return nil, nil
	}
	return result["value"], nil
}

func browserDecodePageState(value any) *browserPageState {
	if value == nil {
		return nil
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil
	}
	state := &browserPageState{}
	if json.Unmarshal(encoded, state) != nil {
		return nil
	}
	return state
}

func browserFormatSnapshot(state *browserPageState) string {
	if state == nil {
		return "The page returned no snapshot."
	}
	text := strings.TrimSpace(state.Text)
	links := make([]string, 0, browserMaxLinks)
	for _, link := range state.Links {
		if link.Href == "" {
			continue
		}
		if len(links) >= browserMaxLinks {
			break
		}
		label := link.Text
		if label == "" {
			label = "(no text)"
		}
		links = append(links, fmt.Sprintf("%d. %s %s", len(links)+1, label, link.Href))
	}
	title := state.Title
	if title == "" {
		title = "(no title)"
	}
	pageURL := state.URL
	if pageURL == "" {
		pageURL = "unknown"
	}
	if text == "" {
		text = "(the page has no visible text)"
	}
	lines := []string{"Page: " + title, "URL: " + pageURL, "", text}
	if len(links) > 0 {
		lines = append(lines, "", "Links:")
		lines = append(lines, links...)
	}
	return strings.Join(lines, "\n")
}

func browserPressEnter(client BrowserClient) error {
	key := map[string]any{
		"key":                   "Enter",
		"code":                  "Enter",
		"windowsVirtualKeyCode": 13,
		"nativeVirtualKeyCode":  13,
	}
	down := map[string]any{"type": "keyDown"}
	for k, v := range key {
		down[k] = v
	}
	if _, err := client.Send("Input.dispatchKeyEvent", down); err != nil {
		return err
	}
	up := map[string]any{"type": "keyUp"}
	for k, v := range key {
		up[k] = v
	}
	_, err := client.Send("Input.dispatchKeyEvent", up)
	return err
}

func browserSaveScreenshot(client BrowserClient, filepathInput string) (string, error) {
	absolute := resolveWithinWorkspace(filepathInput)
	if absolute == nil || !isWithinWorkspace(*absolute, "") {
		return "", util.NewTntError(util.TntErrorReasonUnspecified, fmt.Sprintf("Screenshots must be written inside the workspace: %s", filepathInput))
	}
	target := *absolute
	if !strings.HasSuffix(strings.ToLower(target), ".png") {
		return "", util.NewTntError(util.TntErrorReasonUnspecified, "A screenshot filepath must end in .png.")
	}
	response, err := client.Send("Page.captureScreenshot", map[string]any{"format": "png"})
	if err != nil {
		return "", err
	}
	record, _ := response.(map[string]any)
	data, _ := record["data"].(string)
	if data == "" {
		return "", util.NewTntError(util.TntErrorReasonUnspecified, "The browser returned no screenshot data.")
	}
	decoded, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(target, decoded, 0o644); err != nil {
		return "", err
	}
	relative, err := filepath.Rel(workspaceRoot(), target)
	if err != nil {
		relative = target
	}
	return fmt.Sprintf("Saved a screenshot to %s.", relative), nil
}

// ExecuteBrowserAction 执行一个浏览器动作；独立成函数以便测试用假客户端驱动。
func ExecuteBrowserAction(client BrowserClient, args BrowserActionArgs) (string, error) {
	switch args.Action {
	case "navigate":
		target, err := browserRequireText(args.URL, "url")
		if err != nil {
			return "", err
		}
		parsed, parseErr := url.Parse(target)
		if parseErr != nil || parsed.Scheme == "" {
			return "", util.NewTntError(util.TntErrorReasonUnspecified, fmt.Sprintf("Not a URL: %s", target))
		}
		if parsed.Scheme != "http" && parsed.Scheme != "https" {
			return "", util.NewTntError(util.TntErrorReasonUnspecified, "The browser tool navigates to http or https URLs only.")
		}
		if parsed.Path == "" {
			parsed.Path = "/"
		}
		if _, err := client.Send("Page.navigate", map[string]any{"url": parsed.String()}); err != nil {
			return "", err
		}
		value, err := browserEvaluate(client, browserSnapshotScript)
		if err != nil {
			return "", err
		}
		state := browserDecodePageState(value)
		landed := parsed.String()
		title := "no title"
		if state != nil {
			if state.URL != "" {
				landed = state.URL
			}
			if state.Title != "" {
				title = state.Title
			}
		}
		return fmt.Sprintf("Navigated to %s (%s).", landed, title), nil
	case "snapshot":
		value, err := browserEvaluate(client, browserSnapshotScript)
		if err != nil {
			return "", err
		}
		return browserFormatSnapshot(browserDecodePageState(value)), nil
	case "click":
		selector, err := browserRequireText(args.Selector, "selector")
		if err != nil {
			return "", err
		}
		encodedSelector, _ := json.Marshal(selector)
		script := fmt.Sprintf(`(() => {
          const el = document.querySelector(%s);
          if (!el) return { found: false };
          el.scrollIntoView({ block: "center" });
          el.click();
          return { found: true, text: (el.innerText ?? "").trim().slice(0, 120) };
        })()`, encodedSelector)
		value, err := browserEvaluate(client, script)
		if err != nil {
			return "", err
		}
		record, _ := value.(map[string]any)
		found, _ := record["found"].(bool)
		if !found {
			return "", util.NewTntError(util.TntErrorReasonUnspecified, fmt.Sprintf("No element matches %s.", selector))
		}
		text, _ := record["text"].(string)
		if text != "" {
			return fmt.Sprintf("Clicked %s (%s).", selector, text), nil
		}
		return fmt.Sprintf("Clicked %s.", selector), nil
	case "type":
		if args.Text == nil {
			return "", util.NewTntError(util.TntErrorReasonUnspecified, "Browser text is required for a type action.")
		}
		text := *args.Text
		if args.Selector != "" {
			encodedSelector, _ := json.Marshal(args.Selector)
			script := fmt.Sprintf(`(() => {
            const el = document.querySelector(%s);
            if (!el) return false;
            el.focus();
            if (typeof el.select === "function") el.select();
            return true;
          })()`, encodedSelector)
			value, err := browserEvaluate(client, script)
			if err != nil {
				return "", err
			}
			focused, _ := value.(bool)
			if !focused {
				return "", util.NewTntError(util.TntErrorReasonUnspecified, fmt.Sprintf("No element matches %s.", args.Selector))
			}
		}
		if _, err := client.Send("Input.insertText", map[string]any{"text": text}); err != nil {
			return "", err
		}
		if args.Submit {
			if err := browserPressEnter(client); err != nil {
				return "", err
			}
		}
		target := ""
		if args.Selector != "" {
			target = " into " + args.Selector
		}
		submit := ""
		if args.Submit {
			submit = " and pressed Enter"
		}
		return fmt.Sprintf("Typed %d character(s)%s%s.", len([]rune(text)), target, submit), nil
	case "screenshot":
		filepathInput, err := browserRequireText(args.Filepath, "filepath")
		if err != nil {
			return "", err
		}
		return browserSaveScreenshot(client, filepathInput)
	default:
		return "", util.NewTntError(util.TntErrorReasonUnspecified, fmt.Sprintf("Unknown browser action: %s.", args.Action))
	}
}

// BrowserTool 是 Browser 工具定义。
var BrowserTool = &Tool{
	Name:        "Browser",
	DisplayName: "Browser",
	Description: `Drive a browser the user started with a remote debugging port (default http://127.0.0.1:9222, override with TNT_BROWSER_ENDPOINT). Actions: navigate (http/https), snapshot (title, URL, visible text and links), click (CSS selector), type (text, optional selector and submit), screenshot (write a .png inside the workspace).
The browser must already be running and visible; this tool does not launch a hidden one. It reads the page the user has open, so a click or a typed message is a real action on that page.`,
	Parameters: ToolParametersSchema{
		Type:     "object",
		Required: []string{"action"},
		Properties: map[string]ParameterSchema{
			"action": {Type: "string", Description: "navigate, snapshot, click, type or screenshot"},
			"url":    {Type: "string", Description: "The URL to open"},
			"selector": {
				Type:        "string",
				Description: "CSS selector for click or type",
			},
			"text":     {Type: "string", Description: "Text to type"},
			"submit":   {Type: "boolean", Description: "Press Enter after typing"},
			"filepath": {Type: "string", Description: "A .png path inside the workspace for screenshot"},
		},
	},
	Readonly:      false,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilitySelf,
	Preprocess: func(args map[string]any) (PreprocessToolCallResult, error) {
		action, _ := args["action"].(string)
		if action == "" {
			action = "use"
		}
		content := "Will " + action + " the browser"
		if urlText, ok := args["url"].(string); ok && urlText != "" {
			content += ": " + urlText
		}
		return PreprocessToolCallResult{
			Args:    args,
			Preview: []ToolCallPreview{{Type: "text", Content: content}},
		}, nil
	},
	Run: func(args map[string]any, runCtx *ToolRunContext) (ToolRunResult, error) {
		client, err := ConnectBrowser("")
		if err != nil {
			return nil, err
		}
		defer client.Close()
		parsed := BrowserActionArgs{
			Action: browserStringArg(args, "action"),
			URL:    browserStringArg(args, "url"),
		}
		if value, ok := args["selector"]; ok && value != nil {
			parsed.Selector = fmt.Sprint(value)
		}
		if value, ok := args["text"]; ok && value != nil {
			text := fmt.Sprint(value)
			parsed.Text = &text
		}
		if value, ok := args["submit"]; ok && value != nil {
			parsed.Submit, _ = value.(bool)
		}
		if value, ok := args["filepath"]; ok && value != nil {
			parsed.Filepath = fmt.Sprint(value)
		}
		return ExecuteBrowserAction(client, parsed)
	},
}

func browserStringArg(args map[string]any, name string) string {
	if value, ok := args[name].(string); ok {
		return value
	}
	if value, ok := args[name]; ok && value != nil {
		return fmt.Sprint(value)
	}
	return ""
}
