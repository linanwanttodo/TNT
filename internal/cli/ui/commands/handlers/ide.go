// /ide 处理器：JetBrains IDE 集成入口，如实说明各通道今天能做什么：
//
//	/ide                        环境探测 + 通道状态
//	/ide connect jetbrains      桥接任意 JetBrains IDE 内置的 MCP Server
//	/ide tools <server>         列出桥接 IDE 暴露的工具
//	/ide diagnostics <file>     单个文件的 LSP 诊断
//
// 静态报错来自 TNT 的 LSP 栈（插件声明的语言服务器）与桥接的 JetBrains MCP
// 服务器；动态报错通过 Bash/后台任务（/jobs）运行应用，transcript 捕获 stderr。
//
// 来源：extensions/cli/src/ui/commands/handlers/ide.ts
package handlers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/cli/services"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/lsp"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

// JetBrains 内置 MCP Server 插件的默认端口；第二个 IDE 实例顺延一位。
var jetbrainsMcpPorts = []int{64342, 64343}

const jetbrainsServerName = "jetbrains-ide"

var ideErrorToolPattern = regexp.MustCompile(`(?i)error|problem|diagnostic`)

// HandleIdeCommand 处理 /ide 及其子命令。
func HandleIdeCommand(args []string) SlashCommandResult {
	if len(args) == 0 {
		// 裸 /ide：只要 JetBrains MCP Server 可达就立即桥接，并报告其他通道。
		return autoConnectIDE()
	}
	sub := args[0]
	rest := args[1:]
	switch sub {
	case "connect":
		if len(rest) > 0 && rest[0] == "jetbrains" {
			var port *int
			if len(rest) > 1 && rest[1] != "" {
				if parsed, err := strconv.Atoi(rest[1]); err == nil {
					port = &parsed
				}
			}
			return connectJetBrains(port)
		}
		target := ""
		if len(rest) > 0 {
			target = rest[0]
		}
		return SlashCommandResult{Output: i18n.T("ide.unknownConnectTarget", map[string]any{"target": target})}
	case "tools":
		server := jetbrainsServerName
		if len(rest) > 0 && rest[0] != "" {
			server = rest[0]
		}
		return listServerTools(server)
	case "diagnostics":
		return HandleDiagnostics(rest)
	default:
		return SlashCommandResult{Output: i18n.T("ide.unknownSubcommand", map[string]any{"sub": sub})}
	}
}

func autoConnectIDE() SlashCommandResult {
	lines := []string{i18n.T("ide.statusHeader", nil), ""}

	// 终端归哪个 IDE 所有。
	terminal := detectTerminal()
	if terminal == nil {
		lines = append(lines, cmdDim("  "+i18n.T("ide.terminalUnknown", nil)))
	} else {
		line := "  " + cmdCyan(terminal.label)
		if terminal.note != "" {
			line += cmdDim(" — " + terminal.note)
		}
		lines = append(lines, line)
	}

	// JetBrains MCP：探测，可达就立即桥接。
	jetbrains := probeJetBrainsMcp()
	if jetbrains == "" {
		lines = append(lines, "  "+cmdDim(i18n.T("ide.jetbrainsMcp", nil))+" "+cmdDim(i18n.T("ide.channelDown", nil)))
		lines = append(lines, cmdDim("    "+i18n.T("ide.jetbrainsPluginHint", nil)))
	} else {
		var port *int
		if match := jetbrainsPortPattern.FindStringSubmatch(jetbrains); match != nil {
			if parsed, err := strconv.Atoi(match[1]); err == nil {
				port = &parsed
			}
		}
		bridged := connectJetBrains(port)
		for _, line := range strings.Split(bridged.Output, "\n") {
			lines = append(lines, "  "+line)
		}
	}

	// 静态报错：TNT 的 LSP 栈，只报告正在运行的服务器，不启动所有声明的服务器。
	manager := lsp.GetLspManager("")
	servers := len(manager.RunningServers())
	if servers > 0 {
		lines = append(lines, "  "+cmdCyan(i18n.T("ide.lspChannel", nil))+" "+
			cmdGreen(i18n.T("ide.serversRunning", map[string]any{"count": servers})))
	} else {
		lines = append(lines, "  "+cmdDim(i18n.T("ide.lspChannel", nil))+" "+cmdDim(i18n.T("ide.lspNone", nil)))
	}

	lines = append(lines, "", cmdDim(i18n.T("ide.dynamicHint", nil)))
	lines = append(lines, cmdDim(i18n.T("ide.vscodeNote", nil)))
	return SlashCommandResult{Output: strings.Join(lines, "\n")}
}

var jetbrainsPortPattern = regexp.MustCompile(`:(\d+)/`)

type detectedTerminal struct {
	label string
	note  string
}

