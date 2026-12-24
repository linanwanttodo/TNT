import { describe, expect, it } from "vitest";

import {
  BUILTIN_COMMAND_DESCRIPTORS,
  REMOTE_COMMAND_DESCRIPTORS,
} from "./builtins.js";
import {
  createCommandRegistry,
  filterCommands,
  parseSlashInput,
} from "./registry.js";
import type { CommandDescriptor } from "./types.js";

function descriptor(
  name: string,
  extra: Partial<CommandDescriptor> = {},
): CommandDescriptor {
  return { name, kind: "system", source: "builtin", ...extra };
}

describe("createCommandRegistry", () => {
  it("keeps the first claim on a name and reports later ones as conflicts", () => {
    const builtin = descriptor("compact");
    const plugin = descriptor("compact", { source: "plugin" });
    const registry = createCommandRegistry([
      { source: "builtin", commands: [builtin] },
      { source: "plugin", commands: [plugin] },
    ]);

    expect(registry.commands).toEqual([builtin]);
    expect(registry.get("compact")).toBe(builtin);
    expect(registry.conflicts).toEqual([
      { name: "compact", winner: builtin, losers: [plugin] },
    ]);
  });

  it("compares names case-insensitively", () => {
    const registry = createCommandRegistry([
      { source: "builtin", commands: [descriptor("Init")] },
      {
        source: "custom",
        commands: [descriptor("init", { source: "custom" })],
      },
    ]);

    expect(registry.commands.map((command) => command.name)).toEqual(["Init"]);
    expect(registry.get("INIT")?.name).toBe("Init");
    expect(registry.get("/init")?.name).toBe("Init");
    expect(registry.conflicts[0].name).toBe("init");
  });

  it("lets an alias occupy its name and resolve through get", () => {
    const resume = descriptor("resume", { aliases: ["sessions"] });
    const squatter = descriptor("sessions", { source: "skill" });
    const registry = createCommandRegistry([
      { source: "builtin", commands: [resume] },
      { source: "skill", commands: [squatter] },
    ]);

    expect(registry.get("sessions")).toBe(resume);
    expect(registry.commands).toEqual([resume]);
    expect(registry.conflicts).toEqual([
      { name: "sessions", winner: resume, losers: [squatter] },
    ]);
  });

  it("rejects a command whose alias collides, even when its name is free", () => {
    const clear = descriptor("clear");
    const newcomer = descriptor("wipe", {
      source: "local",
      aliases: ["clear"],
    });
    const registry = createCommandRegistry([
      { source: "builtin", commands: [clear] },
      { source: "local", commands: [newcomer] },
    ]);

    expect(registry.commands).toEqual([clear]);
    expect(registry.get("wipe")).toBeUndefined();
    expect(registry.conflicts).toEqual([
      { name: "clear", winner: clear, losers: [newcomer] },
    ]);
  });

  it("does not treat a repeated alias on the same command as a conflict", () => {
    const registry = createCommandRegistry([
      {
        source: "builtin",
        commands: [
          descriptor("resume", { aliases: ["Resume", "sessions", "sessions"] }),
        ],
      },
    ]);

    expect(registry.commands).toHaveLength(1);
    expect(registry.conflicts).toEqual([]);
  });

  it("filters by surface, treating omitted surfaces as everywhere", () => {
    const registry = createCommandRegistry([
      { source: "builtin", commands: BUILTIN_COMMAND_DESCRIPTORS },
    ]);
    const vscodeNames = registry
      .listForSurface("vscode")
      .map((command) => command.name);
    const cliNames = registry
      .listForSurface("cli")
      .map((command) => command.name);

    expect(vscodeNames).not.toContain("ide");
    expect(vscodeNames).not.toContain("exit");
    expect(vscodeNames).not.toContain("theme");
    expect(vscodeNames).toContain("help");
    expect(cliNames).toContain("ide");
    expect(cliNames).toContain("exit");
    expect(cliNames).toContain("theme");
    expect(cliNames).toHaveLength(BUILTIN_COMMAND_DESCRIPTORS.length);
  });
});

