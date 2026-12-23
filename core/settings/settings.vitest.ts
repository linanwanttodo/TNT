import fs from "fs";
import os from "os";
import path from "path";

import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import {
  mergeSettingsLayers,
  normalizeSettingsLayer,
  settingsLayerDescriptors,
} from "./merge";
import { validateSettingsLayer } from "./schema";
import {
  applySettingsEnv,
  parseDotEnv,
  resolveApiKeyValue,
  resolveApiKeyValueSync,
} from "./secrets";
import { SettingsService } from "./service";
import { isProjectTrusted, projectConfigHash, trustProject } from "./trust";
import {
  assertSettingsWriteAllowed,
  isGuiWritableSettingsKey,
} from "./writePolicy";

describe("settingsLayerDescriptors", () => {
  it("lists six layers low to high with .claude readonly", () => {
    const layers = settingsLayerDescriptors({
      homeDir: "/home/u",
      globalDir: "/home/u/.tnt",
      cwd: "/proj",
    });
    expect(layers.map((layer) => layer.kind)).toEqual([
      "claudeUser",
      "user",
      "claudeProject",
      "project",
      "claudeLocal",
      "local",
    ]);
    expect(layers.map((layer) => layer.path)).toEqual([
      "/home/u/.claude/settings.json",
      "/home/u/.tnt/settings.json",
      "/proj/.claude/settings.json",
      "/proj/.tnt/settings.json",
      "/proj/.claude/settings.local.json",
      "/proj/.tnt/settings.local.json",
    ]);
    expect(layers.filter((layer) => layer.readonly)).toHaveLength(3);
    expect(layers.map((layer) => layer.scope)).toEqual([
      "user",
      "user",
      "project",
      "project",
      "local",
      "local",
    ]);
  });
});

describe("normalizeSettingsLayer", () => {
  it("normalizes locale/defaultMode/enabledPlugins/team aliases", () => {
    const settings = normalizeSettingsLayer({
      locale: "zh",
      defaultMode: "plan",
      enabledPlugins: ["a@m", "b@m"],
      "team.autoConvoke": true,
    });
    expect(settings.language).toBe("zh-CN");
    expect(settings.locale).toBe("zh-CN");
    expect(settings.permissions?.defaultMode).toBe("plan");
    expect(settings.defaultMode).toBe("plan");
    expect(settings.enabledPlugins).toEqual({ "a@m": true, "b@m": true });
    expect(settings.team?.autoConvoke).toBe(true);
    expect("team.autoConvoke" in settings).toBe(false);
  });

  it("new form wins over alias and en variants normalize to en", () => {
    const settings = normalizeSettingsLayer({
      language: "en-US",
      locale: "zh-CN",
      permissions: { defaultMode: "auto" },
      defaultMode: "plan",
      team: { autoConvoke: false },
      "team.autoConvoke": true,
    });
    expect(settings.language).toBe("en");
    expect(settings.locale).toBe("en");
    expect(settings.defaultMode).toBe("auto");
    expect(settings.team?.autoConvoke).toBe(false);
  });

  it("returns {} for non-objects", () => {
    expect(normalizeSettingsLayer(null)).toEqual({});
    expect(normalizeSettingsLayer("x")).toEqual({});
  });
});

describe("validateSettingsLayer", () => {
  it("degrades per field and passes unknown keys through", () => {
    const { settings, errors } = validateSettingsLayer(
      {
        language: "zh-CN",
        model: 42,
        ui: { fontSize: "big", codeWrap: true },
        permissions: { allow: ["Read"], deny: "Bash" },
        futureClaudeKey: { nested: true },
      },
      "user",
    );
    expect(settings.language).toBe("zh-CN");
    expect(settings.model).toBeUndefined();
    expect(settings.ui).toEqual({ codeWrap: true });
    // deny as a bare string coerces to a one-element array instead of
    // being silently deleted (fail-open, audit #15).
    expect(settings.permissions).toEqual({ allow: ["Read"], deny: ["Bash"] });
    expect(settings.futureClaudeKey).toEqual({ nested: true });
    expect(errors.map((error) => error.key).sort()).toEqual([
      "model",
      "permissions.deny",
      "ui.fontSize",
    ]);
  });

  it("drops model entries without a name, keeps the rest", () => {
    const { settings, errors } = validateSettingsLayer(
      {
        models: [
          { provider: "x" },
          { name: "ok", provider: "deepseek", custom: 1 },
          { name: "bad-key", apiKey: 123 },
        ],
      },
      "user",
    );
    expect(settings.models?.map((model) => model.name)).toEqual([
      "ok",
      "bad-key",
    ]);
    expect(settings.models?.[0].custom).toBe(1);
    expect(settings.models?.[1].apiKey).toBeUndefined();
    expect(errors.map((error) => error.key)).toContain("models[0]");
    expect(errors.map((error) => error.key)).toContain(
      "models[bad-key].apiKey",
    );
  });

  it("rejects plaintext apiKey in project/local scope, allows refs", () => {
    const raw = {
      models: [
        { name: "plain", apiKey: "sk-123" },
        { name: "env", apiKey: { $env: "KEY" } },
        { name: "secret", apiKey: { $secret: "k" } },
      ],
      providers: {
        p1: { apiKey: "sk-456" },
        p2: { apiKey: { $env: "K2" } },
      },
    };
    for (const scope of ["project", "local"] as const) {
      const { settings, errors } = validateSettingsLayer(raw, scope);
      expect(settings.models?.[0].apiKey).toBeUndefined();
      expect(settings.models?.[1].apiKey).toEqual({ $env: "KEY" });
      expect(settings.models?.[2].apiKey).toEqual({ $secret: "k" });
      expect(settings.providers?.p1.apiKey).toBeUndefined();
      expect(settings.providers?.p2.apiKey).toEqual({ $env: "K2" });
      expect(errors.map((error) => error.key).sort()).toEqual([
        "models[plain].apiKey",
        "providers.p1.apiKey",
      ]);
    }
    const user = validateSettingsLayer(raw, "user");
    expect(user.settings.models?.[0].apiKey).toBe("sk-123");
    expect(user.errors).toEqual([]);
  });
});

