import fs from "fs";
import path from "path";

import { t } from "core/i18n/index.js";
import { memoryLocations, type MemoryLocation } from "core/memory/locations.js";
import type { MemoryHeader, MemoryScope } from "core/memory/memoryTypes.js";
import {
  duplicateGroups,
  formatMemoryAge,
  todayIso,
} from "core/memory/retention.js";
import { scanMemoryDirs } from "core/memory/scan.js";
import {
  findLocation,
  formatMemoryFile,
  isMemoryType,
  isSafeTeamName,
  isWithinMemoryDir,
  memoryFilePath,
  slugify,
} from "core/memory/write.js";
import { projectDocFiles } from "core/prompt/projectDocs.js";
import { getSessionActiveTeam } from "core/session/index.js";
import { env } from "core/util/env.js";
import {
  isMemoryAutoEnabled,
  isMemoryEnabled,
  isMemoryModelEnabled,
  isMemoryRecallEnabled,
  MAX_RECALL_SETTING,
  memoryMaxRecall,
  setMemoryEnabled,
  setMemoryMaxRecall,
  setMemoryRecallEnabled,
} from "core/utils/memoryState.js";

import type { SlashCommandResult } from "../types.js";

import { cwdOf, type ManagementDeps } from "./managementHelpers.js";
import {
  consolidateMemoryCommand,
  pruneMemoryEntries,
  removeMemoryEntry,
  toggleAutoConsolidation,
  toggleMemoryEntry,
  toggleModelDistillation,
  undoMemoryConsolidation,
} from "./managementMemoryEntries.js";

// ---------------------------------------------------------------------------
// /memory
// ---------------------------------------------------------------------------

interface MemoryFile {
  label: string;
  path: string;
  kind: "memory" | "instructions";
}

function memoryFiles(deps: ManagementDeps): MemoryFile[] {
  const cwd = cwdOf(deps);
  const files: MemoryFile[] = [
    {
      label: t("memory.label.global"),
      path: path.join(env.continueHome, "TNT.md"),
      kind: "memory",
    },
    {
      label: t("memory.label.project"),
      path: path.join(cwd, ".tnt", "TNT.md"),
      kind: "memory",
    },
  ];
  for (const file of projectDocFiles(cwd).files) {
    files.push({
      label: t("memory.label.instructions"),
      path: file,
      kind: "instructions",
    });
  }
  return files;
}

function activeTeamName(): string | undefined {
  try {
    return getSessionActiveTeam();
  } catch {
    return undefined;
  }
}

function stores(deps: ManagementDeps): {
  locations: MemoryLocation[];
  summaries: string[];
  active: {
    slug: string;
    type: string;
    age: string;
    description: string;
    source?: string;
  }[];
  archived: number;
  duplicates: string[];
} {
  const activeTeam = activeTeamName();
  const locations = memoryLocations({
    home: env.continueHome,
    cwd: cwdOf(deps),
    ...(activeTeam ? { activeTeam } : {}),
  });
  const today = todayIso();
  const summaries: string[] = [];
  const active: {
    slug: string;
    type: string;
    age: string;
    description: string;
    source?: string;
  }[] = [];
  const headers: MemoryHeader[] = [];
  let archived = 0;

  for (const location of locations) {
    if (!fs.existsSync(location.dir)) continue;
    const scanned = scanMemoryDirs([location], { today });
    archived += scanned.archived.length;
    headers.push(...scanned.headers);
    summaries.push(
      t("memory.summary", {
        dir: location.dir,
        scope: location.scope,
        active: scanned.headers.length,
        retired:
          scanned.archived.length > 0
            ? t("memory.retired", { count: scanned.archived.length })
            : "",
      }),
    );
    for (const header of scanned.headers) {
      active.push({
        slug: header.slug,
        type: header.type,
        age: formatMemoryAge(header.updated, today),
        description: header.description,
        ...(header.source ? { source: header.source } : {}),
      });
    }
  }

  const duplicates = duplicateGroups(headers).map((group) =>
    t("memory.duplicates", { slugs: group.slugs.join(", ") }),
  );
  return { locations, summaries, active, archived, duplicates };
}

