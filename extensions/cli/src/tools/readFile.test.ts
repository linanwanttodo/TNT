import fs from "fs";
import os from "os";
import path from "path";

import { changedSinceSeen, forgetSeenFiles } from "core/tools/fileState.js";
import { readFileTool, readRange } from "core/tools/readFile.js";
import { TntError } from "core/util/errors.js";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { textRun } from "../../test-utils/toolText.js";

const runText = textRun(readFileTool);

describe("readRange", () => {
  it("is absent when neither end is given", () => {
    expect(readRange({}, 100)).toBeNull();
  });

  it("demands both ends, so a half range cannot read to the end by accident", () => {
    expect(() => readRange({ start_line: 5 }, 100)).toThrow(/both be given/);
    expect(() => readRange({ end_line: 20 }, 100)).toThrow(/both be given/);
    expect(() => readRange({ start_line: 20, end_line: 5 }, 100)).toThrow(
      /end_line at or after start_line/,
    );
  });

  it("counts from one and clamps the tail to the file", () => {
    expect(readRange({ start_line: 2, end_line: 4 }, 100)).toEqual({
      start: 2,
      end: 4,
    });
    expect(readRange({ start_line: 2, end_line: 500 }, 4)).toEqual({
      start: 2,
      end: 4,
    });
    expect(() => readRange({ start_line: 0, end_line: 3 }, 100)).toThrow(
      /counts from 1/,
    );
    expect(() => readRange({ start_line: 101, end_line: 110 }, 100)).toThrow(
      /past the end/,
    );
  });
});

describe("Read with a line range", () => {
  let dir: string;
  let target: string;

  beforeEach(() => {
    forgetSeenFiles();
    dir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-read-range-"));
    const lines = Array.from({ length: 10 }, (_, index) => `line ${index + 1}`);
    target = path.join(dir, "ten.txt");
    fs.writeFileSync(target, `${lines.join("\n")}\n`);
  });

  afterEach(() => {
    fs.rmSync(dir, { recursive: true, force: true });
    forgetSeenFiles();
  });

  it("returns only the section asked for, saying which lines they are", async () => {
    const result = await runText({
      filepath: target,
      start_line: 3,
      end_line: 5,
    } as any);

    expect(result).toContain("lines 3-5 of 11");
    expect(result).toContain("line 3");
    expect(result).toContain("line 5");
    expect(result).not.toContain("line 6");
    expect(result).not.toContain("line 2");
    // Each line arrives prefixed with its own number, which is what makes a
    // `path:line` citation checkable by the reader.
    expect(result).toContain("3\tline 3");
    expect(result).toContain("5\tline 5");
    expect(result).not.toContain("\nline 4\n");
  });

  it("records the file as read, so a later edit is judged against its contents", async () => {
    await runText({
      filepath: target,
      start_line: 1,
      end_line: 2,
    } as any);

    // A section read still stamps the whole file: the edit guard asks whether the
    // file moved since it was read, not how much of it was looked at.
    expect(changedSinceSeen(target)).toBe(false);
    fs.writeFileSync(target, "changed\n");
    expect(changedSinceSeen(target)).toBe(true);
  });

  it("still refuses an oversized file with no range, and points at the range", async () => {
    const big = path.join(dir, "big.txt");
    fs.writeFileSync(
      big,
      Array.from({ length: 6000 }, (_, index) => `line ${index}`).join("\n"),
    );

    await expect(runText({ filepath: big } as any)).rejects.toThrow(TntError);
    await expect(runText({ filepath: big } as any)).rejects.toThrow(
      /start_line and end_line/,
    );
  });

  it("reads a section of a file too large for one whole read", async () => {
    const big = path.join(dir, "big.txt");
    fs.writeFileSync(
      big,
      Array.from({ length: 6000 }, (_, index) => `line ${index}`).join("\n"),
    );

    const result = await runText({
      filepath: big,
      start_line: 100,
      end_line: 105,
    } as any);

    // The file's own labels are zero-based, so line 100 reads "line 99".
    expect(result).toContain("lines 100-105 of 6000");
    expect(result).toContain("line 99");
    expect(result).toContain("line 104");
    expect(result).not.toContain("line 105");
    expect(result).not.toContain("line 98");
  });
});

/**
 * The cap the tool promises in its own description,
 * `DEFAULT_READ_FILE_MAX_CHARS` in readFile.ts, aligned with the session's
 * 25k inline tool-result budget. The cases below are sized against it on
 * purpose: what is being tested is that the limit applies to the text that
 * is actually sent, which is the numbered text, not to the bytes on disk.
 */
const READ_CHAR_CAP = 25_000;

