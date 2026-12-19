import fs from "fs";
import os from "os";
import path from "path";

import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { mergeGuiLocalStoragePrefs, migrateUnifiedSettings } from "./migration";

describe("migrateUnifiedSettings", () => {
  let root: string;
  let globalDir: string;
  let cwd: string;

  const settingsPath = () => path.join(globalDir, "settings.json");
  const readSettings = () =>
    JSON.parse(fs.readFileSync(settingsPath(), "utf-8"));
  const write = (file: string, content: string) => {
    fs.mkdirSync(path.dirname(file), { recursive: true });
    fs.writeFileSync(file, content);
  };

  beforeEach(() => {
    root = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-migration-"));
    globalDir = path.join(root, "home", ".tnt");
    cwd = path.join(root, "proj");
    fs.mkdirSync(globalDir, { recursive: true });
    fs.mkdirSync(cwd, { recursive: true });
  });

  afterEach(() => {
    fs.rmSync(root, { recursive: true, force: true });
  });

  it("nothing to migrate: status nothing and marker written", () => {
    const report = migrateUnifiedSettings({ globalDir, cwd });
    expect(report.status).toBe("nothing");
    expect(
      fs.existsSync(
        path.join(globalDir, ".migrations", "unified-settings-v1.json"),
      ),
    ).toBe(true);
    expect(fs.existsSync(settingsPath())).toBe(false);
    // Second run short-circuits on the marker.
    expect(migrateUnifiedSettings({ globalDir, cwd }).status).toBe("already");
  });

  it("migrates config.yaml, globalContext and state files; idempotent", () => {
    write(
      path.join(globalDir, "config.yaml"),
      [
        "name: main",
        "model: deepseek-flash",
        "models:",
        "  - name: deepseek-flash",
        "    provider: deepseek",
        "    model: deepseek-chat",
        "    apiKey: sk-plain",
        "    roles: [chat]",
        "  - name: embedder",
        "    provider: openai",
        "    apiKey: { $env: OPENAI_KEY }",
        "providers:",
        "  deepseek:",
        "    apiBase: https://api.deepseek.com",
        "context:",
        "  - provider: code",
        "",
      ].join("\n"),
    );
    write(
      path.join(globalDir, "index", "globalContext.json"),
      JSON.stringify({
        sharedConfig: {
          fontSize: 15,
          codeWrap: false,
          allowAnonymousTelemetry: false,
          disableIndexing: true,
          modelTimeout: 800,
          useChromiumForDocsCrawling: true,
        },
        selectedModelsByProfileId: {
          "profile-1": { chat: "deepseek-flash", embed: "embedder" },
        },
        indexingPaused: false,
      }),
    );
    write(
      path.join(globalDir, "memory-state.json"),
      JSON.stringify({ enabled: false }),
    );
    write(
      path.join(globalDir, "commands-state.json"),
      JSON.stringify({ disabled: ["/x/cmd.md"] }),
    );
    write(
      path.join(globalDir, "subagents-state.json"),
      JSON.stringify({
        agents: {
          "builtin:explore": { enabled: true, model: "deepseek-flash" },
        },
      }),
    );

    const report = migrateUnifiedSettings({ globalDir, cwd });
    expect(report.status).toBe("migrated");
    expect(report.backupDir).toBeDefined();
    expect(
      fs.existsSync(path.join(report.backupDir as string, "config.yaml")),
    ).toBe(true);
    expect(
      fs.existsSync(
        path.join(report.backupDir as string, "globalContext.json"),
      ),
    ).toBe(true);
    expect(report.plaintextSecretModels).toEqual(["deepseek-flash"]);
    expect(report.dropped).toContain("config.yaml: name");
    expect(report.dropped).toContain("config.yaml: context");
    expect(report.dropped).toContain("sharedConfig.useChromiumForDocsCrawling");

    const settings = readSettings();
    expect(settings.models.map((m: { name: string }) => m.name)).toEqual([
      "deepseek-flash",
      "embedder",
    ]);
    expect(settings.models[0].apiKey).toBe("sk-plain");
    expect(settings.model).toBe("deepseek-flash");
    expect(settings.modelRoles).toEqual({ embed: "embedder" });
    expect(settings.providers.deepseek.apiBase).toBe(
      "https://api.deepseek.com",
    );
    expect(settings.ui).toEqual({ fontSize: 15, codeWrap: false });
    expect(settings.telemetry).toEqual({ enabled: false });
    expect(settings.indexing).toEqual({ enabled: false });
    expect(settings.autocomplete).toEqual({ timeout: 800 });
    expect(settings.memory).toEqual({ enabled: false });
    expect(settings.commands).toEqual({ disabled: ["/x/cmd.md"] });
    expect(settings.subagents["builtin:explore"].model).toBe("deepseek-flash");
    // Legacy files stay in place; S4 readers no longer need them.
    expect(fs.existsSync(path.join(globalDir, "config.yaml"))).toBe(true);
    // S4: deleting the old paths after migration loses nothing.
    for (const legacy of [
      "config.yaml",
      "memory-state.json",
      "commands-state.json",
      "subagents-state.json",
      path.join("index", "globalContext.json"),
    ]) {
      fs.rmSync(path.join(globalDir, legacy), { force: true });
    }
    const after = readSettings();
    expect(after.models).toHaveLength(2);
    expect(after.ui.fontSize).toBe(15);
    expect(after.memory.enabled).toBe(false);
    expect(after.commands.disabled).toEqual(["/x/cmd.md"]);
    expect(after.subagents["builtin:explore"].model).toBe("deepseek-flash");

    const second = migrateUnifiedSettings({ globalDir, cwd });
    expect(second.status).toBe("already");
    expect(readSettings().models).toHaveLength(2);
  });

  it("existing settings win; aliases in settings are normalized", () => {
    write(
      settingsPath(),
      JSON.stringify({
        locale: "zh",
        defaultMode: "plan",
        enabledPlugins: ["a@m"],
        ui: { fontSize: 20 },
        models: [{ name: "mine", provider: "p" }],
      }),
    );
    write(
      path.join(globalDir, "config.yaml"),
      [
        "name: main",
        "models:",
        "  - name: mine",
        "    provider: other",
        "  - name: extra",
        "    provider: p2",
        "",
      ].join("\n"),
    );
    write(
      path.join(globalDir, "index", "globalContext.json"),
      JSON.stringify({ sharedConfig: { fontSize: 12, codeWrap: true } }),
    );

    const report = migrateUnifiedSettings({ globalDir, cwd });
    expect(report.status).toBe("migrated");
    const settings = readSettings();
    expect(settings.language).toBe("zh-CN");
    expect(settings.permissions.defaultMode).toBe("plan");
    expect(settings.enabledPlugins).toEqual({ "a@m": true });
    expect(settings.ui.fontSize).toBe(20);
    expect(settings.ui.codeWrap).toBe(true);
    expect(settings.models.map((m: { name: string }) => m.name)).toEqual([
      "mine",
      "extra",
    ]);
    expect(settings.models[0].provider).toBe("p");
  });

  it("model conflict between config and cliSelectedModel: mtime wins", () => {
    const configPath = path.join(globalDir, "config.yaml");
    const contextPath = path.join(globalDir, "index", "globalContext.json");
    write(configPath, "name: main\nmodel: from-config\nmodels: []\n");
    write(contextPath, JSON.stringify({ cliSelectedModel: "from-cli" }));
    const past = new Date(Date.now() - 60_000);
    fs.utimesSync(configPath, past, past);

    const report = migrateUnifiedSettings({ globalDir, cwd });
    expect(report.status).toBe("migrated");
    expect(readSettings().model).toBe("from-cli");
    expect(report.warnings.join(" ")).toContain("default model conflict");
  });

  it("multi-profile: models renamed on clash, rules/prompts to markdown", () => {
    write(
      path.join(globalDir, "config.yaml"),
      "name: main\nmodels:\n  - name: shared\n    provider: p1\n",
    );
    write(
      path.join(globalDir, "agents", "coder.yaml"),
      [
        "name: coder",
        "models:",
        "  - name: shared",
        "    provider: p2",
        "    apiKey: sk-profile",
        "  - name: coder-only",
        "    provider: p3",
        "rules:",
        "  - name: style",
        "    content: Be terse.",
        "prompts:",
        "  - name: review",
        "    content: Review this diff.",
        "context:",
        "  - provider: code",
        "",
      ].join("\n"),
    );
    write(
      path.join(cwd, ".tnt", "configs", "proj.yaml"),
      "name: proj\nmodels:\n  - name: proj-model\n    provider: p4\n",
    );

    const report = migrateUnifiedSettings({ globalDir, cwd });
    expect(report.status).toBe("migrated");
    const settings = readSettings();
    expect(settings.models.map((m: { name: string }) => m.name)).toEqual([
      "shared",
      "shared (coder)",
      "coder-only",
      "proj-model",
    ]);
    expect(report.plaintextSecretModels).toEqual(["shared (coder)"]);
    expect(
      fs.readFileSync(path.join(globalDir, "rules", "style.md"), "utf-8"),
    ).toContain("Be terse.");
    expect(
      fs.readFileSync(path.join(globalDir, "prompts", "review.md"), "utf-8"),
    ).toContain("Review this diff.");
    expect(report.dropped).toContain("agents/coder.yaml: name");
    expect(report.dropped).toContain("agents/coder.yaml: context");
  });

  it("config.ts only warns; config.json uses the same pipeline", () => {
    write(path.join(globalDir, "config.ts"), "export default {};\n");
    write(
      path.join(globalDir, "config.json"),
      JSON.stringify({
        models: [{ title: "legacy", provider: "p", apiKey: "sk-json" }],
      }),
    );
    const report = migrateUnifiedSettings({ globalDir, cwd });
    expect(report.status).toBe("migrated");
    expect(report.warnings.join(" ")).toContain("config.ts");
    expect(readSettings().models[0].name).toBe("legacy");
    expect(report.plaintextSecretModels).toEqual(["legacy"]);
  });

  it("write failure rolls back and records a failed marker, no throw", () => {
    write(
      path.join(globalDir, "config.yaml"),
      "name: main\nmodels:\n  - name: m\n    provider: p\n",
    );
    // settings.json as a directory makes the atomic write fail.
    fs.mkdirSync(settingsPath(), { recursive: true });

    const report = migrateUnifiedSettings({ globalDir, cwd });
    expect(report.status).toBe("failed");
    expect(report.error).toBeDefined();
    expect(report.backupDir).toBeDefined();
    const marker = JSON.parse(
      fs.readFileSync(
        path.join(globalDir, ".migrations", "unified-settings-v1.json"),
        "utf-8",
      ),
    );
    expect(marker.status).toBe("failed");
    // No retry storm: the failed marker short-circuits the next run.
    const second = migrateUnifiedSettings({ globalDir, cwd });
    expect(second.status).toBe("already");
    expect(second.warnings.join(" ")).toContain("previous migration failed");
  });
});

