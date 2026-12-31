// 文件说明：本文件定义智能体提供方注册表。
// 注册表记录每个提供方的可执行文件名、默认参数和可选模型，
// 并通过检查 PATH 报告该提供方在当前机器上是否可用。
package providers

import (
	"os"
	"os/exec"
	"runtime"
	"strings"
)

// Model 描述某个提供方支持的一个模型选项。
// 字段与 AHP 会话中的模型标识保持一致，便于前端直接渲染模型选择器。
type Model struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Vendor      string `json:"provider,omitempty"`
	Description string `json:"description,omitempty"`
	IsDefault   bool   `json:"isDefault,omitempty"`
}

// Provider 描述一个已注册的智能体提供方。
// 前三个字段之外的可用性字段在每次解析时根据 PATH 实时填充。
type Provider struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Vendor      string   `json:"vendor,omitempty"`
	Binary      string   `json:"binary"`
	Args        []string `json:"args"`
	// Candidates 列出优先于 PATH 检查的绝对路径。
	// 用于二进制名与桌面启动器同名（例如 devin 指向 Electron 壳）的场景。
	Candidates []string `json:"-"`

	Models    []Model `json:"models"`
	Available bool    `json:"available"`
	Path      string  `json:"path,omitempty"`
}

// registry 保存内置提供方的静态定义。
// 顺序即桌面端与移动端选择器中的展示顺序，新增提供方只需在此追加。
var registry = []Provider{
	{
		ID:          "claude-code",
		Name:        "Claude Code",
		Description: "Anthropic's coding agent",
		Vendor:      "anthropic",
		Binary:      "claude-code-acp",
		Models: []Model{
			{ID: "claude-opus-5-5", Name: "Claude Opus 5.5", Vendor: "Anthropic", Description: "Most capable model for complex work", IsDefault: true},
			{ID: "claude-sonnet-5-5", Name: "Claude Sonnet 5.5", Vendor: "Anthropic", Description: "Balanced speed and capability"},
			{ID: "claude-haiku-5-5", Name: "Claude Haiku 5.5", Vendor: "Anthropic", Description: "Fast and lightweight"},
		},
	},
	{
		ID:          "codex",
		Name:        "Codex",
		Description: "OpenAI's coding agent",
		Vendor:      "openai",
		Binary:      "codex-acp",
		Models: []Model{
			{ID: "gpt-6-1-sol", Name: "GPT-6.1 Sol", Vendor: "OpenAI", Description: "Default model", IsDefault: true},
			{ID: "gpt-6-1-codex", Name: "GPT-6.1 Codex", Vendor: "OpenAI", Description: "Optimized for long coding sessions"},
			{ID: "gpt-6-1-mini", Name: "GPT-6.1 Mini", Vendor: "OpenAI", Description: "Fast responses for small changes"},
		},
	},
	{
		ID:          "gemini",
		Name:        "Gemini",
		Description: "Google's agent",
		Vendor:      "google",
		Binary:      "gemini",
		Args:        []string{"--experimental-acp"},
		Models: []Model{
			{ID: "gemini-4-pro", Name: "Gemini 4 Pro", Vendor: "Google", Description: "Large context understanding", IsDefault: true},
			{ID: "gemini-4-flash", Name: "Gemini 4 Flash", Vendor: "Google", Description: "Low latency"},
		},
	},
	{
		ID:          "junie",
		Name:        "Junie",
		Description: "JetBrains coding agent",
		Vendor:      "jetbrains",
		Binary:      "junie",
		Args:        []string{"--acp"},
		Models: []Model{
			{ID: "junie-2-2", Name: "Junie 2.2", Vendor: "JetBrains", IsDefault: true},
			{ID: "junie-2-2-fast", Name: "Junie 2.2 Fast", Vendor: "JetBrains"},
		},
	},
	{
		ID:          "copilot",
		Name:        "GitHub Copilot",
		Description: "GitHub's coding agent",
		Vendor:      "github",
		Binary:      "copilot",
		Args:        []string{"--acp"},
		Models: []Model{
			{ID: "copilot-gpt-6-1", Name: "GPT-6.1", Vendor: "OpenAI", IsDefault: true},
			{ID: "copilot-claude-sonnet-5-5", Name: "Claude Sonnet 5.5", Vendor: "Anthropic"},
		},
	},
	{
		ID:          "opencode",
		Name:        "OpenCode",
		Description: "Open-source terminal agent",
		Vendor:      "opencode",
		Binary:      "opencode",
		Args:        []string{"acp"},
		Models: []Model{
			{ID: "opencode-default", Name: "OpenCode Default", Vendor: "OpenCode", IsDefault: true},
			{ID: "opencode-fast", Name: "OpenCode Fast", Vendor: "OpenCode"},
		},
	},
	{
		ID:          "pi",
		Name:        "Pi.dev",
		Description: "Pi coding agent",
		Vendor:      "pi",
		Binary:      "pi",
		Args:        []string{"--acp"},
		Models: []Model{
			{ID: "pi-2", Name: "Pi 2", Vendor: "Pi.dev", IsDefault: true},
		},
	},
	{
		ID:          "antigravity",
		Name:        "Antigravity",
		Description: "Google Antigravity agent",
		Vendor:      "google",
		Binary:      "antigravity",
		Args:        []string{"--acp"},
		Models: []Model{
			{ID: "antigravity-gemini-4", Name: "Gemini 4", Vendor: "Google", IsDefault: true},
		},
	},
	{
		ID:          "devin",
		Name:        "Devin",
		Description: "Cognition's coding agent",
		Vendor:      "cognition",
		Binary:      "devin",
		Args:        []string{"acp"},
		// Devin 桌面版会在 /usr/local/bin 放置同名的 Electron 启动器，
		// 这里先按已知的 CLI 绝对路径查找，避免误启动图形界面。
		Candidates: []string{
			"/opt/Devin/resources/app/extensions/windsurf/devin/bin/devin",
		},
		Models: []Model{
			{ID: "devin-default", Name: "Devin", Vendor: "Cognition", Description: "Devin ACP 默认模型", IsDefault: true},
		},
	},
}