describe("Read measured against the cap on what it sends", () => {
  let dir: string;
  let target: string;

  // 520 lines of 46 characters: 24,439 raw, under the cap, and over it once
  // every line carries its number - over the cap by the line numbers alone.
  beforeEach(() => {
    forgetSeenFiles();
    dir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-read-cap-"));
    target = path.join(dir, "saturated.txt");
    fs.writeFileSync(
      target,
      Array.from({ length: 520 }, () => "x".repeat(46)).join("\n"),
    );
  });

  afterEach(() => {
    fs.rmSync(dir, { recursive: true, force: true });
    forgetSeenFiles();
  });

  it("hands over a numbered file that fits the cap it states", async () => {
    const raw = fs.readFileSync(target, "utf-8");
    expect(raw.length).toBeLessThan(READ_CHAR_CAP);

    const result = await runText({ filepath: target } as any);

    expect(result.length).toBeLessThanOrEqual(READ_CHAR_CAP);

    // The bounds sentence is what says how much came back, and it has to agree
    // with the last line number actually printed.
    const stated = result.match(/^\S.*\(lines 1-(\d+) of (\d+)\):/m);
    expect(stated).not.toBeNull();
    const lastShown = stated![1];
    expect(stated![2]).toBe("520");
    expect(Number(lastShown)).toBeLessThan(520);
    expect(result).toContain(`\n${lastShown}\t`);
    // The answer ends by naming the cut and the exact call that continues,
    // and that note is counted inside the cap, not appended past it.
    expect(result).toContain("[Truncated:");
    expect(result).toContain(
      `Resume with start_line=${Number(lastShown) + 1}, end_line=520.`,
    );
    expect(result.split("\n").at(-3)).toMatch(new RegExp(`^${lastShown}\t`));
  });

  it("fits a requested section to the same cap without inventing a refusal", async () => {
    const result = await runText({
      filepath: target,
      start_line: 1,
      end_line: 520,
    } as any);

    expect(result.length).toBeLessThanOrEqual(READ_CHAR_CAP);

    const stated = result.match(/\(lines 1-(\d+) of (\d+)\)/);
    expect(stated).not.toBeNull();
    expect(Number(stated![1])).toBeLessThan(520);
    expect(result).toContain("[Truncated:");
    expect(result.split("\n").at(-3)).toMatch(new RegExp(`^${stated![1]}\t`));
  });

  it("leaves a numbered answer that already fits the header it has always used", async () => {
    const small = path.join(dir, "small.txt");
    fs.writeFileSync(small, ["alpha", "beta", "gamma"].join("\n"));

    const result = await runText({ filepath: small } as any);

    expect(result).toBe(`Content of ${small}:\n1\talpha\n2\tbeta\n3\tgamma`);
  });

  it("refuses on the bytes on disk, which the trim does not replace", async () => {
    // The reverse control: a file over the cap raw is still refused rather than
    // cut, so no readable file became unreadable when the numbered body got a cap.
    const oversized = path.join(dir, "oversized.txt");
    fs.writeFileSync(
      oversized,
      Array.from({ length: 2200 }, () => "x".repeat(46)).join("\n"),
    );
    expect(fs.readFileSync(oversized, "utf-8").length).toBeGreaterThan(
      READ_CHAR_CAP,
    );

    await expect(runText({ filepath: oversized } as any)).rejects.toThrow(
      /too large to read/,
    );
    await expect(runText({ filepath: oversized } as any)).rejects.toThrow(
      /start_line and end_line/,
    );
  });
});

describe("Read offset/limit and structured failures", () => {
  let dir: string;
  let target: string;

  beforeEach(() => {
    forgetSeenFiles();
    dir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-read-offset-"));
    target = path.join(dir, "ten.txt");
    fs.writeFileSync(
      target,
      Array.from({ length: 10 }, (_, i) => `line ${i + 1}`).join("\n"),
    );
  });

  afterEach(() => {
    fs.rmSync(dir, { recursive: true, force: true });
    forgetSeenFiles();
  });

  it("honours offset and limit, the spelling other agent tools use", async () => {
    const result = await runText({
      filepath: target,
      offset: 3,
      limit: 2,
    } as any);
    expect(result).toContain("lines 3-4 of 10");
    expect(result).toContain("3\tline 3");
    expect(result).not.toContain("line 5");
  });

  it("reads from offset to the cap when no limit is given", async () => {
    const result = await runText({ filepath: target, offset: 8 } as any);
    expect(result).toContain("lines 8-10 of 10");
    expect(result).toContain("10\tline 10");
  });

  it("refuses both spellings at once instead of ignoring one", async () => {
    await expect(
      runText({
        filepath: target,
        start_line: 1,
        end_line: 2,
        offset: 3,
      } as any),
    ).rejects.toThrow(/Next step: send only one/);
  });

  it("names what failed, why, and the next step for a missing file", async () => {
    const missing = path.join(dir, "nope.txt");
    await expect(runText({ filepath: missing } as any)).rejects.toThrow(
      /Error: file does not exist:[\s\S]*Why:[\s\S]*Next step:.*Glob/,
    );
  });

  it("refuses a binary file by name instead of returning decoded noise", async () => {
    const binary = path.join(dir, "blob.bin");
    fs.writeFileSync(binary, Buffer.from([0x00, 0x01, 0x02, 0x00, 0xff]));
    await expect(runText({ filepath: binary } as any)).rejects.toThrow(
      /binary file, not text[\s\S]*Next step:/,
    );
  });
});