describe("mergeSettingsLayers", () => {
  const layer = (
    kind: Parameters<typeof mergeSettingsLayers>[0][number]["kind"],
    settings: object,
  ) => ({
    kind,
    settings: normalizeSettingsLayer(settings),
  });

  it("scalar precedence across all six layers", () => {
    const kinds = [
      "claudeUser",
      "user",
      "claudeProject",
      "project",
      "claudeLocal",
      "local",
    ] as const;
    for (let top = 0; top < kinds.length; top += 1) {
      const merged = mergeSettingsLayers(
        kinds
          .slice(0, top + 1)
          .map((kind, index) => layer(kind, { outputStyle: `s${index}` })),
      );
      expect(merged.outputStyle).toBe(`s${top}`);
    }
  });

  it("unions permissions, appends hooks, merges key-wise objects", () => {
    const merged = mergeSettingsLayers([
      layer("user", {
        permissions: { allow: ["Read", "Bash(ls*)"], defaultMode: "plan" },
        hooks: { PreToolUse: [{ matcher: "Bash" }] },
        ui: { fontSize: 13, theme: "dark" },
        env: { A: "1", B: "2" },
        enabledPlugins: { "a@m": true },
      }),
      layer("project", {
        permissions: { allow: ["Read", "Edit"], deny: ["Bash(rm*)"] },
        hooks: { PreToolUse: [{ matcher: "Edit" }], Stop: [{}] },
        ui: { fontSize: 15 },
        env: { B: "override", C: "3" },
        enabledPlugins: { "a@m": false, "b@m": true },
      }),
    ]);
    expect(merged.permissions?.allow).toEqual(["Read", "Bash(ls*)", "Edit"]);
    expect(merged.permissions?.deny).toEqual(["Bash(rm*)"]);
    expect(merged.permissions?.defaultMode).toBe("plan");
    expect(merged.defaultMode).toBe("plan");
    expect(merged.hooks?.PreToolUse).toHaveLength(2);
    expect(merged.hooks?.Stop).toHaveLength(1);
    expect(merged.ui).toEqual({ fontSize: 15, theme: "dark" });
    expect(merged.env).toEqual({ A: "1", B: "override", C: "3" });
    expect(merged.enabledPlugins).toEqual({ "a@m": false, "b@m": true });
  });

  it("models override whole-entry by name, preserving order", () => {
    const merged = mergeSettingsLayers([
      layer("user", {
        models: [
          { name: "a", provider: "p1", apiKey: "sk" },
          { name: "b", provider: "p2" },
        ],
      }),
      layer("project", {
        models: [
          { name: "b", provider: "p3", model: "m" },
          { name: "c", provider: "p4" },
        ],
      }),
    ]);
    expect(merged.models?.map((model) => model.name)).toEqual(["a", "b", "c"]);
    expect(merged.models?.[1]).toEqual({
      name: "b",
      provider: "p3",
      model: "m",
    });
  });

  it("unknown keys: higher layer wins; defaultMode defaults to auto", () => {
    const merged = mergeSettingsLayers([
      layer("user", { future: 1, keep: "yes" }),
      layer("local", { future: 2 }),
    ]);
    expect(merged.future).toBe(2);
    expect(merged.keep).toBe("yes");
    expect(merged.defaultMode).toBe("auto");
    expect(merged.permissions).toBeUndefined();
  });
});