function addMemory(args: string[], deps: ManagementDeps): SlashCommandResult {
  const flags = new Map<string, string>();
  const words: string[] = [];
  for (let index = 0; index < args.length; index++) {
    const arg = args[index];
    if (arg.startsWith("--")) {
      const [name, inline] = arg.slice(2).split("=");
      if (inline !== undefined) {
        flags.set(name, inline);
      } else if (
        (name === "team" || name === "type" || name === "tags") &&
        args[index + 1] !== undefined
      ) {
        flags.set(name, args[index + 1]);
        index += 1;
      } else {
        flags.set(name, "true");
      }
      continue;
    }
    words.push(arg);
  }

  const description = words.join(" ").trim();
  if (!description) {
    return {
      output: t("memory.addUsage"),
      localOnly: true,
    };
  }

  const typeRaw = flags.get("type") ?? "project";
  if (!isMemoryType(typeRaw)) {
    return {
      output: t("memory.unknownType", { type: typeRaw }),
      localOnly: true,
    };
  }

  const team = flags.get("team");
  if (team !== undefined && !isSafeTeamName(team)) {
    return {
      output: t("memory.badTeamName", { team }),
      localOnly: true,
    };
  }
  const scope: MemoryScope = team
    ? "team"
    : flags.get("global") === "true"
      ? "global"
      : "project";

  const locations = memoryLocations({
    home: env.continueHome,
    cwd: cwdOf(deps),
    ...(team ? { activeTeam: team } : {}),
  });
  const location = findLocation(locations, scope, team);
  if (!location) {
    return {
      output: t("memory.noDirectory", { scope }),
      localOnly: true,
    };
  }

  const slug = slugify(description);
  const filePath = memoryFilePath(location, slug);
  if (!isWithinMemoryDir(location.dir, filePath)) {
    return {
      output: t("memory.outsideDir", {
        file: filePath,
        dir: location.dir,
      }),
      localOnly: true,
    };
  }
  if (fs.existsSync(filePath)) {
    return {
      output: t("memory.exists", { file: filePath }),
      localOnly: true,
    };
  }

  const tags = flags.get("tags");
  const formatted = formatMemoryFile({
    description,
    body: description,
    type: typeRaw,
    ...(tags ? { tags: tags.split(",") } : {}),
  });
  if (formatted.content === undefined) {
    return {
      output: t("memory.notWritten", {
        problems: formatted.problems.join("; "),
      }),
      localOnly: true,
    };
  }
  try {
    fs.mkdirSync(location.dir, { recursive: true });
    fs.writeFileSync(filePath, formatted.content);
  } catch (error) {
    return {
      output: t("memory.writeFailed", {
        file: filePath,
        error: String(error),
      }),
      localOnly: true,
    };
  }
  return {
    output: t("memory.written", { file: filePath }),
    localOnly: true,
  };
}

function recallSwitch(mode: string | undefined): SlashCommandResult {
  const normalized = (mode ?? "").trim().toLowerCase();
  if (normalized !== "on" && normalized !== "off") {
    return {
      output: t("memory.recallState", {
        state: isMemoryRecallEnabled()
          ? t("memory.stateOn")
          : t("memory.stateOff"),
      }),
      localOnly: true,
    };
  }
  setMemoryRecallEnabled(normalized === "on");
  return {
    output: normalized === "on" ? t("memory.recallOn") : t("memory.recallOff"),
    localOnly: true,
  };
}

function recallLimit(raw: string | undefined): SlashCommandResult {
  if (raw !== undefined) {
    const parsed = Number.parseInt(raw, 10);
    if (!Number.isFinite(parsed) || parsed < 0 || parsed > MAX_RECALL_SETTING) {
      return {
        output: t("memory.maxInvalid", { max: MAX_RECALL_SETTING }),
        localOnly: true,
      };
    }
    setMemoryMaxRecall(parsed);
  }
  return {
    output: t("memory.maxCurrent", {
      max: memoryMaxRecall(),
      limit: MAX_RECALL_SETTING,
    }),
    localOnly: true,
  };
}

