/**
 * Tool-call aggregation for transcript display, shared by the GUI and the CLI.
 *
 * A run of consecutive tool steps between two blocks of assistant text (or
 * between a thinking block and the next text) collapses into one summary
 * line, the shape the reference clients use:
 *
 *   Thought for 3m 36s, read 1 file, listed 1 directory,
 *   ran 20 shell commands · 1 failed
 *
 * Everything here is a pure function over the render data both surfaces
 * already hold (tool-call states and history entries), so the two surfaces
 * count and phrase a run identically and neither needs a protocol change.
 */

export type ToolCategory =
  "read" | "list" | "search" | "shell" | "edit" | "other";

/**
 * The two naming schemes in the tree: core/GUI tools are snake_case
 * (`read_file`, `run_terminal_command`), CLI tools are PascalCase (`Read`,
 * `Bash`). Normalizing case and separators lets one table cover both.
 */
function normalizeToolName(name: string): string {
  return name.toLowerCase().replace(/[^a-z0-9]/g, "");
}

function isPresent<T>(value: T | null | undefined): value is T {
  return value !== null && value !== undefined;
}

const CATEGORY_BY_TOOL: Record<string, ToolCategory> = {
  // read
  read: "read",
  readfile: "read",
  readfilerange: "read",
  readcurrentlyopenfile: "read",
  readskill: "read",
  viewfile: "read",
  notebookread: "read",
  // list
  ls: "list",
  list: "list",
  listfiles: "list",
  listdirectory: "list",
  viewsubdirectory: "list",
  // search
  grep: "search",
  grepsearch: "search",
  glob: "search",
  globfiles: "search",
  fileglobsearch: "search",
  search: "search",
  searchcode: "search",
  codesearch: "search",
  codebase: "search",
  codebasesearch: "search",
  ripgrep: "search",
  astsearch: "search",
  findsymbol: "search",
  websearch: "search",
  // shell
  bash: "shell",
  shell: "shell",
  terminal: "shell",
  exec: "shell",
  powershell: "shell",
  runcommand: "shell",
  runterminalcommand: "shell",
  // edit
  edit: "edit",
  editexistingfile: "edit",
  singlefindandreplace: "edit",
  multiedit: "edit",
  createnewfile: "edit",
  createfile: "edit",
  write: "edit",
  writefile: "edit",
  applypatch: "edit",
  notebookedit: "edit",
  delete: "edit",
  deletefile: "edit",
};

export function categorizeToolName(name: string | undefined): ToolCategory {
  if (!name) {
    return "other";
  }
  return CATEGORY_BY_TOOL[normalizeToolName(name)] ?? "other";
}

/** The slice of a tool-call state aggregation reads. */
export interface AggregatableToolCall {
  status: string;
  toolCall: { function?: { name?: string } };
}

const ACTIVE_STATUSES = new Set(["generating", "generated", "calling"]);

export interface ToolCategoryCount {
  category: ToolCategory;
  count: number;
  failed: number;
}

export interface ToolAggregate {
  total: number;
  failed: number;
  canceled: number;
  /** Calls still generating, queued, or executing. */
  active: number;
  /** Per-category counts in first-appearance order. */
  categories: ToolCategoryCount[];
}

export function aggregateToolCalls(
  states: readonly AggregatableToolCall[],
): ToolAggregate {
  const aggregate: ToolAggregate = {
    total: states.length,
    failed: 0,
    canceled: 0,
    active: 0,
    categories: [],
  };
  const byCategory = new Map<ToolCategory, ToolCategoryCount>();

  for (const state of states) {
    const category = categorizeToolName(state.toolCall.function?.name);
    let entry = byCategory.get(category);
    if (!entry) {
      entry = { category, count: 0, failed: 0 };
      byCategory.set(category, entry);
      aggregate.categories.push(entry);
    }
    entry.count += 1;
    if (state.status === "errored") {
      entry.failed += 1;
      aggregate.failed += 1;
    } else if (state.status === "canceled") {
      aggregate.canceled += 1;
    } else if (ACTIVE_STATUSES.has(state.status)) {
      aggregate.active += 1;
    }
  }

  return aggregate;
}

/** `45s`, `3m 36s`, `1h 2m`; sub-10s keeps one decimal (`3.2s`). */
export function formatThinkingDuration(
  ms: number,
  locale: "en" | "zh" = "en",
): string {
  const seconds = Math.max(0, ms) / 1000;
  if (seconds < 60) {
    const value =
      seconds < 10
        ? seconds.toFixed(1).replace(/\.0$/, "")
        : String(Math.round(seconds));
    return locale === "zh" ? `${value}秒` : `${value}s`;
  }
  const totalSeconds = Math.floor(seconds);
  const minutes = Math.floor(totalSeconds / 60);
  const remainder = totalSeconds % 60;
  if (minutes < 60) {
    return locale === "zh"
      ? `${minutes}分${remainder}秒`
      : `${minutes}m ${remainder}s`;
  }
  const hours = Math.floor(minutes / 60);
  return locale === "zh"
    ? `${hours}小时${minutes % 60}分`
    : `${hours}h ${minutes % 60}m`;
}

