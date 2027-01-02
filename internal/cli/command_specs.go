// commandSpec 是子命令的元信息：根帮助与 CLI Skill 清单都从这张表生成，
// 新增子命令时在 commandSpecs 里登记一条即可，两处同步刷新。
package cli

// commandSpec 描述一个子命令的签名、一行说明、关键 flag 与示例。
type commandSpec struct {
	Name      string
	Aliases   []string
	Signature string
	Summary   string
	Flags     []string
	Examples  []string
}

// commandSpecs 按面向任务的分组列出 tnt 的全部子命令。
var commandSpecs = []commandSpec{
	{
		Name:      "ls",
		Signature: "tnt ls [--json] [-q]",
		Summary:   "列出最近的聊天会话，交互终端里可选一条继续",
		Flags:     []string{"--json", "-q", "--format"},
		Examples: []string{
			"tnt ls --json | jq '.sessions[].id'",
			"tnt ls -q | head -5",
		},
	},
	{
		Name:      "session",
		Signature: "tnt session <list|export|import|delete|search> [options]",
		Summary:   "管理单个会话：列表、导出/导入（可脱敏）、删除与全文检索",
		Flags:     []string{"--json", "-q", "--sanitize", "--output", "--limit"},
		Examples: []string{
			"tnt session list --json",
			"tnt session export <session-id> --sanitize --output session.json",
			"tnt session search \"migration\" --limit 20 --json",
		},
	},
	{
		Name:      "review",
		Signature: "tnt review [--base <ref>] [--uncommitted] [--pr <n>] [--format text|json]",
		Summary:   "对当前改动或指定 PR 跑 AI 评审",
		Flags:     []string{"--base", "--uncommitted", "--commit", "--range", "--pr", "--format", "--fix"},
		Examples: []string{
			"tnt review",
			"tnt review --uncommitted --format json",
			"tnt review --pr 42 --check",
		},
	},
	{
		Name:      "acp",
		Signature: "tnt acp [--agent <command>] [--socket <path>]",
		Summary:   "独立运行 ACP 控制端（不启动 TUI），桥接运行中的 tnt 会话或托管外部 ACP 智能体",
		Flags:     []string{"--agent", "--socket"},
		Examples: []string{
			"tnt acp",
			"tnt acp --agent 'my-acp-agent'",
		},
	},
	{
		Name:      "checks",
		Signature: "tnt checks [action] [--pr <url>]",
		Summary:   "查看或触发仓库检查状态（仅支持 text 输出）",
		Flags:     []string{"--pr", "--format text"},
		Examples:  []string{"tnt checks", "tnt checks --pr https://github.com/owner/repo/pull/1"},
	},
	{
		Name:      "schedule",
		Signature: "tnt schedule <list|add|remove|enable|disable|run|history|daemon> [options]",
		Summary:   "按 cron / 间隔 / 事件调度定时任务",
		Flags:     []string{"--name", "--task-prompt", "--cron", "--every", "--event", "--workspace", "--json", "-q"},
		Examples: []string{
			"tnt schedule list -q",
			"tnt schedule add --name nightly --task-prompt \"run tests\" --every 1h",
			"tnt schedule history <task-id> --json",
		},
	},
	{
		Name:      "goals",
		Signature: "tnt goals <list|show|add|pause|resume|approve|drop|stop-all> [options]",
		Summary:   "管理自主目标：查看、新增、暂停/恢复与预算",
		Flags:     []string{"--title", "--detail", "--workspace", "--max-runs", "--max-tokens", "--max-cost", "--json", "-q"},
		Examples: []string{
			"tnt goals list -q",
			"tnt goals add --title \"ship docs\" --workspace . --max-runs 5",
			"tnt goals show <goal-id> --json",
		},
	},
	{
		Name:      "usage",
		Aliases:   []string{"stats"},
		Signature: "tnt usage [--days <n>] [--json]",
		Summary:   "本地 token 用量、成本与每日热力图",
		Flags:     []string{"--days", "--json", "--format"},
		Examples:  []string{"tnt usage", "tnt usage --days 7 --json"},
	},
	{
		Name:      "models",
		Signature: "tnt models [--json] [-q]",
		Summary:   "列出已配置的模型、默认选择与密钥是否就绪",
		Flags:     []string{"--json", "-q"},
		Examples:  []string{"tnt models -q", "tnt models --json"},
	},
	{
		Name:      "config",
		Signature: "tnt config <list|get|set|unset> [key] [value] [--layer user|project|local]",
		Summary:   "读写统一设置并显示胜出来源",
		Flags:     []string{"--layer", "--json", "-q"},
		Examples: []string{
			"tnt config list -q",
			"tnt config get model",
			"tnt config set readonly true --layer project",
		},
	},
	{
		Name:      "trust",
		Signature: "tnt trust [list|trust|untrust|programs] [path] [--yes] [--json]",
		Summary:   "查看、授予或撤销项目目录信任与项目内程序批准",
		Flags:     []string{"--yes", "--revoke", "--dir", "--json", "-q"},
		Examples: []string{
			"tnt trust list --json",
			"tnt trust --yes",
			"tnt trust programs --json",
		},
	},
	{
		Name:      "login",
		Signature: "tnt login [--server <url>] [--no-browser]",
		Summary:   "在浏览器里登录并确认设备授权，把凭证保存到本机",
		Flags:     []string{"--server", "--no-browser"},
		Examples:  []string{"tnt login", "tnt login --no-browser"},
	},
	{
		Name:      "auth",
		Signature: "tnt auth <list|switch|export|import> [options]",
		Summary:   "查看登录状态与多账号凭证、切换账号、导出/导入凭证元数据",
		Flags:     []string{"--json", "-q"},
		Examples:  []string{"tnt auth list", "tnt auth list -q", "tnt auth switch <provider> <id>"},
	},
	{
		Name:      "mcp",
		Signature: "tnt mcp <list|get|add|remove|enable|disable|status> [name] [options]",
		Summary:   "管理 mcp.json 里的 MCP 服务器配置",
		Flags:     []string{"--json", "-q", "--command", "--arg", "--url"},
		Examples: []string{
			"tnt mcp list --json",
			"tnt mcp add github --command npx --arg -y --arg @modelcontextprotocol/server-github",
			"tnt mcp remove github",
		},
	},
	{
		Name:      "plugin",
		Signature: "tnt plugin <install|uninstall|update|list|search|enable|disable|marketplace> [name]",
		Summary:   "安装、更新与启停插件，管理插件市场",
		Flags:     []string{"--yes"},
		Examples:  []string{"tnt plugin list", "tnt plugin install <name> --yes", "tnt plugin marketplace list"},
	},
	{
		Name:      "subagent",
		Signature: "tnt subagent <list|read|cancel> [ref] [options]",
		Summary:   "查看、读取与取消子 agent 运行",
		Flags:     []string{"--parent", "--status", "--offset", "--limit", "--json", "-q"},
		Examples: []string{
			"tnt subagent list --json",
			"tnt subagent list -q",
			"tnt subagent cancel <ref>",
		},
	},
	{
		Name:      "audit",
		Signature: "tnt audit [--session [id]] [--limit n] [--since t] [--until t] [--json]",
		Summary:   "读取权限决定审计日志",
		Flags:     []string{"--session", "--limit", "--since", "--until", "--json"},
		Examples:  []string{"tnt audit --session --json", "tnt audit --limit 20"},
	},
	{
		Name:      "doctor",
		Signature: "tnt doctor [--clean] [--yes] [--json]",
		Summary:   "状态目录健康报告；--clean 应用保留策略",
		Flags:     []string{"--clean", "--yes", "--json"},
		Examples:  []string{"tnt doctor", "tnt doctor --json", "tnt doctor --clean --yes"},
	},
	{
		Name:      "storage",
		Signature: "tnt storage [--clean <target>] [--yes] [--json]",
		Summary:   "查看状态目录占用并清理指定项",
		Flags:     []string{"--clean", "--yes", "--json"},
		Examples:  []string{"tnt storage", "tnt storage --json"},
	},
	{
		Name:      "uninstall",
		Signature: "tnt uninstall [--purge] [--all] [--yes] [--json]",
		Summary:   "卸载 tnt 的全局数据",
		Flags:     []string{"--purge", "--all", "--yes", "--json"},
		Examples:  []string{"tnt uninstall --yes", "tnt uninstall --purge --all --yes"},
	},
	{
		Name:      "debug",
		Signature: "tnt debug <paths|config|agents> [--json] [-q]",
		Summary:   "排障用只读视图：全局路径、配置来源与可用 agent",
		Flags:     []string{"--json", "-q"},
		Examples:  []string{"tnt debug paths --json", "tnt debug agents -q"},
	},
	{
		Name:      "graph",
		Signature: "tnt graph <root> [--json] [--store <path>] [--no-cochange]",
		Summary:   "构建或查询代码仓库的符号与共变图",
		Flags:     []string{"--json", "--store", "--no-cochange"},
		Examples:  []string{"tnt graph . --json", "tnt graph . --store graph.sqlite"},
	},
	{
		Name:      "voice",
		Signature: "tnt voice <list|download|select|remove> [model]",
		Summary:   "管理本地语音模型：列出、下载、切换与删除",
		Flags:     []string{},
		Examples:  []string{"tnt voice list", "tnt voice download <model>"},
	},
	{
		Name:      "ssh",
		Signature: "tnt ssh <host> [--cwd <dir>] [-L|-R <port>]",
		Summary:   "通过 SSH 在远端目录里运行会话",
		Flags:     []string{"--cwd", "-L", "-R"},
		Examples:  []string{"tnt ssh devbox --cwd /srv/app"},
	},
	{
		Name:      "serve",
		Signature: "tnt serve [--port <n>] [--token <token>]",
		Summary:   "启动本地服务端（远程连接、定时任务宿主）",
		Flags:     []string{"--port", "--token"},
		Examples:  []string{"tnt serve --port 4310"},
	},
	{
		Name:      "remote",
		Signature: "tnt remote <url> [prompt] [--token <token>] | tnt remote --pair [--server <url>]",
		Summary:   "把终端 UI 连到 tnt serve 实例，或用 --pair 扫码把本机绑定到手机",
		Flags:     []string{"--token", "--pair", "--server", "--session-id"},
		Examples:  []string{"tnt remote http://127.0.0.1:4310", "tnt --remote", "tnt remote --pair"},
	},
	{
		Name:      "skills",
		Signature: "tnt skills <preview|add|update> [--global]",
		Summary:   "预览或安装从命令注册表生成的 CLI 速查 Skill",
		Flags:     []string{"--global", "-g"},
		Examples: []string{
			"tnt skills preview",
			"tnt skills add",
			"tnt skills update --global",
		},
	},
	{
		Name:      "manual",
		Signature: "tnt manual [query] [--domain <name>]",
		Summary:   "搜索内置工程手册；不带关键词时显示总索引",
		Flags:     []string{"--domain"},
		Examples: []string{
			"tnt manual",
			"tnt manual git lost commit",
			"tnt manual --domain docker port already in use",
		},
	},
}
