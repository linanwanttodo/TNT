import * as fs from "fs";
import * as os from "os";
import * as path from "path";

import { afterAll, beforeAll, describe, expect, it } from "vitest";

import {
  buildMemoryIndex,
  buildMemoryIndexCached,
  clearMemoryIndexCache,
} from "./memoryIndex.js";
import { memoryLocations } from "./locations.js";
import { buildQueryText, selectMemories } from "./recall.js";
import {
  renderMemoryIndex,
  renderMemoryRecallEntry,
  recallTextEntry,
} from "./render.js";
import {
  clearMemoryScanCache,
  readMemoryEntry,
  scanMemoryDirs,
} from "./scan.js";

const TODAY = "2026-12-24";
const COUNT = 200;
const RUNS = 25;

/**
 * Retrieval cost at the ceiling the store allows. The number that matters is
 * the whole build the system message pays once per round - a directory scan,
 * the index, the ranking and the rendered blocks - not the ranking alone, so
 * the benchmark measures that path and reports the parts separately.
 *
 * The assertion is a ceiling with headroom, not a target: a shared CI runner is
 * several times slower than the machine this was measured on, and a benchmark
 * that fails on a loaded box teaches nobody anything. The printed numbers are
 * the actual result.
 */
describe("memory recall at 200 memories", () => {
  let root = "";
  let locations: ReturnType<typeof memoryLocations>;

  beforeAll(() => {
    root = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-memory-bench-"));
    const home = path.join(root, "home");
    const cwd = path.join(root, "project");
    const dir = path.join(home, "memory");
    fs.mkdirSync(dir, { recursive: true });
    fs.mkdirSync(cwd, { recursive: true });

    const topics = ["deploy", "vitest", "eslint", "auth", "docker", "release"];
    for (let index = 0; index < COUNT; index++) {
      const topic = topics[index % topics.length];
      const body = `Rule ${index}: ${topic} note ${"detail ".repeat(40)}`;
      fs.writeFileSync(
        path.join(dir, `memory-${String(index).padStart(3, "0")}.md`),
        [
          "---",
          `description: ${topic} note number ${index} about the ${topic} pipeline`,
          `type: ${index % 2 === 0 ? "feedback" : "project"}`,
          `updated: 2026-${String((index % 12) + 1).padStart(2, "0")}-15`,
          `tags: [${topic}, ops]`,
          "---",
          body,
        ].join("\n"),
      );
    }
    locations = memoryLocations({ home, cwd });
  });

  afterAll(() => {
    fs.rmSync(root, { recursive: true, force: true });
  });

  const time = (run: () => void): number => {
    const start = performance.now();
    run();
    return performance.now() - start;
  };

  const median = (values: number[]): number => {
    const sorted = [...values].sort((a, b) => a - b);
    return sorted[Math.floor(sorted.length / 2)];
  };

  it("builds the injected sections well inside a round's budget", () => {
    const build = (): string => {
      const scanned = scanMemoryDirs(locations, { today: TODAY });
      const index = buildMemoryIndexCached(scanned.headers);
      const query = {
        text: buildQueryText({
          cwd: "/src/deploy-service",
          activeTeam: "platform",
        }),
      };
      const selected = selectMemories(index, query, { today: TODAY, limit: 5 });
      let text = renderMemoryIndex(index.headers, TODAY);
      for (const entry of selected) {
        const full = readMemoryEntry(entry.header);
        if (full)
          text += renderMemoryRecallEntry(
            recallTextEntry(full, entry.ageDays),
            TODAY,
          );
      }
      return text;
    };

    const text = build();
    const coldScanTimes: number[] = [];
    const warmScanTimes: number[] = [];
    const warmBuildTimes: number[] = [];
    const rankTimes: number[] = [];

    for (let run = 0; run < RUNS; run++) {
      clearMemoryScanCache();
      coldScanTimes.push(
        time(() => {
          scanMemoryDirs(locations, { today: TODAY });
        }),
      );
      warmScanTimes.push(
        time(() => {
          scanMemoryDirs(locations, { today: TODAY });
        }),
      );
      warmBuildTimes.push(time(build));
    }

    const scanned = scanMemoryDirs(locations, { today: TODAY });
    const indexTimes: number[] = [];
    for (let run = 0; run < RUNS; run++) {
      indexTimes.push(
        time(() => {
          buildMemoryIndex(scanned.headers);
        }),
      );
    }
    clearMemoryIndexCache();
    const index = buildMemoryIndex(scanned.headers);
    const query = { text: "deploy vitest pipeline", profile: "debug" as const };
    for (let run = 0; run < RUNS; run++) {
      rankTimes.push(
        time(() => {
          selectMemories(index, query, { today: TODAY, limit: 5 });
        }),
      );
    }

    const report = {
      memories: index.headers.length,
      coldScanMs: Number(median(coldScanTimes).toFixed(3)),
      warmScanMs: Number(median(warmScanTimes).toFixed(3)),
      indexBuildMs: Number(median(indexTimes).toFixed(3)),
      rankAndSelectMs: Number(median(rankTimes).toFixed(3)),
      warmBuildMs: Number(median(warmBuildTimes).toFixed(3)),
      injectedChars: text.length,
    };
    console.log("memory benchmark:", JSON.stringify(report));

    expect(index.headers).toHaveLength(COUNT);
    // The ranking is pure and must stay in the microsecond range: 200 memories
    // is a small corpus and a scan-per-round budget is what makes per-round
    // recall affordable at all.
    expect(report.rankAndSelectMs).toBeLessThan(5);
    // A round that changed nothing must not pay for reading the store again.
    expect(report.warmBuildMs).toBeLessThan(15);
    expect(report.injectedChars).toBeLessThan(8000);
  });
});
