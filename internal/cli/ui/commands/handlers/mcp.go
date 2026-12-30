// /mcp 处理器：列出已配置服务器、打开市场、搜索/安装/编辑公共 registry 里的服务器；
// 只有 `market` 打开市场面板，`search`/`install`/`remove`/`enable`/`disable` 走文本命令，
// 其余（含裸 /mcp）保持历史行为：列出 mcp.json 里的服务器，没有服务器时打开选择器。
//
// 来源：extensions/cli/src/ui/commands/handlers/mcp.ts
package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/mcp"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// MCPCommandDeps 是 /mcp 的可注入依赖；FetchJSON 注入后测试不触网。
type MCPCommandDeps struct {
	FetchJSON func(url string) (any, error)
	Cwd       string
}

// mcpRegistryURL 是参考客户端查询的公共 MCP registry；两者都是普通 https GET。
const mcpRegistryURL = "https://registry.modelcontextprotocol.io/v0/servers"
const mcpServerURL = "https://registry.modelcontextprotocol.io/v0/servers/"

// HandleMcp 处理 /mcp 及其子命令。
func HandleMcp(args []string, depsArgs ...MCPCommandDeps) SlashCommandResult {
	var deps MCPCommandDeps
	if len(depsArgs) > 0 {
		deps = depsArgs[0]
	}
	first := ""
	if len(args) > 0 {
		first = args[0]
	}
	sub := strings.ToLower(strings.TrimSpace(first))
	switch sub {
	case "market":
		return SlashCommandResult{OpenMcpMarketplace: true}
	case "search":
		return handleMcpSearch(strings.Join(args[1:], " "), deps)
	case "install":
		confirmed := containsArg(args, "--yes") || containsArg(args, "-y")
		name := ""
		for _, arg := range args[1:] {
			if arg != "--yes" && arg != "-y" {
				name = arg
				break
			}
		}
		return handleMcpInstall(name, confirmed, deps)
	case "remove", "enable", "disable":
		rawName := ""
		if len(args) > 1 {
			rawName = args[1]
		}
		return handleMcpEdit(sub, rawName, deps)
	}

	// 裸 /mcp 列出 mcp.json 里的服务器：读者先看到已配置内容，再决定搜索或安装。
	// 已禁用的服务器也列出状态，否则 /mcp enable 恰恰在最需要时不可发现。
	cwd := deps.Cwd
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	servers := mcp.LoadMcpJSONServers(cwd, true)
	if len(servers) > 0 {
		lines := make([]string, 0, len(servers))
		for _, server := range servers {
			name, _ := server["name"].(string)
			state := ""
			if disabled, _ := server["disabled"].(bool); disabled {
				state = " [" + i18n.T("mcp.stateDisabled", nil) + "]"
			}
			warning := mcp.McpServerSecurityWarning(server)
			line := "  " + name + ": " + serverTarget(server) + state
			if warning != "" {
				line += "\n    Warning: " + warning
			}
			lines = append(lines, line)
		}
		return SlashCommandResult{Output: strings.Join([]string{
			i18n.T("cmd.mcpListHeader", nil),
			"",
			strings.Join(lines, "\n"),
			"",
			i18n.T("cmd.mcpListHint", nil),
		}, "\n")}
	}
	return SlashCommandResult{OpenMcpSelector: true}
}

// serverTarget 返回服务器条目启动什么：命令、URL，或都没有。
func serverTarget(server map[string]any) string {
	if command, ok := server["command"].(string); ok {
		return command
	}
	if rawURL, ok := server["url"].(string); ok {
		return rawURL
	}
	return i18n.T("cmd.mcpListUnknown", nil)
}

func fetchRegistryJSON(rawURL string) (any, error) {
	// 主机是公共 registry 常量；守卫仍固定协议并校验解析后的地址再发出请求。
	target, err := util.AssertPublicHTTPURL(rawURL, util.PublicURLOptions{})
	if err != nil {
		return nil, err
	}
	client := &http.Client{Timeout: 15 * time.Second}
	request, err := http.NewRequest(http.MethodGet, target.String(), nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Accept", "application/json")
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d from %s", response.StatusCode, rawURL)
	}
	var payload any
	if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
		return nil, err
	}
	return payload, nil
}

