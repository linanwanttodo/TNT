import fs from "fs";
import path from "path";

import { env } from "core/util/env.js";
import { InputHistory } from "core/utils/inputHistory.js";

// The history file lives in the per-worker temp global dir, so the suite
// exercises the real read and write path rather than a mocked fs. Entries
// append to the JSONL log; the legacy JSON array is read and merged until
// compaction removes it, so both files are reset between cases.
const HISTORY_FILE = path.join(env.continueHome, "input_history.json");
const LOG_FILE = path.join(env.continueHome, "input_history.jsonl");

function resetHistoryFiles(): void {
  fs.rmSync(HISTORY_FILE, { force: true });
  fs.rmSync(LOG_FILE, { force: true });
  fs.rmSync(`${LOG_FILE}.lock`, { force: true });
}

describe("InputHistory", () => {
  let inputHistory: InputHistory;

  beforeEach(() => {
    resetHistoryFiles();
    inputHistory = new InputHistory();
  });

  describe("navigation with typed input preservation", () => {
    beforeEach(() => {
      // Add some history entries
      inputHistory.addEntry("first command");
      inputHistory.addEntry("second command");
    });

    it("should preserve typed input when navigating history", () => {
      const typedInput = "user typed this";

      // User types something then presses up arrow
      const historyEntry1 = inputHistory.navigateUp(typedInput);
      expect(historyEntry1).toBe("second command");

      // Then presses down arrow - should get back their typed input
      const returnedInput = inputHistory.navigateDown();
      expect(returnedInput).toBe("user typed this");
    });

    it("should handle multiple up/down navigation cycles", () => {
      const typedInput = "hello world";

      // Navigate up twice, then back down twice
      inputHistory.navigateUp(typedInput);
      inputHistory.navigateUp(typedInput);
      inputHistory.navigateDown(); // Go back one in history
      const result = inputHistory.navigateDown(); // Go back to original

      expect(result).toBe("hello world");
    });
  });

  describe("basic navigation functionality", () => {
    beforeEach(() => {
      inputHistory.addEntry("command1");
      inputHistory.addEntry("command2");
      inputHistory.addEntry("command3");
    });

    it("should navigate up through history in reverse order", () => {
      const result1 = inputHistory.navigateUp("current");
      expect(result1).toBe("command3"); // Most recent first

      const result2 = inputHistory.navigateUp("current");
      expect(result2).toBe("command2");

      const result3 = inputHistory.navigateUp("current");
      expect(result3).toBe("command1");
    });

    it("should handle navigation with no history", () => {
      resetHistoryFiles();

      const emptyHistory = new InputHistory();
      const result = emptyHistory.navigateUp("test");
      expect(result).toBe(null);
    });
  });

  describe("two instances writing one file", () => {
    it("keeps the other window's entry after both save", () => {
      // Two CLI processes each hold their own view; the file is the shared
      // record between them.
      const windowA = new InputHistory();
      const windowB = new InputHistory();

      windowA.addEntry("from window a");
      windowB.addEntry("from window b");

      // A reload must see both lines: whichever saved last read the other's
      // entry back before writing its own.
      const reloaded = new InputHistory();
      const texts = reloaded.getHistory().map((entry) => entry.text);
      expect(texts).toContain("from window a");
      expect(texts).toContain("from window b");
    });

    it("deduplicates a line both windows submitted", () => {
      const windowA = new InputHistory();
      const windowB = new InputHistory();

      windowA.addEntry("shared line");
      windowB.addEntry("shared line");

      const reloaded = new InputHistory();
      const matches = reloaded
        .getHistory()
        .filter((entry) => entry.text === "shared line");
      expect(matches).toHaveLength(1);
    });

    it("compaction keeps entries appended by another window and releases its lock", () => {
      const lines = Array.from({ length: 2001 }, (_, index) =>
        JSON.stringify({ text: `old-${index}`, timestamp: index + 1 }),
      ).join("\n");
      fs.writeFileSync(LOG_FILE, `${lines}\n`);

      const windowA = new InputHistory();
      const windowB = new InputHistory();
      windowA.addEntry("latest from a");
      windowB.addEntry("latest from b");

      expect(fs.existsSync(`${LOG_FILE}.lock`)).toBe(false);
      const reloaded = new InputHistory();
      const texts = reloaded.getHistory().map((entry) => entry.text);
      expect(texts).toContain("latest from a");
      expect(texts).toContain("latest from b");
      expect(texts).toHaveLength(1000);
    });

    it("the newest entry lands first after a merge", () => {
      const windowA = new InputHistory();
      windowA.addEntry("older");

      const windowB = new InputHistory();
      windowB.addEntry("newer");

      const reloaded = new InputHistory();
      expect(reloaded.getHistory()[0]?.text).toBe("newer");
    });
  });

  describe("append-only log with legacy merge", () => {
    it("appends one line per submit instead of rewriting the file", () => {
      inputHistory.addEntry("first command");
      const afterFirst = fs.readFileSync(LOG_FILE, "utf-8");

      inputHistory.addEntry("second command");
      const afterSecond = fs.readFileSync(LOG_FILE, "utf-8");

      expect(afterSecond.startsWith(afterFirst)).toBe(true);
      expect(afterSecond.trim().split("\n")).toHaveLength(2);
      expect(fs.existsSync(HISTORY_FILE)).toBe(false);
    });

    it("reads the legacy JSON array and merges new appends over it", () => {
      fs.writeFileSync(
        HISTORY_FILE,
        JSON.stringify([
          { text: "legacy newer", timestamp: 2_000 },
          { text: "legacy older", timestamp: 1_000 },
        ]),
      );

      const migrated = new InputHistory();
      expect(migrated.getHistory().map((entry) => entry.text)).toEqual([
        "legacy newer",
        "legacy older",
      ]);

      migrated.addEntry("fresh line");
      const reloaded = new InputHistory();
      expect(reloaded.getHistory().map((entry) => entry.text)).toEqual([
        "fresh line",
        "legacy newer",
        "legacy older",
      ]);
    });

    it("a resubmitted legacy line wins over its legacy occurrence", () => {
      fs.writeFileSync(
        HISTORY_FILE,
        JSON.stringify([
          { text: "other", timestamp: 2_000 },
          { text: "repeated", timestamp: 1_000 },
        ]),
      );

      const history = new InputHistory();
      history.addEntry("repeated");

      const reloaded = new InputHistory();
      expect(reloaded.getHistory().map((entry) => entry.text)).toEqual([
        "repeated",
        "other",
      ]);
    });

    it("keeps at most 1000 entries, newest first", () => {
      const lines: string[] = [];
      for (let index = 0; index < 1_005; index += 1) {
        lines.push(
          JSON.stringify({ text: `entry ${index}`, timestamp: index }),
        );
      }
      fs.writeFileSync(LOG_FILE, `${lines.join("\n")}\n`);

      const history = new InputHistory();
      const entries = history.getHistory();
      expect(entries).toHaveLength(1000);
      expect(entries[0]?.text).toBe("entry 1004");
      expect(entries[999]?.text).toBe("entry 5");
    });

    it("compacts an over-threshold log and folds in the legacy file", () => {
      fs.writeFileSync(
        HISTORY_FILE,
        JSON.stringify([{ text: "legacy survivor", timestamp: 500_000 }]),
      );
      const lines: string[] = [];
      for (let index = 0; index < 2_001; index += 1) {
        lines.push(
          JSON.stringify({ text: `entry ${index}`, timestamp: index }),
        );
      }
      fs.writeFileSync(LOG_FILE, `${lines.join("\n")}\n`);

      const history = new InputHistory();
      history.addEntry("trigger compaction");

      const compacted = fs.readFileSync(LOG_FILE, "utf-8").trim().split("\n");
      expect(compacted.length).toBeLessThanOrEqual(1000);
      expect(fs.existsSync(HISTORY_FILE)).toBe(false);

      const reloaded = new InputHistory();
      const texts = reloaded.getHistory().map((entry) => entry.text);
      expect(texts[0]).toBe("trigger compaction");
      expect(texts).toContain("legacy survivor");
      expect(texts).not.toContain("entry 0");
    });

    it("clearHistory empties both the log and the legacy file", () => {
      fs.writeFileSync(
        HISTORY_FILE,
        JSON.stringify([{ text: "legacy", timestamp: 1 }]),
      );
      const history = new InputHistory();
      history.addEntry("fresh");

      history.clearHistory();

      expect(history.getHistory()).toEqual([]);
      expect(new InputHistory().getHistory()).toEqual([]);
      expect(fs.existsSync(HISTORY_FILE)).toBe(false);
    });
  });
});
