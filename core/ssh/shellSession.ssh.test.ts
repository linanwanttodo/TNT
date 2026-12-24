import fs from "fs";
import os from "os";
import path from "path";

import { afterEach, describe, expect, it } from "vitest";

import {
  ShellSession,
  resetShellSessionsForTests,
} from "../tools/shellSession.js";

import { SshMaster } from "./master.js";
import { createSshShellTransport } from "./session.js";
import { installFakeSsh, type FakeSshRuntime } from "./test-utils/fakeSsh.js";

const TIMEOUT = 15_000;

let fake: FakeSshRuntime | undefined;
let master: SshMaster | undefined;
let session: ShellSession | undefined;
const tempDirs: string[] = [];

function setup(remoteCwd?: string): {
  session: ShellSession;
  master: SshMaster;
  fake: FakeSshRuntime;
  remoteCwd: string;
} {
  const runtime = (fake = installFakeSsh());
  const target =
    remoteCwd ?? fs.mkdtempSync(path.join(os.tmpdir(), "tnt-ssh-cwd-"));
  if (!remoteCwd) tempDirs.push(target);
  const m = (master = new SshMaster({
    destination: "testhost",
    sshBinary: runtime.bin,
  }));
  const s = (session = new ShellSession(
    target,
    createSshShellTransport(m, process.cwd()),
  ));
  return { session: s, master: m, fake: runtime, remoteCwd: target };
}

afterEach(async () => {
  session?.dispose();
  await master?.exit();
  fake?.cleanup();
  session = undefined;
  master = undefined;
  fake = undefined;
  resetShellSessionsForTests();
  for (const dir of tempDirs.splice(0)) {
    fs.rmSync(dir, { recursive: true, force: true });
  }
});

describe.skipIf(process.platform === "win32")("SSH persistent shell", () => {
  it("runs commands in the remote directory and keeps cwd between commands", async () => {
    const { session, master, fake, remoteCwd } = setup();
    const first = await session.run("pwd", { timeoutMs: TIMEOUT });
    expect(first.exitCode).toBe(0);
    expect(first.output.trim()).toBe(remoteCwd);

    const sub = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-ssh-sub-"));
    tempDirs.push(sub);
    const cd = await session.run(`cd ${JSON.stringify(sub)}`, {
      timeoutMs: TIMEOUT,
    });
    expect(cd.exitCode).toBe(0);
    expect(cd.cwd).toBe(sub);

    const again = await session.run("pwd", { timeoutMs: TIMEOUT });
    expect(again.output.trim()).toBe(sub);

    const log = fake.readLog();
    expect(
      log.split("\n").filter((line) => line.split(" ").includes("-fN")),
    ).toHaveLength(1);
    expect(log).toContain(`ControlPath=${master.socketPath}`);
  });

  it("reports a lost connection as an unknown outcome, never replays, and restores cwd", async () => {
    const { session, fake, remoteCwd } = setup();
    const marker = path.join(fake.dir, "replayed.log");

    const setupResult = await session.run(
      `export TNT_SSH_TEST_VAR=kept; cd ${JSON.stringify(remoteCwd)}`,
      { timeoutMs: TIMEOUT },
    );
    expect(setupResult.exitCode).toBe(0);

    const dropped = await session.run(
      `echo before; echo ran >> ${JSON.stringify(marker)}; kill -9 $$`,
      { timeoutMs: TIMEOUT },
    );
    expect(dropped.connectionLost).toBe(true);
    expect(dropped.exitCode).toBeNull();
    expect(dropped.output).toContain("before");
    expect(dropped.output).toContain(
      "SSH connection to testhost lost; the command's outcome is unknown",
    );

    const restarted = await session.run("pwd", { timeoutMs: TIMEOUT });
    expect(restarted.exitCode).toBe(0);
    expect(restarted.output).toContain(
      `remote shell restarted; cwd restored to ${remoteCwd}; exported variables were reset`,
    );
    expect(restarted.output).toContain(remoteCwd);

    const envValue = await session.run('printf %s "$TNT_SSH_TEST_VAR"', {
      timeoutMs: TIMEOUT,
    });
    expect(envValue.output).toBe("");

    const runs = fs.readFileSync(marker, "utf8").trim().split("\n");
    expect(runs).toHaveLength(1);
  });

  it("surfaces a failed reconnect as an actionable error", async () => {
    const { session } = setup();
    const ok = await session.run("pwd", { timeoutMs: TIMEOUT });
    expect(ok.exitCode).toBe(0);
    await master!.exit();
    process.env.FAKE_SSH_ENSURE_FAIL = "Permission denied (publickey).";
    const failed = await session.run("pwd", { timeoutMs: TIMEOUT });
    delete process.env.FAKE_SSH_ENSURE_FAIL;
    expect(failed.connectionLost).toBe(true);
    expect(failed.output).toContain("SSH authentication to testhost failed");

    const recovered = await session.run("pwd", { timeoutMs: TIMEOUT });
    expect(recovered.exitCode).toBe(0);
    expect(recovered.output).toContain("remote shell restarted");
  });
});
