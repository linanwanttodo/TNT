// MessageIde：把 IDE 协议消息请求适配成 IDE 接口调用。
// 来源：core/protocol/messenger/messageIde.ts
package messenger

import (
	"encoding/json"
	"time"

	corepkg "github.com/linanwanttodo/TNT/internal/core"
)

// IdeRequestFunc 向 IDE 发一条协议请求并返回响应数据。
type IdeRequestFunc func(messageType string, data any) (any, error)

// IdeOnFunc 注册监听 IDE 发出的通知消息。
type IdeOnFunc func(messageType string, callback func(data any))

// MessageIde 是经消息通道调用 IDE 的代理实现。
type MessageIde struct {
	request IdeRequestFunc
	on      IdeOnFunc
}

// NewMessageIde 创建 IDE 消息代理。
func NewMessageIde(request IdeRequestFunc, on IdeOnFunc) *MessageIde {
	return &MessageIde{request: request, on: on}
}

func requestAs[T any](ide *MessageIde, messageType string, data any) (T, error) {
	var out T
	raw, err := ide.request(messageType, data)
	if err != nil {
		return out, err
	}
	if raw == nil {
		return out, nil
	}
	if v, ok := raw.(T); ok {
		return v, nil
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal(b, &out); err != nil {
		return out, err
	}
	return out, nil
}

// ReadSecrets 读取密钥。
func (m *MessageIde) ReadSecrets(keys []string) (map[string]string, error) {
	return requestAs[map[string]string](m, "readSecrets", map[string]any{"keys": keys})
}

// WriteSecrets 写入密钥。
func (m *MessageIde) WriteSecrets(secrets map[string]string) error {
	_, err := m.request("writeSecrets", map[string]any{"secrets": secrets})
	return err
}

// FileExists 判断文件是否存在。
func (m *MessageIde) FileExists(fileURI string) (bool, error) {
	return requestAs[bool](m, "fileExists", map[string]any{"filepath": fileURI})
}

// GotoDefinition 跳转定义。
func (m *MessageIde) GotoDefinition(location corepkg.Location) ([]corepkg.RangeInFile, error) {
	return requestAs[[]corepkg.RangeInFile](m, "gotoDefinition", map[string]any{"location": location})
}

// GotoTypeDefinition 跳转类型定义。
func (m *MessageIde) GotoTypeDefinition(location corepkg.Location) ([]corepkg.RangeInFile, error) {
	return requestAs[[]corepkg.RangeInFile](m, "gotoTypeDefinition", map[string]any{"location": location})
}

// GetSignatureHelp 获取签名帮助。
func (m *MessageIde) GetSignatureHelp(location corepkg.Location) (*corepkg.SignatureHelp, error) {
	return requestAs[*corepkg.SignatureHelp](m, "getSignatureHelp", map[string]any{"location": location})
}

// GetReferences 查找引用。
func (m *MessageIde) GetReferences(location corepkg.Location) ([]corepkg.RangeInFile, error) {
	return requestAs[[]corepkg.RangeInFile](m, "getReferences", map[string]any{"location": location})
}

// GetDocumentSymbols 获取文档符号。
func (m *MessageIde) GetDocumentSymbols(textDocumentIdentifier string) ([]corepkg.DocumentSymbol, error) {
	return requestAs[[]corepkg.DocumentSymbol](m, "getDocumentSymbols", map[string]any{"textDocumentIdentifier": textDocumentIdentifier})
}

// OnDidChangeActiveTextEditor 订阅活动编辑器变化。
func (m *MessageIde) OnDidChangeActiveTextEditor(callback func(fileURI string)) {
	if m.on == nil {
		return
	}
	m.on("didChangeActiveTextEditor", func(data any) {
		if record, ok := data.(map[string]any); ok {
			if filepath, ok := record["filepath"].(string); ok {
				callback(filepath)
			}
		}
	})
}

// GetIdeSettings 获取 IDE 设置。
func (m *MessageIde) GetIdeSettings() (corepkg.IdeSettings, error) {
	return requestAs[corepkg.IdeSettings](m, "getIdeSettings", nil)
}

// GetFileStats 获取文件统计。
func (m *MessageIde) GetFileStats(files []string) (corepkg.FileStatsMap, error) {
	return requestAs[corepkg.FileStatsMap](m, "getFileStats", map[string]any{"files": files})
}

// GetGitRootPath 获取 git 根目录。
func (m *MessageIde) GetGitRootPath(dir string) (string, error) {
	return requestAs[string](m, "getGitRootPath", map[string]any{"dir": dir})
}

// ListDir 列出目录。
func (m *MessageIde) ListDir(dir string) ([][2]any, error) {
	return requestAs[[][2]any](m, "listDir", map[string]any{"dir": dir})
}

// ShowToast 弹出 IDE 通知。
func (m *MessageIde) ShowToast(params ...any) (any, error) {
	return m.request("showToast", params)
}

// GetRepoName 获取仓库名。
func (m *MessageIde) GetRepoName(dir string) (string, error) {
	return requestAs[string](m, "getRepoName", map[string]any{"dir": dir})
}

// GetDebugLocals 获取调试局部变量。
func (m *MessageIde) GetDebugLocals(threadIndex int) (string, error) {
	return requestAs[string](m, "getDebugLocals", map[string]any{"threadIndex": threadIndex})
}

// GetTopLevelCallStackSources 获取顶层调用栈源码。
func (m *MessageIde) GetTopLevelCallStackSources(threadIndex, stackDepth int) ([]string, error) {
	return requestAs[[]string](m, "getTopLevelCallStackSources", map[string]any{"threadIndex": threadIndex, "stackDepth": stackDepth})
}

// GetAvailableThreads 获取可用线程。
func (m *MessageIde) GetAvailableThreads() ([]corepkg.Thread, error) {
	return requestAs[[]corepkg.Thread](m, "getAvailableThreads", nil)
}

// GetTags 获取索引标签。
func (m *MessageIde) GetTags(artifactId string) ([]corepkg.IndexTag, error) {
	return requestAs[[]corepkg.IndexTag](m, "getTags", artifactId)
}

// GetIdeInfo 获取 IDE 信息。
func (m *MessageIde) GetIdeInfo() (corepkg.IdeInfo, error) {
	return requestAs[corepkg.IdeInfo](m, "getIdeInfo", nil)
}

// ReadRangeInFile 读取文件范围。
func (m *MessageIde) ReadRangeInFile(filepath string, rng corepkg.Range) (string, error) {
	return requestAs[string](m, "readRangeInFile", map[string]any{"filepath": filepath, "range": rng})
}

// IsTelemetryEnabled 是否启用遥测。
func (m *MessageIde) IsTelemetryEnabled() (bool, error) {
	return requestAs[bool](m, "isTelemetryEnabled", nil)
}

// IsWorkspaceRemote 是否远程工作区。
func (m *MessageIde) IsWorkspaceRemote() (bool, error) {
	return requestAs[bool](m, "isWorkspaceRemote", nil)
}

// GetUniqueID 获取唯一 id。
func (m *MessageIde) GetUniqueID() (string, error) {
	return requestAs[string](m, "getUniqueId", nil)
}

// GetDiff 获取 diff。
func (m *MessageIde) GetDiff(includeUnstaged bool) (any, error) {
	return m.request("getDiff", map[string]any{"includeUnstaged": includeUnstaged})
}

// GetClipboardContent 返回空剪贴板内容与当前时间。
func (m *MessageIde) GetClipboardContent() (corepkg.ClipboardContent, error) {
	return corepkg.ClipboardContent{Text: "", CopiedAt: time.Now().UTC().Format(time.RFC3339Nano)}, nil
}

// GetTerminalContents 获取终端内容。
func (m *MessageIde) GetTerminalContents() (string, error) {
	return requestAs[string](m, "getTerminalContents", nil)
}

// GetWorkspaceDirs 获取工作区目录。
func (m *MessageIde) GetWorkspaceDirs() ([]string, error) {
	return requestAs[[]string](m, "getWorkspaceDirs", nil)
}

// ShowLines 在编辑器中显示行范围。
func (m *MessageIde) ShowLines(fileURI string, startLine, endLine int) error {
	_, err := m.request("showLines", map[string]any{"filepath": fileURI, "startLine": startLine, "endLine": endLine})
	return err
}

// WriteFile 写文件。
func (m *MessageIde) WriteFile(fileURI, contents string) error {
	_, err := m.request("writeFile", map[string]any{"path": fileURI, "contents": contents})
	return err
}

// RemoveFile 删除文件。
func (m *MessageIde) RemoveFile(fileURI string) error {
	_, err := m.request("removeFile", map[string]any{"path": fileURI})
	return err
}

// ShowVirtualFile 显示虚拟文件。
func (m *MessageIde) ShowVirtualFile(title, contents string) error {
	_, err := m.request("showVirtualFile", map[string]any{"name": title, "content": contents})
	return err
}

// OpenFile 打开文件。
func (m *MessageIde) OpenFile(fileURI string) error {
	_, err := m.request("openFile", map[string]any{"path": fileURI})
	return err
}

// OpenURL 打开链接。
func (m *MessageIde) OpenURL(url string) error {
	_, err := m.request("openUrl", url)
	return err
}

// RunCommand 运行命令。
func (m *MessageIde) RunCommand(command string, options *corepkg.TerminalOptions) error {
	_, err := m.request("runCommand", map[string]any{"command": command, "options": options})
	return err
}

// SaveFile 保存文件。
func (m *MessageIde) SaveFile(fileURI string) error {
	_, err := m.request("saveFile", map[string]any{"filepath": fileURI})
	return err
}

// ReadFile 读文件。
func (m *MessageIde) ReadFile(fileURI string) (string, error) {
	return requestAs[string](m, "readFile", map[string]any{"filepath": fileURI})
}

// GetOpenFiles 获取打开的文件。
func (m *MessageIde) GetOpenFiles() ([]string, error) {
	return requestAs[[]string](m, "getOpenFiles", nil)
}

// GetCurrentFile 获取当前文件。
func (m *MessageIde) GetCurrentFile() (*corepkg.CurrentFile, error) {
	return requestAs[*corepkg.CurrentFile](m, "getCurrentFile", nil)
}

// GetPinnedFiles 获取固定文件。
func (m *MessageIde) GetPinnedFiles() ([]string, error) {
	return requestAs[[]string](m, "getPinnedFiles", nil)
}

// GetSearchResults 搜索文本。
func (m *MessageIde) GetSearchResults(query string, maxResults *int) (string, error) {
	return requestAs[string](m, "getSearchResults", map[string]any{"query": query, "maxResults": maxResults})
}

// GetFileResults 搜索文件（TS 的 MessageIde 只发送 pattern，maxResults 仅在 IDE 侧使用）。
func (m *MessageIde) GetFileResults(pattern string, maxResults *int) ([]string, error) {
	return requestAs[[]string](m, "getFileResults", map[string]any{"pattern": pattern})
}

// GetProblems 获取问题列表。
func (m *MessageIde) GetProblems(fileURI string) ([]corepkg.Problem, error) {
	return requestAs[[]corepkg.Problem](m, "getProblems", map[string]any{"filepath": fileURI})
}

// Subprocess 运行子进程。
func (m *MessageIde) Subprocess(command, cwd string) ([2]string, error) {
	return requestAs[[2]string](m, "subprocess", map[string]any{"command": command, "cwd": cwd})
}

// GetBranch 获取当前分支。
func (m *MessageIde) GetBranch(dir string) (string, error) {
	return requestAs[string](m, "getBranch", map[string]any{"dir": dir})
}
