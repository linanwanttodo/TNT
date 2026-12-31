// 文件用途：按工作区保持插件语言服务器存活，记住每个服务器最后一次发布的诊断，
// 并提供补全、hover、符号、引用、调用层级、定义、文档符号与诊断查询。
// 服务器在第一次请求时才启动，空闲窗口后被回收，下一个请求再重建。
// 来源：core/lsp/manager.ts
package lsp

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

const (
	diagnosticTimeoutMs = 3_000
	pollIntervalMs      = 50
)

// LspSymbol 是 CLI 读取的符号子集（保持服务器返回的 JSON 形状）。
type LspSymbol map[string]any

// LspLocation 是归一后的位置。
type LspLocation struct {
	URI   string `json:"uri,omitempty"`
	Range any    `json:"range,omitempty"`
}

// LspCallSite 是调用层级里的一个调用点；行、列从 1 计数，与编辑器一致。
type LspCallSite struct {
	Name      string `json:"name"`
	URI       string `json:"uri,omitempty"`
	Line      *int   `json:"line,omitempty"`
	Character *int   `json:"character,omitempty"`
}

// LspCallHierarchy 是一次调用层级查询的结果。
type LspCallHierarchy struct {
	Symbol    string        `json:"symbol"`
	Direction string        `json:"direction"`
	Sites     []LspCallSite `json:"sites"`
}

// LspDocumentSymbol 是大纲里的一个声明；顶层声明的 Depth 为 0。
type LspDocumentSymbol struct {
	Name      string `json:"name"`
	Kind      *int   `json:"kind,omitempty"`
	Depth     int    `json:"depth"`
	Line      *int   `json:"line,omitempty"`
	Character *int   `json:"character,omitempty"`
}

// LspDiagnostic 是一条语言服务器诊断。
type LspDiagnostic struct {
	Message  string `json:"message"`
	Severity *int   `json:"severity,omitempty"`
	Source   string `json:"source,omitempty"`
	Range    any    `json:"range,omitempty"`
}

// LspClientHandle 是 LspClient（core/lsp/client.ts）的最小句柄。
type LspClientHandle interface {
	OpenOrUpdate(filePath, text string)
	Request(method string, params any) (any, error)
	Dispose() error
	KillNow()
}

// LspClientStarter 启动客户端并完成 initialize 握手。
// shortcut: core/lsp/client.go（子批次 12.3 并行线程）未落盘，默认按未实现处理；
// 落盘后在此接入 LspClient.Start（直接赋值或默认实现改为调用它）。
var LspClientStarter func(declaration LspServerDeclaration, command, rootPath string, onDiagnostics func(uri string, diagnostics []any), onServerError func(message string)) (LspClientHandle, error)

// DeclaredLspServer 是插件声明的一项语言服务器。
type DeclaredLspServer struct {
	Name   string
	Plugin string
	Config any
}

// LoadDeclaredLspServers 返回全部插件声明的语言服务器；默认从插件缓存目录读取
// （batch 16 的 core/plugins/loader.ts 未落盘前的最小等价实现）。
// shortcut: core/plugins/loader.ts 落盘后改为直接调用 loadAllPlugins().lspServers。
var LoadDeclaredLspServers = loadDeclaredLspServersFromCache

// LspManager 保持服务器存活并缓存最后一次诊断。
type LspManager struct {
	mu            sync.Mutex
	servers       map[string]*RunningServer
	diagnostics   map[string][]LspDiagnostic
	reclaimed     map[string]bool
	starting      chan struct{}
	rootPath      string
	idleTimer     *time.Timer
	idleTimeoutMs int
}

// NewLspManager 创建管理器；idleTimeoutMs 为 0 时取 ConfiguredIdleTimeoutMs()。
func NewLspManager(idleTimeoutMs int) *LspManager {
	if idleTimeoutMs == 0 {
		idleTimeoutMs = ConfiguredIdleTimeoutMs()
	}
	return &LspManager{
		servers:       map[string]*RunningServer{},
		diagnostics:   map[string][]LspDiagnostic{},
		reclaimed:     map[string]bool{},
		idleTimeoutMs: idleTimeoutMs,
	}
}