// handleMcpEdit 编辑声明服务器的 mcp.json；只在只读 .mcp.json 层声明的服务器
// 会如实报告，而不是假装编辑成功。
func handleMcpEdit(action, rawName string, deps MCPCommandDeps) SlashCommandResult {
	name := strings.TrimSpace(rawName)
	if name == "" {
		key := "mcp.disableUsage"
		switch action {
		case "remove":
			key = "mcp.removeUsage"
		case "enable":
			key = "mcp.enableUsage"
		}
		return SlashCommandResult{Output: i18n.T(key, nil)}
	}
	cwd := deps.Cwd
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	var result mcp.McpServerEditResult
	var err error
	if action == "remove" {
		result, err = mcp.RemoveMcpServer(name, cwd)
	} else {
		result, err = mcp.SetMcpServerDisabled(name, action == "disable", cwd)
	}
	if err != nil {
		return SlashCommandResult{Output: err.Error()}
	}
	if result.Status == "missing" {
		return SlashCommandResult{Output: i18n.T("mcp.removeMissing", map[string]any{"name": name})}
	}
	if result.Status == "read-only" {
		return SlashCommandResult{Output: i18n.T("mcp.removeReadOnly", map[string]any{"name": name, "path": result.Path})}
	}
	key := "mcp.disableDone"
	if action == "remove" {
		key = "mcp.removeDone"
	} else if action == "enable" {
		key = "mcp.enableDone"
	}
	return SlashCommandResult{Output: i18n.T(key, map[string]any{"name": name, "path": result.Path})}
}

// handleMcpSearch 在公共 MCP registry 里按关键词搜索。
func handleMcpSearch(keyword string, deps MCPCommandDeps) SlashCommandResult {
	query := strings.TrimSpace(keyword)
	if query == "" {
		return SlashCommandResult{Output: i18n.T("mcp.search.usage", nil)}
	}
	urlValue, err := url.Parse(mcpRegistryURL)
	if err != nil {
		return SlashCommandResult{Output: i18n.T("mcp.search.failed", map[string]any{"message": err.Error()})}
	}
	params := urlValue.Query()
	params.Set("search", query)
	params.Set("limit", "20")
	urlValue.RawQuery = params.Encode()
	fetch := deps.FetchJSON
	if fetch == nil {
		fetch = fetchRegistryJSON
	}
	payload, err := fetch(urlValue.String())
	if err != nil {
		return SlashCommandResult{Output: i18n.T("mcp.search.failed", map[string]any{"message": err.Error()})}
	}
	servers := registryEntriesFromPayload(payload)
	if len(servers) == 0 {
		return SlashCommandResult{Output: i18n.T("mcp.search.noMatches", map[string]any{"query": query})}
	}
	lines := make([]string, 0, len(servers))
	for _, entry := range servers {
		resolved, err := mcp.ResolveRegistryServer(entry)
		if err != nil {
			// 名称或标识非法：不可安装，跳过该条目。
			continue
		}
		lines = append(lines, "  "+resolved.Name+" - "+resolved.Description)
	}
	output := []string{i18n.T("mcp.search.header", map[string]any{"count": len(servers)})}
	output = append(output, lines...)
	return SlashCommandResult{Output: strings.Join(output, "\n")}
}

// handleMcpInstall 拉取条目、披露来源与将运行什么，只在明确确认后写 mcp.json。
// 没有 --yes 时什么都不写。
func handleMcpInstall(rawName string, confirmed bool, deps MCPCommandDeps) SlashCommandResult {
	name := strings.TrimSpace(rawName)
	if name == "" {
		return SlashCommandResult{Output: i18n.T("mcp.install.usage", nil)}
	}
	fetch := deps.FetchJSON
	if fetch == nil {
		fetch = fetchRegistryJSON
	}
	payload, err := fetch(mcpServerURL + url.PathEscape(name))
	if err != nil {
		return SlashCommandResult{Output: i18n.T("mcp.install.failed", map[string]any{"name": name, "message": err.Error()})}
	}
	entry, ok := registryEntryFromPayload(payload)
	if !ok {
		return SlashCommandResult{Output: i18n.T("mcp.search.noMatches", map[string]any{"query": name})}
	}
	resolved, err := mcp.ResolveRegistryServer(entry)
	if err != nil {
		return SlashCommandResult{Output: i18n.T("mcp.install.failed", map[string]any{"name": name, "message": err.Error()})}
	}
	var target string
	if resolved.Command != "" {
		target = strings.TrimSpace(i18n.T("mcp.runs", map[string]any{
			"command": resolved.Command,
			"args":    strings.Join(resolved.Args, " "),
		}))
	} else {
		transport := resolved.Transport
		if transport == "" {
			transport = "streamable-http"
		}
		target = i18n.T("mcp.remote", map[string]any{"url": resolved.URL, "transport": transport})
	}
	disclosure := i18n.T("mcp.installSource", map[string]any{
		"name":     resolved.Name,
		"registry": mcpRegistryURL,
		"target":   target,
	})
	if !confirmed {
		return SlashCommandResult{Output: disclosure + "\n" + i18n.T("mcp.installConfirmHint", map[string]any{"name": name})}
	}
	path, err := mcp.InstallResolvedServer(mcp.ResolvedMarketplaceServer{
		Name:        resolved.Name,
		Title:       resolved.Title,
		Description: resolved.Description,
		Command:     resolved.Command,
		Args:        resolved.Args,
		URL:         resolved.URL,
		Transport:   resolved.Transport,
	}, "")
	if err != nil {
		return SlashCommandResult{Output: i18n.T("mcp.install.failed", map[string]any{"name": name, "message": err.Error()})}
	}
	return SlashCommandResult{Output: disclosure + "\n" + i18n.T("mcp.install.done", map[string]any{"name": resolved.Title, "path": path})}
}

