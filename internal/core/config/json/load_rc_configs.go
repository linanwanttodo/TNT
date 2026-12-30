// 读取工作区里的 .tntrc.json（JSONC）覆盖配置。
// 来源：core/config/json/loadRcConfigs.ts
package json

import (
	"context"
	stdjson "encoding/json"
	"fmt"
	"net/url"
	"os"
	"path"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
)

// GetWorkspaceRcConfigs 收集所有工作区目录下的 .tntrc.json 并解析。
// 任何失败都按 TS 的 catch 语义降级为空列表，只打印一条 debug 日志。
func GetWorkspaceRcConfigs(ctx context.Context, ide core.IDE) []core.TntRcJson {
	rcContents, err := readWorkspaceRcContents(ctx, ide)
	if err != nil {
		// console.debug("Failed to load workspace configs: ", e)
		fmt.Fprintf(os.Stderr, "Failed to load workspace configs: %v\n", err)
		return []core.TntRcJson{}
	}
	result := make([]core.TntRcJson, 0, len(rcContents))
	for _, content := range rcContents {
		var rc core.TntRcJson
		if err := stdjson.Unmarshal([]byte(stripJSONC(content)), &rc); err != nil {
			fmt.Fprintf(os.Stderr, "Failed to load workspace configs: %v\n", err)
			return []core.TntRcJson{}
		}
		result = append(result, rc)
	}
	return result
}

func readWorkspaceRcContents(ctx context.Context, ide core.IDE) ([]string, error) {
	workspaces, err := ide.GetWorkspaceDirs(ctx)
	if err != nil {
		return nil, err
	}
	var contents []string
	for _, dir := range workspaces {
		entries, err := ide.ListDir(ctx, dir)
		if err != nil {
			return nil, err
		}
		var rcPaths []string
		for _, entry := range entries {
			if len(entry) < 2 {
				continue
			}
			name, ok := entry[0].(string)
			if !ok {
				continue
			}
			fileType := fileTypeValue(entry[1])
			if (fileType == int(core.FileTypeFile) || fileType == int(core.FileTypeSymbolicLink)) &&
				strings.HasSuffix(name, ".tntrc.json") {
				rcPaths = append(rcPaths, joinPathsToUri(dir, name))
			}
		}
		for _, rcPath := range rcPaths {
			content, err := ide.ReadFile(ctx, rcPath)
			if err != nil {
				return nil, err
			}
			contents = append(contents, content)
		}
	}
	return contents, nil
}

// fileTypeValue 兼容 IDE 适配器返回 int 或 core.FileType 两种情况。
func fileTypeValue(value any) int {
	switch typed := value.(type) {
	case int:
		return typed
	case int64:
		return int(typed)
	case core.FileType:
		return int(typed)
	case float64:
		return int(typed)
	default:
		return int(core.FileTypeUnkown)
	}
}

// pathToUriPathSegment 把 OS 路径片段转成 URI 路径片段（对应 util/uri.ts 同名函数）。
// shortcut: util/uri.ts（02.3）尚未落盘，先内联；落盘后改为调用 util。
func pathToUriPathSegment(raw string) string {
	clean := strings.ReplaceAll(raw, "\\", "/")
	clean = strings.TrimPrefix(clean, "/")
	clean = strings.TrimSuffix(clean, "/")
	parts := strings.Split(clean, "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/")
}

// joinPathsToUri 拼接 URI 路径片段（对应 util/uri.ts 的 joinPathsToUri）。
func joinPathsToUri(uri string, segments ...string) string {
	base := uri
	if !strings.HasSuffix(base, "/") {
		base += "/"
	}
	encoded := make([]string, len(segments))
	for i, segment := range segments {
		encoded[i] = pathToUriPathSegment(segment)
	}
	return uriResolve(base, strings.Join(encoded, "/"))
}

// uriResolve 实现 uri-js 的 URI.resolve 在文件路径场景下的语义。
func uriResolve(base, ref string) string {
	if ref == "" {
		return base
	}
	scheme := ""
	rest := base
	if idx := strings.Index(base, "://"); idx >= 0 {
		scheme = base[:idx+3]
		rest = base[idx+3:]
	}
	if strings.HasPrefix(ref, "/") {
		return scheme + path.Clean(ref)
	}
	dir := rest
	if slash := strings.LastIndex(dir, "/"); slash >= 0 {
		dir = dir[:slash+1]
	} else {
		dir = ""
	}
	joined := path.Clean(dir + ref)
	if strings.HasSuffix(ref, "/") && !strings.HasSuffix(joined, "/") {
		joined += "/"
	}
	return scheme + joined
}

// stripJSONC 去掉 // 与 /* */ 注释以及尾随逗号，保留字符串字面量内容。
// shortcut: comment-json 未引入；只覆盖 JSONC 的注释与尾逗号，字符串转义按 JSON 规则处理。
func stripJSONC(input string) string {
	var out strings.Builder
	out.Grow(len(input))
	inString := false
	escaped := false
	i := 0
	for i < len(input) {
		c := input[i]
		if inString {
			out.WriteByte(c)
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				inString = false
			}
			i++
			continue
		}
		if c == '"' {
			inString = true
			out.WriteByte(c)
			i++
			continue
		}
		if c == '/' && i+1 < len(input) && input[i+1] == '/' {
			for i < len(input) && input[i] != '\n' {
				i++
			}
			continue
		}
		if c == '/' && i+1 < len(input) && input[i+1] == '*' {
			i += 2
			for i+1 < len(input) && !(input[i] == '*' && input[i+1] == '/') {
				i++
			}
			if i+1 < len(input) {
				i += 2
			} else {
				i = len(input)
			}
			continue
		}
		out.WriteByte(c)
		i++
	}
	cleaned := out.String()
	// 去掉对象/数组末尾多余的逗号
	var result strings.Builder
	result.Grow(len(cleaned))
	inString = false
	escaped = false
	for i := 0; i < len(cleaned); i++ {
		c := cleaned[i]
		if inString {
			result.WriteByte(c)
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				inString = false
			}
			continue
		}
		if c == '"' {
			inString = true
			result.WriteByte(c)
			continue
		}
		if c == ',' {
			j := i + 1
			for j < len(cleaned) && (cleaned[j] == ' ' || cleaned[j] == '\t' || cleaned[j] == '\n' || cleaned[j] == '\r') {
				j++
			}
			if j < len(cleaned) && (cleaned[j] == '}' || cleaned[j] == ']') {
				continue
			}
		}
		result.WriteByte(c)
	}
	return result.String()
}