// EnsureStarted 启动本工作区需要的声明服务器：不传文件时启动所有适用服务器
// （workspace/symbol 需要全部），传文件时只启动覆盖该文件的服务器。已运行的
// 服务器不会重复启动。
func (m *LspManager) EnsureStarted(rootPath, filePath string) (int, error) {
	m.mu.Lock()
	m.rootPath = rootPath
	for m.starting != nil {
		ch := m.starting
		m.mu.Unlock()
		<-ch
		m.mu.Lock()
	}
	ch := make(chan struct{})
	m.starting = ch
	m.mu.Unlock()

	err := m.startEligible(rootPath, filePath)

	m.mu.Lock()
	m.starting = nil
	m.mu.Unlock()
	close(ch)
	if err != nil {
		return 0, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if filePath == "" {
		return len(m.servers), nil
	}
	absolute := resolvePath(filePath)
	count := 0
	for _, server := range m.servers {
		if DeclarationSupportsFile(server.Declaration, absolute) {
			count++
		}
	}
	return count, nil
}

func (m *LspManager) startEligible(rootPath, filePath string) error {
	absolute := ""
	if filePath != "" {
		absolute = resolvePath(filePath)
	}
	declared := LoadDeclaredLspServers()
	// typescript-language-server 与原生 `tsc --lsp` 说同一种语言；两者都在时
	// 优先前者，避免为两个 TypeScript 服务器付费。
	preferTypescriptLS := false
	for _, server := range declared {
		if !strings.HasSuffix(server.Name, "-typescript-language-server") {
			continue
		}
		parsed := ToResolvedDeclaration(server.Config)
		if parsed != nil && ResolveLspCommand(parsed.Declaration.Command, rootPath, os.Getenv("PATH"), "") != nil {
			preferTypescriptLS = true
			break
		}
	}
	for _, server := range declared {
		m.mu.Lock()
		_, running := m.servers[server.Name]
		m.mu.Unlock()
		if running {
			continue
		}
		resolved := ToResolvedDeclaration(server.Config)
		if resolved == nil {
			util.Logger.Warn(fmt.Sprintf("Skipping language server %s: no usable command", server.Name))
			continue
		}
		if preferTypescriptLS && strings.HasSuffix(server.Name, "-typescript-native") {
			continue
		}
		declaration := resolved.Declaration
		if len(declaration.RootMarkers) > 0 && !HasRootMarkers(rootPath, declaration.RootMarkers) {
			continue
		}
		if absolute != "" && !DeclarationSupportsFile(declaration, absolute) {
			continue
		}
		executable := ResolveLspCommand(declaration.Command, rootPath, os.Getenv("PATH"), "")
		if executable == nil {
			hint := ""
			if declaration.InstallHint != "" {
				hint = ": " + declaration.InstallHint
			}
			util.Logger.Warn(fmt.Sprintf("Language server %s is not installed (%s)%s", server.Name, declaration.Command, hint))
			continue
		}
		if LspClientStarter == nil {
			util.Logger.Warn(fmt.Sprintf("Language server %s did not start: %s", server.Name, "lsp client unavailable"))
			continue
		}
		serverName := server.Name
		client, err := LspClientStarter(
			declaration,
			*executable,
			rootPath,
			func(uri string, published []any) {
				m.mu.Lock()
				m.diagnostics[uri] = diagnosticsFromRaw(published)
				m.mu.Unlock()
			},
			func(message string) {
				util.Logger.Warn(fmt.Sprintf("Language server %s: %s", serverName, message))
				m.mu.Lock()
				delete(m.servers, serverName)
				m.mu.Unlock()
			},
		)
		if err != nil {
			util.Logger.Warn(fmt.Sprintf("Language server %s did not start: %s", server.Name, err.Error()))
			continue
		}
		m.mu.Lock()
		m.servers[server.Name] = &RunningServer{
			Name:        server.Name,
			Client:      client,
			Declaration: declaration,
			LastUsedAt:  time.Now().UnixMilli(),
		}
		delete(m.reclaimed, server.Name)
		m.mu.Unlock()
	}
	return nil
}

func diagnosticsFromRaw(raw []any) []LspDiagnostic {
	out := make([]LspDiagnostic, 0, len(raw))
	for _, item := range raw {
		entry := asMap(item)
		if entry == nil {
			continue
		}
		diagnostic := LspDiagnostic{
			Message: jsString(entry["message"], ""),
			Range:   entry["range"],
		}
		if kind, ok := numberValue(entry["severity"]); ok {
			diagnostic.Severity = &kind
		}
		if source, ok := entry["source"].(string); ok {
			diagnostic.Source = source
		}
		out = append(out, diagnostic)
	}
	return out
}

// clientsForFile 返回服务该文件的已运行服务器；首次使用时按需启动。
func (m *LspManager) clientsForFile(absolute string) []*RunningServer {
	m.mu.Lock()
	root := m.rootPath
	m.mu.Unlock()
	if root == "" {
		root = filepath.Dir(absolute)
	}
	_, _ = m.EnsureStarted(root, absolute)
	return m.matchingServers(absolute)
}

func (m *LspManager) matchingServers(absolute string) []*RunningServer {
	m.mu.Lock()
	defer m.mu.Unlock()
	entries := []*RunningServer{}
	for _, server := range m.servers {
		if DeclarationSupportsFile(server.Declaration, absolute) {
			entries = append(entries, server)
		}
	}
	return entries
}

func (m *LspManager) touch(entries []*RunningServer) []*RunningServer {
	now := time.Now().UnixMilli()
	for _, entry := range entries {
		entry.LastUsedAt = now
	}
	if len(entries) > 0 {
		m.scheduleIdleSweep()
	}
	return entries
}

func (m *LspManager) scheduleIdleSweep() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.scheduleIdleSweepLocked()
}

