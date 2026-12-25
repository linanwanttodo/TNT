import fs from "fs";
import net from "net";
import path from "path";

import { afterEach, describe, expect, it } from "vitest";

import {
  SshDestinationError,
  SshMaster,
  SshMasterError,
  chooseSocketLocation,
  classifySshFailure,
  normalizeForwardSpec,
  preparePrivateDir,
  quotePosix,
  sanitizeSshOutput,
  validateDestination,
} from "./master.js";
import { installFakeSsh, type FakeSshRuntime } from "./test-utils/fakeSsh.js";

let fake: FakeSshRuntime | undefined;

afterEach(() => {
  fake?.cleanup();
  fake = undefined;
});

function master(
  overrides: Partial<ConstructorParameters<typeof SshMaster>[0]> = {},
) {
  const runtime = fake ?? (fake = installFakeSsh());
  return new SshMaster({
    destination: "devbox",
    sshBinary: runtime.bin,
    ...overrides,
  });
}

describe("validateDestination", () => {
  it("accepts user@host destinations", () => {
    expect(validateDestination("dev@example.com")).toBe("dev@example.com");
  });

  it("refuses options and control characters", () => {
    expect(() => validateDestination("-oProxyCommand=sh")).toThrow(
      SshDestinationError,
    );
    expect(() => validateDestination("dev box")).toThrow(SshDestinationError);
    expect(() => validateDestination("dev\nbox")).toThrow(SshDestinationError);
    expect(() => validateDestination("")).toThrow(SshDestinationError);
  });
});

describe.skipIf(process.platform === "win32")("socket path selection", () => {
  it("keeps within the sun_path budget and falls back to shorter directories", () => {
    const longDir = `/tmp/${"a".repeat(80)}`;
    const shortHome = "/tmp/tnt-home";
    const location = chooseSocketLocation({
      destination: "user@very-long-hostname.example.com",
      uid: 1000,
      env: { XDG_RUNTIME_DIR: longDir, TNT_HOME: shortHome, HOME: "/home/u" },
    });
    expect(location.dir).toBe(path.join(shortHome, "run", "ssh"));
    expect(Buffer.byteLength(location.socketPath) + 1 + 16).toBeLessThan(102);
  });

  it("falls back to the per-user /tmp directory when both private homes are too long", () => {
    const long = `/tmp/${"b".repeat(90)}`;
    const location = chooseSocketLocation({
      destination: "devbox",
      uid: 4242,
      env: { XDG_RUNTIME_DIR: long, TNT_HOME: long, HOME: long },
    });
    expect(location.dir).toContain("tnt-ssh-4242");
    expect(location.dir.startsWith("/tmp")).toBe(true);
  });

  it("is deterministic per user and destination", () => {
    const env = { XDG_RUNTIME_DIR: "/tmp/runtime" };
    const first = chooseSocketLocation({ destination: "devbox", uid: 7, env });
    const second = chooseSocketLocation({ destination: "devbox", uid: 7, env });
    const other = chooseSocketLocation({ destination: "other", uid: 7, env });
    expect(first.socketPath).toBe(second.socketPath);
    expect(first.socketPath).not.toBe(other.socketPath);
    expect(path.basename(first.socketPath)).toMatch(
      /^devbox-[0-9a-f]{12}\.sock$/,
    );
  });
});

describe.skipIf(process.platform === "win32")(
  "private socket directory",
  () => {
    it("accepts a 0700 directory and rejects group/world access", () => {
      if (!fake) fake = installFakeSsh();
      const dir = path.join(fake.dir, "private");
      preparePrivateDir(dir);
      expect(fs.statSync(dir).mode & 0o077).toBe(0);
      fs.chmodSync(dir, 0o755);
      expect(() => preparePrivateDir(dir)).toThrow(SshMasterError);
    });
  },
);