// List 返回全部提供方及其实时可用状态。
// 每次调用都会重新执行 PATH 查找，因此新增或移除二进制后无需重启进程。
func List() []Provider {
	// 分配结果切片，逐项复制并解析可用性。
	out := make([]Provider, 0, len(registry))
	for _, p := range registry {
		out = append(out, resolveOne(cloneProvider(p)))
	}
	return out
}

// Resolve 按标识查找提供方，并检查其二进制是否存在于 PATH 中。
// 找不到标识时返回 false；找到时返回带有可用性状态的副本。
func Resolve(id string) (Provider, bool) {
	// 遍历注册表匹配标识，命中后立即解析可用性。
	for _, p := range registry {
		if p.ID == id {
			return resolveOne(cloneProvider(p)), true
		}
	}
	return Provider{}, false
}

// resolveOne 根据 PATH 查找提供方的可执行文件并填充可用性字段。
// 查找到时将解析到的绝对路径写入 Path，否则保持不可用状态。
func resolveOne(p Provider) Provider {
	// 优先检查候选绝对路径，命中即视为可用。
	for _, candidate := range p.Candidates {
		if isExecutable(candidate) {
			p.Available = true
			p.Path = candidate
			return p
		}
	}
	// 通过 exec.LookPath 按照当前 PATH 查找二进制文件。
	path, err := exec.LookPath(p.Binary)
	if err != nil {
		p.Available = false
		return p
	}
	// 找到二进制后记录路径并标记为可用。
	p.Available = true
	p.Path = path
	return p
}

// isExecutable 判断给定路径是否为可直接执行的普通文件。
// 仅检查存在性与执行位，不验证文件内容。
func isExecutable(path string) bool {
	// 读取文件属性，失败或非普通文件直接排除。
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return false
	}
	// Windows 不维护执行位，文件是否可执行由扩展名与 PATHEXT 决定。
	if runtime.GOOS == "windows" {
		return true
	}
	return info.Mode().Perm()&0o111 != 0
}

// CommandLine 返回可直接交给 shell 执行的完整命令行。
// 优先使用解析到的绝对路径，参数依次用单引号转义以保留空格。
func (p Provider) CommandLine() string {
	// 首选解析到的绝对路径，未解析时退回原始二进制名。
	binary := p.Binary
	if p.Path != "" {
		binary = p.Path
	}
	// 拼接二进制与默认参数，形成 ACP 启动命令。
	parts := make([]string, 0, len(p.Args)+1)
	parts = append(parts, quoteShellArg(binary))
	for _, arg := range p.Args {
		parts = append(parts, quoteShellArg(arg))
	}
	return strings.Join(parts, " ")
}

// cloneProvider 深拷贝提供方定义，避免调用方修改共享的注册表。
// 参数与模型切片都在此复制，保证并发调用时互不影响。
func cloneProvider(p Provider) Provider {
	// 复制参数切片与模型切片。
	p.Args = append([]string(nil), p.Args...)
	p.Candidates = append([]string(nil), p.Candidates...)
	p.Models = append([]Model(nil), p.Models...)
	return p
}

// quoteShellArg 用单引号包裹参数，防止空格或特殊字符被 shell 拆分。
// 参数为空时返回一对空单引号，保持命令行结构稳定。
func quoteShellArg(s string) string {
	// 将内部单引号转义为 '\'' 形式后再整体包裹。
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
