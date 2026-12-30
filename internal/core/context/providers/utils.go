// 上下文提供者共用常量与小工具：指令基项、目录遍历、HTTP fetch 适配。
//
// 来源：core/context/providers/utils.ts
package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// InstructionsBaseItem 是所有检索类提供者共用的指令占位条目（内容由调用方填充）。
var InstructionsBaseItem = core.ContextItem{
	Name:        "Instructions",
	Description: "Instructions",
	Content:     "",
	Hidden:      true,
}

// walkOptions 是目录遍历选项（对应 walkDir 的 WalkerOptions 子集）。
type walkOptions struct {
	include string // ""/"files" 仅文件，"dirs" 仅目录，"both" 两者
	source  string
}

// walkDirHook 允许测试替换目录遍历（与 TS 测试 mock walkDir 对应）。
//
// shortcut: core/indexing/walkDir.ts（batch 12）未落盘，这里用 IDE.ListDir 递归实现，
// 不解析 .tntignore/.gitignore（仅跳过常见构建目录）；落盘后改为调用 indexing 包。
var walkDirHook = walkDirDefault

var walkIgnoredDirs = map[string]struct{}{
	".git": {}, "node_modules": {}, ".venv": {}, "venv": {}, "dist": {}, "build": {},
	"out": {}, "target": {}, ".next": {}, ".cache": {}, ".vscode": {}, ".idea": {},
	"__pycache__": {}, ".tnt": {},
}

func walkDirDefault(ctx context.Context, ide core.IDE, dir string, options *walkOptions) ([]string, error) {
	include := ""
	if options != nil {
		include = options.include
	}
	exists, err := ide.FileExists(ctx, dir)
	if err != nil {
		return nil, err
	}
	if !exists {
		return []string{}, nil
	}
	var out []string
	var visit func(current string) error
	visit = func(current string) error {
		entries, err := ide.ListDir(ctx, current)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if len(entry) < 2 {
				continue
			}
			name, ok := entry[0].(string)
			if !ok {
				continue
			}
			child := util.JoinPathsToURI(current, name)
			if walkEntryIsDir(entry[1]) {
				if _, skip := walkIgnoredDirs[name]; skip {
					continue
				}
				if include == "dirs" || include == "both" {
					out = append(out, child)
				}
				if err := visit(child); err != nil {
					return err
				}
				continue
			}
			if include == "" || include == "files" || include == "both" {
				out = append(out, child)
			}
		}
		return nil
	}
	if err := visit(dir); err != nil {
		return nil, err
	}
	return out, nil
}

func walkEntryIsDir(value any) bool {
	switch typed := value.(type) {
	case int:
		return typed == int(core.FileTypeDirectory)
	case int64:
		return int(typed) == int(core.FileTypeDirectory)
	case core.FileType:
		return typed == core.FileTypeDirectory
	case float64:
		return int(typed) == int(core.FileTypeDirectory)
	default:
		return false
	}
}

// walkDir 遍历单个目录，返回 URI 列表。
func walkDir(ctx context.Context, ide core.IDE, dir string, options *walkOptions) ([]string, error) {
	return walkDirHook(ctx, ide, dir, options)
}

// walkDirs 依次遍历多个目录并拼接结果（顺序与 TS 的 Promise.all(...).flat() 相同）。
func walkDirs(ctx context.Context, ide core.IDE, options *walkOptions, dirs []string) ([]string, error) {
	result := []string{}
	for _, dir := range dirs {
		uris, err := walkDir(ctx, ide, dir, options)
		if err != nil {
			return nil, err
		}
		result = append(result, uris...)
	}
	return result, nil
}

// fetchResult 是 FetchFunction 或标准库客户端返回的最小响应视图。
type fetchResult struct {
	OK         bool
	Status     int
	StatusText string
	Text       string
	JSON       any
}

// decodeJSON 把响应解析到目标结构；优先使用已解析的 JSON，否则解析 Text。
func (r fetchResult) decodeJSON(target any) error {
	if r.JSON != nil {
		encoded, err := json.Marshal(r.JSON)
		if err != nil {
			return err
		}
		return json.Unmarshal(encoded, target)
	}
	return json.Unmarshal([]byte(r.Text), target)
}

