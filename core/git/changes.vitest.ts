import { execFileSync } from "child_process";
import * as fs from "fs";
import * as os from "os";
import * as path from "path";
import { afterAll, beforeAll, describe, expect, it } from "vitest";
import {
  getGitChanges,
  gitCheckoutBranch,
  gitRevert,
  gitStage,
  gitUnstage,
} from "./changes";
import {
  filterByScope,
  parseNumstat,
  parsePorcelainStatus,
  summarizeChanges,
} from "./changesShared";

describe("porcelain / numstat parsing", () => {
  it("parses status records including renames and untracked", () => {
    const output =
      " M src/a.ts\0M  src/b.ts\0?? notes.md\0R  src/new.ts\0src/old.ts\0";
    expect(parsePorcelainStatus(output)).toEqual([
      { path: "src/a.ts", indexStatus: " ", worktreeStatus: "M" },
      { path: "src/b.ts", indexStatus: "M", worktreeStatus: " " },
      { path: "notes.md", indexStatus: "?", worktreeStatus: "?" },
      {
        path: "src/new.ts",
        origPath: "src/old.ts",
        indexStatus: "R",
        worktreeStatus: " ",
      },
    ]);
  });

  it("parses numstat including binary and renames", () => {
    const output = "3\t1\tsrc/a.ts\0-\t-\timg.png\0";
    const map = parseNumstat(output);
    expect(map.get("src/a.ts")).toEqual({
      additions: 3,
      deletions: 1,
      binary: false,
    });
    expect(map.get("img.png")?.binary).toBe(true);
  });

  it("filters by scope and summarizes", () => {
    const files = [
      {
        path: "a",
        indexStatus: "M",
        worktreeStatus: " ",
        stagedAdditions: 2,
        stagedDeletions: 1,
        unstagedAdditions: 0,
        unstagedDeletions: 0,
        binary: false,
      },
      {
        path: "b",
        indexStatus: " ",
        worktreeStatus: "M",
        stagedAdditions: 0,
        stagedDeletions: 0,
        unstagedAdditions: 5,
        unstagedDeletions: 0,
        binary: false,
      },
      {
        path: "c",
        indexStatus: "?",
        worktreeStatus: "?",
        stagedAdditions: 0,
        stagedDeletions: 0,
        unstagedAdditions: 7,
        unstagedDeletions: 0,
        binary: false,
      },
    ];
    expect(filterByScope(files, "staged").map((f) => f.path)).toEqual(["a"]);
    expect(filterByScope(files, "unstaged").map((f) => f.path)).toEqual([
      "b",
      "c",
    ]);
    expect(summarizeChanges(files)).toEqual({
      fileCount: 3,
      additions: 14,
      deletions: 1,
    });
  });
});