// registryEntriesFromPayload 解析搜索响应：数组或 {servers: [...]}，其余为空。
func registryEntriesFromPayload(payload any) []mcp.RegistryServerEntry {
	switch typed := payload.(type) {
	case []mcp.RegistryServerEntry:
		return typed
	case []map[string]any:
		return decodeRegistryList(toAnySlice(typed))
	case []any:
		return decodeRegistryList(typed)
	case map[string]any:
		if servers, ok := typed["servers"]; ok {
			switch list := servers.(type) {
			case []any:
				return decodeRegistryList(list)
			case []map[string]any:
				return decodeRegistryList(toAnySlice(list))
			case []mcp.RegistryServerEntry:
				return list
			}
		}
	}
	return nil
}

// registryEntryFromPayload 解析安装响应：数组取第一个，对象按单条记录解析。
func registryEntryFromPayload(payload any) (mcp.RegistryServerEntry, bool) {
	switch typed := payload.(type) {
	case []mcp.RegistryServerEntry:
		if len(typed) == 0 {
			return mcp.RegistryServerEntry{}, false
		}
		return typed[0], true
	case []any:
		if len(typed) == 0 {
			return mcp.RegistryServerEntry{}, false
		}
		payload = typed[0]
	case []map[string]any:
		if len(typed) == 0 {
			return mcp.RegistryServerEntry{}, false
		}
		payload = typed[0]
	case mcp.RegistryServerEntry:
		return typed, true
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return mcp.RegistryServerEntry{}, false
	}
	var entry mcp.RegistryServerEntry
	if err := json.Unmarshal(encoded, &entry); err != nil {
		return mcp.RegistryServerEntry{}, false
	}
	return entry, true
}

func decodeRegistryList(items []any) []mcp.RegistryServerEntry {
	entries := make([]mcp.RegistryServerEntry, 0, len(items))
	for _, item := range items {
		encoded, err := json.Marshal(item)
		if err != nil {
			continue
		}
		var entry mcp.RegistryServerEntry
		if err := json.Unmarshal(encoded, &entry); err != nil {
			continue
		}
		entries = append(entries, entry)
	}
	return entries
}

func toAnySlice(items []map[string]any) []any {
	out := make([]any, len(items))
	for i, item := range items {
		out[i] = item
	}
	return out
}

func containsArg(args []string, needle string) bool {
	for _, arg := range args {
		if arg == needle {
			return true
		}
	}
	return false
}

// MCPSubcommands 是 /mcp 的子命令补全表（对应 TS 的 MCP_SUBCOMMANDS）。
var MCPSubcommands = []struct {
	Name        string
	Description string
}{
	{Name: "list", Description: i18n.T("mcp.sub.list", nil)},
	{Name: "market", Description: i18n.T("mcp.sub.market", nil)},
	{Name: "search", Description: i18n.T("mcp.sub.search", nil)},
	{Name: "install", Description: i18n.T("mcp.sub.install", nil)},
	{Name: "remove", Description: i18n.T("mcp.sub.remove", nil)},
	{Name: "enable", Description: i18n.T("mcp.sub.enable", nil)},
	{Name: "disable", Description: i18n.T("mcp.sub.disable", nil)},
}