export interface ToolAggregatePart {
  kind: "thinking" | "category" | "failed" | "canceled";
  text: string;
}

export interface FormatToolAggregateOptions {
  locale?: "en" | "zh";
  /** A thinking block leads the run, even when its duration is unknown. */
  hasThinking?: boolean;
  /** Measured thinking time; null/undefined when the surface never saw it. */
  thinkingMs?: number | null;
  /** The thinking block is still streaming. */
  thinkingActive?: boolean;
}

const CATEGORY_PHRASES: Record<
  ToolCategory,
  {
    past: (n: number) => string;
    present: (n: number) => string;
    zhPast: (n: number) => string;
    zhPresent: (n: number) => string;
  }
> = {
  read: {
    past: (n) => `read ${n} ${n === 1 ? "file" : "files"}`,
    present: (n) => `reading ${n} ${n === 1 ? "file" : "files"}`,
    zhPast: (n) => `读取了 ${n} 个文件`,
    zhPresent: (n) => `正在读取 ${n} 个文件`,
  },
  list: {
    past: (n) => `listed ${n} ${n === 1 ? "directory" : "directories"}`,
    present: (n) => `listing ${n} ${n === 1 ? "directory" : "directories"}`,
    zhPast: (n) => `列出了 ${n} 个目录`,
    zhPresent: (n) => `正在列出 ${n} 个目录`,
  },
  search: {
    past: (n) => `searched for ${n} ${n === 1 ? "pattern" : "patterns"}`,
    present: (n) => `searching for ${n} ${n === 1 ? "pattern" : "patterns"}`,
    zhPast: (n) => `搜索了 ${n} 个模式`,
    zhPresent: (n) => `正在搜索 ${n} 个模式`,
  },
  shell: {
    past: (n) => `ran ${n} shell ${n === 1 ? "command" : "commands"}`,
    present: (n) => `running ${n} shell ${n === 1 ? "command" : "commands"}`,
    zhPast: (n) => `运行了 ${n} 条命令`,
    zhPresent: (n) => `正在运行 ${n} 条命令`,
  },
  edit: {
    past: (n) => `edited ${n} ${n === 1 ? "file" : "files"}`,
    present: (n) => `editing ${n} ${n === 1 ? "file" : "files"}`,
    zhPast: (n) => `编辑了 ${n} 个文件`,
    zhPresent: (n) => `正在编辑 ${n} 个文件`,
  },
  other: {
    past: (n) => `called ${n} ${n === 1 ? "tool" : "tools"}`,
    present: (n) => `calling ${n} ${n === 1 ? "tool" : "tools"}`,
    zhPast: (n) => `调用了 ${n} 个工具`,
    zhPresent: (n) => `正在调用 ${n} 个工具`,
  },
};

/**
 * The summary line as parts, so a surface can colour the failure count
 * without parsing the string back apart. While any call is still active the
 * verbs go present-tense and the counts are the live ones.
 */
export function formatToolAggregateParts(
  aggregate: ToolAggregate,
  options: FormatToolAggregateOptions = {},
): ToolAggregatePart[] {
  const zh = options.locale === "zh";
  const running = aggregate.active > 0;
  const parts: ToolAggregatePart[] = [];

  if (options.hasThinking || options.thinkingActive) {
    const thinkingMs = options.thinkingMs;
    let text: string;
    if (options.thinkingActive) {
      text = isPresent(thinkingMs)
        ? zh
          ? `思考中 ${formatThinkingDuration(thinkingMs, "zh")}`
          : `Thinking for ${formatThinkingDuration(thinkingMs)}`
        : zh
          ? "思考中"
          : "Thinking";
    } else if (isPresent(thinkingMs) && thinkingMs > 0) {
      text = zh
        ? `思考了 ${formatThinkingDuration(thinkingMs, "zh")}`
        : `Thought for ${formatThinkingDuration(thinkingMs)}`;
    } else {
      text = zh ? "已思考" : "Thought";
    }
    parts.push({ kind: "thinking", text });
  }

  const mixed = aggregate.categories.length > 1;
  for (const { category, count } of aggregate.categories) {
    const phrase = CATEGORY_PHRASES[category];
    let text = zh
      ? running
        ? phrase.zhPresent(count)
        : phrase.zhPast(count)
      : running
        ? phrase.present(count)
        : phrase.past(count);
    if (category === "other" && mixed) {
      text = zh
        ? text.replace("个工具", "个其他工具")
        : text.replace(
            / tools?$/,
            count === 1 ? " other tool" : " other tools",
          );
    }
    parts.push({ kind: "category", text });
  }

  if (aggregate.failed > 0) {
    parts.push({
      kind: "failed",
      text: zh ? `${aggregate.failed} 个失败` : `${aggregate.failed} failed`,
    });
  }
  if (aggregate.canceled > 0) {
    parts.push({
      kind: "canceled",
      text: zh
        ? `${aggregate.canceled} 个已取消`
        : `${aggregate.canceled} canceled`,
    });
  }

  // Without a thinking lead-in the first verb opens the sentence.
  if (!zh && parts.length > 0 && parts[0].kind === "category") {
    parts[0] = {
      ...parts[0],
      text: parts[0].text.charAt(0).toUpperCase() + parts[0].text.slice(1),
    };
  }

  return parts;
}

