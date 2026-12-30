// ReverseMessageIde：把 webview/core 发来的 IDE 消息转发给本进程的 IDE 实现。
// 来源：core/protocol/messenger/reverseMessageIde.ts
package messenger

import (
	"encoding/json"

	corepkg "github.com/linanwanttodo/TNT/internal/core"
)

// IdeLike 是 ReverseMessageIde 需要的 IDE 能力集（与 TS 的 IDE 接口对应）。
type IdeLike interface {
	GetFileStats(files []string) (corepkg.FileStatsMap, error)
	GetGitRootPath(dir string) (string, error)
	ListDir(dir string) ([][2]any, error)
	ShowToast(params ...any) (any, error)
	GetRepoName(dir string) (string, error)
	GetDebugLocals(threadIndex int) (string, error)
	GetTopLevelCallStackSources(threadIndex, stackDepth int) ([]string, error)
	GetAvailableThreads() ([]corepkg.Thread, error)
	GetTags(artifactId string) ([]corepkg.IndexTag, error)
	GetIdeInfo() (corepkg.IdeInfo, error)
	ReadRangeInFile(filepath string, rng corepkg.Range) (string, error)
	IsTelemetryEnabled() (bool, error)
	GetUniqueID() (string, error)
	GetIdeSettings() (corepkg.IdeSettings, error)
	GetDiff(includeUnstaged bool) (any, error)
	GetTerminalContents() (string, error)
	GetWorkspaceDirs() ([]string, error)
	ShowLines(fileURI string, startLine, endLine int) error
	WriteFile(fileURI, contents string) error
	FileExists(fileURI string) (bool, error)
	ShowVirtualFile(title, contents string) error
	OpenFile(fileURI string) error
	RunCommand(command string, options *corepkg.TerminalOptions) error
	SaveFile(fileURI string) error
	ReadFile(fileURI string) (string, error)
	GetOpenFiles() ([]string, error)
	GetCurrentFile() (*corepkg.CurrentFile, error)
	GetPinnedFiles() ([]string, error)
	GetSearchResults(query string, maxResults *int) (string, error)
	GetFileResults(pattern string, maxResults *int) ([]string, error)
	GetProblems(fileURI string) ([]corepkg.Problem, error)
	Subprocess(command, cwd string) ([2]string, error)
	GetBranch(dir string) (string, error)
}

// OnHandler 注册入站消息处理器。
type OnHandler func(messageType string, handler Handler)

// ReverseMessageIde 把 IDE 消息转成本地 IDE 调用。
type ReverseMessageIde struct {
	on  OnHandler
	ide IdeLike
}

// NewReverseMessageIde 创建反向 IDE 消息适配器并注册全部监听。
func NewReverseMessageIde(on OnHandler, ide IdeLike) *ReverseMessageIde {
	r := &ReverseMessageIde{on: on, ide: ide}
	r.initializeListeners()
	return r
}

func (r *ReverseMessageIde) handle(messageType string, fn func(data any) (any, error)) {
	r.on(messageType, func(msg Message) (any, error) {
		return fn(msg.Data)
	})
}

func asMap(data any) map[string]any {
	if m, ok := data.(map[string]any); ok {
		return m
	}
	b, err := json.Marshal(data)
	if err != nil {
		return map[string]any{}
	}
	out := map[string]any{}
	if err := json.Unmarshal(b, &out); err != nil {
		return map[string]any{}
	}
	return out
}

func decodeInto(data any, out any) {
	if data == nil {
		return
	}
	b, err := json.Marshal(data)
	if err != nil {
		return
	}
	_ = json.Unmarshal(b, out)
}

func asStringValue(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func asIntValue(v any) int {
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(n)
	case json.Number:
		i, _ := n.Int64()
		return int(i)
	}
	return 0
}

func asIntPtr(v any) *int {
	if v == nil {
		return nil
	}
	n := asIntValue(v)
	return &n
}

func asBoolValue(v any) bool {
	if b, ok := v.(bool); ok {
		return b
	}
	return false
}

func asStringSlice(v any) []string {
	switch s := v.(type) {
	case []string:
		return s
	case []any:
		out := make([]string, 0, len(s))
		for _, item := range s {
			out = append(out, asStringValue(item))
		}
		return out
	}
	return nil
}

