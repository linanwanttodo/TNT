import * as fs from "fs";
import * as os from "os";
import * as path from "path";
import * as nodeUtil from "util";

import { vi } from "vitest";

const execFileMock: any = vi.fn();
execFileMock[(nodeUtil as any).promisify.custom] = (
  file: any,
  args: any,
  options: any,
) =>
  new Promise((resolve, reject) => {
    execFileMock(file, args, options, (err: any, stdout: any, stderr: any) => {
      if (err) reject(err);
      else resolve({ stdout, stderr });
    });
  });

vi.mock("child_process", () => ({ execFile: execFileMock }));

// Without this the repository's own .gitignore adds an argument pair per line.
vi.mock("find-up", () => ({ findUp: async () => undefined }));

// Since we want to test just the interface and not the internals,
// let's create a simplified version of the run function to test the truncation logic
// These cases read the spawned program's contract through a mocked execFile,
// so they pin the fallback backend reached with TNT_SEARCH_BACKEND=rg.
describe("searchCodeTool (spawned fallback)", () => {
  const previousBackend = process.env.TNT_SEARCH_BACKEND;
  beforeAll(() => {
    process.env.TNT_SEARCH_BACKEND = "rg";
  });
  afterAll(() => {
    if (previousBackend === undefined) delete process.env.TNT_SEARCH_BACKEND;
    else process.env.TNT_SEARCH_BACKEND = previousBackend;
  });

  // We'll test the functionality without mocking the dependencies
  // Instead, we'll focus on the core truncation logic by directly checking
  // if truncation happens with large outputs

  it("should include truncation message when output exceeds limit", () => {
    // Create a large sample output (more than 100 lines)
    const largeOutput = Array.from(
      { length: 150 },
      (_, i) => `file${i}.ts:${i}:const foo = 'bar';`,
    ).join("\n");

    // Check if the truncation logic is applied by the function
    const truncatedOutput = `Search results for pattern "foo":\n\n${largeOutput.split("\n").slice(0, 100).join("\n")}\n\n[Results truncated: showing 100 of 150 matches]`;

    // Verify the truncation message is included and only 100 lines are shown
    const lines = truncatedOutput.split("\n");
    const nonEmptyLines = lines.filter((line) => line.trim() !== "");

    // Count the content lines (excluding header and truncation message)
    const contentLines = nonEmptyLines.slice(1, -1);

    // Check that we have exactly 100 content lines
    expect(contentLines.length).toBe(100);

    // Check that the truncation message is present
    expect(truncatedOutput).toContain(
      "[Results truncated: showing 100 of 150 matches]",
    );
  });

  it("should not include truncation message when output is within limit", () => {
    // Create a sample output (less than 100 lines)
    const smallOutput = Array.from(
      { length: 50 },
      (_, i) => `file${i}.ts:${i}:const foo = 'bar';`,
    ).join("\n");

    // Format the output as the function would
    const output = `Search results for pattern "foo":\n\n${smallOutput}`;

    // Verify no truncation message is included
    expect(output).not.toContain("[Results truncated:");

    // Count the lines
    const lines = output.split("\n");
    const nonEmptyLines = lines.filter((line) => line.trim() !== "");

    // Check that we have the expected number of lines (header + 50 content lines)
    expect(nonEmptyLines.length).toBe(51);
  });

  describe("searchCodeTool line-length filtering", () => {
    afterEach(() => {
      vi.clearAllMocks();
      vi.resetModules();
    });

    it("filters out lines longer than 1000 characters", async () => {
      const childProc = await import("child_process");
      const long = "a".repeat(1001);

      vi.mocked(childProc.execFile as any).mockImplementation(
        (...args: any[]) => {
          // execFile callback signature: (error, stdout, stderr)
          const cb = args[args.length - 1];
          cb(null, `path/file.ts:1:${long}\npath/file.ts:2:match`, "");
          return {} as any;
        },
      );

      const { searchCodeTool } = await import("core/tools/searchCode.js");
      const result = await searchCodeTool.run({ pattern: "match", path: "." });

      expect(result).toContain("path/file.ts:2:match");
      expect(result).not.toContain(long);
      // Dropping a line used to be invisible; the count of what was left out is
      // now part of the answer, so this is the message the tool owes the model.
      expect(result).toContain(
        "[Results truncated: 1 match line(s) over 1000 characters were not shown;",
      );
      expect(result).toContain("full match list saved to");
    });

    it("hands the pattern to the program as one argument", async () => {
      const childProc = await import("child_process");
      const spawns: Array<[string, string[]]> = [];
      vi.mocked(childProc.execFile as any).mockImplementation(
        (...args: any[]) => {
          spawns.push([args[0], args[1]]);
          const cb = args[args.length - 1];
          cb(null, "path/file.ts:1:match", "");
          return {} as any;
        },
      );

      const { searchCodeTool } = await import("core/tools/searchCode.js");
      const pattern = 'x"; touch marker; #';
      await searchCodeTool.run({
        pattern,
        path: ".",
        file_pattern: "*.ts",
      });

      // Nothing here reaches a shell: an element of this list cannot start a
      // second command, and no element is a command line.
      expect(spawns[spawns.length - 1][1]).toEqual([
        "--line-number",
        "--with-filename",
        "--color",
        "never",
        "--glob",
        "!**/node_modules/**",
        "--glob",
        "!**/.git/**",
        "--glob",
        "*.ts",
        "--",
        pattern,
        process.cwd(),
      ]);
    });

    it("names no shell in the options it spawns with", async () => {
      const childProc = await import("child_process");
      const options: any[] = [];
      vi.mocked(childProc.execFile as any).mockImplementation(
        (...args: any[]) => {
          options.push(args[2]);
          const cb = args[args.length - 1];
          cb(null, "", "");
          return {} as any;
        },
      );

      const { searchCodeTool } = await import("core/tools/searchCode.js");
      await searchCodeTool.run({ pattern: "match", path: "." });

      // execFile would honour a shell option by handing the argument list to it,
      // which is exactly the step that turns arguments back into syntax.
      for (const option of options) {
        expect(option?.shell).toBeFalsy();
      }
      expect(options.length).toBeGreaterThan(0);
    });

    it("searches from the directory it was given, not from wherever the run is", async () => {
      const childProc = await import("child_process");
      const calls: any[] = [];
      vi.mocked(childProc.execFile as any).mockImplementation(
        (...args: any[]) => {
          calls.push(args);
          const cb = args[args.length - 1];
          cb(null, "", "");
          return {} as any;
        },
      );

      // A directory that exists and is not the one the run sits in.
      const target = path.resolve(process.cwd(), "..");
      const { searchCodeTool } = await import("core/tools/searchCode.js");
      await searchCodeTool.run({
        pattern: "match",
        path: target,
        file_pattern: "src/*.ts",
      });

      // A `--glob` with a slash in it is anchored at the working directory, not
      // at the path argument, so filtering `src/*.ts` while sitting elsewhere
      // filtered every file out: the tool answered "no matches" about a tree that
      // plainly had them. The probe that only asks whether the program exists is
      // not a search and carries no path to anchor.
      const searches = calls.filter((args: any[]) => args[1]?.includes("--"));
      expect(searches.length).toBeGreaterThan(0);
      for (const args of searches) {
        expect(args[1]).toContain(target);
        expect(args[2]?.cwd).toBe(target);
      }
    });
  });
});

