// 多个命令共享的基础选项，字段名使用命令行 flag 名保持直接兼容。
//
// 来源：core/commands/BaseCommandOptions.ts
package commands

// BaseCommandOptions 是各命令共享的基础选项。
type BaseCommandOptions struct {
	// Config 是配置文件路径（--config）。
	Config string `json:"config,omitempty"`
	// Org 是本次会话使用的组织 slug（--org）。
	Org string `json:"org,omitempty"`
	// Rule 是规则规格列表（--rule）。
	Rule []string `json:"rule,omitempty"`
	// Mcp 是来自 hub 的 MCP server slug 列表（--mcp）。
	Mcp []string `json:"mcp,omitempty"`
	// Model 是来自 hub 的模型 slug 列表（--model）。
	Model []string `json:"model,omitempty"`
	// Prompt 是来自 hub 的 prompt slug 列表（--prompt）。
	Prompt []string `json:"prompt,omitempty"`
	// Allow 是允许的工具列表（--allow）。
	Allow []string `json:"allow,omitempty"`
	// Ask 是需要询问权限的工具列表（--ask）。
	Ask []string `json:"ask,omitempty"`
	// Exclude 是排除使用的工具列表（--exclude）。
	Exclude []string `json:"exclude,omitempty"`
	// Agent 是本地 agent markdown 文件（--agent）。
	Agent string `json:"agent,omitempty"`
	// TrustProject 表示信任本项目的设置、hooks 与 MCP server（--trust-project）。
	TrustProject bool `json:"trustProject,omitempty"`
	// BetaUploadArtifactTool 启用 beta UploadArtifact 工具。
	BetaUploadArtifactTool bool `json:"betaUploadArtifactTool,omitempty"`
}

// ExtendedCommandOptions 在基础选项上增加 verbose 与工具控制 flag。
type ExtendedCommandOptions struct {
	BaseCommandOptions
	// Verbose 启用 verbose 日志。
	Verbose bool `json:"verbose,omitempty"`
	// Readonly 以 plan 模式启动（向后兼容）。
	Readonly bool `json:"readonly,omitempty"`
	// Auto 以 auto 模式启动（允许所有工具）。
	Auto bool `json:"auto,omitempty"`
	// Format 是 --format 选定的输出格式（无头模式的 JSON 模式会注入系统提示）。
	Format string `json:"format,omitempty"`
	// Mode 是启动权限模式：agent、plan 或 auto。
	Mode string `json:"mode,omitempty"`
}