/**
 * The summary as one string: categories comma-joined, the failure count set
 * off with a middot, as in `ran 20 shell commands · 1 failed`.
 */
export function formatToolAggregate(
  aggregate: ToolAggregate,
  options: FormatToolAggregateOptions = {},
): string {
  const parts = formatToolAggregateParts(aggregate, options);
  const main = parts.filter(
    (part) => part.kind === "thinking" || part.kind === "category",
  );
  const tail = parts.filter(
    (part) => part.kind === "failed" || part.kind === "canceled",
  );
  const joiner = options.locale === "zh" ? "，" : ", ";
  let line = main.map((part) => part.text).join(joiner);
  for (const part of tail) {
    line += line ? ` · ${part.text}` : part.text;
  }
  return line;
}

/** One history entry, reduced to what segmentation needs to know. */
export interface ToolSegmentEntry {
  role: string;
  /** Visible assistant/user text; text breaks a run. */
  hasText: boolean;
  /** A reasoning/thinking block rides on (or is) this entry. */
  hasThinking: boolean;
  /** Measured thinking time when the surface recorded it. */
  thinkingMs?: number | null;
  /** Start of a still-streaming thinking block, for a live duration. */
  thinkingStartAt?: number | null;
  toolCount: number;
}

export type TranscriptBlock =
  | { type: "entry"; index: number }
  | {
      type: "segment";
      /** Entry indexes the segment absorbs, in order. */
      indexes: number[];
      hasThinking: boolean;
      thinkingMs: number | null;
      thinkingStartAt: number | null;
      toolCount: number;
    };

function isAbsorbable(entry: ToolSegmentEntry): boolean {
  return (
    (entry.role === "assistant" || entry.role === "thinking") &&
    !entry.hasText &&
    (entry.toolCount > 0 || entry.hasThinking)
  );
}

/**
 * Splits a transcript into single entries and aggregated tool segments.
 *
 * A segment is a leading thinking block (optional) followed by consecutive
 * text-free tool steps. Assistant text breaks a run, and so does a fresh
 * thinking block once tools have started: that thought opens the next
 * segment instead of joining the previous one. Tool-result entries are
 * transparent glue inside a run. A segment is only emitted when it merges
 * at least two entries; a lone step renders through the surface's per-entry
 * path, which aggregates its own calls (and its thinking) the same way.
 */
export function segmentToolEntries(
  entries: readonly ToolSegmentEntry[],
): TranscriptBlock[] {
  const blocks: TranscriptBlock[] = [];
  let open: {
    indexes: number[];
    absorbableCount: number;
    hasThinking: boolean;
    thinkingMs: number | null;
    thinkingStartAt: number | null;
    toolCount: number;
  } | null = null;

  const close = () => {
    if (!open) {
      return;
    }
    if (open.toolCount > 0 && open.absorbableCount >= 2) {
      blocks.push({
        type: "segment",
        indexes: open.indexes,
        hasThinking: open.hasThinking,
        thinkingMs: open.thinkingMs,
        thinkingStartAt: open.thinkingStartAt,
        toolCount: open.toolCount,
      });
    } else {
      for (const index of open.indexes) {
        blocks.push({ type: "entry", index });
      }
    }
    open = null;
  };

  entries.forEach((entry, index) => {
    if (entry.role === "tool" && open) {
      open.indexes.push(index);
      return;
    }
    if (!isAbsorbable(entry)) {
      close();
      blocks.push({ type: "entry", index });
      return;
    }
    // A new thought after tools have run starts the next segment.
    if (open && entry.hasThinking && open.toolCount > 0) {
      close();
    }
    if (!open) {
      open = {
        indexes: [],
        absorbableCount: 0,
        hasThinking: false,
        thinkingMs: null,
        thinkingStartAt: null,
        toolCount: 0,
      };
    }
    open.indexes.push(index);
    open.absorbableCount += 1;
    if (entry.hasThinking) {
      open.hasThinking = true;
      if (isPresent(entry.thinkingMs) && entry.thinkingMs > 0) {
        open.thinkingMs = (open.thinkingMs ?? 0) + entry.thinkingMs;
      }
      if (isPresent(entry.thinkingStartAt)) {
        open.thinkingStartAt = entry.thinkingStartAt;
      }
    }
    open.toolCount += entry.toolCount;
  });
  close();

  return blocks;
}