// doFetch 发起 HTTP 请求：优先使用注入的 FetchFunction（沿用 TS 的 fetch 注入），
// 未注入时用标准库客户端。init 形如 {"method","headers","body"}。
func doFetch(ctx context.Context, fetch core.FetchFunction, target, method string, headers map[string]string, body []byte) (fetchResult, error) {
	if fetch != nil {
		init := map[string]any{"method": method, "headers": headers}
		if body != nil {
			init["body"] = string(body)
		}
		raw, err := fetch(target, init)
		if err != nil {
			return fetchResult{}, err
		}
		return normalizeFetchResult(raw)
	}
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	request, err := http.NewRequestWithContext(ctx, method, target, reader)
	if err != nil {
		return fetchResult{}, err
	}
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return fetchResult{}, err
	}
	defer response.Body.Close()
	payload, err := io.ReadAll(response.Body)
	if err != nil {
		return fetchResult{}, err
	}
	return fetchResult{
		OK:         response.StatusCode >= 200 && response.StatusCode < 300,
		Status:     response.StatusCode,
		StatusText: http.StatusText(response.StatusCode),
		Text:       string(payload),
	}, nil
}

// normalizeFetchResult 把注入 fetch 返回的多种形态统一为 fetchResult：
// *http.Response、TS 风格 {ok,status,statusText,text,json} map、字符串或任意 JSON 值。
func normalizeFetchResult(raw any) (fetchResult, error) {
	switch value := raw.(type) {
	case *http.Response:
		if value == nil {
			return fetchResult{}, nil
		}
		defer value.Body.Close()
		payload, err := io.ReadAll(value.Body)
		if err != nil {
			return fetchResult{}, err
		}
		statusText := value.Status
		if statusText == "" {
			statusText = http.StatusText(value.StatusCode)
		}
		return fetchResult{
			OK:         value.StatusCode >= 200 && value.StatusCode < 300,
			Status:     value.StatusCode,
			StatusText: statusText,
			Text:       string(payload),
		}, nil
	case map[string]any:
		result := fetchResult{OK: true, Status: 200}
		if ok, exists := value["ok"].(bool); exists {
			result.OK = ok
		}
		if status, ok := providerToInt(value["status"]); ok {
			result.Status = status
		}
		if statusText, ok := value["statusText"].(string); ok {
			result.StatusText = statusText
		}
		if text, ok := value["text"].(string); ok {
			result.Text = text
			return result, nil
		}
		if jsonValue, exists := value["json"]; exists {
			result.JSON = jsonValue
			encoded, _ := json.Marshal(jsonValue)
			result.Text = string(encoded)
			return result, nil
		}
		if body, ok := value["body"].(string); ok {
			result.Text = body
			return result, nil
		}
		result.JSON = value
		encoded, _ := json.Marshal(value)
		result.Text = string(encoded)
		return result, nil
	case string:
		return fetchResult{OK: true, Status: 200, Text: value}, nil
	default:
		encoded, _ := json.Marshal(value)
		return fetchResult{OK: true, Status: 200, JSON: value, Text: string(encoded)}, nil
	}
}

// providerStringOption 读取字符串选项；缺失或类型不符返回默认值。
func providerStringOption(options map[string]any, key, fallback string) string {
	if options != nil {
		if value, ok := options[key].(string); ok {
			return value
		}
	}
	return fallback
}

// providerBoolOption 读取布尔选项；缺失返回默认值。
func providerBoolOption(options map[string]any, key string, fallback bool) bool {
	if options != nil {
		if value, ok := options[key].(bool); ok {
			return value
		}
	}
	return fallback
}

// providerNumberOption 读取数值选项；缺失返回默认值。
func providerNumberOption(options map[string]any, key string, fallback float64) float64 {
	if options != nil {
		if value, ok := providerToInt(options[key]); ok {
			return float64(value)
		}
		switch typed := options[key].(type) {
		case float64:
			return typed
		case int:
			return float64(typed)
		}
	}
	return fallback
}

// isLocalhostHost 判断主机名是否指向本机（对应 is-localhost-ip 的常见分支）。
func isLocalhostHost(hostname string) bool {
	host := strings.ToLower(strings.Trim(hostname, "[]"))
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	return host == "127.0.0.1" || host == "::1" || host == "0.0.0.0"
}