describe("builtin descriptors", () => {
  it("covers the 54 CLI builtins with unique names", () => {
    expect(BUILTIN_COMMAND_DESCRIPTORS).toHaveLength(54);
    expect(
      new Set(BUILTIN_COMMAND_DESCRIPTORS.map((command) => command.name)).size,
    ).toBe(54);
    expect(
      BUILTIN_COMMAND_DESCRIPTORS.every(
        (command) => command.source === "builtin" && command.descriptionKey,
      ),
    ).toBe(true);
  });

  it("marks only init and import-skill as prompt commands", () => {
    const promptNames = BUILTIN_COMMAND_DESCRIPTORS.filter(
      (command) => command.kind === "prompt",
    ).map((command) => command.name);

    expect(promptNames).toEqual(["init", "import-skill"]);
  });

  it("marks clear immediate and restricts ide/exit/theme/config/vim/debug/usage/lsp to the CLI", () => {
    const byName = new Map(
      BUILTIN_COMMAND_DESCRIPTORS.map((command) => [command.name, command]),
    );

    expect(byName.get("clear")?.immediate).toBe(true);
    for (const name of [
      "ide",
      "exit",
      "theme",
      "config",
      "vim",
      "debug",
      "usage",
      "lsp",
    ]) {
      expect(byName.get(name)?.surfaces).toEqual(["cli"]);
    }
    for (const command of BUILTIN_COMMAND_DESCRIPTORS) {
      if (
        ![
          "ide",
          "exit",
          "theme",
          "config",
          "vim",
          "debug",
          "usage",
          "lsp",
        ].includes(
          command.name,
        )
      ) {
        expect(command.surfaces).toBeUndefined();
      }
    }
  });

  it("carries subcommands for think, mcp, team, meeting and language", () => {
    const byName = new Map(
      BUILTIN_COMMAND_DESCRIPTORS.map((command) => [command.name, command]),
    );

    expect(byName.get("think")?.subcommands?.map((sub) => sub.name)).toEqual([
      "off",
      "low",
      "medium",
      "high",
      "xhigh",
      "max",
      "default",
    ]);
    expect(byName.get("think")?.subcommands?.[3].descriptionKey).toBe(
      "thought.level.high",
    );
    expect(byName.get("mcp")?.subcommands?.map((sub) => sub.name)).toEqual([
      "list",
      "market",
      "search",
      "install",
      "remove",
      "enable",
      "disable",
    ]);
    expect(byName.get("team")?.subcommands?.map((sub) => sub.name)).toEqual([
      "tasks",
      "off",
      "create",
    ]);
    expect(byName.get("plugins")?.subcommands?.map((sub) => sub.name)).toEqual([
      "list",
      "install",
      "uninstall",
      "search",
      "enable",
      "disable",
      "marketplace",
    ]);
    expect(byName.get("meeting")?.subcommands?.map((sub) => sub.name)).toEqual([
      "status",
      "say",
      "review",
      "summary",
      "stop",
      "merge",
      "permissions",
    ]);
    expect(byName.get("meeting")?.subcommands?.[0].descriptionKey).toBe(
      "meeting.sub.status",
    );
    // Management commands are offered on every surface; only ide/exit/theme
    // and the CLI settings panel (/config) are terminal-only (asserted above).
    for (const name of [
      "context",
      "permissions",
      "memory",
      "hooks",
      "skills",
      "agents",
    ]) {
      expect(byName.get(name)?.surfaces).toBeUndefined();
      expect(byName.get(name)?.descriptionKey).toBe(`cmd.${name}`);
    }
    expect(byName.get("config")?.descriptionKey).toBe("cmd.config");
    expect(
      byName.get("permissions")?.subcommands?.map((sub) => sub.name),
    ).toEqual(["list", "add", "remove", "mode"]);
    expect(byName.get("config")?.subcommands?.map((sub) => sub.name)).toEqual([
      "list",
      "get",
      "set",
      "unset",
    ]);
    expect(byName.get("hooks")?.subcommands?.map((sub) => sub.name)).toEqual([
      "list",
      "enable",
      "disable",
    ]);
    expect(byName.get("skills")?.subcommands?.map((sub) => sub.name)).toEqual([
      "list",
      "enable",
      "disable",
    ]);
    // Locale labels are the host's to fill in.
    expect(byName.get("language")?.subcommands).toEqual([
      { name: "en" },
      { name: "zh-CN" },
    ]);
  });

  it("declares the remote-mode set as CLI-only remote commands", () => {
    expect(REMOTE_COMMAND_DESCRIPTORS.map((command) => command.name)).toEqual([
      "exit",
      "diff",
      "apply",
    ]);
    expect(
      REMOTE_COMMAND_DESCRIPTORS.every(
        (command) =>
          command.source === "remote" &&
          command.kind === "system" &&
          command.surfaces?.length === 1 &&
          command.surfaces[0] === "cli",
      ),
    ).toBe(true);
  });
});