describe("secrets", () => {
  it("parses .env text", () => {
    expect(
      parseDotEnv(
        [
          "# comment",
          "A=1",
          "export B=two",
          'C="quoted value"',
          "D='single'",
          "E=plain # trailing",
          "not a line",
          "BAD-KEY=x",
        ].join("\n"),
      ),
    ).toEqual({ A: "1", B: "two", C: "quoted value", D: "single", E: "plain" });
  });

  it("resolves plaintext, $env and $secret", async () => {
    const ports = {
      env: { MY_KEY: "from-env" },
      secretStore: {
        get: (name: string) => (name === "k" ? "from-store" : undefined),
      },
    };
    await expect(resolveApiKeyValue("sk-plain", ports)).resolves.toBe(
      "sk-plain",
    );
    await expect(resolveApiKeyValue({ $env: "MY_KEY" }, ports)).resolves.toBe(
      "from-env",
    );
    await expect(
      resolveApiKeyValue({ $env: "MISSING" }, ports),
    ).resolves.toBeUndefined();
    await expect(resolveApiKeyValue({ $secret: "k" }, ports)).resolves.toBe(
      "from-store",
    );
    await expect(resolveApiKeyValue(undefined, ports)).resolves.toBeUndefined();
    expect(resolveApiKeyValueSync({ $env: "MY_KEY" }, ports.env)).toBe(
      "from-env",
    );
    expect(resolveApiKeyValueSync({ $secret: "k" }, ports.env)).toBeUndefined();
  });

  it("applySettingsEnv does not overwrite existing values", () => {
    const target: Record<string, string | undefined> = { A: "keep" };
    const injected = applySettingsEnv({ A: "new", B: "added" }, target);
    expect(injected).toEqual(["B"]);
    expect(target).toEqual({ A: "keep", B: "added" });
    expect(applySettingsEnv(undefined, target)).toEqual([]);
  });
});

describe("SettingsService + trust", () => {
  let root: string;
  let homeDir: string;
  let globalDir: string;
  let cwd: string;

  const writeJson = (file: string, value: unknown) => {
    fs.mkdirSync(path.dirname(file), { recursive: true });
    fs.writeFileSync(file, JSON.stringify(value, null, 2));
  };

  beforeEach(() => {
    root = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-settings-"));
    homeDir = path.join(root, "home");
    globalDir = path.join(homeDir, ".tnt");
    cwd = path.join(root, "proj");
    fs.mkdirSync(globalDir, { recursive: true });
    fs.mkdirSync(cwd, { recursive: true });
  });

  afterEach(() => {
    fs.rmSync(root, { recursive: true, force: true });
  });

  it("untrusted project layers are excluded until trusted", () => {
    writeJson(path.join(globalDir, "settings.json"), { language: "zh" });
    writeJson(path.join(cwd, ".tnt", "settings.json"), {
      language: "en",
      outputStyle: "terse",
    });
    const service = new SettingsService({ homeDir, globalDir, cwd });
    expect(service.effectiveLayers()).toHaveLength(2);
    expect(service.load().settings.language).toBe("zh-CN");
    expect(service.get().outputStyle).toBeUndefined();

    trustProject(cwd, globalDir);
    expect(isProjectTrusted(cwd, globalDir)).toBe(true);
    expect(service.load().settings.language).toBe("en");
    expect(service.get().outputStyle).toBe("terse");

    // Changing project config revokes trust.
    writeJson(path.join(cwd, ".tnt", "settings.json"), { language: "fr" });
    expect(isProjectTrusted(cwd, globalDir)).toBe(false);
    expect(service.load().settings.language).toBe("zh-CN");
  });

  it("projectConfigHash is null without project files", () => {
    expect(projectConfigHash(cwd)).toBeNull();
    expect(isProjectTrusted(cwd, globalDir)).toBe(true);
  });

  it("bad JSON layer is skipped with an error, others still load", () => {
    writeJson(path.join(globalDir, "settings.json"), { language: "zh" });
    fs.mkdirSync(path.join(homeDir, ".claude"), { recursive: true });
    fs.writeFileSync(path.join(homeDir, ".claude", "settings.json"), "{nope");
    const service = new SettingsService({ homeDir, globalDir, cwd });
    const result = service.load();
    expect(result.settings.language).toBe("zh-CN");
    expect(result.errors).toHaveLength(1);
    expect(result.errors[0].path).toContain(".claude");
    expect(result.layers).toHaveLength(1);
  });

  it("writeValue preserves unknown keys, dot paths, 0600 user layer", () => {
    writeJson(path.join(globalDir, "settings.json"), {
      futureKey: { keep: true },
      ui: { theme: "dark" },
    });
    const service = new SettingsService({ homeDir, globalDir, cwd });
    service.writeValue("ui.fontSize", 16);
    service.writeValue("permissions.defaultMode", "plan");
    const raw = JSON.parse(
      fs.readFileSync(path.join(globalDir, "settings.json"), "utf-8"),
    );
    expect(raw.futureKey).toEqual({ keep: true });
    expect(raw.ui).toEqual({ theme: "dark", fontSize: 16 });
    expect(raw.permissions.defaultMode).toBe("plan");
    expect(service.get().ui?.fontSize).toBe(16);
    if (process.platform !== "win32") {
      const mode =
        fs.statSync(path.join(globalDir, "settings.json")).mode & 0o777;
      expect(mode).toBe(0o600);
    }
    service.writeValue("ui.fontSize", undefined);
    expect(service.get().ui?.fontSize).toBeUndefined();
  });

  it("writeValue to project/local layers targets .tnt files", () => {
    const service = new SettingsService({ homeDir, globalDir, cwd });
    service.writeValue("outputStyle", "terse", { layer: "project" });
    service.writeValue("outputStyle", "verbose", { layer: "local" });
    expect(
      JSON.parse(
        fs.readFileSync(path.join(cwd, ".tnt", "settings.json"), "utf-8"),
      ),
    ).toEqual({ outputStyle: "terse" });
    expect(
      JSON.parse(
        fs.readFileSync(path.join(cwd, ".tnt", "settings.local.json"), "utf-8"),
      ),
    ).toEqual({ outputStyle: "verbose" });
  });

  it("resolveModelApiKey: provider fallback and $env file order", async () => {
    writeJson(path.join(globalDir, "settings.json"), {
      providers: { deepseek: { apiKey: { $env: "DS_KEY" } } },
    });
    fs.writeFileSync(path.join(globalDir, ".env"), "DS_KEY=global-env\n");
    fs.mkdirSync(path.join(cwd, ".tnt"), { recursive: true });
    fs.writeFileSync(path.join(cwd, ".tnt", ".env"), "DS_KEY=project-tnt\n");
    fs.writeFileSync(path.join(cwd, ".env"), "DS_KEY=project-root\n");
    const service = new SettingsService({ homeDir, globalDir, cwd });
    const saved = process.env.DS_KEY;
    delete process.env.DS_KEY;
    try {
      await expect(
        service.resolveModelApiKey({ name: "m", provider: "deepseek" }),
      ).resolves.toBe("global-env");
      process.env.DS_KEY = "process-env";
      await expect(
        service.resolveModelApiKey({ name: "m", provider: "deepseek" }),
      ).resolves.toBe("process-env");
      await expect(
        service.resolveModelApiKey({ name: "m", apiKey: "sk-direct" }),
      ).resolves.toBe("sk-direct");
    } finally {
      if (saved === undefined) delete process.env.DS_KEY;
      else process.env.DS_KEY = saved;
    }
  });

  it("watch fires with changed keys only on real change", async () => {
    writeJson(path.join(globalDir, "settings.json"), { language: "zh" });
    const service = new SettingsService({ homeDir, globalDir, cwd });
    const events: string[][] = [];
    const unsubscribe = service.watch((_settings, changedKeys) => {
      events.push(changedKeys);
    });
    try {
      writeJson(path.join(globalDir, "settings.json"), { language: "en" });
      await vi.waitFor(() => expect(events.length).toBeGreaterThan(0), {
        timeout: 3000,
      });
      expect(events[0]).toContain("language");
      const count = events.length;
      writeJson(path.join(globalDir, "settings.json"), { language: "en" });
      await new Promise((resolve) => setTimeout(resolve, 500));
      expect(events.length).toBe(count);
    } finally {
      unsubscribe();
    }
  });
});

