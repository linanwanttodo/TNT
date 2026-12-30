// CLI 命令共享选项定义与父命令选项继承。
//
// TS 原版通过 commander 给每个 Command 注册同一组公共选项，并在子命令入口把
// 父命令的选项合并进来。Go 侧没有 commander，这里保留等价的数据描述与合并函数，
// 供批 17 的命令注册表复用。
//
// 来源：extensions/cli/src/config/sharedOptions.ts
package config

// CommonOptionSpec 描述一个共享选项；Repeatable 对应 TS 中按数组累加的写法。
type CommonOptionSpec struct {
	Flag        string
	Description string
	Repeatable  bool
}

// commonOptions 与 TS 中 command.option(...) 的顺序、文案保持一致。
var commonOptions = []CommonOptionSpec{
	{Flag: "--config <path>", Description: "Configuration file for the assistant (a local file path; hub slugs are refused)"},
	{Flag: "--org <slug>", Description: "Organization slug to use for this session (supported only in headless mode)"},
	{Flag: "--readonly", Description: "Deprecated alias for plan mode"},
	{Flag: "--auto", Description: "Deprecated alias for bypassPermissions (all tools allowed)"},
	{Flag: "--permission-mode <mode>", Description: "Permission mode: ask, plan, auto, yolo"},
	{Flag: "--dangerously-skip-permissions", Description: "Allow bypassPermissions mode: every tool runs without asking"},
	{Flag: "--mode <mode>", Description: "Legacy mode entry: agent (default), plan, or auto (bypassPermissions)"},
	{Flag: "--trust-project", Description: "Trust this project's settings, hooks and MCP servers for their current contents"},
	{Flag: "--verbose", Description: "Enable verbose logging"},
	{Flag: "--beta-status-tool", Description: "Enable beta status tool"},
	{Flag: "--rule <rule>", Description: "Add a rule (can be a file path, hub slug, or string content). Can be specified multiple times.", Repeatable: true},
	{Flag: "--mcp <slug>", Description: "Deprecated: MCP servers were loaded from the hub, which has been removed. Add MCP servers to the assistant configuration file instead.", Repeatable: true},
	{Flag: "--model <slug>", Description: "Deprecated: model packages were loaded from the hub, which has been removed. Add models to the assistant configuration file instead.", Repeatable: true},
	{Flag: "--prompt <prompt>", Description: "Add to the initial user message (can be a file path, hub slug, or string content). Can be specified multiple times.", Repeatable: true},
	{Flag: "--allow <tool>", Description: "Allow specified tool (overrides default policies). Can be specified multiple times.", Repeatable: true},
	{Flag: "--ask <tool>", Description: "Ask for permission before using specified tool (overrides default policies). Can be specified multiple times.", Repeatable: true},
	{Flag: "--exclude <tool>", Description: "Exclude specified tool from use (overrides default policies). Can be specified multiple times.", Repeatable: true},
	{Flag: "--agent <path>", Description: "Load an agent from a local markdown path (hub loading has been removed)"},
}

// AddCommonOptions 在传入的选项列表后追加共享选项并返回。
func AddCommonOptions(options []CommonOptionSpec) []CommonOptionSpec {
	return append(options, commonOptions...)
}

// inheritableOptions 是子命令未提供时需要从父命令继承的选项名。
var inheritableOptions = []string{
	"config",
	"org",
	"readonly",
	"auto",
	"tools",
	"verbose",
	"rule",
	"mcp",
	"model",
	"prompt",
	"allow",
	"ask",
	"exclude",
	"agent",
	"maxSteps",
}

// MergeParentOptions 把父命令已解析但子命令未提供的选项合并进子命令选项。
func MergeParentOptions(parentOpts, options map[string]any) map[string]any {
	merged := make(map[string]any, len(options))
	for key, value := range options {
		merged[key] = value
	}
	for _, name := range inheritableOptions {
		if value, ok := parentOpts[name]; ok && value != nil {
			if _, exists := merged[name]; !exists || merged[name] == nil {
				merged[name] = value
			}
		}
	}
	return merged
}
