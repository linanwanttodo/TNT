// 检测当前进程是否由 CLI agent 宿主启动：读取宿主环境变量，给出宿主名与非交互判定。
// 环境变量名与宿主名均按大小写不敏感处理；显式 --format 优先于自动判定。
package startup

import (
	"os"
	"strings"

	"golang.org/x/term"
)

// AgentEnvironment 是检测到的 agent 宿主信息。
type AgentEnvironment struct {
	AgentName string
	IsAgent   bool
}

// agentEnvMarkers 把已知宿主的环境变量（小写）映射到统一宿主名。
var agentEnvMarkers = []struct {
	names []string
	name  string
}{
	{names: []string{"claudecode", "claude_code", "claude_code_entrypoint"}, name: "claude-code"},
	{names: []string{"codex_sandbox", "codex_sandbox_network_disabled", "codex_session_id"}, name: "codex"},
	{names: []string{"cursor_trace_id", "cursor_session_id", "cursor_agent"}, name: "cursor"},
	{names: []string{"gemini_cli", "gemini_cli_session_id", "gemini_code"}, name: "gemini"},
	{names: []string{"pi_agent", "pi_coding_agent", "pi_session_id"}, name: "pi"},
}

// agentNameAliases 把 AI_AGENT 的原始取值归一化成宿主名。
var agentNameAliases = map[string]string{
	"claude":      "claude-code",
	"claudecode":  "claude-code",
	"claude-code": "claude-code",
	"claude_code": "claude-code",
	"codex":       "codex",
	"cursor":      "cursor",
	"gemini":      "gemini",
	"pi":          "pi",
}

// truthyEnvValue 判断环境变量取值是否表示已启用（空串与常见否定值不算）。
func truthyEnvValue(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "0", "false", "no", "off":
		return false
	}
	return true
}

// normalizeAgentName 取小写并去掉空白，让大小写不同的宿主名落到同一个标识。
func normalizeAgentName(value, fallback string) string {
	name := strings.ToLower(strings.TrimSpace(value))
	name = strings.Join(strings.Fields(name), "-")
	if name == "" || name == "1" || name == "true" || name == "yes" || name == "on" {
		return fallback
	}
	if alias, ok := agentNameAliases[name]; ok {
		return alias
	}
	return name
}

// DetectAgentEnv 读取进程环境，返回 agent 宿主信息。
func DetectAgentEnv() AgentEnvironment {
	values := map[string]string{}
	for _, entry := range os.Environ() {
		key, value, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		values[strings.ToLower(key)] = value
	}
	for _, marker := range agentEnvMarkers {
		for _, name := range marker.names {
			if truthyEnvValue(values[name]) {
				return AgentEnvironment{AgentName: marker.name, IsAgent: true}
			}
		}
	}
	if truthyEnvValue(values["ai_agent"]) {
		return AgentEnvironment{AgentName: normalizeAgentName(values["ai_agent"], "agent"), IsAgent: true}
	}
	return AgentEnvironment{}
}

// AgentName 返回检测到的宿主名；不在 agent 宿主中时为空。
func AgentName() string {
	return DetectAgentEnv().AgentName
}

// IsAgent 报告当前进程是否运行在 agent 宿主中。
func IsAgent() bool {
	return DetectAgentEnv().IsAgent
}

// ResolveFormat 返回生效的输出格式：显式 --format 覆盖自动判定，
// 未指定时 agent 宿主默认使用 agent 格式。
func ResolveFormat(requested string, env AgentEnvironment) string {
	if requested != "" {
		return requested
	}
	if env.IsAgent {
		return "agent"
	}
	return ""
}

// 终端判定在测试里可替换，用来模拟 TTY / 非 TTY 组合。
var (
	stdinIsTerminal  = func() bool { return term.IsTerminal(int(os.Stdin.Fd())) }
	stdoutIsTerminal = func() bool { return term.IsTerminal(int(os.Stdout.Fd())) }
)

// NonInteractive 报告本次运行是否应走非交互路径：agent 宿主、
// stdin/stdout 任一非 TTY，或显式 FORCE_NO_TTY 都视为不可交互。
func NonInteractive() bool {
	if DetectAgentEnv().IsAgent {
		return true
	}
	if os.Getenv("FORCE_NO_TTY") == "true" {
		return true
	}
	return !stdinIsTerminal() || !stdoutIsTerminal()
}

// AgentPrefix 返回错误/日志标注用的宿主前缀；非 agent 环境为空串。
func AgentPrefix() string {
	env := DetectAgentEnv()
	if !env.IsAgent {
		return ""
	}
	return "[agent:" + env.AgentName + "] "
}
