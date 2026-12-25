import fs from "fs";
import path from "path";

import { t } from "core/i18n/index.js";
import {
  consolidationStateFile,
  setMemoryDisabled,
  undoLastConsolidation,
} from "core/memory/consolidationStore.js";
import { memoryLocations } from "core/memory/locations.js";
import type { MemoryHeader } from "core/memory/memoryTypes.js";
import { todayIso } from "core/memory/retention.js";
import { archiveMemoryFile, scanMemoryDirs } from "core/memory/scan.js";
import { getSessionActiveTeam } from "core/session/index.js";
import { env } from "core/util/env.js";
import {
  isMemoryAutoEnabled,
  isMemoryModelEnabled,
  memoryModelDailyLimit,
  setMemoryAutoEnabled,
  setMemoryModelEnabled,
} from "core/utils/memoryState.js";

import { consolidateMemoryNow } from "../../../memory/sessionConsolidation.js";
import type { SlashCommandResult } from "../types.js";

import { cwdOf, type ManagementDeps } from "./managementHelpers.js";

/**
 * The /memory subcommands that act on one stored memory or on consolidation.
 * Kept beside the main handler rather than inside it: the main handler is at
 * its size ceiling, and each of these is one answer with its own state.
 */
function activeTeamName(): string | undefined {
  try {
    return getSessionActiveTeam();
  } catch {
    return undefined;
  }
}

export function toggleAutoConsolidation(
  mode: string | undefined,
): SlashCommandResult {
  const normalized = (mode ?? "").trim().toLowerCase();
  if (normalized !== "on" && normalized !== "off") {
    return {
      output: t("memory.autoState", {
        state: isMemoryAutoEnabled()
          ? t("memory.stateOn")
          : t("memory.stateOff"),
      }),
      localOnly: true,
    };
  }
  setMemoryAutoEnabled(normalized === "on");
  return {
    output: normalized === "on" ? t("memory.autoOn") : t("memory.autoOff"),
    localOnly: true,
  };
}

export function toggleModelDistillation(
  mode: string | undefined,
): SlashCommandResult {
  const normalized = (mode ?? "").trim().toLowerCase();
  if (normalized !== "on" && normalized !== "off") {
    return {
      output: t("memory.modelState", {
        state: isMemoryModelEnabled()
          ? t("memory.stateOn")
          : t("memory.stateOff"),
      }),
      localOnly: true,
    };
  }
  setMemoryModelEnabled(normalized === "on");
  return {
    output:
      normalized === "on"
        ? t("memory.modelOn", { limit: memoryModelDailyLimit() })
        : t("memory.modelOff"),
    localOnly: true,
  };
}

/**
 * A memory by slug, disabled or not. The lookup reads the directory rather than
 * the active set: a memory disabled by expiry is exactly what `/memory enable`
 * has to find again.
 */
function memoryBySlug(
  deps: ManagementDeps,
  slug: string,
): MemoryHeader | undefined {
  if (!/^[A-Za-z0-9._-]+$/.test(slug) || slug === "." || slug === "..") {
    return undefined;
  }
  const activeTeam = activeTeamName();
  for (const location of memoryLocations({
    home: env.continueHome,
    cwd: cwdOf(deps),
    ...(activeTeam ? { activeTeam } : {}),
  })) {
    const filePath = path.join(location.dir, `${slug}.md`);
    try {
      const stat = fs.statSync(filePath);
      if (!stat.isFile()) continue;
    } catch {
      continue;
    }
    return {
      slug,
      filePath,
      scope: location.scope,
      ...(location.team ? { team: location.team } : {}),
      type: "legacy",
      description: "",
      tags: [],
      updated: todayIso(),
      supersedes: [],
      mtimeMs: 0,
      bytes: 0,
    };
  }
  return undefined;
}

export function removeMemoryEntry(
  args: string[],
  deps: ManagementDeps,
): SlashCommandResult {
  const slug = (args[0] ?? "").trim();
  const header = slug ? memoryBySlug(deps, slug) : undefined;
  if (!header) {
    return {
      output: t("memory.removeUnknown", { slug }),
      localOnly: true,
    };
  }
  const target = archiveMemoryFile(header);
  return {
    output: target
      ? t("memory.removed", { slug, target })
      : t("memory.archiveFailed", { file: header.filePath, reason: "remove" }),
    localOnly: true,
  };
}

export function toggleMemoryEntry(
  args: string[],
  deps: ManagementDeps,
  disabled: boolean,
): SlashCommandResult {
  const slug = (args[0] ?? "").trim();
  const header = slug ? memoryBySlug(deps, slug) : undefined;
  if (!header) {
    return {
      output: t("memory.removeUnknown", { slug }),
      localOnly: true,
    };
  }
  const updated = setMemoryDisabled(header, disabled, todayIso());
  if (!updated) {
    return {
      output: t("memory.entryToggleFailed", { file: header.filePath }),
      localOnly: true,
    };
  }
  return {
    output: disabled
      ? t("memory.entryDisabled", { slug })
      : t("memory.entryEnabled", { slug }),
    localOnly: true,
  };
}

export function undoMemoryConsolidation(): SlashCommandResult {
  const run = undoLastConsolidation(consolidationStateFile(env.continueHome));
  if (!run) {
    return { output: t("memory.undoNone"), localOnly: true };
  }
  const restored = run.writes.filter(
    (write) => write.action === "update" && write.previous !== undefined,
  ).length;
  return {
    output: t("memory.undoDone", {
      removed: run.writes.length - restored,
      restored,
    }),
    localOnly: true,
  };
}

export async function consolidateMemoryCommand(
  deps: ManagementDeps,
): Promise<SlashCommandResult> {
  const summary = await consolidateMemoryNow({ cwd: cwdOf(deps) });
  if (!summary) {
    return { output: t("memory.consolidateUnavailable"), localOnly: true };
  }
  if (summary.runs.length === 0) {
    return { output: t("memory.consolidateNone"), localOnly: true };
  }
  return {
    output: t("memory.consolidateDone", {
      added: summary.added,
      updated: summary.updated,
      superseded: summary.superseded,
      skipped: summary.skipped,
    }),
    localOnly: true,
  };
}

export function pruneMemoryEntries(
  args: string[],
  deps: ManagementDeps,
): SlashCommandResult {
  const dryRun = args.includes("--dry-run");
  const today = todayIso();
  const activeTeam = activeTeamName();
  const locations = memoryLocations({
    home: env.continueHome,
    cwd: cwdOf(deps),
    ...(activeTeam ? { activeTeam } : {}),
  });

  const lines: string[] = [];
  for (const location of locations) {
    if (!fs.existsSync(location.dir)) continue;
    const scanned = scanMemoryDirs([location], { today });
    for (const entry of scanned.archived) {
      const target = dryRun ? undefined : archiveMemoryFile(entry.header);
      if (dryRun) {
        lines.push(
          t("memory.wouldArchive", {
            file: entry.header.filePath,
            reason: entry.reason,
          }),
        );
      } else if (target) {
        lines.push(
          t("memory.archived", {
            file: entry.header.filePath,
            reason: entry.reason,
            target,
          }),
        );
      } else {
        lines.push(
          t("memory.archiveFailed", {
            file: entry.header.filePath,
            reason: entry.reason,
          }),
        );
      }
    }
  }

  if (lines.length === 0) {
    return {
      output: t("memory.nothingToPrune"),
      localOnly: true,
    };
  }
  return {
    output: [dryRun ? t("memory.dryRun") : t("memory.pruned"), ...lines].join(
      "\n",
    ),
    localOnly: true,
  };
}
