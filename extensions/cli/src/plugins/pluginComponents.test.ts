import fs from "fs";
import os from "os";
import path from "path";

import { afterEach, beforeEach, describe, expect, it } from "vitest";

import type { LoadedPlugin } from "./manifest.js";
import {
  componentsFor,
  estimatePluginTokens,
  hasComponents,
} from "./pluginComponents.js";

describe("pluginComponents", () => {
  let root: string;

  beforeEach(() => {
    root = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-plugin-components-"));
  });

  afterEach(() => {
    fs.rmSync(root, { recursive: true, force: true });
  });

  function plugin(manifest: Record<string, unknown> = {}): LoadedPlugin {
    return {
      id: "hello@alpha",
      name: "hello",
      path: root,
      manifest: { name: "hello", ...manifest },
    } as LoadedPlugin;
  }

  it("names skills, agents, commands, MCP servers and hook events", () => {
    fs.mkdirSync(path.join(root, "commands"), { recursive: true });
    fs.writeFileSync(path.join(root, "commands", "greet.md"), "# greet");
    fs.mkdirSync(path.join(root, "agents"), { recursive: true });
    fs.writeFileSync(path.join(root, "agents", "review.md"), "# review");
    fs.mkdirSync(path.join(root, "skills", "triage"), { recursive: true });
    fs.writeFileSync(
      path.join(root, "skills", "triage", "SKILL.md"),
      "---\nname: triage\n---\n",
    );
    fs.mkdirSync(path.join(root, "hooks"), { recursive: true });
    fs.writeFileSync(
      path.join(root, "hooks", "hooks.json"),
      JSON.stringify({
        hooks: {
          PreToolUse: [{ hooks: [{ type: "command", command: "true" }] }],
          Stop: [],
        },
      }),
    );

    const components = componentsFor(
      plugin({ mcpServers: { calc: { command: "node" } } }),
    );
    expect(components).toEqual({
      commands: ["greet"],
      agents: ["review"],
      skills: ["triage"],
      mcpServers: ["calc"],
      hooks: ["PreToolUse"],
    });
    expect(hasComponents(components)).toBe(true);
  });

  it("reads inline manifest hooks and reports empty trees honestly", () => {
    const components = componentsFor(
      plugin({
        hooks: {
          SessionStart: [{ hooks: [{ type: "command", command: "true" }] }],
        },
      }),
    );
    expect(components.hooks).toEqual(["SessionStart"]);
    expect(hasComponents(componentsFor(plugin()))).toBe(false);
  });

  it("estimates tokens from real contribution files, chars / 4", () => {
    fs.mkdirSync(path.join(root, "skills", "triage"), { recursive: true });
    const body = `---\nname: triage\n---\n${"x".repeat(400)}`;
    fs.writeFileSync(path.join(root, "skills", "triage", "SKILL.md"), body);
    fs.mkdirSync(path.join(root, "commands"), { recursive: true });
    fs.writeFileSync(path.join(root, "commands", "greet.md"), "y".repeat(40));

    const estimate = estimatePluginTokens(plugin());
    expect(estimate?.chars).toBe(body.length + 40);
    expect(estimate?.tokens).toBe(Math.ceil((body.length + 40) / 4));
  });

  it("returns no estimate when nothing measurable is on disk", () => {
    expect(estimatePluginTokens(plugin())).toBeUndefined();
  });
});