func (m *LspManager) scheduleIdleSweepLocked() {
	if m.idleTimer != nil || m.idleTimeoutMs <= 0 {
		return
	}
	var timer *time.Timer
	timer = time.AfterFunc(time.Duration(m.idleTimeoutMs)*time.Millisecond, func() {
		m.mu.Lock()
		if m.idleTimer == timer {
			m.idleTimer = nil
		}
		m.mu.Unlock()
		_, _ = m.SweepIdle()
	})
	m.idleTimer = timer
}

// SweepIdle 停止空闲窗口内无人请求的服务器；它们仍保持声明，下次匹配的请求会
// 启动新的实例。
func (m *LspManager) SweepIdle() ([]string, error) {
	now := time.Now().UnixMilli()
	m.mu.Lock()
	idle := []*RunningServer{}
	for name, server := range m.servers {
		if now-server.LastUsedAt >= int64(m.idleTimeoutMs) {
			idle = append(idle, server)
			delete(m.servers, name)
			m.reclaimed[name] = true
		}
	}
	m.mu.Unlock()
	names := make([]string, 0, len(idle))
	for _, server := range idle {
		names = append(names, server.Name)
		_ = server.Client.Dispose()
	}
	sort.Strings(names)
	m.mu.Lock()
	if len(m.servers) > 0 {
		m.scheduleIdleSweepLocked()
	}
	m.mu.Unlock()
	return names, nil
}

// DescribeServers 返回 `/lsp` 需要的状态快照。
func (m *LspManager) DescribeServers(rootPath string) []LspServerStatus {
	m.mu.Lock()
	running := map[string]bool{}
	for name := range m.servers {
		running[name] = true
	}
	reclaimed := map[string]bool{}
	for name := range m.reclaimed {
		reclaimed[name] = true
	}
	m.mu.Unlock()
	return DescribeServerStatuses(rootPath, running, reclaimed)
}