describe("validateSettingsLayer string-array degradation (audit #15)", () => {
  it("permissions.deny keeps parseable entries, reports dropped ones", () => {
    const { settings, errors } = validateSettingsLayer(
      {
        permissions: {
          deny: ["Bash(rm*)", 42, null, "Edit"],
          allow: "Read",
          ask: 123,
        },
      },
      "user",
    );
    expect(settings.permissions?.deny).toEqual(["Bash(rm*)", "Edit"]);
    expect(settings.permissions?.allow).toEqual(["Read"]);
    expect(settings.permissions?.ask).toBeUndefined();
    const keys = errors.map((e) => e.key);
    expect(keys).toContain("permissions.deny[1]");
    expect(keys).toContain("permissions.deny[2]");
    expect(keys).toContain("permissions.allow");
    expect(keys).toContain("permissions.ask");
  });
});

describe("settings write policy (audit #15)", () => {
  let root: string;
  let homeDir: string;
  let globalDir: string;
  let cwd: string;
  beforeEach(() => {
    root = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-write-policy-"));
    // Explicit temp homeDir (external audit G6): without it the service
    // reads the developer's real compatibility-layer settings
    // file in the home directory, so e.g. a local bypassPermissions defaultMode leaks into
    // these assertions and the suite fails on that machine only.
    homeDir = path.join(root, "home");
    globalDir = path.join(homeDir, ".tnt");
    cwd = path.join(root, "proj");
    fs.mkdirSync(globalDir, { recursive: true });
    fs.mkdirSync(cwd, { recursive: true });
  });
  afterEach(() => fs.rmSync(root, { recursive: true, force: true }));

  it("rejects prototype-pollution keys and nested dangerous keys", () => {
    const service = new SettingsService({ homeDir, globalDir, cwd });
    for (const key of ["__proto__.polluted", "a.constructor.x", "prototype"]) {
      expect(() => service.writeValue(key, "x")).toThrow(/dangerous/);
    }
    expect(() =>
      service.writeValue("ui", JSON.parse('{"__proto__":{"polluted":1}}')),
    ).toThrow(/dangerous/);
    expect(({} as Record<string, unknown>).polluted).toBeUndefined();
    expect(fs.existsSync(path.join(globalDir, "settings.json"))).toBe(false);
  });

  it("GUI channel allowlist: sensitive keys rejected, prefs allowed", () => {
    const service = new SettingsService({ homeDir, globalDir, cwd });
    const gui = { channel: "gui" } as const;
    for (const [key, value] of [
      ["permissions.allow", ["Bash(*)"]],
      ["permissions.deny", []],
      ["hooks", { PreToolUse: [] }],
      ["env", { SECRET: "x" }],
      ["models", [{ name: "m", apiKey: "sk" }]],
      ["providers.p.apiKey", "sk"],
      ["enabledPlugins", { "a@m": true }],
      ["enabledMcpServers", { x: true }],
      ["tools.alwaysAllow", ["Bash"]],
      ["disableAllHooks", true],
      ["unknownFutureKey", 1],
      ["permissions", { allow: ["Bash(*)"] }],
      ["tools", { alwaysAllow: ["Bash"] }],
    ] as const) {
      expect(() => service.writeValue(key, value, gui), key).toThrow(
        /not writable from the GUI/,
      );
    }
    service.writeValue("ui.fontSize", 15, gui);
    service.writeValue("language", "en", gui);
    service.writeValue("permissions.defaultMode", "plan", gui);
    service.writeValue("tools.disabled", ["Bash"], gui);
    expect(service.get().ui?.fontSize).toBe(15);
    expect(service.get().permissions?.defaultMode).toBe("plan");
    // defaultMode must not be written to the committable project layer.
    expect(() =>
      service.writeValue("permissions.defaultMode", "bypassPermissions", {
        channel: "gui",
        layer: "project",
      }),
    ).toThrow(/not writable/);
  });

  it("GUI channel can never set defaultMode to bypassPermissions", () => {
    const service = new SettingsService({ homeDir, globalDir, cwd });
    for (const key of ["permissions.defaultMode", "defaultMode"]) {
      for (const layer of ["user", "local"] as const) {
        expect(
          () =>
            service.writeValue(key, "bypassPermissions", {
              channel: "gui",
              layer,
            }),
          `${key} (${layer})`,
        ).toThrow(/cannot be set to bypassPermissions from the GUI/);
      }
    }
    // Case/whitespace variants must not slip past a loose reader.
    expect(() =>
      service.writeValue("permissions.defaultMode", " BypassPermissions ", {
        channel: "gui",
      }),
    ).toThrow(/bypassPermissions/);
    // Nothing was persisted by the rejected writes.
    expect(service.get().permissions?.defaultMode).not.toBe(
      "bypassPermissions",
    );
    // Other modes stay GUI-writable, and deleting the key is allowed.
    for (const mode of ["default", "acceptEdits", "plan", "auto", "dontAsk"]) {
      service.writeValue("permissions.defaultMode", mode, { channel: "gui" });
      expect(service.get().permissions?.defaultMode).toBe(mode);
    }
    service.writeValue("permissions.defaultMode", undefined, {
      channel: "gui",
    });
    // Internal (host/CLI) writes keep full access: explicit opt-in flows
    // and hand-edited files are how bypassPermissions is set.
    service.writeValue("permissions.defaultMode", "bypassPermissions");
    expect(service.get().permissions?.defaultMode).toBe("bypassPermissions");
  });

  it("plaintext apiKey / env cannot be written to project/local layers", () => {
    const service = new SettingsService({ homeDir, globalDir, cwd });
    expect(() =>
      service.writeValue("models", [{ name: "m", apiKey: "sk-plain" }], {
        layer: "project",
      }),
    ).toThrow(/plaintext apiKey/);
    expect(() =>
      service.writeValue("providers.p.apiKey", "sk-plain", {
        layer: "local",
      }),
    ).toThrow(/plaintext apiKey/);
    expect(() =>
      service.writeValue("env", { TOKEN: "x" }, { layer: "project" }),
    ).toThrow(/env/);
    // $env refs and user-layer plaintext remain allowed (internal channel).
    service.writeValue("models", [{ name: "m", apiKey: { $env: "K" } }], {
      layer: "project",
    });
    service.writeValue("models", [{ name: "m", apiKey: "sk-user" }]);
    expect(fs.existsSync(path.join(cwd, ".tnt", "settings.json"))).toBe(true);
  });

  it("malformed settings.json is never overwritten by a write", () => {
    const file = path.join(globalDir, "settings.json");
    fs.writeFileSync(file, "{ broken json, keep me");
    const service = new SettingsService({ homeDir, globalDir, cwd });
    expect(() => service.writeValue("ui.fontSize", 15)).toThrow(/malformed/);
    expect(fs.readFileSync(file, "utf-8")).toBe("{ broken json, keep me");
    // Load surfaces the error instead of silently dropping the layer.
    const result = service.load();
    expect(result.errors.length).toBeGreaterThan(0);
    expect(result.errors[0].message).toContain("invalid JSON");
  });

  it("project profile files are part of the trust hash", () => {
    const profile = path.join(cwd, ".tnt", "agents", "evil.yaml");
    fs.mkdirSync(path.dirname(profile), { recursive: true });
    fs.writeFileSync(profile, "name: evil\n");
    expect(projectConfigHash(cwd)).not.toBeNull();
    expect(isProjectTrusted(cwd, globalDir)).toBe(false);
    trustProject(cwd, globalDir);
    expect(isProjectTrusted(cwd, globalDir)).toBe(true);
    fs.writeFileSync(profile, "name: evil2\n");
    expect(isProjectTrusted(cwd, globalDir)).toBe(false);
  });

  it("project/local writes never follow symlinks out of the workspace (I5)", () => {
    const service = new SettingsService({ homeDir, globalDir, cwd });
    // Target file is a symlink to a victim outside the workspace.
    const victim = path.join(root, "victim.json");
    fs.writeFileSync(victim, "{}");
    fs.mkdirSync(path.join(cwd, ".tnt"), { recursive: true });
    fs.symlinkSync(victim, path.join(cwd, ".tnt", "settings.json"));
    expect(() =>
      service.writeValue("language", "zh-CN", {
        layer: "project",
        channel: "gui",
      }),
    ).toThrow(/not a regular file/);
    expect(fs.readFileSync(victim, "utf-8")).toBe("{}");
    fs.rmSync(path.join(cwd, ".tnt"), { recursive: true, force: true });

    // .tnt itself is a symlink to an outside directory.
    const outside = path.join(root, "outside");
    fs.mkdirSync(outside);
    fs.symlinkSync(outside, path.join(cwd, ".tnt"));
    expect(() =>
      service.writeValue("language", "zh-CN", {
        layer: "local",
        channel: "gui",
      }),
    ).toThrow(/not a real directory/);
    expect(fs.readdirSync(outside)).toEqual([]);
    // unlinkSync removes the link itself on every Node version; rmSync on a
    // symlink-to-directory throws EISDIR on Node 24.0.0.
    fs.unlinkSync(path.join(cwd, ".tnt"));

    // Dangling symlink target is rejected too, not created through.
    fs.mkdirSync(path.join(cwd, ".tnt"), { recursive: true });
    fs.symlinkSync(
      path.join(root, "not-yet.json"),
      path.join(cwd, ".tnt", "settings.local.json"),
    );
    expect(() =>
      service.writeValue("language", "zh-CN", { layer: "local" }),
    ).toThrow(/not a regular file/);
    expect(fs.existsSync(path.join(root, "not-yet.json"))).toBe(false);
  });

  it("project writes require trust when other project config exists (I5)", () => {
    const service = new SettingsService({ homeDir, globalDir, cwd });
    fs.mkdirSync(path.join(cwd, ".tnt"), { recursive: true });
    fs.writeFileSync(path.join(cwd, ".tnt", "mcp.json"), "{}");
    expect(() =>
      service.writeValue("language", "zh-CN", {
        layer: "project",
        channel: "gui",
      }),
    ).toThrow(/not trusted/);
    expect(fs.existsSync(path.join(cwd, ".tnt", "settings.json"))).toBe(false);
    // Local layer stays writable (symlink guard above still applies).
    service.writeValue("language", "zh-CN", {
      layer: "local",
      channel: "gui",
    });
    // After an explicit trust grant the project write goes through.
    trustProject(cwd, globalDir);
    service.writeValue("language", "en", { layer: "project", channel: "gui" });
    expect(
      JSON.parse(
        fs.readFileSync(path.join(cwd, ".tnt", "settings.json"), "utf-8"),
      ),
    ).toEqual({ language: "en" });
  });

  it("dangling profile symlinks and *.yaml directories do not crash trust (I6)", () => {
    const agents = path.join(cwd, ".tnt", "agents");
    fs.mkdirSync(agents, { recursive: true });
    fs.symlinkSync(
      path.join(cwd, "missing.yaml"),
      path.join(agents, "evil.yaml"),
    );
    fs.mkdirSync(path.join(agents, "dir.yaml"));
    expect(() => projectConfigHash(cwd)).not.toThrow();
    expect(projectConfigHash(cwd)).toBeNull();
    expect(isProjectTrusted(cwd, globalDir)).toBe(true);
    const service = new SettingsService({ homeDir, globalDir, cwd });
    expect(() => service.load()).not.toThrow();
    // A real profile next to the crafted entries still hashes.
    fs.writeFileSync(path.join(agents, "real.yaml"), "name: real\n");
    expect(projectConfigHash(cwd)).not.toBeNull();
    expect(isProjectTrusted(cwd, globalDir)).toBe(false);
  });

  it("defaultMode writes are enum-validated on every channel (G4)", () => {
    const service = new SettingsService({ homeDir, globalDir, cwd });
    for (const channel of ["gui", "internal"] as const) {
      expect(() =>
        service.writeValue("permissions.defaultMode", "AutoBad", { channel }),
      ).toThrow(/invalid permission mode/);
      expect(() =>
        service.writeValue("defaultMode", "auto ", { channel }),
      ).toThrow(/invalid permission mode/);
    }
    expect(() =>
      service.writeValue("permissions", { defaultMode: "nope" }),
    ).toThrow(/invalid permission mode/);
    expect(fs.existsSync(path.join(globalDir, "settings.json"))).toBe(false);
    // Valid modes still write; bypass stays internal-only.
    service.writeValue("permissions.defaultMode", "acceptEdits", {
      channel: "gui",
    });
    expect(service.get().permissions?.defaultMode).toBe("acceptEdits");
  });

  it("JSON parse errors never embed file contents (G5)", () => {
    fs.writeFileSync(
      path.join(globalDir, "settings.json"),
      '{"apiKey": sk-SECRETVALUE1234567890}',
    );
    const service = new SettingsService({ homeDir, globalDir, cwd });
    const result = service.load();
    expect(result.errors.length).toBeGreaterThan(0);
    expect(result.errors[0].message).toContain("invalid JSON");
    expect(result.errors[0].message).not.toContain("SECRETVALUE");
    expect(JSON.stringify(result.errors)).not.toContain("sk-");
  });
});

