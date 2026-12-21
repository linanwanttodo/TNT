import { beforeEach, describe, expect, it, vi } from "vitest";

const execFileMock = vi.hoisted(() => vi.fn());

vi.mock("node:child_process", async (importOriginal) => {
  const actual = await importOriginal<typeof import("node:child_process")>();
  const execFile = Object.assign(
    (...args: unknown[]) => execFileMock(...args),
    {
      [Symbol.for("nodejs.util.promisify.custom")]: (...args: unknown[]) =>
        execFileMock(...args),
    },
  );
  return { ...actual, execFile };
});

import { rewriteCommandWithRtk } from "./rtk.js";

describe("rewriteCommandWithRtk", () => {
  beforeEach(() => {
    execFileMock.mockReset();
    execFileMock.mockImplementation(async (file: string, args: string[]) => {
      if (file === "which") return { stdout: "/fake/rtk\n", stderr: "" };
      if (file === "where") return { stdout: "", stderr: "" };
      if (args?.[0] === "rewrite") {
        throw Object.assign(new Error("approval required"), {
          code: 3,
          stdout: "rtk git status\n",
          stderr: "",
        });
      }
      throw new Error("unexpected command");
    });
  });

  it("keeps the rewrite stdout when rtk exits 3 for approval", async () => {
    await expect(rewriteCommandWithRtk("git status")).resolves.toBe(
      "rtk git status",
    );
  });

  it("does not return stdout for a denial exit", async () => {
    execFileMock.mockImplementation(async (file: string, args: string[]) => {
      if (file === "which") return { stdout: "/fake/rtk\n", stderr: "" };
      if (args?.[0] === "rewrite") {
        throw Object.assign(new Error("denied"), {
          code: 2,
          stdout: "rtk rm -rf /\n",
          stderr: "denied by rule",
        });
      }
      throw new Error("unexpected command");
    });

    await expect(rewriteCommandWithRtk("rm -rf /")).resolves.toBeNull();
  });
});