describe("filterCommands", () => {
  const commands = [
    descriptor("reindex"),
    descriptor("resume", { aliases: ["sessions"] }),
    descriptor("rename"),
    descriptor("index"),
    descriptor("secret", { hidden: true }),
  ];

  it("ranks prefix matches before substring matches", () => {
    expect(
      filterCommands(commands, "in").map((command) => command.name),
    ).toEqual(["index", "reindex"]);
    expect(
      filterCommands(commands, "re").map((command) => command.name),
    ).toEqual(["reindex", "resume", "rename"]);
  });

  it("matches aliases, ranking alias-prefix after name-prefix", () => {
    expect(
      filterCommands(commands, "sess").map((command) => command.name),
    ).toEqual(["resume"]);
    expect(
      filterCommands(
        [descriptor("resume", { aliases: ["sessions"] }), descriptor("search")],
        "se",
      ).map((command) => command.name),
    ).toEqual(["search", "resume"]);
  });

  it("excludes hidden commands and honours the limit", () => {
    expect(filterCommands(commands, "secret")).toEqual([]);
    expect(filterCommands(commands, "").map((command) => command.name)).toEqual(
      ["reindex", "resume", "rename", "index"],
    );
    expect(filterCommands(commands, "/", 2)).toHaveLength(2);
    expect(
      filterCommands(commands, "re", 1).map((command) => command.name),
    ).toEqual(["reindex"]);
  });

  it("is case-insensitive and ignores a leading slash in the query", () => {
    expect(
      filterCommands(commands, "/RE").map((command) => command.name),
    ).toEqual(["reindex", "resume", "rename"]);
  });
});

describe("parseSlashInput", () => {
  it("parses a bare command and a command with plain arguments", () => {
    expect(parseSlashInput("/clear")).toEqual({
      name: "clear",
      normalizedName: "clear",
      args: [],
      rawArgs: "",
    });
    expect(parseSlashInput("/think high now")).toEqual({
      name: "think",
      normalizedName: "think",
      args: ["high", "now"],
      rawArgs: "high now",
    });
  });

  it("keeps the typed case in name and lowercases normalizedName", () => {
    expect(parseSlashInput("/Init")?.name).toBe("Init");
    expect(parseSlashInput("/Init")?.normalizedName).toBe("init");
  });

  it("honours single and double quotes and backslash escapes", () => {
    expect(parseSlashInput('/title "my session" draft')?.args).toEqual([
      "my session",
      "draft",
    ]);
    expect(parseSlashInput("/title 'my session'")?.args).toEqual([
      "my session",
    ]);
    expect(parseSlashInput('/title "say \\"hi\\""')?.args).toEqual([
      'say "hi"',
    ]);
    expect(parseSlashInput('/title "unterminated')?.args).toEqual([
      "unterminated",
    ]);
    expect(parseSlashInput('/title ""')?.args).toEqual([""]);
  });

  it("keeps backslashes outside quotes verbatim (Windows paths)", () => {
    expect(parseSlashInput("/import C:\\path\\file")?.args).toEqual([
      "C:\\path\\file",
    ]);
    expect(parseSlashInput("/import C:\\Users\\me\\my file.txt")?.args).toEqual(
      ["C:\\Users\\me\\my", "file.txt"],
    );
    expect(parseSlashInput("/title my\\ session")?.args).toEqual([
      "my\\",
      "session",
    ]);
    expect(parseSlashInput("/import trailing\\")?.args).toEqual(["trailing\\"]);
  });

  it("only escapes quote and backslash inside double quotes", () => {
    expect(parseSlashInput('/import "C:\\path\\file"')?.args).toEqual([
      "C:\\path\\file",
    ]);
    expect(parseSlashInput('/title "a\\\\b"')?.args).toEqual(["a\\b"]);
    expect(parseSlashInput("/title 'C:\\path\\file'")?.args).toEqual([
      "C:\\path\\file",
    ]);
  });

  it("returns null for anything that is not a slash at the start", () => {
    expect(parseSlashInput("hello")).toBeNull();
    expect(parseSlashInput(" /clear")).toBeNull();
    expect(parseSlashInput("run /clear")).toBeNull();
    expect(parseSlashInput("")).toBeNull();
    expect(parseSlashInput("/")).toBeNull();
    expect(parseSlashInput("/ clear")).toBeNull();
  });

  it("parses a path as a name the dispatch layer can reject as text", () => {
    const parsed = parseSlashInput("/usr/bin");

    expect(parsed?.name).toBe("usr");
    expect(parsed?.normalizedName).toBe("usr");
    expect(parsed?.rawArgs).toBe("/bin");
  });

  it("keeps plugin-style colon names intact", () => {
    expect(parseSlashInput("/my-plugin:deploy prod")?.name).toBe(
      "my-plugin:deploy",
    );
  });
});