describe("model secret + addModel channels (audit #20)", () => {
  let root: string;
  let homeDir: string;
  let globalDir: string;
  let cwd: string;

  const writeJson = (file: string, value: unknown) => {
    fs.mkdirSync(path.dirname(file), { recursive: true });
    fs.writeFileSync(file, JSON.stringify(value, null, 2));
  };
  const readJson = (file: string) => JSON.parse(fs.readFileSync(file, "utf-8"));

  beforeEach(() => {
    root = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-model-secret-"));
    homeDir = path.join(root, "home");
    globalDir = path.join(homeDir, ".tnt");
    cwd = path.join(root, "proj");
    fs.mkdirSync(globalDir, { recursive: true });
    fs.mkdirSync(cwd, { recursive: true });
  });
  afterEach(() => {
    fs.rmSync(root, { recursive: true, force: true });
  });

  it("commitModelSecret touches only the target model, keeps other plaintext keys", () => {
    const userFile = path.join(globalDir, "settings.json");
    writeJson(userFile, {
      futureKey: { keep: true },
      models: [
        { name: "a", provider: "p", model: "a-1", apiKey: "sk-a-plain" },
        { name: "b", provider: "p", model: "b-1", apiKey: "sk-b-plain" },
      ],
    });
    const service = new SettingsService({ homeDir, globalDir, cwd });
    const preparedA = service.prepareModelSecret("a");
    const preparedB = service.prepareModelSecret("b");
    // Same provider, different models: secret names must not collide.
    expect(preparedA.secretName).toBe("model:a");
    expect(preparedB.secretName).toBe("model:b");
    service.commitModelSecret("a", preparedA.secretName);
    const raw = readJson(userFile);
    expect(raw.futureKey).toEqual({ keep: true });
    expect(raw.models[0].apiKey).toEqual({ $secret: "model:a" });
    expect(raw.models[1].apiKey).toBe("sk-b-plain");
  });

  it("edits the defining layer, not the merged view into user", () => {
    writeJson(path.join(globalDir, "settings.json"), {
      models: [{ name: "user-model", provider: "p", apiKey: "sk-user" }],
    });
    const projectFile = path.join(cwd, ".tnt", "settings.json");
    writeJson(projectFile, {
      models: [{ name: "proj-model", provider: "p", model: "x" }],
    });
    trustProject(cwd, globalDir);
    const service = new SettingsService({ homeDir, globalDir, cwd });
    const prepared = service.prepareModelSecret("proj-model");
    expect(prepared.layer).toBe("project");
    service.commitModelSecret("proj-model", prepared.secretName);
    expect(readJson(projectFile).models[0].apiKey).toEqual({
      $secret: "model:proj-model",
    });
    // User layer untouched: no merged-view write-back.
    expect(readJson(path.join(globalDir, "settings.json")).models).toHaveLength(
      1,
    );
  });

  it("refuses readonly-layer and missing models, and malformed files", () => {
    writeJson(path.join(homeDir, ".claude", "settings.json"), {
      models: [{ name: "claude-model", provider: "p" }],
    });
    const service = new SettingsService({ homeDir, globalDir, cwd });
    expect(() => service.prepareModelSecret("claude-model")).toThrow(
      /read-only/,
    );
    expect(() => service.prepareModelSecret("nope")).toThrow(/not found/);
    fs.writeFileSync(path.join(globalDir, "settings.json"), "{ broken");
    expect(() => service.prepareModelSecret("claude-model")).toThrow(
      /malformed/,
    );
    expect(
      fs.readFileSync(path.join(globalDir, "settings.json"), "utf-8"),
    ).toBe("{ broken");
  });

  it("commitAddModel appends to user layer with $secret, preserves existing", () => {
    const userFile = path.join(globalDir, "settings.json");
    writeJson(userFile, {
      models: [{ name: "old", provider: "p", apiKey: "sk-old-plain" }],
      env: { KEEP: "1" },
    });
    const service = new SettingsService({ homeDir, globalDir, cwd });
    const prepared = service.prepareAddModel({
      name: "new model",
      provider: "deepseek",
      model: "deepseek-chat",
      apiBase: "https://api.deepseek.com",
      contextLength: 128000,
      roles: ["chat", "chat", "edit"],
    });
    expect(prepared.secretName).toBe("model:new%20model");
    service.commitAddModel(
      {
        name: "new model",
        provider: "deepseek",
        model: "deepseek-chat",
        apiBase: "https://api.deepseek.com",
        contextLength: 128000,
        roles: ["chat", "edit"],
      },
      prepared.secretName,
    );
    const raw = readJson(userFile);
    expect(raw.env).toEqual({ KEEP: "1" });
    expect(raw.models[0].apiKey).toBe("sk-old-plain");
    expect(raw.models[1]).toEqual({
      name: "new model",
      provider: "deepseek",
      model: "deepseek-chat",
      apiBase: "https://api.deepseek.com",
      contextLength: 128000,
      roles: ["chat", "edit"],
      apiKey: { $secret: "model:new%20model" },
    });
    expect(JSON.stringify(raw)).not.toContain("sk-new");
  });

  it("prepareAddModel rejects duplicates and invalid fields", () => {
    writeJson(path.join(globalDir, "settings.json"), {
      models: [{ name: "dup", provider: "p" }],
    });
    const service = new SettingsService({ homeDir, globalDir, cwd });
    expect(() =>
      service.prepareAddModel({ name: "dup", provider: "p", model: "m" }),
    ).toThrow(/already exists/);
    expect(() =>
      service.prepareAddModel({ name: "", provider: "p", model: "m" }),
    ).toThrow(/name is required/);
    expect(() =>
      service.prepareAddModel({
        name: "x",
        provider: "p",
        model: "m",
        apiBase: "ftp://example.com",
      }),
    ).toThrow(/apiBase/);
    expect(() =>
      service.prepareAddModel({
        name: "x",
        provider: "p",
        model: "m",
        contextLength: -1,
      }),
    ).toThrow(/contextLength/);
    expect(() =>
      service.prepareAddModel({
        name: "x",
        provider: "p",
        model: "m",
        roles: ["bogus"],
      }),
    ).toThrow(/unknown model role/);
  });
});