func detectTerminal() *detectedTerminal {
	if os.Getenv("TERM_PROGRAM") == "vscode" {
		return &detectedTerminal{label: i18n.T("ide.terminal.vscode", nil)}
	}
	if os.Getenv("TERMINAL_EMULATOR") == "JetBrains-JediTerm" {
		return &detectedTerminal{label: i18n.T("ide.terminal.jetbrains", nil)}
	}
	if os.Getenv("CLAUDE_CODE_SSE_PORT") != "" {
		return &detectedTerminal{
			label: i18n.T("ide.terminal.claude", nil),
			note:  i18n.T("ide.otherAgent", nil),
		}
	}
	return nil
}

// probeJetBrainsMcp 探测默认 JetBrains MCP 端口，返回可达的 URL（不可达为 ""）。
func probeJetBrainsMcp() string {
	client := &http.Client{Timeout: 800 * time.Millisecond}
	body, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      0,
		"method":  "ping",
	})
	for _, port := range jetbrainsMcpPorts {
		url := fmt.Sprintf("http://localhost:%d/mcp", port)
		request, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
		if err != nil {
			continue
		}
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Accept", "application/json")
		response, err := client.Do(request)
		if err != nil {
			continue
		}
		_ = response.Body.Close()
		// 任何 HTTP 应答都证明该端口上有 MCP 端点；握手本身由 MCPService 完成。
		if response.StatusCode < 500 {
			return url
		}
	}
	return ""
}

func mcpServiceFromContainer() *coreservices.MCPService {
	state, err := services.ServiceContainer.Get(coreservices.ServiceNameMCP)
	if err != nil || state == nil {
		return nil
	}
	mcpState, ok := state.(coreservices.MCPServiceState)
	if !ok {
		return nil
	}
	service, _ := mcpState.McpService.(*coreservices.MCPService)
	return service
}

func connectJetBrains(port *int) SlashCommandResult {
	service := mcpServiceFromContainer()
	if service == nil {
		return SlashCommandResult{Output: i18n.T("ide.mcpUnavailable", nil)}
	}

	ports := jetbrainsMcpPorts
	if port != nil {
		ports = []int{*port}
	}
	for index, candidate := range ports {
		url := fmt.Sprintf("http://localhost:%d/mcp", candidate)
		service.AddServer(coreservices.MCPServerConfig{Name: jetbrainsServerName, URL: url})
		if errorMessage := mcpServerError(service, jetbrainsServerName); errorMessage != "" {
			if index == len(ports)-1 {
				return SlashCommandResult{
					Output: i18n.T("ide.connectFailed", map[string]any{"url": url}) + ": " + errorMessage,
				}
			}
			continue
		}
		tools := listToolNames(service, jetbrainsServerName)
		lines := []string{
			cmdGreen(i18n.T("ide.connected", nil) + " " + url),
			cmdDim(i18n.T("ide.toolsHint", map[string]any{"count": len(tools)})),
		}
		for _, tool := range tools {
			if ideErrorToolPattern.MatchString(tool) {
				lines = append(lines, cmdYellow("  ★ "+tool))
			} else {
				lines = append(lines, cmdDim("  · "+tool))
			}
		}
		lines = append(lines, "", cmdDim(i18n.T("ide.toolsErrorsNote", nil)))
		return SlashCommandResult{Output: strings.Join(lines, "\n")}
	}
	return SlashCommandResult{Output: i18n.T("ide.connectFailed", map[string]any{"url": "jetbrains"})}
}

func mcpServerError(service *coreservices.MCPService, serverName string) string {
	for _, entry := range service.GetState().Connections {
		if entry.Config.Name == serverName {
			return entry.Error
		}
	}
	return ""
}

func listToolNames(service *coreservices.MCPService, serverName string) []string {
	if service == nil {
		return nil
	}
	for _, entry := range service.GetState().Connections {
		if entry.Config.Name == serverName {
			names := make([]string, 0, len(entry.Tools))
			for _, tool := range entry.Tools {
				if name, ok := tool["name"].(string); ok {
					names = append(names, name)
				}
			}
			return names
		}
	}
	return nil
}

func listServerTools(serverName string) SlashCommandResult {
	service := mcpServiceFromContainer()
	var connection *coreservices.MCPConnectionInfo
	if service != nil {
		connections := service.GetState().Connections
		for i := range connections {
			if connections[i].Config.Name == serverName {
				connection = &connections[i]
				break
			}
		}
	}
	if connection == nil {
		return SlashCommandResult{
			Output: i18n.T("ide.serverNotConnected", map[string]any{"server": serverName}),
		}
	}
	if len(connection.Tools) == 0 {
		return SlashCommandResult{
			Output: i18n.T("ide.serverNoTools", map[string]any{"server": serverName}),
		}
	}
	lines := make([]string, 0, len(connection.Tools))
	for _, tool := range connection.Tools {
		name, _ := tool["name"].(string)
		marker := "· " + name
		if ideErrorToolPattern.MatchString(name) {
			marker = cmdYellow("★ " + name)
		}
		line := "  " + marker
		if description, ok := tool["description"].(string); ok && description != "" {
			line += cmdDim(" — " + description)
		}
		lines = append(lines, line)
	}
	out := []string{i18n.T("ide.toolsHeader", map[string]any{"server": serverName})}
	out = append(out, lines...)
	return SlashCommandResult{Output: strings.Join(out, "\n")}
}