describe("mergeGuiLocalStoragePrefs", () => {
  let root: string;
  let globalDir: string;

  beforeEach(() => {
    root = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-gui-prefs-"));
    globalDir = path.join(root, ".tnt");
    fs.mkdirSync(globalDir, { recursive: true });
  });

  afterEach(() => {
    fs.rmSync(root, { recursive: true, force: true });
  });

  it("fill-only merge with dead switches ignored; idempotent", () => {
    fs.writeFileSync(
      path.join(globalDir, "settings.json"),
      JSON.stringify({ ui: { fontSize: 18 } }),
    );
    const prefs = {
      language: "zh",
      fontSize: 12,
      agentSettingsPrefs: {
        submitWithCtrlEnter: true,
        newMessages: "steer",
        usageSummary: "always",
        agentAutocomplete: true,
        webSearchTool: false,
      },
    };
    const first = mergeGuiLocalStoragePrefs({ globalDir, prefs });
    expect(first.applied.sort()).toEqual([
      "language",
      "ui.newMessages",
      "ui.submitWithCtrlEnter",
      "ui.usageSummary",
    ]);
    expect(first.ignored.sort()).toEqual([
      "agentSettingsPrefs.agentAutocomplete",
      "agentSettingsPrefs.webSearchTool",
    ]);
    const settings = JSON.parse(
      fs.readFileSync(path.join(globalDir, "settings.json"), "utf-8"),
    );
    expect(settings.language).toBe("zh-CN");
    expect(settings.ui.fontSize).toBe(18);
    expect(settings.ui.submitWithCtrlEnter).toBe(true);

    const second = mergeGuiLocalStoragePrefs({ globalDir, prefs });
    expect(second.applied).toEqual([]);
  });
});