describe.skipIf(process.platform === "win32")("ssh arguments", () => {
  it("builds the reused-connection argument set for channels", () => {
    const m = master({ localForwards: ["5432:127.0.0.1:5432"] });
    const args = m.channelArgs("echo hi");
    const joined = args.join(" ");
    expect(args[0]).toBe("-T");
    expect(joined).toContain("ControlMaster=auto");
    expect(joined).toContain(`ControlPath=${m.socketPath}`);
    expect(joined).toContain("ControlPersist=600");
    expect(joined).toContain("BatchMode=yes");
    expect(joined).toContain("ConnectTimeout=10");
    expect(joined).toContain("ServerAliveInterval=30");
    expect(joined).toContain("ServerAliveCountMax=3");
    expect(joined).toContain("StrictHostKeyChecking=accept-new");
    expect(joined).toContain("LogLevel=ERROR");
    expect(joined).not.toContain("-L");
    expect(args.at(-1)).toBe("echo hi");
    expect(args.at(-2)).toBe("devbox");
  });

  it("attaches port forwards to the master only", async () => {
    const runtime = (fake = installFakeSsh());
    const m = new SshMaster({
      destination: "devbox",
      sshBinary: runtime.bin,
      localForwards: ["5432:127.0.0.1:5432"],
      remoteForwards: ["9000:127.0.0.1:9000"],
    });
    await m.ensure();
    const masterLine = runtime
      .readLog()
      .split("\n")
      .find((line) => line.split(" ").includes("-fN"));
    expect(masterLine).toContain("-L 127.0.0.1:5432:127.0.0.1:5432");
    expect(masterLine).toContain("-R 127.0.0.1:9000:127.0.0.1:9000");
    expect(m.channelArgs("echo hi").join(" ")).not.toContain("-L");
    await m.exit();
  });

  it("keeps standalone connection forwards on a platform without ControlMaster", () => {
    const m = master({
      platform: "win32",
      localForwards: ["5432:127.0.0.1:5432"],
    });
    expect(m.channelArgs("echo hi").join(" ")).toContain(
      "-L 127.0.0.1:5432:127.0.0.1:5432",
    );
  });

  it("degrades on Windows without ControlMaster options", () => {
    const m = master({ platform: "win32" });
    expect(m.controlMaster).toBe(false);
    expect(m.socketPath).toBeUndefined();
    const joined = m.channelArgs("echo hi").join(" ");
    expect(joined).not.toContain("ControlMaster");
    expect(joined).not.toContain("ControlPath");
    expect(joined).not.toContain("ControlPersist");
  });

  it("normalizes a missing local bind address to loopback", () => {
    expect(normalizeForwardSpec("5432:db:5432")).toBe("127.0.0.1:5432:db:5432");
    expect(normalizeForwardSpec("0.0.0.0:8080:db:80")).toBe(
      "0.0.0.0:8080:db:80",
    );
    expect(() => normalizeForwardSpec("bad spec")).toThrow(SshDestinationError);
  });

  it("quotes shell arguments and rejects control characters", () => {
    expect(quotePosix("/srv/it's")).toBe("'/srv/it'\\''s'");
    expect(() => quotePosix("/srv/a\nb")).toThrow(SshDestinationError);
  });
});

describe("failure classification", () => {
  it("tells the user how to fix an authentication failure", () => {
    const failure = classifySshFailure(
      "user@devbox's password: \nPermission denied (publickey).",
      "devbox",
    );
    expect(failure.category).toBe("auth");
    expect(failure.detail).not.toContain("password");
    expect(failure.message).toContain("ssh devbox");
  });

  it("keeps host key failures distinct and never offers to accept them", () => {
    const failure = classifySshFailure(
      "REMOTE HOST IDENTIFICATION HAS CHANGED!",
      "devbox",
    );
    expect(failure.category).toBe("host-key");
    expect(failure.message).toContain("host key verification failed");
  });

  it("classifies network and existing-socket errors", () => {
    expect(
      classifySshFailure("ssh: Could not resolve hostname devbox", "devbox")
        .category,
    ).toBe("network");
    expect(
      classifySshFailure(
        "ControlSocket /tmp/x already exists, disabling multiplexing",
        "devbox",
      ).category,
    ).toBe("already-exists");
  });

  it("filters credential lines and truncates output", () => {
    const filtered = sanitizeSshOutput(
      "Passphrase needed\nerror one\ntoken=abc",
    );
    expect(filtered).toBe("error one");
    expect(sanitizeSshOutput("x".repeat(800)).length).toBe(500);
  });
});

