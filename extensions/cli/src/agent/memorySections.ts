import * as fs from "fs";
import * as path from "path";

import { memoryLocations } from "core/memory/locations.js";
import {
  buildMemoryIndexCached,
  type MemoryIndex,
} from "core/memory/memoryIndex.js";
import {
  buildQueryText,
  selectMemories,
  type MemoryProfile,
} from "core/memory/recall.js";
import {
  MAX_RECALL_CHARS,
  recallTextEntry,
  renderMemoryIndex,
  renderMemoryRecallEntry,
} from "core/memory/render.js";
import { todayIso } from "core/memory/retention.js";
import { readMemoryEntry, scanMemoryDirs } from "core/memory/scan.js";
import { loadInstructionFile } from "core/prompt/instructionIncludes.js";
import type { PromptProfile } from "core/prompt/promptProfiles.js";
import type { RuleSource } from "core/prompt/systemMessage.js";

/**
 * The memory half of the rule material. Two sources replace one:
 *
 * - `memory-index` lists every active memory in one line, always, so a memory
 *   the query missed is still one file read away;
 * - `memory-recall` carries the bodies of the few that match this session.
 *
 * Both land in the volatile `userRules` channel, beside the legacy TNT.md
 * layers they sit next to. They must stay volatile: the index changes whenever
 * a memory is written, and a changed byte in the static spine would rebill the
 * cached prefix of every session on the machine.
 *
 * The legacy files are read whole, as before. They hold notes written by the
 * one-line append contract, they are bounded by the instruction limit, and a
 * silent change of their handling would lose them.
 */
export interface MemorySectionsInput {
  readonly cwd: string;
  readonly home: string;
  readonly activeTeam?: string;
  readonly goal?: string;
  readonly profile?: PromptProfile;
  readonly recall?: boolean;
  readonly maxRecall: number;
  readonly now?: Date;
}

function legacyLayers(cwd: string, home: string): RuleSource[] {
  const layers: RuleSource[] = [];
  const globalMemory = path.join(home, "TNT.md");
  if (fs.existsSync(globalMemory)) {
    layers.push({
      id: "userRules:memory:global",
      text: `Global memory from TNT.md:\n${loadInstructionFile(globalMemory)}`,
    });
  }
  const projectMemory = path.join(cwd, ".tnt", "TNT.md");
  if (fs.existsSync(projectMemory)) {
    layers.push({
      id: "userRules:memory:project",
      text: `Project memory from TNT.md:\n${loadInstructionFile(projectMemory)}`,
    });
  }
  return layers;
}

const MEMORY_PROFILES: readonly MemoryProfile[] = [
  "default",
  "plan",
  "debug",
  "review",
];

function asMemoryProfile(
  profile: PromptProfile | undefined,
): MemoryProfile | undefined {
  return profile && (MEMORY_PROFILES as readonly string[]).includes(profile)
    ? (profile as MemoryProfile)
    : undefined;
}

export function memoryRuleSources(input: MemorySectionsInput): RuleSource[] {
  const sources = legacyLayers(input.cwd, input.home);
  const today = todayIso(input.now ?? new Date());

  let index: MemoryIndex;
  try {
    const locations = memoryLocations({
      home: input.home,
      cwd: input.cwd,
      ...(input.activeTeam ? { activeTeam: input.activeTeam } : {}),
    });
    const scanned = scanMemoryDirs(locations, { today });
    index = buildMemoryIndexCached(scanned.headers);
  } catch {
    // An unreadable store is an empty store: the session keeps its rules and
    // the legacy layers instead of failing to build a prompt at all.
    return sources;
  }

  if (index.headers.length === 0) return sources;

  const indexText = renderMemoryIndex(index.headers, today);
  if (indexText)
    sources.push({ id: "userRules:memory:index", text: indexText });

  const limit = Math.min(Math.floor(input.maxRecall), 10);
  if (input.recall === false || limit <= 0) return sources;

  const query = {
    text: buildQueryText({
      cwd: input.cwd,
      ...(input.activeTeam ? { activeTeam: input.activeTeam } : {}),
      ...(input.goal ? { goal: input.goal } : {}),
    }),
    ...(asMemoryProfile(input.profile)
      ? { profile: asMemoryProfile(input.profile) }
      : {}),
  };

  const selected = selectMemories(index, query, { today, limit });

  let budget = MAX_RECALL_CHARS;
  for (const scored of selected) {
    const entry = readMemoryEntry(scored.header);
    if (!entry) continue;
    const text = renderMemoryRecallEntry(
      recallTextEntry(entry, scored.ageDays),
      today,
    );
    if (text.length > budget) continue;
    budget -= text.length;
    sources.push({ id: `userRules:memory:recall:${scored.header.slug}`, text });
  }

  return sources;
}