// RunningServers 返回已运行服务器的排序名称。
func (m *LspManager) RunningServers() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	names := make([]string, 0, len(m.servers))
	for name := range m.servers {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func fileURIForPath(absolute string) string {
	// 与客户端 documentURI 保持同一套转换，避免 Windows 盘符路径出现双斜杠/三斜杠不一致。
	return util.LocalPathToUri(absolute)
}

func resolvePath(p string) string {
	if abs, err := filepath.Abs(p); err == nil {
		return abs
	}
	return filepath.Clean(p)
}

func readTextFileOrError(absolute string) (string, bool) {
	data, err := os.ReadFile(absolute)
	if err != nil {
		return "", false
	}
	return string(data), true
}

// CompletionAt 询问服务器在位置处的补全项；答案可能是裸列表或包装列表。
func (m *LspManager) CompletionAt(filePath string, line, character int) ([]LspCompletionItem, error) {
	absolute := resolvePath(filePath)
	text, ok := readTextFileOrError(absolute)
	if !ok {
		return []LspCompletionItem{}, nil
	}
	entries := m.touch(m.clientsForFile(absolute))
	for _, entry := range entries {
		client := entry.Client
		client.OpenOrUpdate(absolute, text)
		answer, err := client.Request("textDocument/completion", map[string]any{
			"textDocument": map[string]any{"uri": fileURIForPath(absolute)},
			"position":     map[string]any{"line": line - 1, "character": character - 1},
		})
		if err != nil {
			continue
		}
		items := NormalizeCompletion(answer)
		if len(items) > 0 {
			return items, nil
		}
	}
	return []LspCompletionItem{}, nil
}

// HoverAt 读取服务器在位置处上报的签名；先打开文档，因为服务器未必回答它从未见过的文件。
func (m *LspManager) HoverAt(filePath string, line, character int) (*string, error) {
	absolute := resolvePath(filePath)
	text, ok := readTextFileOrError(absolute)
	if !ok {
		return nil, nil
	}
	entries := m.touch(m.clientsForFile(absolute))
	for _, entry := range entries {
		client := entry.Client
		client.OpenOrUpdate(absolute, text)
		answer, err := client.Request("textDocument/hover", map[string]any{
			"textDocument": map[string]any{"uri": fileURIForPath(absolute)},
			// LSP 位置从 0 计数，调用方从 1 计数。
			"position": map[string]any{"line": line - 1, "character": character - 1},
		})
		if err != nil {
			continue
		}
		if rendered := RenderHover(answer); rendered != nil && *rendered != "" {
			return rendered, nil
		}
	}
	return nil, nil
}

// FindSymbols 询问所有已运行服务器并合并结果；一个服务器失败不影响其它服务器。
func (m *LspManager) FindSymbols(query string) ([]LspSymbol, error) {
	trimmed := strings.TrimSpace(query)
	if trimmed == "" {
		return []LspSymbol{}, nil
	}
	m.mu.Lock()
	all := make([]*RunningServer, 0, len(m.servers))
	for _, server := range m.servers {
		all = append(all, server)
	}
	m.mu.Unlock()
	entries := m.touch(all)
	answers := make([][]any, len(entries))
	var wg sync.WaitGroup
	for i, entry := range entries {
		wg.Add(1)
		go func(index int, client LspClientHandle) {
			defer wg.Done()
			answer, err := client.Request("workspace/symbol", map[string]any{"query": trimmed})
			if err != nil {
				return
			}
			if items := asSlice(answer); items != nil {
				answers[index] = items
			}
		}(i, entry.Client)
	}
	wg.Wait()
	symbols := []LspSymbol{}
	for _, answer := range answers {
		for _, item := range answer {
			if entry := asMap(item); entry != nil {
				symbols = append(symbols, LspSymbol(entry))
			}
		}
	}
	return symbols, nil
}

// ReferencesAt 返回服务器上报的引用位置；逐个服务器尝试，直到有人给出引用。
func (m *LspManager) ReferencesAt(filePath string, line, character int, includeDeclaration bool) ([]LspLocation, error) {
	absolute := resolvePath(filePath)
	text, ok := readTextFileOrError(absolute)
	if !ok {
		return []LspLocation{}, nil
	}
	entries := m.touch(m.clientsForFile(absolute))
	for _, entry := range entries {
		client := entry.Client
		client.OpenOrUpdate(absolute, text)
		answer, err := client.Request("textDocument/references", map[string]any{
			"textDocument": map[string]any{"uri": fileURIForPath(absolute)},
			"position":     map[string]any{"line": line - 1, "character": character - 1},
			"context":      map[string]any{"includeDeclaration": includeDeclaration},
		})
		if err != nil {
			continue
		}
		if items := asSlice(answer); len(items) > 0 {
			locations := make([]LspLocation, 0, len(items))
			for _, item := range items {
				if locationMap := asMap(item); locationMap != nil {
					locations = append(locations, LspLocation{
						URI:   stringOrEmpty(locationMap["uri"]),
						Range: locationMap["range"],
					})
				}
			}
			return locations, nil
		}
	}
	return []LspLocation{}, nil
}

// RenameAt 询问服务器把位置上的符号改成 newName 需要哪些编辑；
// 服务器返回空或没有可用编辑时返回 nil,nil。
func (m *LspManager) RenameAt(filePath string, line, character int, newName string) (*LspWorkspaceEdit, error) {
	absolute := resolvePath(filePath)
	text, ok := readTextFileOrError(absolute)
	if !ok {
		return nil, nil
	}
	entries := m.touch(m.clientsForFile(absolute))
	var lastErr error
	for _, entry := range entries {
		client := entry.Client
		client.OpenOrUpdate(absolute, text)
		answer, err := client.Request("textDocument/rename", map[string]any{
			"textDocument": map[string]any{"uri": fileURIForPath(absolute)},
			"position":     map[string]any{"line": line - 1, "character": character - 1},
			"newName":      newName,
		})
		if err != nil {
			lastErr = err
			continue
		}
		if edit := NormalizeWorkspaceEdit(answer); edit != nil {
			return edit, nil
		}
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, nil
}

// CallHierarchyAt 查询位置的调用层级：协议需要 prepare 再按方向请求；
// 不支持任一请求的服务器返回 nil，而不是误导性的空列表。
func (m *LspManager) CallHierarchyAt(filePath string, line, character int, direction string) (*LspCallHierarchy, error) {
	absolute := resolvePath(filePath)
	text, ok := readTextFileOrError(absolute)
	if !ok {
		return nil, nil
	}
	entries := m.touch(m.clientsForFile(absolute))
	for _, entry := range entries {
		client := entry.Client
		client.OpenOrUpdate(absolute, text)
		prepared, err := client.Request("textDocument/prepareCallHierarchy", map[string]any{
			"textDocument": map[string]any{"uri": fileURIForPath(absolute)},
			"position":     map[string]any{"line": line - 1, "character": character - 1},
		})
		if err != nil {
			continue
		}
		preparedItems := asSlice(prepared)
		if len(preparedItems) == 0 {
			continue
		}
		item := asMap(preparedItems[0])
		if item == nil {
			continue
		}
		method := "callHierarchy/outgoingCalls"
		if direction == "incoming" {
			method = "callHierarchy/incomingCalls"
		}
		answer, err := client.Request(method, map[string]any{"item": item})
		if err != nil {
			continue
		}
		hierarchy := NormalizeCallHierarchy(item, answer, direction)
		return &hierarchy, nil
	}
	return nil, nil
}

// DefinitionAt 查询位置符号的定义或实现；Location、Location[]、LocationLink[]
// 三种方言归一成同一形状。
func (m *LspManager) DefinitionAt(filePath string, line, character int, kind string) ([]LspLocation, error) {
	absolute := resolvePath(filePath)
	text, ok := readTextFileOrError(absolute)
	if !ok {
		return []LspLocation{}, nil
	}
	method := "textDocument/definition"
	if kind != "definition" {
		method = "textDocument/implementation"
	}
	entries := m.touch(m.clientsForFile(absolute))
	for _, entry := range entries {
		client := entry.Client
		client.OpenOrUpdate(absolute, text)
		answer, err := client.Request(method, map[string]any{
			"textDocument": map[string]any{"uri": fileURIForPath(absolute)},
			"position":     map[string]any{"line": line - 1, "character": character - 1},
		})
		if err != nil {
			continue
		}
		locations := NormalizeLocations(answer)
		if len(locations) > 0 {
			return locations, nil
		}
	}
	return []LspLocation{}, nil
}

// DocumentSymbols 返回单个文件的声明大纲；层级树与扁平列表都归一成带 depth 的形状。
func (m *LspManager) DocumentSymbols(filePath string) ([]LspDocumentSymbol, error) {
	absolute := resolvePath(filePath)
	text, ok := readTextFileOrError(absolute)
	if !ok {
		return []LspDocumentSymbol{}, nil
	}
	entries := m.touch(m.clientsForFile(absolute))
	for _, entry := range entries {
		client := entry.Client
		client.OpenOrUpdate(absolute, text)
		answer, err := client.Request("textDocument/documentSymbol", map[string]any{
			"textDocument": map[string]any{"uri": fileURIForPath(absolute)},
		})
		if err != nil {
			continue
		}
		if items := asSlice(answer); len(items) > 0 {
			return FlattenDocumentSymbols(items), nil
		}
	}
	return []LspDocumentSymbol{}, nil
}

// CollectDiagnostics 在每个已运行服务器里打开文档，并在限定时间内等待诊断；
// 从未应答的服务器返回空列表，而不是阻塞调用方。
func (m *LspManager) CollectDiagnostics(filePath string) ([]LspDiagnostic, error) {
	absolute := resolvePath(filePath)
	uri := fileURIForPath(absolute)
	entries := m.touch(m.clientsForFile(absolute))
	if len(entries) == 0 {
		return []LspDiagnostic{}, nil
	}
	m.mu.Lock()
	delete(m.diagnostics, uri)
	m.mu.Unlock()
	text, ok := readTextFileOrError(absolute)
	if !ok {
		return []LspDiagnostic{}, nil
	}
	for _, entry := range entries {
		// 重复 didOpen 是协议错误，所以同一文件的第二次请求走 didChange。
		entry.Client.OpenOrUpdate(absolute, text)
	}
	deadline := time.Now().Add(diagnosticTimeoutMs * time.Millisecond)
	for time.Now().Before(deadline) {
		m.mu.Lock()
		published, has := m.diagnostics[uri]
		m.mu.Unlock()
		if has {
			return published, nil
		}
		time.Sleep(pollIntervalMs * time.Millisecond)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if published, has := m.diagnostics[uri]; has {
		return published, nil
	}
	return []LspDiagnostic{}, nil
}

// StopAllNow 是进程退出时的同步清理：不能等待协议 shutdown。
func (m *LspManager) StopAllNow() {
	m.mu.Lock()
	if m.idleTimer != nil {
		m.idleTimer.Stop()
		m.idleTimer = nil
	}
	clients := make([]LspClientHandle, 0, len(m.servers))
	for _, entry := range m.servers {
		clients = append(clients, entry.Client)
	}
	m.servers = map[string]*RunningServer{}
	m.diagnostics = map[string][]LspDiagnostic{}
	m.reclaimed = map[string]bool{}
	m.mu.Unlock()
	for _, client := range clients {
		client.KillNow()
	}
}

// Dispose 停止空闲定时器并优雅关闭全部客户端。
func (m *LspManager) Dispose() error {
	m.mu.Lock()
	if m.idleTimer != nil {
		m.idleTimer.Stop()
		m.idleTimer = nil
	}
	clients := make([]LspClientHandle, 0, len(m.servers))
	for _, entry := range m.servers {
		clients = append(clients, entry.Client)
	}
	m.servers = map[string]*RunningServer{}
	m.diagnostics = map[string][]LspDiagnostic{}
	m.reclaimed = map[string]bool{}
	m.mu.Unlock()
	for _, client := range clients {
		_ = client.Dispose()
	}
	return nil
}

var (
	managersMu sync.Mutex
	managers   = map[string]*LspManager{}
)

// GetLspManager 返回工作区根对应的共享管理器（按解析后的绝对路径区分）。
func GetLspManager(rootPath string) *LspManager {
	if rootPath == "" {
		rootPath = util.WorkspaceRoot(context.Background())
	}
	root := resolvePath(rootPath)
	managersMu.Lock()
	defer managersMu.Unlock()
	manager := managers[root]
	if manager == nil {
		manager = NewLspManager(0)
		managers[root] = manager
	}
	return manager
}

// DisposeLspManager 关闭并移除工作区的共享管理器。
func DisposeLspManager(rootPath string) error {
	if rootPath == "" {
		rootPath = util.WorkspaceRoot(context.Background())
	}
	root := resolvePath(rootPath)
	managersMu.Lock()
	manager := managers[root]
	managersMu.Unlock()
	if manager == nil {
		return nil
	}
	if err := manager.Dispose(); err != nil {
		return err
	}
	managersMu.Lock()
	if managers[root] == manager {
		delete(managers, root)
	}
	managersMu.Unlock()
	return nil
}
