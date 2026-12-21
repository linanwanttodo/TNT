import * as fs from "node:fs";
import * as os from "node:os";
import * as path from "node:path";

import { afterEach, beforeEach, describe, expect, it } from "vitest";

import {
  deleteSavedWorkflow,
  listAllSavedWorkflows,
  moveSavedWorkflow,
  readSavedWorkflowInScope,
  saveWorkflow,
  SavedWorkflowError,
  type SavedWorkflowDirs,
} from "./saved";

let root: string;
let dirs: SavedWorkflowDirs;

beforeEach(() => {
  root = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-saved-workflows-"));
  dirs = {
    projectDir: path.join(root, "project"),
    globalDirPath: path.join(root, "global"),
  };
});

afterEach(() => {
  fs.rmSync(root, { recursive: true, force: true });
});

describe("saved workflow management", () => {
  it("lists both scopes unshadowed for management", () => {
    saveWorkflow("audit", "return 1;", "project", dirs);
    saveWorkflow("audit", "return 2;", "global", dirs);
    expect(
      listAllSavedWorkflows(dirs).map((w) => `${w.name}:${w.scope}`),
    ).toEqual(["audit:global", "audit:project"]);
    expect(readSavedWorkflowInScope("audit", "global", dirs).script).toBe(
      "return 2;",
    );
  });

  it("deletes only the named scope and reports a missing file", () => {
    saveWorkflow("audit", "return 1;", "project", dirs);
    saveWorkflow("audit", "return 2;", "global", dirs);
    deleteSavedWorkflow("audit", "project", dirs);
    expect(fs.existsSync(path.join(dirs.projectDir, "audit.ts"))).toBe(false);
    expect(fs.existsSync(path.join(dirs.globalDirPath, "audit.ts"))).toBe(true);
    expect(() => deleteSavedWorkflow("audit", "project", dirs)).toThrow(
      SavedWorkflowError,
    );
    try {
      deleteSavedWorkflow("audit", "project", dirs);
    } catch (error) {
      expect((error as SavedWorkflowError).code).toBe("notFound");
    }
  });

  it("promotes project to global and moves back", () => {
    saveWorkflow("audit", "return 1;", "project", dirs);
    const promoted = moveSavedWorkflow("audit", "project", "global", dirs);
    expect(promoted.scope).toBe("global");
    expect(fs.existsSync(path.join(dirs.projectDir, "audit.ts"))).toBe(false);
    expect(readSavedWorkflowInScope("audit", "global", dirs).script).toBe(
      "return 1;",
    );

    moveSavedWorkflow("audit", "global", "project", dirs);
    expect(readSavedWorkflowInScope("audit", "project", dirs).script).toBe(
      "return 1;",
    );
  });

  it("refuses a move onto an existing name, leaving both files intact", () => {
    saveWorkflow("audit", "return 1;", "project", dirs);
    saveWorkflow("audit", "return 2;", "global", dirs);
    expect(() => moveSavedWorkflow("audit", "project", "global", dirs)).toThrow(
      /already exists in global scope/,
    );
    expect(readSavedWorkflowInScope("audit", "project", dirs).script).toBe(
      "return 1;",
    );
    expect(readSavedWorkflowInScope("audit", "global", dirs).script).toBe(
      "return 2;",
    );
  });

  it("rejects path traversal in every management operation", () => {
    for (const name of ["../secret", "a/b", "..", "/etc/passwd"]) {
      expect(() => deleteSavedWorkflow(name, "project", dirs)).toThrow(
        /Invalid workflow name/,
      );
      expect(() => moveSavedWorkflow(name, "project", "global", dirs)).toThrow(
        /Invalid workflow name/,
      );
      expect(() => readSavedWorkflowInScope(name, "global", dirs)).toThrow(
        /Invalid workflow name/,
      );
    }
  });
});

describe("saveWorkflow overwrite and symlink guards", () => {
  it("refuses to overwrite without opt-in, replaces with it", () => {
    saveWorkflow("audit", "return 1;", "project", dirs);
    expect(() => saveWorkflow("audit", "return 2;", "project", dirs)).toThrow(
      /already exists in project scope/,
    );
    expect(readSavedWorkflowInScope("audit", "project", dirs).script).toBe(
      "return 1;",
    );
    saveWorkflow("audit", "return 2;", "project", dirs, { overwrite: true });
    expect(readSavedWorkflowInScope("audit", "project", dirs).script).toBe(
      "return 2;",
    );
  });

  it("refuses to write through a symlinked target file", () => {
    const outside = path.join(root, "outside.ts");
    fs.writeFileSync(outside, "precious", "utf8");
    fs.mkdirSync(dirs.projectDir, { recursive: true });
    fs.symlinkSync(outside, path.join(dirs.projectDir, "audit.ts"));
    expect(() =>
      saveWorkflow("audit", "return 1;", "project", dirs, {
        overwrite: true,
      }),
    ).toThrow(/symbolic link/);
    expect(fs.readFileSync(outside, "utf8")).toBe("precious");
  });

  it("refuses a symlinked workflows directory", () => {
    const elsewhere = path.join(root, "elsewhere");
    fs.mkdirSync(elsewhere, { recursive: true });
    fs.mkdirSync(path.dirname(dirs.projectDir), { recursive: true });
    fs.symlinkSync(elsewhere, dirs.projectDir);
    expect(() => saveWorkflow("audit", "return 1;", "project", dirs)).toThrow(
      /symbolic link/,
    );
    expect(fs.existsSync(path.join(elsewhere, "audit.ts"))).toBe(false);
  });
});

describe("saved workflow symlink guards on read/delete/move", () => {
  it("refuses delete/move/read through a symlinked workflows directory", () => {
    const elsewhere = path.join(root, "elsewhere");
    fs.mkdirSync(elsewhere, { recursive: true });
    const victim = path.join(elsewhere, "audit.ts");
    fs.writeFileSync(victim, "return 9;", "utf8");
    fs.symlinkSync(elsewhere, dirs.projectDir);

    expect(() => deleteSavedWorkflow("audit", "project", dirs)).toThrow(
      /symbolic link/,
    );
    expect(() => moveSavedWorkflow("audit", "project", "global", dirs)).toThrow(
      /symbolic link/,
    );
    expect(() => readSavedWorkflowInScope("audit", "project", dirs)).toThrow(
      /symbolic link/,
    );
    expect(listAllSavedWorkflows(dirs)).toEqual([]);
    expect(fs.readFileSync(victim, "utf8")).toBe("return 9;");
  });

  it("refuses delete/move/read of a symlinked workflow file", () => {
    const outside = path.join(root, "outside.ts");
    fs.writeFileSync(outside, "precious", "utf8");
    fs.mkdirSync(dirs.projectDir, { recursive: true });
    fs.symlinkSync(outside, path.join(dirs.projectDir, "audit.ts"));

    expect(() => deleteSavedWorkflow("audit", "project", dirs)).toThrow(
      /not a regular file/,
    );
    expect(() => moveSavedWorkflow("audit", "project", "global", dirs)).toThrow(
      /not a regular file/,
    );
    expect(() => readSavedWorkflowInScope("audit", "project", dirs)).toThrow(
      /not a regular file/,
    );
    expect(listAllSavedWorkflows(dirs)).toEqual([]);
    expect(fs.readFileSync(outside, "utf8")).toBe("precious");
  });
});
