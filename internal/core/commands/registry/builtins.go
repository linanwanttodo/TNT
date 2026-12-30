// 各界面共享的内置命令声明，对应 CLI 的 builtins 表（名称与 descriptionKey
// 逐字一致）。描述符携带 i18n key 而非译后文本，宿主重建列表时即感知语言切换。
// 界面限制是例外而非常态：ide、exit、theme、config、vim、debug 等仅存在于
// 终端，其余命令在所有界面提供，由各宿主决定如何呈现动作。
//
// 来源：core/commands/registry/builtins.ts
package registry

func builtin(name, descriptionKey string, configure ...func(*CommandDescriptor)) CommandDescriptor {
	descriptor := CommandDescriptor{
		Name:           name,
		DescriptionKey: descriptionKey,
		Kind:           CommandKindSystem,
		Source:         CommandSourceBuiltin,
	}
	for _, apply := range configure {
		apply(&descriptor)
	}
	return descriptor
}

func withImmediate() func(*CommandDescriptor) {
	return func(d *CommandDescriptor) { d.Immediate = true }
}

func withKind(kind CommandKind) func(*CommandDescriptor) {
	return func(d *CommandDescriptor) { d.Kind = kind }
}

func withSurfaces(surfaces ...CommandSurface) func(*CommandDescriptor) {
	return func(d *CommandDescriptor) { d.Surfaces = surfaces }
}

func withSource(source CommandSource) func(*CommandDescriptor) {
	return func(d *CommandDescriptor) { d.Source = source }
}

func withSubcommands(subcommands ...CommandSubcommand) func(*CommandDescriptor) {
	return func(d *CommandDescriptor) { d.Subcommands = subcommands }
}

func sub(name, descriptionKey string) CommandSubcommand {
	return CommandSubcommand{Name: name, DescriptionKey: descriptionKey}
}

