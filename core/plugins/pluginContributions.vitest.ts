import { afterEach, describe, expect, it } from "vitest";

import {
  getPluginContributions,
  pluginCommandToSlashCommand,
  setPluginContributionsProvider,
  stripFrontmatter,
} from "./pluginContributions";

describe("plugin contributions", () => {
  afterEach(() => setPluginContributionsProvider(undefined));

  it("returns what the host registered", () => {
    setPluginContributionsProvider(() => ({
      commands: [],
      skills: [],
      mcpServers: { demo: { command: "demo" } },
    }));

    expect(getPluginContributions()?.mcpServers).toHaveProperty("demo");
  });

  it("survives a failing host provider", () => {
    setPluginContributionsProvider(() => {
      throw new Error("broken plugin tree");
    });

    expect(getPluginContributions()).toBeUndefined();
  });

  it("turns a plugin command into a non-legacy slash command", () => {
    const command = pluginCommandToSlashCommand({
      name: "feature-dev:feature-dev",
      description: "Feature workflow",
      content: "---\ndescription: x\n---\n\nRun $ARGUMENTS",
    });

    expect(command.source).toBe("plugin-command");
    expect(command.prompt).toBe("Run $ARGUMENTS");
  });

  it("strips frontmatter but keeps the body", () => {
    expect(stripFrontmatter("---\na: b\n---\nBody")).toBe("Body");
    expect(stripFrontmatter("Body")).toBe("Body");
  });
});