function showLegacyFile(
  selectorRaw: string,
  files: MemoryFile[],
): SlashCommandResult {
  const selector = selectorRaw;
  const index = Number.parseInt(selector, 10);
  const file =
    Number.isInteger(index) && index >= 1
      ? files[index - 1]
      : files.find(
          (entry) =>
            entry.path === selector || path.basename(entry.path) === selector,
        );
  if (!file) {
    return {
      output: t("memory.showUnknown", { selector }),
      localOnly: true,
    };
  }
  if (!fs.existsSync(file.path)) {
    return {
      output: t("memory.showMissing", {
        path: file.path,
        label: file.label,
      }),
      localOnly: true,
    };
  }
  const content = fs.readFileSync(file.path, "utf-8");
  const shown =
    content.length > 4000
      ? `${content.slice(0, 4000)}\n${t("memory.truncated", {
          chars: content.length,
        })}`
      : content;
  return {
    output: t("memory.showBody", {
      path: file.path,
      label: file.label,
      body: shown,
    }),
    localOnly: true,
  };
}

export async function handleMemory(
  args: string[] = [],
  deps: ManagementDeps = {},
): Promise<SlashCommandResult> {
  const sub = (args[0] ?? "list").trim().toLowerCase();
  if (sub === "enable" || sub === "disable") {
    // `enable <slug>` / `disable <slug>` toggle one memory; with no slug they
    // toggle injection, which is what the bare command always meant.
    if (args[1])
      return toggleMemoryEntry(args.slice(1), deps, sub === "disable");
    setMemoryEnabled(sub === "enable");
    return {
      output: sub === "enable" ? t("memory.enableOn") : t("memory.enableOff"),
      localOnly: true,
    };
  }
  if (sub === "recall") return recallSwitch(args[1]);
  if (sub === "max") return recallLimit(args[1]);
  if (sub === "add") {
    return addMemory(args.slice(1), deps);
  }
  if (sub === "prune") return pruneMemoryEntries(args.slice(1), deps);
  if (sub === "auto") return toggleAutoConsolidation(args[1]);
  if (sub === "model") return toggleModelDistillation(args[1]);
  if (sub === "remove") return removeMemoryEntry(args.slice(1), deps);
  if (sub === "undo") return undoMemoryConsolidation();
  if (sub === "consolidate") return consolidateMemoryCommand(deps);

  const files = memoryFiles(deps);
  if (sub === "show") return showLegacyFile((args[1] ?? "").trim(), files);
  const lines = files.map((file, index) => {
    let detail = t("memory.notPresent");
    try {
      const stat = fs.statSync(file.path);
      const content = fs.readFileSync(file.path, "utf-8");
      const firstLine =
        content.split("\n").find((line) => line.trim() !== "") ?? "";
      detail = t("memory.fileDetail", {
        bytes: stat.size,
        lines: content.split("\n").length,
        firstLine: firstLine.slice(0, 80),
      });
    } catch {
      // Absent is a state worth showing, with the path to create.
    }
    return t("memory.fileLine", {
      index: index + 1,
      path: file.path,
      label: file.label,
      detail,
    });
  });

  const store = stores(deps);
  const listed = store.active.slice(0, 20).map((entry) =>
    entry.source
      ? t("memory.activeRowSource", {
          slug: entry.slug,
          type: entry.type,
          age: entry.age,
          description: entry.description.slice(0, 80),
          source: entry.source,
        })
      : t("memory.activeRow", {
          slug: entry.slug,
          type: entry.type,
          age: entry.age,
          description: entry.description.slice(0, 80),
        }),
  );
  if (store.active.length > listed.length) {
    listed.push(
      t("memory.more", { count: store.active.length - listed.length }),
    );
  }

  return {
    output: [
      isMemoryEnabled() ? t("memory.injectionOn") : t("memory.injectionOff"),
      t("memory.recallLine", {
        state: isMemoryRecallEnabled()
          ? t("memory.stateOn")
          : t("memory.stateOff"),
        max: memoryMaxRecall(),
      }),
      t("memory.autoState", {
        state: isMemoryAutoEnabled()
          ? t("memory.stateOn")
          : t("memory.stateOff"),
      }),
      t("memory.modelState", {
        state: isMemoryModelEnabled()
          ? t("memory.stateOn")
          : t("memory.stateOff"),
      }),
      t("memory.legacyHeader"),
      ...lines,
      ...(store.summaries.length > 0
        ? [
            t("memory.stored", {
              active: store.active.length,
              retired:
                store.archived > 0
                  ? t("memory.storedRetired", { count: store.archived })
                  : "",
            }),
            ...store.summaries,
            ...(listed.length > 0 ? [t("memory.tableHeader"), ...listed] : []),
          ]
        : [t("memory.storedNone")]),
      t("memory.showHint"),
    ].join("\n"),
    localOnly: true,
  };
}
