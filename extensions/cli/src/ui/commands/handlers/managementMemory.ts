import fs from "fs";
import path from "path";

import { memoryLocations, type MemoryLocation } from "core/memory/locations.js";
import type {
  MemoryHeader,
  MemoryScope,
} from "core/memory/memoryTypes.js";
import {
  duplicateGroups,
  formatMemoryAge,
  todayIso,
} from "core/memory/retention.js";
import { archiveMemoryFile, scanMemoryDirs } from "core/memory/scan.js";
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
import { env } from "core/util/env.js";

import {
  isMemoryEnabled,
  isMemoryRecallEnabled,
  MAX_RECALL_SETTING,
  memoryMaxRecall,
  setMemoryEnabled,
  setMemoryMaxRecall,
  setMemoryRecallEnabled,
} from "../../../utils/memoryState.js";
import type { SlashCommandResult } from "../types.js";

import { cwdOf, type ManagementDeps } from "./managementHelpers.js";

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
      label: "global memory",
      path: path.join(env.continueHome, "TNT.md"),
      kind: "memory",
    },
    {
      label: "project memory",
      path: path.join(cwd, ".tnt", "TNT.md"),
      kind: "memory",
    },
  ];
  for (const file of projectDocFiles(cwd).files) {
    files.push({
      label: "project instructions",
      path: file,
      kind: "instructions",
    });
  }
  return files;
}

function stores(deps: ManagementDeps): {
  locations: MemoryLocation[];
  summaries: string[];
  active: { slug: string; type: string; age: string; description: string }[];
  archived: number;
  duplicates: string[];
} {
  const locations = memoryLocations({
    home: env.continueHome,
    cwd: cwdOf(deps),
  });
  const today = todayIso();
  const summaries: string[] = [];
  const active: {
    slug: string;
    type: string;
    age: string;
    description: string;
  }[] = [];
  const headers: MemoryHeader[] = [];
  let archived = 0;

  for (const location of locations) {
    if (!fs.existsSync(location.dir)) continue;
    const scanned = scanMemoryDirs([location], { today });
    archived += scanned.archived.length;
    headers.push(...scanned.headers);
    summaries.push(
      `  ${location.dir} [${location.scope}] ${scanned.headers.length} active` +
        (scanned.archived.length > 0
          ? `, ${scanned.archived.length} retired (/memory prune)`
          : ""),
    );
    for (const header of scanned.headers) {
      active.push({
        slug: header.slug,
        type: header.type,
        age: formatMemoryAge(header.updated, today),
        description: header.description,
      });
    }
  }

  const duplicates = duplicateGroups(headers).map(
    (group) =>
      `  ${group.slugs.join(", ")} share one description; keep one and supersede the others`,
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
      output:
        'Usage: /memory add "<what you learned>" [--global|--team <name>] [--type feedback] [--tags a,b]',
      localOnly: true,
    };
  }

  const typeRaw = flags.get("type") ?? "project";
  if (!isMemoryType(typeRaw)) {
    return {
      output: `Unknown memory type "${typeRaw}". Use one of: user, feedback, project, reference.`,
      localOnly: true,
    };
  }

  const team = flags.get("team");
  if (team !== undefined && !isSafeTeamName(team)) {
    return {
      output: `"${team}" is not a usable team name.`,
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
      output: `No memory directory for scope ${scope}.`,
      localOnly: true,
    };
  }

  const slug = slugify(description);
  const filePath = memoryFilePath(location, slug);
  if (!isWithinMemoryDir(location.dir, filePath)) {
    return {
      output: `Refusing to write ${filePath}: it is outside ${location.dir}.`,
      localOnly: true,
    };
  }
  if (fs.existsSync(filePath)) {
    return {
      output: `${filePath} exists. Edit it instead of adding a second note about the same thing.`,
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
      output: `Not written: ${formatted.problems.join("; ")}.`,
      localOnly: true,
    };
  }
  try {
    fs.mkdirSync(location.dir, { recursive: true });
    fs.writeFileSync(filePath, formatted.content);
  } catch (error) {
    return {
      output: `Could not write ${filePath}: ${String(error)}`,
      localOnly: true,
    };
  }
  return {
    output: `Wrote ${filePath}. It reaches the next session's index; edit the file to add Why and How to apply.`,
    localOnly: true,
  };
}

function pruneMemories(
  args: string[],
  deps: ManagementDeps,
): SlashCommandResult {
  const dryRun = args.includes("--dry-run");
  const today = todayIso();
  const locations = memoryLocations({
    home: env.continueHome,
    cwd: cwdOf(deps),
  });

  const lines: string[] = [];
  for (const location of locations) {
    if (!fs.existsSync(location.dir)) continue;
    const scanned = scanMemoryDirs([location], { today });
    for (const entry of scanned.archived) {
      const target = dryRun ? undefined : archiveMemoryFile(entry.header);
      if (dryRun) {
        lines.push(
          `  would archive ${entry.header.filePath} (${entry.reason})`,
        );
      } else if (target) {
        lines.push(
          `  archived ${entry.header.filePath} (${entry.reason}) -> ${target}`,
        );
      } else {
        lines.push(
          `  could not archive ${entry.header.filePath} (${entry.reason})`,
        );
      }
    }
  }

  if (lines.length === 0) {
    return {
      output:
        "Nothing to prune: no memory is expired, superseded or over the size ceiling.",
      localOnly: true,
    };
  }
  return {
    output: [dryRun ? "Dry run:" : "Pruned:", ...lines].join("\n"),
    localOnly: true,
  };
}

