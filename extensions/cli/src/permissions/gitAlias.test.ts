import { describe, expect, it } from "vitest";

import { gitSegmentShape, isConfigDefinedGitSegment } from "./gitAlias.js";

describe("config-defined git segments", () => {
  it("judges a built-in subcommand by its own name", () => {
    // An alias cannot shadow a built-in, so these are what they say.
    for (const segment of [
      "git status",
      "git log --oneline -5",
      "git -C ../other diff",
      "git --no-pager show HEAD",
      "git --git-dir=.git rev-parse HEAD",
      "/usr/bin/git status",
      "git.exe status",
      "git",
      "git --version",
    ]) {
      expect(isConfigDefinedGitSegment(segment), segment).toBe(false);
    }
  });

  it("treats an unknown subcommand as config-defined", () => {
    // `wipe`, `st` and `lfs` may be an alias, a shell alias, or an external
    // program; the line alone cannot say which, or what it expands to.
    for (const segment of [
      "git wipe",
      "git st",
      "git lfs pull",
      "git -C ../other wipe --all",
      "git --git-dir ../other/.git wipe",
    ]) {
      expect(isConfigDefinedGitSegment(segment), segment).toBe(true);
    }
    expect(gitSegmentShape("git wipe --all")?.subcommand).toBe("wipe");
  });

  it("sees an inline alias definition even for a built-in-looking call", () => {
    expect(isConfigDefinedGitSegment("git -c alias.wipe=clean wipe")).toBe(
      true,
    );
    expect(isConfigDefinedGitSegment("git -calias.wipe=clean wipe")).toBe(true);
    expect(
      isConfigDefinedGitSegment("git --config-env=alias.wipe=WIPE_DEF wipe"),
    ).toBe(true);
    // A command-valued key is the same hole without the word alias.
    expect(isConfigDefinedGitSegment("git -c core.pager=evil log")).toBe(true);
    expect(
      isConfigDefinedGitSegment("git -c core.hooksPath=/tmp/hooks commit"),
    ).toBe(true);
    // Ordinary config stays coverable: it names no program.
    expect(isConfigDefinedGitSegment("git -c user.name=ada commit -m x")).toBe(
      false,
    );
  });

  it("sees config handed over through the environment", () => {
    expect(
      isConfigDefinedGitSegment(
        "GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=alias.wipe GIT_CONFIG_VALUE_0=clean git wipe",
      ),
    ).toBe(true);
    expect(
      isConfigDefinedGitSegment("GIT_CONFIG_GLOBAL=/tmp/evil git status"),
    ).toBe(true);
    expect(isConfigDefinedGitSegment("GIT_PAGER=evil git log")).toBe(true);
    expect(isConfigDefinedGitSegment("FOO=bar git status")).toBe(false);
  });

  it("looks through wrappers that pass their arguments through", () => {
    for (const segment of [
      "env git wipe",
      "env FOO=bar git wipe",
      "command git wipe",
      "exec git wipe",
      "nohup git wipe",
      "timeout 5 git wipe",
      "timeout -k 2 5 git wipe",
      "nice -n 5 git wipe",
    ]) {
      expect(isConfigDefinedGitSegment(segment), segment).toBe(true);
    }
    expect(isConfigDefinedGitSegment("env git status")).toBe(false);
  });

  it("leaves other programs alone", () => {
    expect(gitSegmentShape("ls -la")).toBeNull();
    expect(gitSegmentShape("gitk --all")).toBeNull();
    expect(isConfigDefinedGitSegment("echo git wipe")).toBe(false);
  });
});
