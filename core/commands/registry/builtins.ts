import type { CommandDescriptor } from "./types.js";

/**
 * The built-in command declarations shared by every surface, mirroring the
 * CLI's table in `extensions/cli/src/ui/commands/builtins.ts` (names and
 * `descriptionKey`s verbatim). Descriptors carry i18n keys, not translated
 * text, so a locale switch is picked up whenever a host rebuilds its list.
 *
 * Surface restrictions are the exception, not the rule: `ide`, `exit`,
 * `theme`, `config`, `vim` and `debug` only exist in the terminal,
 * everything else is offered everywhere and each host decides how to render
 * its action.
 */
function builtin(
  name: string,
  descriptionKey: string,
  extra: Partial<CommandDescriptor> = {},
): CommandDescriptor {
  return {
    name,
    descriptionKey,
    kind: "system",
    source: "builtin",
    ...extra,
  };
}

export const BUILTIN_COMMAND_DESCRIPTORS: CommandDescriptor[] = [
  builtin("help", "cmd.help"),
  builtin("clear", "cmd.clear", { immediate: true }),
  builtin("update", "cmd.update"),
  builtin("theme", "cmd.theme", { surfaces: ["cli"] }),
  builtin("config", "cmd.config", {
    surfaces: ["cli"],
    subcommands: [
      { name: "list", descriptionKey: "config.sub.list" },
      { name: "get", descriptionKey: "config.sub.get" },
      { name: "set", descriptionKey: "config.sub.set" },
      { name: "unset", descriptionKey: "config.sub.unset" },
    ],
  }),
  builtin("info", "cmd.info"),
  builtin("model", "cmd.model"),
  builtin("brief", "cmd.brief"),
  builtin("vim", "cmd.vim", { surfaces: ["cli"] }),
  builtin("debug", "cmd.debug", { surfaces: ["cli"] }),
  builtin("think", "cmd.think", {
    // The depth is a fixed vocabulary, so completion can offer it: typing
    // `/think ` is how a reader switches without guessing the words.
    subcommands: [
      { name: "off", descriptionKey: "thought.level.off" },
      { name: "low", descriptionKey: "thought.level.low" },
      { name: "medium", descriptionKey: "thought.level.medium" },
      { name: "high", descriptionKey: "thought.level.high" },
      { name: "xhigh", descriptionKey: "thought.level.xhigh" },
      { name: "max", descriptionKey: "thought.level.max" },
      { name: "default", descriptionKey: "think.default" },
    ],
  }),
  builtin("mcp", "cmd.mcp", {
    subcommands: [
      { name: "list", descriptionKey: "mcp.sub.list" },
      { name: "market", descriptionKey: "mcp.sub.market" },
      { name: "search", descriptionKey: "mcp.sub.search" },
      { name: "install", descriptionKey: "mcp.sub.install" },
      { name: "remove", descriptionKey: "mcp.sub.remove" },
      { name: "enable", descriptionKey: "mcp.sub.enable" },
      { name: "disable", descriptionKey: "mcp.sub.disable" },
    ],
  }),
  builtin("init", "cmd.init", { kind: "prompt" }),
  builtin("compact", "cmd.compact"),
  builtin("resume", "cmd.resume"),
  builtin("fork", "cmd.fork"),
  builtin("tree", "cmd.tree"),
  builtin("title", "cmd.title"),
  builtin("goal", "cmd.goal"),
  builtin("plugins", "cmd.plugins", {
    subcommands: [
      { name: "list", descriptionKey: "plugin.sub.list" },
      { name: "install", descriptionKey: "plugin.sub.install" },
      { name: "uninstall", descriptionKey: "plugin.sub.uninstall" },
      { name: "search", descriptionKey: "plugin.sub.search" },
      { name: "enable", descriptionKey: "plugin.sub.enable" },
      { name: "disable", descriptionKey: "plugin.sub.disable" },
      { name: "marketplace", descriptionKey: "plugin.sub.marketplace" },
    ],
  }),
  builtin("worktree", "cmd.worktree"),
  builtin("output-style", "cmd.outputStyle"),
  builtin("peer", "cmd.peer"),
  builtin("loop", "cmd.loop"),
  builtin("meeting", "cmd.meeting", {
    subcommands: [
      { name: "status", descriptionKey: "meeting.sub.status" },
      { name: "say", descriptionKey: "meeting.sub.say" },
      { name: "review", descriptionKey: "meeting.sub.review" },
      { name: "summary", descriptionKey: "meeting.sub.summary" },
      { name: "stop", descriptionKey: "meeting.sub.stop" },
      { name: "merge", descriptionKey: "meeting.sub.merge" },
      { name: "permissions", descriptionKey: "meeting.sub.permissions" },
    ],
  }),
  builtin("ide", "cmd.ide", { surfaces: ["cli"] }),
  builtin("lsp", "cmd.lsp", { surfaces: ["cli"] }),
  builtin("diagnostics", "cmd.diagnostics"),
  builtin("index", "cmd.index"),
  builtin("rename", "cmd.rename"),
  builtin("exit", "cmd.exit", { surfaces: ["cli"] }),
  builtin("jobs", "cmd.jobs"),
  builtin("tasks", "cmd.tasks"),
  builtin("cost", "cmd.cost"),
  builtin("usage", "cmd.usage", { surfaces: ["cli"] }),
  builtin("ssh", "cmd.ssh", {
    surfaces: ["cli"],
    subcommands: [
      { name: "status", descriptionKey: "ssh.sub.status" },
      { name: "disconnect", descriptionKey: "ssh.sub.disconnect" },
    ],
  }),
  builtin("sessions", "cmd.sessions"),
  builtin("subagents", "cmd.subagents"),
  builtin("workflow", "cmd.workflow"),
  builtin("workflows", "cmd.workflows"),
  builtin("back", "cmd.back"),
  builtin("parent", "cmd.parent"),
  builtin("todos", "cmd.todos"),
  builtin("profile", "cmd.profile"),
  builtin("plan", "cmd.plan", {
    subcommands: [{ name: "edit", descriptionKey: "plan.sub.edit" }],
  }),
  builtin("import-skill", "cmd.importSkill", { kind: "prompt" }),
  builtin("export", "cmd.export"),
  builtin("import", "cmd.import"),
  builtin("context", "cmd.context"),
  builtin("permissions", "cmd.permissions", {
    subcommands: [
      { name: "list", descriptionKey: "permissions.sub.list" },
      { name: "add", descriptionKey: "permissions.sub.add" },
      { name: "remove", descriptionKey: "permissions.sub.remove" },
      { name: "mode", descriptionKey: "permissions.sub.mode" },
    ],
  }),
  builtin("memory", "cmd.memory", {
    subcommands: [
      { name: "list", descriptionKey: "memory.sub.list" },
      { name: "show", descriptionKey: "memory.sub.show" },
      { name: "enable", descriptionKey: "memory.sub.enable" },
      { name: "disable", descriptionKey: "memory.sub.disable" },
      { name: "consolidate", descriptionKey: "memory.sub.consolidate" },
      { name: "auto", descriptionKey: "memory.sub.auto" },
      { name: "remove", descriptionKey: "memory.sub.remove" },
      { name: "undo", descriptionKey: "memory.sub.undo" },
    ],
  }),
  builtin("hooks", "cmd.hooks", {
    subcommands: [
      { name: "list", descriptionKey: "hooks.sub.list" },
      { name: "enable", descriptionKey: "hooks.sub.enable" },
      { name: "disable", descriptionKey: "hooks.sub.disable" },
    ],
  }),
  builtin("skills", "cmd.skills", {
    // The host appends the installed skill names after these management
    // verbs, so `/skills <name>` still runs a skill from completion.
    subcommands: [
      { name: "list", descriptionKey: "skills.sub.list" },
      { name: "enable", descriptionKey: "skills.sub.enable" },
      { name: "disable", descriptionKey: "skills.sub.disable" },
    ],
  }),
  builtin("agents", "cmd.agents", {
    subcommands: [{ name: "list", descriptionKey: "agents.sub.list" }],
  }),
  builtin("language", "language.title", {
    // Locale names only; the host fills in each locale's label (the CLI's
    // LOCALES/LOCALE_LABELS today: en, zh-CN).
    subcommands: [{ name: "en" }, { name: "zh-CN" }],
  }),
];

/**
 * Commands available while attached to a remote session. A separate set, not
 * an addition to the builtins: `exit` appears in both because the remote
 * surface offers it on its own.
 */
export const REMOTE_COMMAND_DESCRIPTORS: CommandDescriptor[] = [
  builtin("exit", "cmd.exit", { source: "remote", surfaces: ["cli"] }),
  builtin("diff", "cmd.diff", { source: "remote", surfaces: ["cli"] }),
  builtin("apply", "cmd.apply", { source: "remote", surfaces: ["cli"] }),
];