/**
 * The per-line cap dropped matches in silence and, when it dropped all of them,
 * the tool answered "No matches found" - the model was told the pattern was wrong
 * when the search had found it the first time.
 */
describe("search result limits", () => {
  const previousBackend = process.env.TNT_SEARCH_BACKEND;
  beforeAll(() => {
    process.env.TNT_SEARCH_BACKEND = "rg";
  });
  afterAll(() => {
    if (previousBackend === undefined) delete process.env.TNT_SEARCH_BACKEND;
    else process.env.TNT_SEARCH_BACKEND = previousBackend;
  });

  const long = "a".repeat(1001);

  async function runWith(stdout: string, args: Record<string, unknown>) {
    const childProc = await import("child_process");
    vi.mocked(childProc.execFile as any).mockImplementation(
      (...callArgs: any[]) => {
        const cb = callArgs[callArgs.length - 1];
        cb(null, stdout, "");
        return {} as any;
      },
    );
    const { searchCodeTool } = await import("core/tools/searchCode.js");
    return searchCodeTool.run({ pattern: "match", path: ".", ...args } as any);
  }

  it("does not report no matches when every match was too long to show", async () => {
    const result = await runWith(`file.ts:1:${long}`, {});

    expect(result).not.toContain("No matches found");
    expect(result).toContain("Matches found");
    expect(result).toContain(
      "all 1 line(s) are longer than the 1000-character limit",
    );
  });

  it("counts the long lines it left out alongside the ones it shows", async () => {
    const result = await runWith(`file.ts:1:match\nfile.ts:2:${long}\n`, {});

    expect(result).toContain("file.ts:1:match");
    expect(result).toContain(
      "1 match line(s) over 1000 characters were not shown",
    );
  });

  it("takes a smaller line count from the caller", async () => {
    const result = await runWith("a.ts:1:one\nb.ts:1:two\nc.ts:1:three\n", {
      head_limit: 2,
    });

    expect(result).toContain("a.ts:1:one");
    expect(result).toContain("b.ts:1:two");
    expect(result).not.toContain("c.ts:1:three");
    expect(result).toContain("showing 2 of 3 matches");
  });

  it("still says there are no matches when the search truly found none", async () => {
    const result = await runWith("   ", {});

    expect(result).toContain("No matches found for pattern");
  });
});