// BuiltinCommandDescriptors 是内置命令描述符表（TS 名 BUILTIN_COMMAND_DESCRIPTORS）。
var BuiltinCommandDescriptors = []CommandDescriptor{
	builtin("help", "cmd.help"),
	builtin("clear", "cmd.clear", withImmediate()),
	builtin("update", "cmd.update"),
	builtin("theme", "cmd.theme", withSurfaces("cli")),
	builtin("config", "cmd.config", withSurfaces("cli"), withSubcommands(
		sub("list", "config.sub.list"),
		sub("get", "config.sub.get"),
		sub("set", "config.sub.set"),
		sub("unset", "config.sub.unset"),
	)),
	builtin("info", "cmd.info"),
	builtin("model", "cmd.model"),
	builtin("brief", "cmd.brief"),
	builtin("vim", "cmd.vim", withSurfaces("cli")),
	builtin("debug", "cmd.debug", withSurfaces("cli")),
	builtin("think", "cmd.think", withSubcommands(
		// 深度是固定词表，补全可直接提供：输入 `/think ` 即可切换。
		sub("off", "thought.level.off"),
		sub("low", "thought.level.low"),
		sub("medium", "thought.level.medium"),
		sub("high", "thought.level.high"),
		sub("xhigh", "thought.level.xhigh"),
		sub("max", "thought.level.max"),
		sub("default", "think.default"),
	)),
	builtin("mcp", "cmd.mcp", withSubcommands(
		sub("list", "mcp.sub.list"),
		sub("market", "mcp.sub.market"),
		sub("search", "mcp.sub.search"),
		sub("install", "mcp.sub.install"),
		sub("remove", "mcp.sub.remove"),
		sub("enable", "mcp.sub.enable"),
		sub("disable", "mcp.sub.disable"),
	)),
	builtin("init", "cmd.init", withKind(CommandKindPrompt)),
	builtin("compact", "cmd.compact"),
	builtin("resume", "cmd.resume"),
	builtin("fork", "cmd.fork"),
	builtin("tree", "cmd.tree"),
	builtin("title", "cmd.title"),
	builtin("goal", "cmd.goal"),
	builtin("plugins", "cmd.plugins", withSubcommands(
		sub("list", "plugin.sub.list"),
		sub("install", "plugin.sub.install"),
		sub("uninstall", "plugin.sub.uninstall"),
		sub("update", "plugin.sub.update"),
		sub("search", "plugin.sub.search"),
		sub("enable", "plugin.sub.enable"),
		sub("disable", "plugin.sub.disable"),
		sub("marketplace", "plugin.sub.marketplace"),
	)),
	builtin("worktree", "cmd.worktree"),
	builtin("output-style", "cmd.outputStyle"),
	builtin("peer", "cmd.peer"),
	builtin("loop", "cmd.loop"),
	builtin("meeting", "cmd.meeting", withSubcommands(
		sub("status", "meeting.sub.status"),
		sub("say", "meeting.sub.say"),
		sub("review", "meeting.sub.review"),
		sub("summary", "meeting.sub.summary"),
		sub("stop", "meeting.sub.stop"),
		sub("merge", "meeting.sub.merge"),
		sub("permissions", "meeting.sub.permissions"),
	)),
	builtin("ide", "cmd.ide", withSurfaces("cli")),
	builtin("lsp", "cmd.lsp", withSurfaces("cli")),
	builtin("diagnostics", "cmd.diagnostics"),
	builtin("index", "cmd.index"),
	builtin("rename", "cmd.rename"),
	builtin("exit", "cmd.exit", withSurfaces("cli")),
	builtin("jobs", "cmd.jobs"),
	builtin("tasks", "cmd.tasks"),
	builtin("cost", "cmd.cost"),
	builtin("usage", "cmd.usage", withSurfaces("cli")),
	builtin("ssh", "cmd.ssh", withSurfaces("cli"), withSubcommands(
		sub("status", "ssh.sub.status"),
		sub("disconnect", "ssh.sub.disconnect"),
	)),
	builtin("sessions", "cmd.sessions"),
	builtin("subagents", "cmd.subagents"),
	builtin("workflow", "cmd.workflow"),
	builtin("workflows", "cmd.workflows"),
	builtin("back", "cmd.back"),
	builtin("parent", "cmd.parent"),
	builtin("todos", "cmd.todos"),
	builtin("profile", "cmd.profile"),
	builtin("plan", "cmd.plan", withSubcommands(
		sub("edit", "plan.sub.edit"),
	)),
	builtin("import-skill", "cmd.importSkill", withKind(CommandKindPrompt)),
	builtin("export", "cmd.export"),
	builtin("import", "cmd.import"),
	builtin("context", "cmd.context"),
	builtin("permissions", "cmd.permissions", withSubcommands(
		sub("list", "permissions.sub.list"),
		sub("add", "permissions.sub.add"),
		sub("remove", "permissions.sub.remove"),
		sub("mode", "permissions.sub.mode"),
	)),
	builtin("memory", "cmd.memory", withSubcommands(
		sub("list", "memory.sub.list"),
		sub("show", "memory.sub.show"),
		sub("enable", "memory.sub.enable"),
		sub("disable", "memory.sub.disable"),
		sub("consolidate", "memory.sub.consolidate"),
		sub("auto", "memory.sub.auto"),
		sub("remove", "memory.sub.remove"),
		sub("undo", "memory.sub.undo"),
	)),
	builtin("hooks", "cmd.hooks", withSubcommands(
		sub("list", "hooks.sub.list"),
		sub("enable", "hooks.sub.enable"),
		sub("disable", "hooks.sub.disable"),
	)),
	builtin("skills", "cmd.skills", withSubcommands(
		// 宿主会在这些管理动词后追加已安装技能名，`/skills <name>` 仍可运行技能。
		sub("list", "skills.sub.list"),
		sub("enable", "skills.sub.enable"),
		sub("disable", "skills.sub.disable"),
	)),
	builtin("agents", "cmd.agents", withSubcommands(
		sub("list", "agents.sub.list"),
	)),
	builtin("language", "language.title", withSubcommands(
		// 只有语言名；各 locale 的标签由宿主填充（目前为 en、zh-CN）。
		CommandSubcommand{Name: "en"},
		CommandSubcommand{Name: "zh-CN"},
	)),
}

// RemoteCommandDescriptors 是连接远程会话时可用的命令集合。
var RemoteCommandDescriptors = []CommandDescriptor{
	builtin("exit", "cmd.exit", withSource("remote"), withSurfaces("cli")),
	builtin("diff", "cmd.diff", withSource("remote"), withSurfaces("cli")),
	builtin("apply", "cmd.apply", withSource("remote"), withSurfaces("cli")),
}