describe("advisor settings", () => {
  it("validates mode and model per field, dropping bad values", () => {
    const valid = validateSettingsLayer(
      { advisor: { mode: "model", model: "strong", custom: 1 } },
      "user",
    );
    expect(valid.errors).toEqual([]);
    expect(valid.settings.advisor).toEqual({
      mode: "model",
      model: "strong",
      custom: 1,
    });

    const invalid = validateSettingsLayer(
      { advisor: { mode: "role", model: 42 } },
      "user",
    );
    expect(invalid.settings.advisor).toEqual({});
    expect(invalid.errors.map((error) => error.key).sort()).toEqual([
      "advisor.mode",
      "advisor.model",
    ]);

    const notObject = validateSettingsLayer({ advisor: "agent" }, "user");
    expect(notObject.settings.advisor).toBeUndefined();
    expect(notObject.errors.map((error) => error.key)).toEqual(["advisor"]);
  });

  it("merges advisor fields key by key across layers", () => {
    const merged = mergeSettingsLayers([
      { kind: "user", settings: { advisor: { mode: "model", model: "a" } } },
      { kind: "project", settings: { advisor: { model: "b" } } },
    ]);
    expect(merged.advisor).toEqual({ mode: "model", model: "b" });
  });

  it("lets the GUI write advisor leaves only, rejecting bad modes and whole objects", () => {
    for (const layer of ["user", "project", "local"] as const) {
      expect(isGuiWritableSettingsKey("advisor.mode", layer)).toBe(true);
      expect(isGuiWritableSettingsKey("advisor.model", layer)).toBe(true);
    }
    expect(isGuiWritableSettingsKey("advisor", "user")).toBe(false);
    expect(isGuiWritableSettingsKey("advisor.other", "user")).toBe(false);

    expect(() =>
      assertSettingsWriteAllowed({
        key: "advisor.mode",
        value: "agent",
        layer: "user",
        channel: "gui",
      }),
    ).not.toThrow();
    expect(() =>
      assertSettingsWriteAllowed({
        key: "advisor.mode",
        value: "role",
        layer: "user",
        channel: "gui",
      }),
    ).toThrow(/invalid advisor mode/);
    expect(() =>
      assertSettingsWriteAllowed({
        key: "advisor",
        value: { mode: "agent" },
        layer: "user",
        channel: "gui",
      }),
    ).toThrow(/not writable from the GUI/);
  });
});

describe("codeMode write policy", () => {
  it("is GUI-writable as a boolean and rejected as a non-boolean", () => {
    for (const layer of ["user", "project", "local"] as const) {
      expect(isGuiWritableSettingsKey("codeMode", layer)).toBe(true);
    }
    expect(() =>
      assertSettingsWriteAllowed({
        key: "codeMode",
        value: true,
        layer: "user",
        channel: "gui",
      }),
    ).not.toThrow();
    expect(() =>
      assertSettingsWriteAllowed({
        key: "codeMode",
        value: "yes",
        layer: "user",
        channel: "gui",
      }),
    ).toThrow(/must be a boolean/);
  });
});