describe("git working tree operations (temp repo)", () => {
  let repo: string;
  const git = (...args: string[]) =>
    execFileSync("git", args, { cwd: repo, encoding: "utf8" });

  beforeAll(() => {
    repo = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-git-test-"));
    git("init", "-b", "main");
    git("config", "user.email", "test@example.com");
    git("config", "user.name", "Test");
    fs.writeFileSync(path.join(repo, "a.txt"), "one\ntwo\n");
    git("add", ".");
    git("commit", "-m", "init");
    git("branch", "feature");
  });

  afterAll(() => {
    fs.rmSync(repo, { recursive: true, force: true });
  });

  it("reports changes, stages, unstages, reverts, checks out", async () => {
    fs.writeFileSync(path.join(repo, "a.txt"), "one\nTWO\nthree\n");
    fs.writeFileSync(path.join(repo, "new.txt"), "hello\nworld\n");

    let changes = await getGitChanges(repo);
    expect(changes.root).toBe(fs.realpathSync(repo));
    expect(changes.branch).toBe("main");
    expect(changes.branches).toContain("feature");
    const a = changes.files.find((f) => f.path === "a.txt");
    expect(a?.worktreeStatus).toBe("M");
    expect(a?.unstagedAdditions).toBe(2);
    expect(a?.unstagedDeletions).toBe(1);
    const untracked = changes.files.find((f) => f.path === "new.txt");
    expect(untracked?.indexStatus).toBe("?");
    expect(untracked?.unstagedAdditions).toBe(2);

    await gitStage(repo, "a.txt");
    changes = await getGitChanges(repo);
    expect(changes.files.find((f) => f.path === "a.txt")?.indexStatus).toBe(
      "M",
    );
    expect(filterByScope(changes.files, "staged")).toHaveLength(1);

    await gitUnstage(repo, "a.txt");
    changes = await getGitChanges(repo);
    expect(changes.files.find((f) => f.path === "a.txt")?.indexStatus).toBe(
      " ",
    );

    await gitRevert(repo, "a.txt");
    expect(fs.readFileSync(path.join(repo, "a.txt"), "utf8")).toBe(
      "one\ntwo\n",
    );

    await gitRevert(repo, "new.txt");
    expect(fs.existsSync(path.join(repo, "new.txt"))).toBe(false);

    await gitCheckoutBranch(repo, "feature");
    changes = await getGitChanges(repo);
    expect(changes.branch).toBe("feature");
    expect(changes.files).toHaveLength(0);
  });

  it("refuses paths outside the repo", async () => {
    await expect(gitStage(repo, "../outside.txt")).rejects.toThrow(
      /outside the repo/,
    );
  });

  it("refuses symlink escapes and .git paths on revert/stage", async () => {
    const outside = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-git-out-"));
    try {
      fs.writeFileSync(path.join(outside, "victim.txt"), "victim\n");
      fs.symlinkSync(outside, path.join(repo, "link"));
      // Reverting through the link used to delete the outside file;
      // staging through it would index outside content.
      await expect(gitRevert(repo, "link/victim.txt")).rejects.toThrow(
        /symbolic link/,
      );
      await expect(gitStage(repo, "link/victim.txt")).rejects.toThrow(
        /symbolic link/,
      );
      await expect(gitUnstage(repo, "link/victim.txt")).rejects.toThrow(
        /symbolic link/,
      );
      expect(fs.readFileSync(path.join(outside, "victim.txt"), "utf8")).toBe(
        "victim\n",
      );
      // Repository internals are never revert/stage targets.
      await expect(gitRevert(repo, ".git/config")).rejects.toThrow(
        /outside the repo/,
      );
      await expect(gitStage(repo, ".git/hooks/pre-commit")).rejects.toThrow(
        /outside the repo/,
      );
      expect(fs.existsSync(path.join(repo, ".git", "config"))).toBe(true);
      // A leaf symlink is a real repo entry: reverting the untracked
      // link removes the link only, never its outside target.
      fs.symlinkSync(
        path.join(outside, "victim.txt"),
        path.join(repo, "leaf-link.txt"),
      );
      await gitRevert(repo, "leaf-link.txt");
      expect(fs.existsSync(path.join(repo, "leaf-link.txt"))).toBe(false);
      expect(fs.existsSync(path.join(outside, "victim.txt"))).toBe(true);
    } finally {
      try {
        fs.unlinkSync(path.join(repo, "link"));
      } catch {
        // Already gone.
      }
      fs.rmSync(outside, { recursive: true, force: true });
    }
  });

  it("only checks out existing local branches", async () => {
    // `git checkout .` would discard the working tree; a revision
    // would detach HEAD. Neither is a branch-picker choice.
    await expect(gitCheckoutBranch(repo, ".")).rejects.toThrow(
      /Invalid branch/,
    );
    await expect(gitCheckoutBranch(repo, "HEAD")).rejects.toThrow(
      /Invalid branch/,
    );
    await expect(gitCheckoutBranch(repo, "--orphan")).rejects.toThrow(
      /Invalid branch/,
    );
  });

  it("reports non-repo workspaces honestly", async () => {
    const plain = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-plain-"));
    try {
      const changes = await getGitChanges(plain);
      expect(changes.root).toBeNull();
      expect(changes.error).toMatch(/not a git repository/);
    } finally {
      fs.rmSync(plain, { recursive: true, force: true });
    }
  });
});
