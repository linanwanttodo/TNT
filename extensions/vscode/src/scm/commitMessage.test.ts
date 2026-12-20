import { describe, expect, it } from "vitest";

import {
  applyGeneratedMessage,
  buildCommitMessagePrompt,
  cleanGeneratedMessage,
  resolveCommitModel,
  truncateDiff,
} from "./commitMessage";

function fileDiff(path: string, bodyLines: number): string {
  const lines = [
    `diff --git a/${path} b/${path}`,
    `--- a/${path}`,
    `+++ b/${path}`,
    "@@ -1,1 +1,1 @@",
  ];
  for (let i = 0; i < bodyLines; i++) {
    lines.push(`+line ${i} of ${path} with some padding text`);
  }
  return lines.join("\n") + "\n";
}

describe("truncateDiff", () => {
  it("returns the diff untouched when it fits", () => {
    const diff = fileDiff("a.ts", 3) + fileDiff("b.ts", 3);
    const result = truncateDiff(diff, 100000);
    expect(result.truncated).toBe(false);
    expect(result.text).toBe(diff);
    expect(result.keptFiles).toBe(2);
    expect(result.totalFiles).toBe(2);
  });

  it("keeps whole file sections and reports truncation", () => {
    const diff =
      fileDiff("a.ts", 20) + fileDiff("b.ts", 20) + fileDiff("c.ts", 20);
    const oneFile = fileDiff("a.ts", 20).length;
    const result = truncateDiff(diff, oneFile + 10);
    expect(result.truncated).toBe(true);
    expect(result.text.length).toBeLessThanOrEqual(oneFile + 10);
    expect(result.text).toContain("a.ts");
    expect(result.totalFiles).toBe(3);
    expect(result.originalChars).toBe(diff.length);
  });

  it("cuts a single oversized section at a line boundary", () => {
    const diff = fileDiff("big.ts", 500);
    const result = truncateDiff(diff, 1000);
    expect(result.truncated).toBe(true);
    expect(result.text.length).toBeLessThanOrEqual(1000);
    expect(result.text.endsWith("\n")).toBe(true);
  });

  it("handles a diff without file headers", () => {
    const diff = "+added\n".repeat(500);
    const result = truncateDiff(diff, 500);
    expect(result.truncated).toBe(true);
    expect(result.text.length).toBeLessThanOrEqual(500);
  });
});

describe("buildCommitMessagePrompt", () => {
  const base = {
    diff: "diff --git a/a.ts b/a.ts\n+const x = 1;\n",
    truncated: false,
    source: "staged" as const,
    conventionalCommits: true,
    language: "zh-cn",
  };

  it("asks for conventional commits in the configured language", () => {
    const prompt = buildCommitMessagePrompt(base);
    expect(prompt.system).toContain("Conventional Commits");
    expect(prompt.system).toContain("zh-cn");
    expect(prompt.system).toContain("nothing else");
    expect(prompt.user).toContain("staged");
    expect(prompt.user).toContain(base.diff);
    expect(prompt.user).not.toContain("truncated");
  });

  it("discloses truncation and working-tree source to the model", () => {
    const prompt = buildCommitMessagePrompt({
      ...base,
      truncated: true,
      source: "workingTree",
      conventionalCommits: false,
      language: "",
      branch: "feature/login",
      changedFiles: ["src/a.ts"],
    });
    expect(prompt.system).not.toContain("Conventional Commits");
    expect(prompt.system).toContain("English");
    expect(prompt.user).toContain("truncated");
    expect(prompt.user).toContain("working tree");
    expect(prompt.user).toContain("feature/login");
    expect(prompt.user).toContain("src/a.ts");
  });
});

describe("resolveCommitModel", () => {
  const chat = { title: "Chat Model", model: "chat-1" };
  const other = { title: "Small Model", model: "small-1" };
  const roleModel = { title: "Role Model", model: "role-1" };

  const args = {
    settingValue: "",
    commitMessageModels: [other, roleModel],
    selectedCommitMessageModel: null,
    chatModels: [chat, other],
    selectedChatModel: chat,
  };

  it("falls back to the chat model when nothing is configured", () => {
    const resolved = resolveCommitModel(args);
    expect(resolved?.model).toBe(chat);
    expect(resolved?.source).toBe("chatFallback");
    expect(resolved?.unmatchedSetting).toBeUndefined();
  });

  it("uses the role selection when no setting names a model", () => {
    const resolved = resolveCommitModel({
      ...args,
      selectedCommitMessageModel: roleModel,
    });
    expect(resolved?.model).toBe(roleModel);
    expect(resolved?.source).toBe("role");
  });

  it("prefers the model named in the setting, matched by title or id", () => {
    expect(
      resolveCommitModel({ ...args, settingValue: "Small Model" })?.model,
    ).toBe(other);
    const byId = resolveCommitModel({ ...args, settingValue: "small-1" });
    expect(byId?.model).toBe(other);
    expect(byId?.source).toBe("setting");
  });

  it("reports an unmatched setting instead of silently swapping models", () => {
    const resolved = resolveCommitModel({
      ...args,
      settingValue: "No Such Model",
    });
    expect(resolved?.model).toBe(chat);
    expect(resolved?.source).toBe("chatFallback");
    expect(resolved?.unmatchedSetting).toBe("No Such Model");
  });

  it("returns null when no model is available at all", () => {
    expect(resolveCommitModel({ ...args, selectedChatModel: null })).toBeNull();
  });
});

describe("applyGeneratedMessage", () => {
  it("replaces existing input", () => {
    expect(applyGeneratedMessage("draft", "feat: add login", "replace")).toBe(
      "feat: add login",
    );
  });

  it("appends below existing input with a blank line", () => {
    expect(
      applyGeneratedMessage("draft subject\n", "feat: add login", "append"),
    ).toBe("draft subject\n\nfeat: add login");
  });

  it("appending to empty input just sets the message", () => {
    expect(applyGeneratedMessage("  ", "feat: add login", "append")).toBe(
      "feat: add login",
    );
  });

  it("cancel leaves the input untouched", () => {
    expect(
      applyGeneratedMessage("draft", "feat: add login", "cancel"),
    ).toBeNull();
  });
});

describe("cleanGeneratedMessage", () => {
  it("strips code fences and labels", () => {
    expect(cleanGeneratedMessage("```\nfeat: add login\n```")).toBe(
      "feat: add login",
    );
    expect(cleanGeneratedMessage("Commit message: fix: typo")).toBe(
      "fix: typo",
    );
  });

  it("unwraps quotes around a one-line message", () => {
    expect(cleanGeneratedMessage('"feat: add login"')).toBe("feat: add login");
  });

  it("keeps a multi-line body intact", () => {
    const message = "feat: add login\n\n- add form\n- add session store";
    expect(cleanGeneratedMessage(message)).toBe(message);
  });
});
