import * as fs from "fs";
import * as os from "os";
import * as path from "path";
import { afterAll, beforeAll, describe, expect, it } from "vitest";

import { listWorkspaceFiles } from "./listFiles";
import {
  resolveAllowedWorkspaceDir,
  workspaceDirToPath,
} from "./workspaceDir";

describe("resolveAllowedWorkspaceDir", () => {
  let root: string;
  let other: string;

  beforeAll(() => {
    root = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-ws-root-"));
    other = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-ws-other-"));
  });

  afterAll(() => {
    fs.rmSync(root, { recursive: true, force: true });
    fs.rmSync(other, { recursive: true, force: true });
  });

  it("defaults to the first open folder and accepts it by URI or path", () => {
    const uri = `file://${root}`;
    expect(resolveAllowedWorkspaceDir(undefined, [uri])).toBe(
      fs.realpathSync(root),
    );
    expect(resolveAllowedWorkspaceDir(uri, [uri])).toBe(
      fs.realpathSync(root),
    );
    expect(resolveAllowedWorkspaceDir(root, [uri])).toBe(
      fs.realpathSync(root),
    );
    expect(resolveAllowedWorkspaceDir("", [])).toBe("");
  });

  it("refuses a directory that is not an open workspace folder", () => {
    // The webview naming an arbitrary repo must not aim git/fs
    // operations at it, even when it exists on disk.
    expect(() =>
      resolveAllowedWorkspaceDir(other, [`file://${root}`]),
    ).toThrow(/not one of the open workspace folders/);
    expect(() =>
      resolveAllowedWorkspaceDir(path.join(root, "sub"), [`file://${root}`]),
    ).toThrow(/not one of the open workspace folders/);
    expect(() => resolveAllowedWorkspaceDir(other, [])).toThrow(
      /not one of the open workspace folders/,
    );
  });

  it("accepts a symlinked alias of an open folder, by real path", () => {
    const alias = path.join(other, "alias");
    fs.symlinkSync(root, alias);
    expect(resolveAllowedWorkspaceDir(alias, [`file://${root}`])).toBe(
      fs.realpathSync(root),
    );
  });

  it("decodes file URIs", () => {
    expect(workspaceDirToPath("file:///tmp/a%20b")).toBe("/tmp/a b");
    expect(workspaceDirToPath("/plain/path")).toBe("/plain/path");
  });
});

describe("listWorkspaceFiles symlink containment", () => {
  let root: string;
  let outside: string;

  beforeAll(() => {
    root = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-list-root-"));
    outside = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-list-out-"));
    fs.mkdirSync(path.join(root, "src"));
    fs.writeFileSync(path.join(root, "src", "a.ts"), "a\n");
    fs.mkdirSync(path.join(root, ".git"));
    fs.writeFileSync(path.join(root, ".git", "config"), "secret\n");
    fs.writeFileSync(path.join(outside, "victim.txt"), "victim\n");
    fs.symlinkSync(outside, path.join(root, "escape-link"));
    fs.symlinkSync(path.join(root, "src"), path.join(root, "inside-link"));
    fs.symlinkSync(path.join(root, ".git"), path.join(root, "git-link"));
  });

  afterAll(() => {
    fs.rmSync(root, { recursive: true, force: true });
    fs.rmSync(outside, { recursive: true, force: true });
  });

  it("lists the root without hidden dirs and marks link kinds honestly", () => {
    const result = listWorkspaceFiles(root, "");
    expect(result.error).toBeUndefined();
    const byName = new Map(result.entries.map((e) => [e.name, e]));
    expect(byName.has(".git")).toBe(false);
    expect(byName.get("src")?.isDirectory).toBe(true);
    // Link to an in-workspace directory is browsable; a link pointing
    // out is a plain entry, never a directory to descend into.
    expect(byName.get("inside-link")?.isDirectory).toBe(true);
    expect(byName.get("escape-link")?.isDirectory).toBe(false);
  });

  it("refuses to list through a symlink that leaves the workspace", () => {
    const result = listWorkspaceFiles(root, "escape-link");
    expect(result.entries).toEqual([]);
    expect(result.error).toMatch(/escapes the workspace/);
  });

  it("refuses hidden directories directly and through links", () => {
    expect(listWorkspaceFiles(root, ".git").error).toMatch(/escapes/);
    expect(listWorkspaceFiles(root, "git-link").error).toMatch(/escapes/);
    expect(listWorkspaceFiles(root, "../").error).toMatch(/escapes/);
  });

  it("lists through a link that stays inside the workspace", () => {
    const result = listWorkspaceFiles(root, "inside-link");
    expect(result.error).toBeUndefined();
    expect(result.entries.map((e) => e.name)).toEqual(["a.ts"]);
  });
});
