import fs from "fs";
import path from "path";

import { env } from "core/util/env.js";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { InputHistory } from "core/utils/inputHistory.js";

/**
 * The input history is the record of what the user typed. It appends one
 * JSON line per submit, so a save interrupted partway through can tear at
 * most that last line; the entries before it must survive and load.
 */
const LEGACY_FILE = path.join(env.continueHome, "input_history.json");
const LOG_FILE = path.join(env.continueHome, "input_history.jsonl");
const control = vi.hoisted(() => ({ failAppendFor: null as string | null }));

vi.mock("fs", async (importOriginal) => {
  const actual = await importOriginal<typeof import("fs")>();
  const appendFileSync = (
    target: unknown,
    data: unknown,
    ...rest: unknown[]
  ) => {
    if (
      control.failAppendFor &&
      String(target).includes(control.failAppendFor)
    ) {
      throw new Error("no space left on device");
    }
    return (actual.appendFileSync as (...args: unknown[]) => void)(
      target as never,
      data as never,
      ...rest,
    );
  };
  return {
    ...actual,
    appendFileSync,
    default: { ...actual, appendFileSync },
  };
});

function leftoverTemporaryFiles(): string[] {
  const dir = path.dirname(LOG_FILE);
  const base = path.basename(LOG_FILE);
  if (!fs.existsSync(dir)) return [];
  return fs
    .readdirSync(dir)
    .filter((name) => name.startsWith(`${base}.`) && name.endsWith(".tmp"));
}

beforeEach(() => {
  fs.rmSync(LEGACY_FILE, { force: true });
  fs.rmSync(LOG_FILE, { force: true });
});

afterEach(() => {
  control.failAppendFor = null;
  for (const file of [LEGACY_FILE, LOG_FILE, ...leftoverTemporaryFiles()]) {
    fs.rmSync(file, { force: true });
  }
});

describe("the input history file", () => {
  it("appends the entry whole and leaves no temporary file behind", () => {
    const history = new InputHistory();

    history.addEntry("first command");

    const lines = fs.readFileSync(LOG_FILE, "utf-8").trim().split("\n");
    expect(lines).toHaveLength(1);
    expect(JSON.parse(lines[0]).text).toBe("first command");
    expect(leftoverTemporaryFiles()).toEqual([]);
  });

  it("keeps the previous history when an append fails", () => {
    const history = new InputHistory();
    history.addEntry("first command");
    const before = fs.readFileSync(LOG_FILE, "utf-8");

    control.failAppendFor = "input_history";

    history.addEntry("second command");

    expect(fs.readFileSync(LOG_FILE, "utf-8")).toBe(before);
    expect(new InputHistory().getHistory().map((entry) => entry.text)).toEqual([
      "first command",
    ]);
  });

  it("skips a torn final line and keeps every entry before it", () => {
    const history = new InputHistory();
    history.addEntry("first command");
    history.addEntry("second command");

    // A crash mid-append leaves half a JSON line at the end of the log.
    fs.appendFileSync(LOG_FILE, '{"text":"torn comm');

    const reloaded = new InputHistory();
    expect(reloaded.getHistory().map((entry) => entry.text)).toEqual([
      "second command",
      "first command",
    ]);
  });
});
