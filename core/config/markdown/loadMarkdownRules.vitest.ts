import { describe, expect, it, vi } from "vitest";

import { IDE } from "../..";
import { expandRuleIncludes, loadMarkdownRules } from "./loadMarkdownRules";

vi.mock("../loadLocalAssistants", () => ({
  getAllDotTntDefinitionFiles: vi.fn().mockResolvedValue([]),
}));

vi.mock("../../util/rtk", () => ({
  resolveRtkPath: vi.fn().mockResolvedValue(undefined),
}));

function mockIde(files: Record<string, string>): IDE {
  return {
    getWorkspaceDirs: vi.fn().mockResolvedValue(["file:///workspace"]),
    fileExists: vi.fn().mockImplementation(async (uri: string) => uri in files),
    readFile: vi
      .fn()
      .mockImplementation(async (uri: string) => files[uri] ?? ""),
  } as unknown as IDE;
}

describe("loadMarkdownRules agent files", () => {
  it("falls through to CLAUDE.md when AGENTS.md is absent", async () => {
    const ide = mockIde({
      "file:///workspace/CLAUDE.md": "Project conventions here.",
    });
    const { rules } = await loadMarkdownRules(ide);
    const agent = rules.find((r) => r.sourceFile?.endsWith("CLAUDE.md"));
    expect(agent?.rule).toContain("Project conventions here.");
    // Repository rules are labelled as conventions, not user instructions.
    expect(agent?.rule).toContain("repository conventions");
  });

  it("expands a workspace @include", async () => {
    const ide = mockIde({
      "file:///workspace/AGENTS.md": "Main rules.\n\n@RTK.md\n",
      "file:///workspace/RTK.md": "Prefer `rtk <command>`.",
    });
    const { rules } = await loadMarkdownRules(ide);
    const agent = rules.find((r) => r.sourceFile?.endsWith("AGENTS.md"));
    expect(agent?.rule).toContain("Prefer `rtk <command>`.");
  });

  it("copies included text that looks like a replacement pattern", async () => {
    const ide = mockIde({
      "file:///workspace/AGENTS.md": "Main rules.\n\n@RTK.md\n",
      "file:///workspace/RTK.md": "Use $& and $1 and $' literally.",
    });
    const { rules } = await loadMarkdownRules(ide);
    const agent = rules.find((r) => r.sourceFile?.endsWith("AGENTS.md"));
    expect(agent?.rule).toContain("Use $& and $1 and $' literally.");
  });

  it("refuses includes that escape the allowed roots", async () => {
    const ide = mockIde({
      "file:///workspace/AGENTS.md": "Rules.\n\n@../secret.md\n",
      "file:///secret.md": "should never be read into the prompt",
    });
    const expanded = await expandRuleIncludes(
      ide,
      "Rules.\n\n@../secret.md\n",
      "file:///workspace/AGENTS.md",
      ["file:///workspace"],
    );
    expect(expanded).not.toContain("should never be read");
    expect(expanded).toContain("was not included");
  });

  it("stops circular includes", async () => {
    const ide = mockIde({
      "file:///workspace/a.md": "A\n\n@b.md\n",
      "file:///workspace/b.md": "B\n\n@a.md\n",
    });
    const expanded = await expandRuleIncludes(
      ide,
      "A\n\n@b.md\n",
      "file:///workspace/a.md",
      ["file:///workspace"],
    );
    expect(expanded).toContain("circular");
  });
});
