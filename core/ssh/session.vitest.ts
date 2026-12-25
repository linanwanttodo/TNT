import path from "path";

import { afterEach, describe, expect, it } from "vitest";

import { SshMaster } from "./master.js";
import {
  clearActiveSshSession,
  remoteToolPath,
  setActiveSshSession,
} from "./session.js";
import { installFakeSsh, type FakeSshRuntime } from "./test-utils/fakeSsh.js";

let fake: FakeSshRuntime | undefined;

afterEach(() => {
  clearActiveSshSession();
  fake?.cleanup();
  fake = undefined;
});

function activate(remoteRoot = "/srv/project"): void {
  const runtime = (fake = installFakeSsh());
  const master = new SshMaster({
    destination: "testhost",
    sshBinary: runtime.bin,
  });
  setActiveSshSession({
    destination: "testhost",
    master,
    localCwd: "/Users/dev/project",
    remoteCwd: remoteRoot,
    remoteRoot,
    noPersist: true,
    localForwards: [],
    remoteForwards: [],
  });
}

describe("remoteToolPath", () => {
  it("maps local workspace paths onto the remote root", () => {
    activate();
    expect(remoteToolPath()).toBe("/srv/project");
    expect(remoteToolPath("src/a.ts")).toBe("/srv/project/src/a.ts");
    expect(remoteToolPath("/srv/project/src")).toBe("/srv/project/src");
  });

  it("refuses traversal and absolute paths outside the remote root", () => {
    activate();
    expect(() => remoteToolPath("../../../etc")).toThrow(
      /outside the SSH workspace root/i,
    );
    expect(() => remoteToolPath("/etc")).toThrow(
      /outside the SSH workspace root/i,
    );
    expect(() => remoteToolPath("src/../../../etc")).toThrow(
      /outside the SSH workspace root/i,
    );
    expect(remoteToolPath("src/../lib")).toBe(
      path.posix.join("/srv/project", "lib"),
    );
  });
});
