import fs from "fs";
import os from "os";
import path from "path";

import { environmentSection } from "core/agent/systemMessage.js";
import { SshDestinationError } from "core/ssh/master.js";
import {
  clearActiveSshSession,
  setActiveSshSession,
  type ActiveSshSession,
} from "core/ssh/session.js";
import {
  installFakeSsh,
  type FakeSshRuntime,
} from "core/ssh/test-utils/fakeSsh.js";
import {
  readWorkspaceTextFile,
  writeWorkspaceTextFile,
} from "core/tools/workspaceFiles.js";
import { afterEach, describe, expect, it } from "vitest";

import { handleIndex } from "../ui/commands/handlers/codebaseIndex.js";
import { handleSsh } from "../ui/commands/handlers/ssh.js";

import { createSshSession } from "./sshCli.js";

let fake: FakeSshRuntime | undefined;
let session: ActiveSshSession | undefined;
const tempDirs: string[] = [];

afterEach(async () => {
  await session?.master.exit();
  clearActiveSshSession();
  session = undefined;
  fake?.cleanup();
  fake = undefined;
  for (const dir of tempDirs.splice(0)) {
    fs.rmSync(dir, { recursive: true, force: true });
  }
});

describe.skipIf(process.platform === "win32")("createSshSession", () => {
  it("establishes the shared connection and records the session options", async () => {
    fake = installFakeSsh();
    session = await createSshSession("devbox", {
      cwd: "/srv/app",
      local: ["5432:127.0.0.1:5432"],
      noPersist: true,
      sshBinary: fake.bin,
    });
    expect(session.destination).toBe("devbox");
    expect(session.remoteCwd).toBe("/srv/app");
    expect(session.noPersist).toBe(true);
    expect(session.degraded).toBeUndefined();
    expect(await session.master.check()).toBe(true);
    expect(session.master.socketPath).toContain("devbox-");
    expect(session.remoteRoot).toBe("/srv/app");
    expect(environmentSection()).toContain("SSH session: devbox");
    expect(environmentSection()).toContain(
      "language server tools are disabled",
    );
    const index = await handleIndex(["status"]);
    expect(index.output).toContain("unavailable in an SSH session");
  });

  it("routes workspace text file services to the remote root", async () => {
    fake = installFakeSsh();
    const remote = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-ssh-ws-"));
    tempDirs.push(remote);
    session = await createSshSession("devbox", {
      cwd: remote,
      sshBinary: fake.bin,
    });
    await writeWorkspaceTextFile("nested/remote.txt", "remote content");
    expect(
      fs.readFileSync(path.join(remote, "nested", "remote.txt"), "utf8"),
    ).toBe("remote content");
    const read = await readWorkspaceTextFile("nested/remote.txt");
    expect(read.content).toBe("remote content");
  });

  it("rejects option-like destinations before spawning ssh", async () => {
    fake = installFakeSsh();
    await expect(createSshSession("-oProxyCommand=sh")).rejects.toThrow(
      SshDestinationError,
    );
    expect(fake.readLog()).toBe("");
  });

  it("propagates connection failures with their category", async () => {
    fake = installFakeSsh();
    process.env.FAKE_SSH_ENSURE_FAIL = "Permission denied (publickey).";
    try {
      await expect(
        createSshSession("devbox", { sshBinary: fake.bin }),
      ).rejects.toMatchObject({
        category: "auth",
      });
    } finally {
      delete process.env.FAKE_SSH_ENSURE_FAIL;
    }
    expect(session).toBeUndefined();
  });
});

describe.skipIf(process.platform === "win32")("/ssh", () => {
  it("reports when no session is active", async () => {
    clearActiveSshSession();
    const result = await handleSsh(["status"]);
    expect(result.output).toContain("No SSH session");
  });

  it("shows the connection state and disconnects", async () => {
    fake = installFakeSsh();
    session = await createSshSession("devbox", {
      cwd: "/srv/app",
      sshBinary: fake.bin,
    });
    setActiveSshSession(session);
    const status = await handleSsh(["status"]);
    expect(status.output).toContain("devbox");
    expect(status.output).toContain("connected");
    expect(status.output).toContain(session.master.socketPath!);
    const disconnected = await handleSsh(["disconnect"]);
    expect(disconnected.output).toContain("devbox");
    expect(await session.master.check()).toBe(false);
  });

  it("prints usage for an unknown subcommand", async () => {
    fake = installFakeSsh();
    session = await createSshSession("devbox", { sshBinary: fake.bin });
    const result = await handleSsh(["frobnicate"]);
    expect(result.output).toContain("/ssh status|disconnect");
  });
});