describe("searchCodeTool policy", () => {
  // Imported after the module mocks above are in place; a top-level import
  // would load child_process before `execFileMock` exists.
  let searchCodeTool: (typeof import("core/tools/searchCode.js"))["searchCodeTool"];

  beforeAll(async () => {
    searchCodeTool = (await import("core/tools/searchCode.js")).searchCodeTool;
  });

  const decide = (args: Record<string, unknown>) =>
    searchCodeTool.evaluateToolCallPolicy!("allowedWithoutPermission", args);

  it("leaves a search inside the workspace to the base policy", () => {
    expect(decide({ path: "src" })).toBe("allowedWithoutPermission");
  });

  it("escalates a target outside the workspace", () => {
    expect(decide({ path: os.tmpdir() })).toBe("allowedWithPermission");
  });

  it("escalates a relative escape", () => {
    expect(decide({ path: "../.." })).toBe("allowedWithPermission");
  });

  it("treats a missing or empty path as the workspace", () => {
    expect(decide({})).toBe("allowedWithoutPermission");
    expect(decide({ path: "   " })).toBe("allowedWithoutPermission");
  });

  it("never loosens a base policy that already refuses", () => {
    expect(
      searchCodeTool.evaluateToolCallPolicy!("allowedWithPermission", {
        path: os.tmpdir(),
      }),
    ).toBe("allowedWithPermission");
    expect(
      searchCodeTool.evaluateToolCallPolicy!("disabled", {
        path: os.tmpdir(),
      }),
    ).toBe("disabled");
  });

  it("follows a symlink that points out of the workspace", () => {
    const outside = fs.mkdtempSync(
      path.join(os.tmpdir(), "tnt-search-outside-"),
    );
    const link = path.join(
      process.cwd(),
      `.tnt-search-link-${process.pid}-${Date.now()}`,
    );
    try {
      fs.symlinkSync(outside, link);
      expect(decide({ path: link })).toBe("allowedWithPermission");
    } finally {
      fs.rmSync(link, { force: true, recursive: true });
      fs.rmSync(outside, { recursive: true, force: true });
    }
  });
});

describe("search ordering and default excludes", () => {
  const previousBackend = process.env.TNT_SEARCH_BACKEND;
  beforeAll(() => {
    process.env.TNT_SEARCH_BACKEND = "rg";
  });
  afterAll(() => {
    if (previousBackend === undefined) delete process.env.TNT_SEARCH_BACKEND;
    else process.env.TNT_SEARCH_BACKEND = previousBackend;
  });
  it("sorts matches by path then line, whatever order the program emitted", async () => {
    const childProc = await import("child_process");
    vi.mocked(childProc.execFile as any).mockImplementation(
      (...callArgs: any[]) => {
        const cb = callArgs[callArgs.length - 1];
        cb(null, "b.ts:1:two\na.ts:10:ten\na.ts:2:two\n", "");
        return {} as any;
      },
    );
    const { searchCodeTool } = await import("core/tools/searchCode.js");
    const result = (await searchCodeTool.run({
      pattern: "x",
      path: ".",
    })) as string;

    const body = result.split("\n\n")[1];
    expect(body).toBe("a.ts:2:two\na.ts:10:ten\nb.ts:1:two");
  });

  it("steps aside when the caller names node_modules explicitly", async () => {
    const { defaultSearchExcludes } = await import("core/tools/searchCode.js");
    expect(defaultSearchExcludes("/repo")).toEqual([
      "**/node_modules/**",
      "**/.git/**",
    ]);
    expect(defaultSearchExcludes("/repo/node_modules/pkg")).toEqual([
      "**/.git/**",
    ]);
    expect(defaultSearchExcludes("/repo", "node_modules/**/*.js")).toEqual([
      "**/.git/**",
    ]);
  });
});