func (r *ReverseMessageIde) initializeListeners() {
	r.handle("getFileStats", func(data any) (any, error) {
		m := asMap(data)
		return r.ide.GetFileStats(asStringSlice(m["files"]))
	})
	r.handle("getGitRootPath", func(data any) (any, error) {
		return r.ide.GetGitRootPath(asStringValue(asMap(data)["dir"]))
	})
	r.handle("listDir", func(data any) (any, error) {
		return r.ide.ListDir(asStringValue(asMap(data)["dir"]))
	})
	r.handle("showToast", func(data any) (any, error) {
		return r.ide.ShowToast(asAnySlice(data)...)
	})
	r.handle("getRepoName", func(data any) (any, error) {
		return r.ide.GetRepoName(asStringValue(asMap(data)["dir"]))
	})
	r.handle("getDebugLocals", func(data any) (any, error) {
		return r.ide.GetDebugLocals(asIntValue(asMap(data)["threadIndex"]))
	})
	r.handle("getTopLevelCallStackSources", func(data any) (any, error) {
		m := asMap(data)
		return r.ide.GetTopLevelCallStackSources(asIntValue(m["threadIndex"]), asIntValue(m["stackDepth"]))
	})
	r.handle("getAvailableThreads", func(data any) (any, error) {
		return r.ide.GetAvailableThreads()
	})
	r.handle("getTags", func(data any) (any, error) {
		return r.ide.GetTags(asStringValue(data))
	})
	r.handle("getIdeInfo", func(data any) (any, error) {
		return r.ide.GetIdeInfo()
	})
	r.handle("readRangeInFile", func(data any) (any, error) {
		m := asMap(data)
		var rng corepkg.Range
		decodeInto(m["range"], &rng)
		return r.ide.ReadRangeInFile(asStringValue(m["filepath"]), rng)
	})
	r.handle("isTelemetryEnabled", func(data any) (any, error) {
		return r.ide.IsTelemetryEnabled()
	})
	r.handle("getUniqueId", func(data any) (any, error) {
		return r.ide.GetUniqueID()
	})
	r.handle("getIdeSettings", func(data any) (any, error) {
		return r.ide.GetIdeSettings()
	})
	r.handle("getDiff", func(data any) (any, error) {
		return r.ide.GetDiff(asBoolValue(asMap(data)["includeUnstaged"]))
	})
	r.handle("getTerminalContents", func(data any) (any, error) {
		return r.ide.GetTerminalContents()
	})
	r.handle("getWorkspaceDirs", func(data any) (any, error) {
		return r.ide.GetWorkspaceDirs()
	})
	r.handle("showLines", func(data any) (any, error) {
		m := asMap(data)
		return nil, r.ide.ShowLines(asStringValue(m["filepath"]), asIntValue(m["startLine"]), asIntValue(m["endLine"]))
	})
	r.handle("writeFile", func(data any) (any, error) {
		m := asMap(data)
		return nil, r.ide.WriteFile(asStringValue(m["path"]), asStringValue(m["contents"]))
	})
	r.handle("fileExists", func(data any) (any, error) {
		return r.ide.FileExists(asStringValue(asMap(data)["filepath"]))
	})
	r.handle("showVirtualFile", func(data any) (any, error) {
		m := asMap(data)
		return nil, r.ide.ShowVirtualFile(asStringValue(m["name"]), asStringValue(m["content"]))
	})
	r.handle("openFile", func(data any) (any, error) {
		return nil, r.ide.OpenFile(asStringValue(asMap(data)["path"]))
	})
	r.handle("runCommand", func(data any) (any, error) {
		return nil, r.ide.RunCommand(asStringValue(asMap(data)["command"]), nil)
	})
	r.handle("saveFile", func(data any) (any, error) {
		return nil, r.ide.SaveFile(asStringValue(asMap(data)["filepath"]))
	})
	r.handle("readFile", func(data any) (any, error) {
		return r.ide.ReadFile(asStringValue(asMap(data)["filepath"]))
	})
	r.handle("getOpenFiles", func(data any) (any, error) {
		return r.ide.GetOpenFiles()
	})
	r.handle("getCurrentFile", func(data any) (any, error) {
		return r.ide.GetCurrentFile()
	})
	r.handle("getPinnedFiles", func(data any) (any, error) {
		return r.ide.GetPinnedFiles()
	})
	r.handle("getSearchResults", func(data any) (any, error) {
		m := asMap(data)
		return r.ide.GetSearchResults(asStringValue(m["query"]), asIntPtr(m["maxResults"]))
	})
	r.handle("getFileResults", func(data any) (any, error) {
		m := asMap(data)
		return r.ide.GetFileResults(asStringValue(m["pattern"]), asIntPtr(m["maxResults"]))
	})
	r.handle("getProblems", func(data any) (any, error) {
		return r.ide.GetProblems(asStringValue(asMap(data)["filepath"]))
	})
	r.handle("subprocess", func(data any) (any, error) {
		m := asMap(data)
		return r.ide.Subprocess(asStringValue(m["command"]), asStringValue(m["cwd"]))
	})
	r.handle("getBranch", func(data any) (any, error) {
		return r.ide.GetBranch(asStringValue(asMap(data)["dir"]))
	})
}

func asAnySlice(v any) []any {
	if v == nil {
		return nil
	}
	if s, ok := v.([]any); ok {
		return s
	}
	if s, ok := v.([]string); ok {
		out := make([]any, len(s))
		for i, item := range s {
			out[i] = item
		}
		return out
	}
	return []any{v}
}