function recallSwitch(mode: string | undefined): SlashCommandResult {
  const normalized = (mode ?? "").trim().toLowerCase();
  if (normalized !== "on" && normalized !== "off") {
    return {
      output: `Memory recall is ${isMemoryRecallEnabled() ? "on" : "off"} (/memory recall on|off).`,
      localOnly: true,
    };
  }
  setMemoryRecallEnabled(normalized === "on");
  return {
    output:
      normalized === "on"
        ? "Memory recall on: the memories that match this session are injected with their bodies."
        : "Memory recall off: only the one-line index is injected; read a memory file for the body.",
    localOnly: true,
  };
}

function recallLimit(raw: string | undefined): SlashCommandResult {
  if (raw !== undefined) {
    const parsed = Number.parseInt(raw, 10);
    if (!Number.isFinite(parsed) || parsed < 0 || parsed > MAX_RECALL_SETTING) {
      return {
        output: `Use a number from 0 to ${MAX_RECALL_SETTING}.`,
        localOnly: true,
      };
    }
    setMemoryMaxRecall(parsed);
  }
  return {
    output: `At most ${memoryMaxRecall()} memories are injected per session (/memory max <0-${MAX_RECALL_SETTING}>).`,
    localOnly: true,
  };
}

export function handleMemory(
  args: string[] = [],
  deps: ManagementDeps = {},
): SlashCommandResult {
  const sub = (args[0] ?? "list").trim().toLowerCase();
  if (sub === "enable" || sub === "disable") {
    setMemoryEnabled(sub === "enable");
    return {
      output:
        sub === "enable"
          ? "Memory enabled: the memory index, the recalled memories and the legacy TNT.md files are injected into the system prompt."
          : "Memory disabled: memory files stay on disk but are not injected.",
      localOnly: true,
    };
  }
  if (sub === "recall") return recallSwitch(args[1]);
  if (sub === "max") return recallLimit(args[1]);
  if (sub === "add") {
    return addMemory(args.slice(1), deps);
  }
  if (sub === "prune") {
    return pruneMemories(args.slice(1), deps);
  }

  const files = memoryFiles(deps);
  if (sub === "show") {
    const selector = (args[1] ?? "").trim();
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
        output: `No memory file matches "${selector}". Run /memory list first.`,
        localOnly: true,
      };
    }
    if (!fs.existsSync(file.path)) {
      return {
        output: `${file.path} does not exist yet. Create it to add ${file.label}.`,
        localOnly: true,
      };
    }
    const content = fs.readFileSync(file.path, "utf-8");
    const shown =
      content.length > 4000
        ? `${content.slice(0, 4000)}\n… (truncated, ${content.length} chars total)`
        : content;
    return {
      output: `${file.path} (${file.label}):\n\n${shown}\n\nEdit it at that path with your editor.`,
      localOnly: true,
    };
  }
  const lines = files.map((file, index) => {
    let detail = "not present";
    try {
      const stat = fs.statSync(file.path);
      const content = fs.readFileSync(file.path, "utf-8");
      const firstLine =
        content.split("\n").find((line) => line.trim() !== "") ?? "";
      detail = `${stat.size} bytes, ${content.split("\n").length} lines — ${firstLine.slice(0, 80)}`;
    } catch {
      // Absent is a state worth showing, with the path to create.
    }
    return `  ${index + 1}. ${file.path} [${file.label}] ${detail}`;
  });

  const store = stores(deps);
  const listed = store.active
    .slice(0, 20)
    .map(
      (entry) =>
        `  ${entry.slug} | ${entry.type} | ${entry.age} | ${entry.description.slice(0, 80)}`,
    );
  if (store.active.length > listed.length) {
    listed.push(`  ... ${store.active.length - listed.length} more`);
  }

  return {
    output: [
      `Memory injection: ${isMemoryEnabled() ? "enabled" : "disabled"} (/memory enable|disable)`,
      `Recall: ${isMemoryRecallEnabled() ? "on" : "off"}, at most ${memoryMaxRecall()} per session (/memory recall on|off, /memory max <n>)`,
      "Legacy files loaded whole:",
      ...lines,
      ...(store.summaries.length > 0
        ? [
            `Stored memories: ${store.active.length} active${store.archived > 0 ? `, ${store.archived} retired` : ""}`,
            ...store.summaries,
            ...(listed.length > 0
              ? ["  slug | type | updated | description", ...listed]
              : []),
          ]
        : [
            'Stored memories: none. /memory add "<what you learned>" writes the first one.',
          ]),
      "Show: /memory show <number>. Edit the file at its path; there is no in-CLI editor.",
    ].join("\n"),
    localOnly: true,
  };
}
