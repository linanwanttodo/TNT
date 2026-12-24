import * as fs from "fs";
import * as os from "os";
import * as path from "path";

import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { pruneOldest } from "core/utils/pruneOldest.js";

describe("pruneOldest", () => {
  let dir: string;

  beforeEach(() => {
    dir = fs.mkdtempSync(path.join(os.tmpdir(), "prune-oldest-"));
    for (let i = 0; i < 5; i++) {
      const file = path.join(dir, `f${i}.txt`);
      fs.writeFileSync(file, `${i}`);
      const time = new Date(1_700_000_000_000 + i * 1000);
      fs.utimesSync(file, time, time);
    }
  });

  afterEach(() => {
    fs.rmSync(dir, { recursive: true, force: true });
  });

  it("keeps the newest files and deletes the rest", () => {
    pruneOldest(dir, 2);
    expect(fs.readdirSync(dir).sort()).toEqual(["f3.txt", "f4.txt"]);
  });

  it("keeps everything when the limit covers the directory", () => {
    pruneOldest(dir, 5);
    expect(fs.readdirSync(dir)).toHaveLength(5);
  });
});
