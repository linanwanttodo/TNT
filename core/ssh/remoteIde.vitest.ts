import fs from "fs";
import os from "os";
import path from "path";
import { pathToFileURL } from "url";

import { afterEach, describe, expect, it } from "vitest";

import { SshMaster } from "./master.js";
import { SshIde } from "./remoteIde.js";
import { installFakeSsh, type FakeSshRuntime } from "./test-utils/fakeSsh.js";
import { SshWorkspaceFileService } from "./workspaceFileService.js";

const MAX_READ = 64;

let fake: FakeSshRuntime | undefined;
let master: SshMaster | undefined;
let remoteRoot: string | undefined;

function setup(): { ide: SshIde; remoteRoot: string; fake: FakeSshRuntime } {
  fake = installFakeSsh();
  remoteRoot = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-ssh-remote-"));
  master = new SshMaster({
    destination: "testhost",
    sshBinary: fake.bin,
  });
  const ide = new SshIde({
    master,
    remoteRoot,
    maxReadBytes: MAX_READ,
  });
  return { ide, remoteRoot, fake };
}

afterEach(async () => {
  await master?.exit();
  master = undefined;
  fake?.cleanup();
  fake = undefined;
  if (remoteRoot) fs.rmSync(remoteRoot, { recursive: true, force: true });
  remoteRoot = undefined;
});

describe.skipIf(process.platform === "win32")("SshIde", () => {
  it("writes, reads, stats and lists remote paths", async () => {
    const { ide, remoteRoot } = setup();
    const file = path.join(remoteRoot, "nested", "a.txt");
    await ide.writePath(file, "hello\nworld");
    expect(await ide.readPath(file)).toBe("hello\nworld");
    expect(await ide.existsPath(file)).toBe(true);
    expect(await ide.existsPath(path.join(remoteRoot, "missing.txt"))).toBe(
      false,
    );
    const uri = pathToFileURL(file).toString();
    expect(await ide.readFile(uri)).toBe("hello\nworld");

    const stats = await ide.getFileStats([uri]);
    expect(stats[uri]?.size).toBe(11);
    expect(stats[uri]?.lastModified).toBeGreaterThan(0);

    await ide.writeFile(
      pathToFileURL(path.join(remoteRoot, "nested", "b.txt")).toString(),
      "second",
    );
    const entries = await ide.listDir(
      pathToFileURL(path.join(remoteRoot, "nested")).toString(),
    );
    expect(entries.map(([name]) => name).sort()).toEqual(["a.txt", "b.txt"]);
    expect(entries[0]?.[1]).toBe(1);
  });

  it("quotes paths with spaces and single quotes", async () => {
    const { ide, remoteRoot } = setup();
    const file = path.join(remoteRoot, "dir with space", "it's.txt");
    await ide.writePath(file, "quoted");
    expect(await ide.readPath(file)).toBe("quoted");
  });

  it("replaces files atomically and keeps their permissions", async () => {
    const { ide, remoteRoot } = setup();
    const file = path.join(remoteRoot, "script.sh");
    fs.writeFileSync(file, "old");
    fs.chmodSync(file, 0o755);
    await ide.writePath(file, "new");
    expect(fs.readFileSync(file, "utf8")).toBe("new");
    expect(fs.statSync(file).mode & 0o777).toBe(0o755);
    expect(fs.readdirSync(remoteRoot)).toEqual(["script.sh"]);
  });

  it("rejects oversized reads and cleans up failed writes", async () => {
    const { ide, remoteRoot } = setup();
    const big = path.join(remoteRoot, "big.txt");
    fs.writeFileSync(big, "x".repeat(MAX_READ + 1));
    await expect(ide.readPath(big)).rejects.toThrow(/too large/i);
    await expect(
      ide.readPath(path.join(remoteRoot, "nope.txt")),
    ).rejects.toThrow(/does not exist/i);
    const directory = path.join(remoteRoot, "target-dir");
    fs.mkdirSync(directory);
    await expect(ide.writePath(directory, "data")).rejects.toThrow(
      /could not write/i,
    );
    expect(fs.readdirSync(remoteRoot).sort()).toEqual([
      "big.txt",
      "target-dir",
    ]);
  });

  it("gives new remote files normal permissions", async () => {
    const { ide, remoteRoot } = setup();
    const file = path.join(remoteRoot, "fresh.txt");
    await ide.writePath(file, "content");
    expect(fs.statSync(file).mode & 0o777).toBe(0o644);
  });

  it("refuses remote paths outside the workspace root", async () => {
    const { ide, remoteRoot } = setup();
    await expect(ide.readPath("/etc/passwd")).rejects.toThrow(
      /outside the SSH workspace root/i,
    );
    await expect(
      ide.writePath(path.posix.join(remoteRoot, "..", "escape.txt"), "x"),
    ).rejects.toThrow(/outside the SSH workspace root/i);
    await expect(ide.globFiles("*.ts", { baseDir: "/" })).rejects.toThrow(
      /outside the SSH workspace root/i,
    );
  });

  it("lists files by glob and searches their contents remotely", async () => {
    const { ide, remoteRoot } = setup();
    fs.mkdirSync(path.join(remoteRoot, "src"), { recursive: true });
    fs.writeFileSync(
      path.join(remoteRoot, "src", "a.ts"),
      "const needle = 1\n",
    );
    fs.writeFileSync(path.join(remoteRoot, "src", "b.js"), "// needle here\n");
    fs.writeFileSync(path.join(remoteRoot, "README.md"), "readme\n");

    const tsFiles = await ide.globFiles("**/*.ts");
    expect(tsFiles).toEqual([path.join(remoteRoot, "src", "a.ts")]);

    const scoped = await ide.globFiles("*.ts", {
      baseDir: path.join(remoteRoot, "src"),
    });
    expect(scoped).toEqual([path.join(remoteRoot, "src", "a.ts")]);

    const nested = await ide.globFiles("*.ts");
    expect(nested).toEqual([path.join(remoteRoot, "src", "a.ts")]);

    const allMatches = await ide.searchText("needle");
    expect(allMatches).toContain("a.ts:1:const needle = 1");
    expect(allMatches).toContain("b.js:1:// needle here");

    const tsMatches = await ide.searchText("needle", { filePattern: "*.ts" });
    expect(tsMatches).toContain("a.ts");
    expect(tsMatches).not.toContain("b.js");
  });
});

describe("SshWorkspaceFileService", () => {
  it("maps local workspace paths onto the remote root", async () => {
    const { ide, remoteRoot } = setup();
    const localRoot = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-ssh-local-"));
    try {
      const service = new SshWorkspaceFileService(ide, localRoot, remoteRoot);
      const localPath = path.join(localRoot, "pkg", "x.txt");
      await service.writeTextFile(localPath, "mapped");
      expect(
        fs.readFileSync(path.join(remoteRoot, "pkg", "x.txt"), "utf8"),
      ).toBe("mapped");
      expect(await service.readTextFile(localPath)).toBe("mapped");
      expect(
        await service.readTextFile(path.join(remoteRoot, "pkg", "x.txt")),
      ).toBe("mapped");
      expect(() => service.toRemotePath("/etc/passwd")).toThrow(
        /outside the SSH workspace root/i,
      );
    } finally {
      fs.rmSync(localRoot, { recursive: true, force: true });
    }
  });
});
