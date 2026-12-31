// 服务调试面板：显示各服务的加载状态、配置摘要与欢迎页条件。
// TS 版是 Ink 组件；Go 版按同样行文渲染成纯文本，供调试命令输出。
//
// 来源：extensions/cli/src/ui/ServiceDebugger.tsx
package ui

import (
	"fmt"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/services"
)

// ServiceDebuggerProps 是调试面板需要的最少状态。
// serviceErrors 对应 TS 里各服务对象上可选的 error 字段。
type ServiceDebuggerProps struct {
	Config          *services.ConfigServiceState
	Model           *services.ModelServiceState
	MCP             *services.MCPServiceState
	APIClient       *services.ApiClientServiceState
	ServiceErrors   map[string]string
	Loading         bool
	Error           error
	AllReady        bool
	ServicesLoading bool
	ServicesError   error
}

// ServiceDebugger 承载调试面板的渲染逻辑（无内部可变状态）。
type ServiceDebugger struct {
	Props ServiceDebuggerProps
}

// getServiceStatus 返回服务的单行状态。
func (d *ServiceDebugger) getServiceStatus(serviceName string) string {
	loaded := false
	switch serviceName {
	case "config":
		loaded = d.Props.Config != nil
	case "model":
		loaded = d.Props.Model != nil
	case "mcp":
		loaded = d.Props.MCP != nil
	case "apiClient":
		loaded = d.Props.APIClient != nil
	}
	if !loaded {
		return "x Not loaded"
	}
	if errMessage, ok := d.Props.ServiceErrors[serviceName]; ok && errMessage != "" {
		return "x Error: " + errMessage
	}
	return CurrentSymbols().Check + " Ready"
}

// getServiceDetails 返回该服务的配置摘要。
func (d *ServiceDebugger) getServiceDetails(serviceName string) string {
	switch serviceName {
	case "config":
		if d.Props.Config != nil && d.Props.Config.Config != nil {
			return fmt.Sprintf("Config: %s", d.Props.Config.Config.Name)
		}
		return i18n.T("debug.noConfig", nil)
	case "model":
		if d.Props.Model != nil && d.Props.Model.Model != nil {
			return fmt.Sprintf("Model: %s", d.Props.Model.Model.Name)
		}
		return i18n.T("debug.noModel", nil)
	case "mcp":
		if d.Props.MCP != nil && d.Props.MCP.McpService != nil {
			count := 0
			if getter, ok := d.Props.MCP.McpService.(interface{ GetTools() []map[string]any }); ok {
				count = len(getter.GetTools())
			} else {
				count = len(d.Props.MCP.Tools)
			}
			return fmt.Sprintf("Tools: %d", count)
		}
		return i18n.T("debug.noMcp", nil)
	case "apiClient":
		if d.Props.APIClient != nil && d.Props.APIClient.APIClient != nil {
			return i18n.T("debug.apiReady", nil)
		}
		return i18n.T("debug.noApi", nil)
	}
	return ""
}

// View 渲染调试面板。
func (d *ServiceDebugger) View() string {
	check := CurrentSymbols().Check
	lines := []string{
		"🔧 Service Debug Info",
		"",
		i18n.T("debug.overallStatus", nil),
		"Loading: " + tern(d.Props.Loading, "~ Yes", check+" No"),
		"All Ready: " + tern(d.Props.AllReady, check+" Yes", "x No"),
		"Services Loading: " + tern(d.Props.ServicesLoading, "~ Yes", check+" No"),
	}
	if d.Props.Error != nil {
		lines = append(lines, "Error: "+d.Props.Error.Error())
	}
	if d.Props.ServicesError != nil {
		lines = append(lines, "Services Error: "+d.Props.ServicesError.Error())
	}
	lines = append(lines, "", i18n.T("debug.individualServices", nil))
	for _, serviceName := range []string{"config", "model", "mcp", "apiClient"} {
		lines = append(lines, "  "+serviceName+": "+d.getServiceStatus(serviceName))
		if details := d.getServiceDetails(serviceName); details != "" {
			lines = append(lines, "    "+details)
		}
	}
	lines = append(lines, "", i18n.T("debug.introConditions", nil))
	lines = append(lines, "Services ready: "+tern(d.Props.AllReady, check, "x"))
	lines = append(lines, "Has config: "+tern(d.Props.Config != nil && d.Props.Config.Config != nil, check, "x"))
	lines = append(lines, "Has model: "+tern(d.Props.Model != nil && d.Props.Model.Model != nil, check, "x"))
	lines = append(lines, "Has MCP service: "+tern(d.Props.MCP != nil && d.Props.MCP.McpService != nil, check, "x"))
	lines = append(lines, "", "Comment out this component when debugging is complete")
	return strings.Join(lines, "\n")
}

func tern(condition bool, yes, no string) string {
	if condition {
		return yes
	}
	return no
}
