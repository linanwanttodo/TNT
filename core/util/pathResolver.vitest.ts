import { describe, expect, it } from "vitest";

import { resolveRelativePathInDir } from "./ideUtils";
import { resolveInputPath } from "./pathResolver";

function fakeIde(workspaceDirs: string[]) {
  return {
    getWorkspaceDirs: async () => workspaceDirs,
    // Every path is reported as existing, like a real filesystem holding
    // /etc/passwd outside the workspace.
    fileExists: async () => true,
  } as any;
}

describe("workspace path resolution", () => {
  it("does not resolve a relative path that escapes the workspace", async () => {
    const ide = fakeIde(["file:///workspace/proj"]);

    expect(await resolveRelativePathInDir("../../etc/passwd", ide)).toBe(
      undefined,
    );
    expect(await resolveInputPath(ide, "../../etc/passwd")).toBeNull();
  });

  it("does not treat a sibling directory sharing the workspace prefix as inside", async () => {
    const ide = fakeIde(["file:///workspace/proj"]);

    expect(
      await resolveRelativePathInDir("../project2/secret.txt", ide),
    ).toBeUndefined();
    expect(await resolveInputPath(ide, "../project2/secret.txt")).toBeNull();
  });

  it("still resolves a relative path inside the workspace", async () => {
    const ide = fakeIde(["file:///workspace/proj"]);

    expect(await resolveInputPath(ide, "src/index.ts")).toEqual({
      uri: "file:///workspace/proj/src/index.ts",
      displayPath: "src/index.ts",
      isAbsolute: false,
      isWithinWorkspace: true,
    });
  });

  it("marks an absolute path outside the workspace as outside", async () => {
    const ide = fakeIde(["file:///workspace/proj"]);

    expect(await resolveInputPath(ide, "/etc/passwd")).toEqual({
      uri: "file:///etc/passwd",
      displayPath: "/etc/passwd",
      isAbsolute: true,
      isWithinWorkspace: false,
    });
  });
});
