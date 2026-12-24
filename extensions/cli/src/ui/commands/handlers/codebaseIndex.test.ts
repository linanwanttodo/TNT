import fs from "fs";
import os from "os";
import path from "path";

import { getLocale, setLocale } from "core/i18n/index.js";
import { RetrievalService } from "core/retrieval/service.js";
import { env } from "core/util/env.js";
import { GlobalContext } from "core/util/GlobalContext.js";
import { afterAll, beforeAll, describe, expect, it, vi } from "vitest";

import { handleIndex } from "./codebaseIndex.js";

// This suite rewrites config.yaml, so it owns a throwaway global directory of
// its own instead of trusting the runner setup. That way a direct run outside
// vitest.config.ts (for example from the repository root) still cannot touch
// the real ~/.tnt.
const isolated = vi.hoisted(() => {
  const fs = process.getBuiltinModule("node:fs") as typeof import("node:fs");
  const os = process.getBuiltinModule("node:os") as typeof import("node:os");
  const path = process.getBuiltinModule(
    "node:path",
  ) as typeof import("node:path");
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-codebase-index-"));
  process.env.TNT_GLOBAL_DIR = dir;
  process.env.HOME = dir;
  process.env.USERPROFILE = dir;
  // The index build continues in the background after the cases finish, so
  // the directory is removed when the worker exits rather than in afterAll.
  process.on("exit", () => {
    try {
      fs.rmSync(dir, { recursive: true, force: true });
    } catch {
      // Ignore cleanup errors on exit.
    }
  });
  return dir;
});

/**
 * The command works on the current working directory, which is how the CLI
 * defines a workspace, so the suite moves into a temp workspace and back. The
 * config and the index database land in the per-worker global directory.
 */
let workspace: string;
const originalCwd = process.cwd();
const originalLocale = getLocale();

const CONFIG = `name: index-command-test
version: 0.0.1
models:
  - name: test-chat
    provider: openai
    model: gpt-4
    roles:
      - chat
    apiKey: test
context:
  - provider: codebase
`;

const EMBEDDINGS_CONFIG = `name: embeddings-test
version: 0.0.1
models:
  - name: first-embed
    provider: transformers.js
    model: all-MiniLM-L6-v2
    roles:
      - embed
  - name: second-embed
    provider: transformers.js
    model: bge-small-en
    roles:
      - embed
context:
  - provider: codebase
`;

beforeAll(() => {
  workspace = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-index-cmd-"));
  fs.mkdirSync(path.join(workspace, "src"), { recursive: true });
  fs.writeFileSync(
    path.join(workspace, "src", "first.ts"),
    "export const commandMarker = 1;\n",
  );
  fs.writeFileSync(path.join(env.continueHome, "config.yaml"), CONFIG);
});

afterAll(() => {
  process.chdir(originalCwd);
  setLocale(originalLocale);
  fs.rmSync(workspace, { recursive: true, force: true });
});

describe("the /index command", () => {
  it("refuses an unknown subcommand", async () => {
    const result = await handleIndex(["wat"]);

    expect(result.output).toContain("/index [status]");
  });

  it("reports that no index exists yet", async () => {
    const result = await handleIndex(["status"]);

    expect(result.output).toContain("No codebase index");
  });

  it("starts the build and reports progress until it lands", async () => {
    process.chdir(workspace);
    try {
      const started = await handleIndex([]);
      expect(started.output).toContain("background");

      // Still running: the status reports the live build rather than the
      // "no index" message it showed before the build was started.
      const running = await handleIndex(["status"]);
      const runningOutput = running.output ?? "";
      expect(runningOutput).not.toContain("No codebase index");
      expect(runningOutput).not.toContain("还没有代码库索引");

      // Poll the status the way a user would; the build runs in the
      // background and the command never blocks on it.
      const landed = await waitFor(async () => {
        const status = await handleIndex(["status"]);
        const output = status.output ?? "";
        return output.includes("full text only") || output.includes("is built");
      });

      // The test config selects no embeddings model, so the final status is
      // the full-text variant, which also names the way to enable semantic
      // search.
      const status = await handleIndex(["status"]);
      const finalOutput = status.output ?? "";
      expect(landed).toBe(true);
      expect(finalOutput).toContain("full text only");
      expect(finalOutput).toContain("transformers.js");
    } finally {
      process.chdir(originalCwd);
    }
  }, 120_000);

  it("answers in the active locale", async () => {
    setLocale("zh-CN");

    const result = await handleIndex(["status"]);

    expect(result.output).toMatch(/代码库索引|正在索引/);
    setLocale(originalLocale);
  }, 30_000);

  it("explains when no embeddings model is configured", async () => {
    const result = await handleIndex(["embed"]);

    expect(result.output ?? "").toContain("No embeddings model");
  });

  it("lists embeddings models and applies the chosen one", async () => {
    const configPath = path.join(env.continueHome, "config.yaml");
    fs.writeFileSync(configPath, EMBEDDINGS_CONFIG);
    try {
      const listed = await handleIndex(["embed"]);
      expect(listed.output ?? "").toContain("first-embed");
      expect(listed.output ?? "").toContain("second-embed");

      const selected = await handleIndex(["embed", "second-embed"]);
      expect(selected.output ?? "").toContain("second-embed");

      // The choice lands where the config load picks it up.
      const stored = new GlobalContext().get("selectedModelsByProfileId") ?? {};
      const chosen = Object.values(stored).map((entry) => entry?.embed);
      expect(chosen).toContain("second-embed");

      // And a freshly loaded config resolves embeddings to it.
      const fresh = new RetrievalService(workspace);
      expect(await fresh.selectedEmbeddingModel()).toBe("second-embed");
    } finally {
      fs.writeFileSync(configPath, CONFIG);
    }
  }, 60_000);

  it("refuses an embeddings model that is not configured", async () => {
    const configPath = path.join(env.continueHome, "config.yaml");
    fs.writeFileSync(configPath, EMBEDDINGS_CONFIG);
    try {
      const result = await handleIndex(["embed", "missing-embed"]);

      expect(result.output ?? "").toContain("No embeddings model named");
    } finally {
      fs.writeFileSync(configPath, CONFIG);
    }
  }, 60_000);
});

async function waitFor(
  check: () => Promise<boolean>,
  timeoutMs = 60_000,
): Promise<boolean> {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    if (await check()) {
      return true;
    }
    await new Promise((resolve) => setTimeout(resolve, 100));
  }
  return false;
}
