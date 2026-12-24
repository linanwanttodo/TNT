import * as fs from "fs";
import * as os from "os";
import * as path from "path";

import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import {
  findRtkBinary,
  resetRtkBinaryCacheForTests,
  rewriteCommandWithRtk,
} from "core/utils/rtk.js";

const execFileMock = vi.hoisted(() => vi.fn());

vi.mock("child_process", async (importOriginal) => {
  const actual = await importOriginal<typeof import("child_process")>();
  const execFile = Object.assign(
    (...args: unknown[]) => execFileMock(...args),
    {
      [Symbol.for("nodejs.util.promisify.custom")]: (...args: unknown[]) =>
        execFileMock(...args),
    },
  );
  return { ...actual, execFile };
});

describe("rtk binary integration", () => {
  let home: string;

  beforeEach(() => {
    home = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-rtk-"));
    execFileMock.mockReset();
  });

  afterEach(() => {
    fs.rmSync(home, { recursive: true, force: true });
    resetRtkBinaryCacheForTests();
    vi.unstubAllEnvs();
  });

  function writeFakeRtk(): string {
    const name = process.platform === "win32" ? "rtk.exe" : "rtk";
    const bin = path.join(home, ".local", "bin", name);
    fs.mkdirSync(path.dirname(bin), { recursive: true });
    fs.writeFileSync(bin, "", { mode: 0o755 });
    return bin;
  }

  function stubHome(): void {
    vi.stubEnv("HOME", home);
    vi.stubEnv("USERPROFILE", home);
    vi.stubEnv("PATH", "");
    vi.stubEnv("TNT_DISABLE_RTK", undefined);
  }

  it("finds rtk in known install locations and honors the opt-out", () => {
    const bin = writeFakeRtk();

    expect(findRtkBinary(home, { PATH: "" })).toBe(bin);
    expect(
      findRtkBinary(home, { PATH: "", TNT_DISABLE_RTK: "1" }),
    ).toBeUndefined();
  });

  it("keeps rtk enabled when the setup default is stubbed away", async () => {
    // vitest.setup.ts defaults TNT_DISABLE_RTK to "1" when unset for
    // hermeticity. Deleting the variable through stubEnv must keep rtk
    // enabled: the default must not be re-applied after the stub.
    writeFakeRtk();
    stubHome();
    execFileMock.mockImplementation(async () => ({
      stdout: "rtk git status\n",
    }));

    expect(process.env.TNT_DISABLE_RTK).toBeUndefined();
    expect(await rewriteCommandWithRtk("git status")).toBe("rtk git status");
  });

  it("rewrites through rtk and falls back when it has no rewrite", async () => {
    const bin = writeFakeRtk();
    execFileMock.mockImplementation(async (file: string, args: string[]) => ({
      stdout:
        file === bin && args[0] === "rewrite" && args[1] === "git status"
          ? "rtk git status\n"
          : "",
    }));
    stubHome();

    expect(await rewriteCommandWithRtk("git status")).toBe("rtk git status");
    expect(await rewriteCommandWithRtk("make tea")).toBeNull();
    expect(await rewriteCommandWithRtk("rtk git status")).toBeNull();

    expect(execFileMock).toHaveBeenCalledTimes(2);
    expect(execFileMock.mock.calls[0][0]).toBe(bin);
    expect(execFileMock.mock.calls[0][1]).toEqual(["rewrite", "git status"]);
  });

  it("returns null when rtk is disabled", async () => {
    writeFakeRtk();
    stubHome();
    vi.stubEnv("TNT_DISABLE_RTK", "1");

    expect(await rewriteCommandWithRtk("git status")).toBeNull();
    expect(execFileMock).not.toHaveBeenCalled();
  });

  it("falls back to the raw command when rtk fails", async () => {
    writeFakeRtk();
    execFileMock.mockRejectedValue(new Error("boom"));
    stubHome();

    expect(await rewriteCommandWithRtk("git status")).toBeNull();
  });

  it("keeps the rewrite rtk prints when it exits 3 for approval", async () => {
    writeFakeRtk();
    execFileMock.mockRejectedValue(
      Object.assign(new Error("approval required"), {
        code: 3,
        stdout: "rtk git status\n",
        stderr: "",
      }),
    );
    stubHome();

    expect(await rewriteCommandWithRtk("git status")).toBe("rtk git status");
  });

  it("does not rewrite a command rtk denied with exit 2", async () => {
    writeFakeRtk();
    execFileMock.mockRejectedValue(
      Object.assign(new Error("denied"), {
        code: 2,
        stdout: "rtk rm -rf /\n",
        stderr: "denied by rule",
      }),
    );
    stubHome();

    expect(await rewriteCommandWithRtk("rm -rf /")).toBeNull();
  });
});
