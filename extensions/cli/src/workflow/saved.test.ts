import * as fs from "fs";
import * as os from "os";
import * as path from "path";

import { afterEach, beforeEach, describe, expect, it } from "vitest";

import {
  listSavedWorkflows,
  readSavedWorkflow,
  saveWorkflow,
  type SavedWorkflowDirs,
} from "core/workflow/savedDefaults.js";

let root: string;
let dirs: SavedWorkflowDirs;

function write(dir: string, name: string, script: string): void {
  fs.mkdirSync(dir, { recursive: true });
  fs.writeFileSync(path.join(dir, `${name}.ts`), script, "utf8");
}

beforeEach(() => {
  root = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-workflows-"));
  dirs = {
    projectDir: path.join(root, "project"),
    globalDirPath: path.join(root, "global"),
  };
});

afterEach(() => {
  fs.rmSync(root, { recursive: true, force: true });
});

describe("saved workflows", () => {
  it("discovers project and global scripts, project shadowing global", () => {
    write(
      dirs.globalDirPath,
      "audit",
      'export const meta = { name: "audit", description: "global" };\nreturn 1;',
    );
    write(
      dirs.projectDir,
      "audit",
      'export const meta = { name: "audit", description: "project", phases: ["scan"] };\nreturn 2;',
    );
    write(dirs.globalDirPath, "only-global", "return 3;");
    write(dirs.projectDir, "notes", "return 4;");
    fs.writeFileSync(path.join(dirs.projectDir, "ignore.md"), "x");

    const listed = listSavedWorkflows(dirs);
    expect(listed.map((workflow) => workflow.name)).toEqual([
      "audit",
      "notes",
      "only-global",
    ]);
    const audit = listed.find((workflow) => workflow.name === "audit");
    expect(audit?.scope).toBe("project");
    expect(audit?.meta?.description).toBe("project");
    expect(audit?.meta?.phases).toEqual(["scan"]);

    expect(readSavedWorkflow("audit", dirs)?.script).toContain("return 2");
    expect(readSavedWorkflow("missing", dirs)).toBeNull();
  });

  it("treats the file name as authoritative over meta.name on read", () => {
    write(
      dirs.projectDir,
      "renamed",
      'export const meta = { name: "original" };\nreturn 1;',
    );
    const found = readSavedWorkflow("renamed", dirs);
    expect(found?.name).toBe("renamed");
    expect(found?.meta?.name).toBe("renamed");
  });

  it("saves, and refuses a meta.name that disagrees with the file name", () => {
    const saved = saveWorkflow(
      "mine",
      'export const meta = { name: "mine" };\nreturn 1;',
      "global",
      dirs,
    );
    expect(saved.scope).toBe("global");
    expect(readSavedWorkflow("mine", dirs)?.script).toContain("return 1");

    expect(() =>
      saveWorkflow(
        "other",
        'export const meta = { name: "mine" };\nreturn 1;',
        "project",
        dirs,
      ),
    ).toThrow(/does not match the file name/);
  });

  it("rejects names that could escape the workflows directory", () => {
    expect(() => readSavedWorkflow("../secret", dirs)).toThrow(
      /Invalid workflow name/,
    );
    expect(() => saveWorkflow("a/b", "return 1;", "project", dirs)).toThrow(
      /Invalid workflow name/,
    );
  });
});