describe.skipIf(process.platform === "win32")("master lifecycle", () => {
  it("starts one master, reuses it for later ensures, and exits it", async () => {
    const m = master();
    expect(await m.check()).toBe(false);
    await m.ensure();
    expect(await m.check()).toBe(true);
    await m.ensure();
    const log = fake!.readLog();
    expect(
      log.split("\n").filter((line) => line.split(" ").includes("-fN")),
    ).toHaveLength(1);
    expect(log).toContain("ControlMaster=yes");
    expect(log).toContain("ExitOnForwardFailure=yes");
    const socketDir = path.dirname(m.socketPath!);
    expect(fs.statSync(socketDir).mode & 0o077).toBe(0);
    await m.exit();
    expect(await m.check()).toBe(false);
    expect(
      fake!
        .readLog()
        .split("\n")
        .some((line) => line.includes("-O exit")),
    ).toBe(true);
  });

  it("removes a stale socket owned by the current user before reconnecting", async () => {
    const m = master();
    const socketPath = m.socketPath!;
    fs.mkdirSync(path.dirname(socketPath), { recursive: true, mode: 0o700 });
    const server = net.createServer();
    await new Promise<void>((resolve, reject) => {
      server.once("error", reject);
      server.listen(socketPath, resolve);
    });
    expect(fs.lstatSync(socketPath).isSocket()).toBe(true);
    await m.ensure();
    expect(fs.existsSync(socketPath)).toBe(false);
    expect(await m.check()).toBe(true);
    await m.exit();
    server.close();
  });

  it("reports an authentication error and allows a later retry", async () => {
    const m = master();
    process.env.FAKE_SSH_ENSURE_FAIL = "Permission denied (publickey).";
    await expect(m.ensure()).rejects.toMatchObject({ category: "auth" });
    delete process.env.FAKE_SSH_ENSURE_FAIL;
    await m.ensure();
    expect(await m.check()).toBe(true);
    await m.exit();
  });

  it("treats an already-existing control socket as alive when the check passes", async () => {
    const m = master();
    await m.ensure();
    await m.ensure();
    expect(
      fake!
        .readLog()
        .split("\n")
        .filter((line) => line.split(" ").includes("-fN")),
    ).toHaveLength(1);
    await m.exit();
  });

  it("truncates channel output at the byte limit without splitting UTF-8", async () => {
    const m = master();
    const command = `i=0; while [ $i -lt 100 ]; do printf 'é'; i=$((i+1)); done`;
    const result = await m.channel(command, { maxBytes: 10 });
    expect(result.stdout).toBe("ééééé");
    expect(result.stdoutTruncated).toBe(true);
    expect(result.stdout).not.toContain("\uFFFD");
  });

  it("serializes master startup across instances sharing a socket", async () => {
    const runtime = (fake = installFakeSsh());
    const first = new SshMaster({
      destination: "devbox",
      sshBinary: runtime.bin,
    });
    const second = new SshMaster({
      destination: "devbox",
      sshBinary: runtime.bin,
    });
    await Promise.all([first.ensure(), second.ensure()]);
    const masters = runtime
      .readLog()
      .split("\n")
      .filter((line) => line.split(" ").includes("-fN"));
    expect(masters).toHaveLength(1);
    await first.exit();
  });

  it("does not spawn anything on Windows", async () => {
    const runtime = (fake = installFakeSsh());
    const m = master({ platform: "win32" });
    await m.ensure();
    expect(await m.check()).toBe(false);
    await m.exit();
    expect(runtime.readLog()).toBe("");
  });
});
