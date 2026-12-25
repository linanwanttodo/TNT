import { t } from "core/i18n/index.js";
import { formatUsageCost, formatUsageTokens } from "core/usage/usageFormat.js";
import {
  shiftDay,
  sumUsageTotals,
  type UsageDaily,
  type UsageSummary,
} from "core/usage/usageSummary.js";

export { formatUsageTokens };

export const USAGE_HEATMAP_GLYPHS = [" ", ".", ":", "+", "#"] as const;

const MAX_SESSION_ROWS = 10;
const MAX_MODEL_ROWS = 10;
const MAX_HEATMAP_WEEKS = 53;

export function heatmapLevel(value: number, max: number): 0 | 1 | 2 | 3 | 4 {
  if (!(value > 0) || !(max > 0)) {
    return 0;
  }
  const ratio = value / max;
  if (ratio >= 0.75) return 4;
  if (ratio >= 0.5) return 3;
  if (ratio >= 0.25) return 2;
  return 1;
}

export interface HeatmapGrid {
  /** Columns are weeks, rows are weekdays Monday to Sunday. */
  columns: (UsageDaily | null)[][];
  startDay: string;
  endDay: string;
}

export function buildHeatmapGrid(
  daily: readonly UsageDaily[],
  today: string,
  weeks: number,
): HeatmapGrid {
  const byDay = new Map(daily.map((point) => [point.day, point]));
  const [year, month, date] = today.split("-").map(Number);
  const weekday = (new Date(year, month - 1, date).getDay() + 6) % 7;
  const firstMonday = shiftDay(today, -weekday - (weeks - 1) * 7);
  const columns: (UsageDaily | null)[][] = [];
  for (let column = 0; column < weeks; column += 1) {
    const rows: (UsageDaily | null)[] = [];
    for (let row = 0; row < 7; row += 1) {
      const day = shiftDay(firstMonday, column * 7 + row);
      rows.push(day > today ? null : (byDay.get(day) ?? null));
    }
    columns.push(rows);
  }
  return { columns, startDay: firstMonday, endDay: today };
}

function displayWidth(text: string): number {
  let width = 0;
  for (const char of text) {
    width += (char.codePointAt(0) ?? 0) >= 0x2e80 ? 2 : 1;
  }
  return width;
}

function padToWidth(text: string, width: number, right: boolean): string {
  const padding = " ".repeat(Math.max(0, width - displayWidth(text)));
  return right ? padding + text : text + padding;
}

function renderTable(
  headers: string[],
  rows: string[][],
  rightAligned: boolean[],
): string[] {
  const widths = headers.map((header, index) =>
    Math.max(
      displayWidth(header),
      ...rows.map((row) => displayWidth(row[index] ?? "")),
    ),
  );
  const formatRow = (cells: string[]) =>
    cells
      .map((cell, index) =>
        padToWidth(cell, widths[index], rightAligned[index]),
      )
      .join("  ")
      .trimEnd();
  return [formatRow(headers), ...rows.map(formatRow)];
}

function shortSessionId(sessionId: string): string {
  if (!sessionId) {
    return t("usage.unknownSession");
  }
  return sessionId.length > 8 ? `${sessionId.slice(0, 8)}...` : sessionId;
}

function windowLine(summary: UsageSummary, days: number): string {
  const totals = sumUsageTotals(
    summary.daily.slice(-Math.min(days, summary.daily.length)),
  );
  const unpriced =
    totals.unpricedRequests > 0
      ? t("usage.unpricedInline", { count: totals.unpricedRequests })
      : "";
  return t("usage.windowLine", {
    days,
    tokens: formatUsageTokens(totals.totalTokens),
    cost: formatUsageCost(totals.cost),
    requests: totals.requests,
    unpriced,
  });
}

export interface UsageReportOptions {
  width?: number;
  ledgerDir?: string;
}

export function renderUsageReport(
  summary: UsageSummary,
  options: UsageReportOptions = {},
): string[] {
  const width = Math.max(40, Math.floor(options.width ?? 80));
  const lines: string[] = [t("usage.title"), ""];

  if (summary.totals.requests === 0) {
    lines.push(t("usage.empty"));
    if (options.ledgerDir) {
      lines.push(t("usage.localNote", { path: options.ledgerDir }));
    }
    return lines;
  }

  lines.push(windowLine(summary, 7));
  lines.push(windowLine(summary, 30), "");

  const weeks = Math.min(
    MAX_HEATMAP_WEEKS,
    Math.max(8, Math.floor(width / 2)),
    Math.max(1, Math.floor(summary.daily.length / 7)),
  );
  const grid = buildHeatmapGrid(summary.daily, summary.today, weeks);
  const maxTokens = Math.max(
    0,
    ...summary.daily.map((point) => point.totalTokens),
  );
  lines.push(
    t("usage.heatmapTitle", {
      weeks,
      from: grid.startDay,
      to: grid.endDay,
    }),
  );
  for (let row = 0; row < 7; row += 1) {
    const cells = grid.columns.map((column) => column[row]);
    const text = cells
      .map((cell) => {
        const level = cell ? heatmapLevel(cell.totalTokens, maxTokens) : 0;
        return USAGE_HEATMAP_GLYPHS[level];
      })
      .join(" ")
      .trimEnd();
    lines.push(text);
  }
  lines.push(
    t("usage.heatmapLegend", {
      glyphs: USAGE_HEATMAP_GLYPHS.slice(1).join(" "),
    }),
    t("usage.heatmapCaption"),
    "",
  );

  const streaks = usageStreaks(summary.daily, summary.today);
  const activeDay = summary.daily.reduce<UsageDaily | null>(
    (best, day) => (day.totalTokens > (best?.totalTokens ?? 0) ? day : best),
    null,
  );
  const topModel = summary.models[0];
  lines.push(
    t("usage.statsTitle"),
    ...renderTable(
      [
        t("usage.table.metric"),
        t("usage.table.value"),
        t("usage.table.metric"),
        t("usage.table.value"),
      ],
      [
        [
          t("usage.stats.topModel"),
          topModel ? topModel.model : "-",
          t("usage.stats.totalTokens"),
          formatUsageTokens(summary.totals.totalTokens),
        ],
        [
          t("usage.stats.requests"),
          String(summary.totals.requests),
          t("usage.stats.activeDays"),
          `${summary.activeDays} / ${summary.daily.length}`,
        ],
        [
          t("usage.stats.longestStreak"),
          String(streaks.longest),
          t("usage.stats.currentStreak"),
          String(streaks.current),
        ],
        [
          t("usage.stats.busiestDay"),
          activeDay && activeDay.totalTokens > 0
            ? `${activeDay.day} (${formatUsageTokens(activeDay.totalTokens)})`
            : "-",
          t("usage.stats.window"),
          `${summary.firstDay} → ${summary.today}`,
        ],
      ],
      [false, true, false, true],
    ),
    "",
  );

  lines.push(t("usage.dailyBarsTitle"));
  lines.push(...renderDailyBars(summary.daily, width).map((row) => row), "");

  const sessionRows = summary.sessions
    .slice(0, MAX_SESSION_ROWS)
    .map((session) => [
      shortSessionId(session.sessionId),
      String(session.requests),
      formatUsageTokens(session.totalTokens),
      formatUsageCost(session.cost),
    ]);
  lines.push(
    t("usage.sessionsTitle", {
      shown: sessionRows.length,
      total: summary.sessions.length,
    }),
    ...renderTable(
      [
        t("usage.table.session"),
        t("usage.table.requests"),
        t("usage.table.tokens"),
        t("usage.table.cost"),
      ],
      sessionRows,
      [false, true, true, true],
    ),
  );
  if (summary.sessions.length > sessionRows.length) {
    lines.push(
      t("usage.moreSessions", {
        count: summary.sessions.length - sessionRows.length,
      }),
    );
  }
  lines.push("");

  const modelRows = summary.models
    .slice(0, MAX_MODEL_ROWS)
    .map((model) => [
      model.model.length > 36 ? `${model.model.slice(0, 33)}...` : model.model,
      String(model.requests),
      formatUsageTokens(model.totalTokens),
      formatUsageCost(model.cost),
    ]);
  lines.push(
    t("usage.modelsTitle"),
    ...renderTable(
      [
        t("usage.table.model"),
        t("usage.table.requests"),
        t("usage.table.tokens"),
        t("usage.table.cost"),
      ],
      modelRows,
      [false, true, true, true],
    ),
  );
  if (summary.models.length > modelRows.length) {
    lines.push(
      t("usage.moreModels", {
        count: summary.models.length - modelRows.length,
      }),
    );
  }

  if (summary.totals.unpricedRequests > 0) {
    lines.push(
      "",
      t("usage.unpricedNote", { count: summary.totals.unpricedRequests }),
    );
  }
  if (options.ledgerDir) {
    lines.push("", t("usage.localNote", { path: options.ledgerDir }));
  }
  return lines;
}

/** Longest and current run of days with any recorded usage. */
export function usageStreaks(
  daily: readonly UsageDaily[],
  today: string,
): { longest: number; current: number } {
  let longest = 0;
  let run = 0;
  for (const day of daily) {
    if (day.totalTokens > 0 || day.requests > 0) {
      run += 1;
      longest = Math.max(longest, run);
    } else {
      run = 0;
    }
  }
  let current = 0;
  for (let index = daily.length - 1; index >= 0; index -= 1) {
    const day = daily[index];
    if (day.day > today) continue;
    if (day.totalTokens > 0 || day.requests > 0) {
      current += 1;
    } else {
      break;
    }
  }
  return { longest, current };
}

const BAR_ROWS = 6;

/** A compact column chart of tokens per day, scaled to the busiest day. */
export function renderDailyBars(
  daily: readonly UsageDaily[],
  width: number,
): string[] {
  const usable = Math.max(10, width - 8);
  const days = daily.slice(-usable);
  if (days.length === 0) {
    return [""];
  }
  const max = Math.max(1, ...days.map((day) => day.totalTokens));
  const rows: string[] = [];
  for (let level = BAR_ROWS; level >= 1; level -= 1) {
    const threshold = (max * level) / BAR_ROWS;
    const label =
      level === BAR_ROWS
        ? formatUsageTokens(max)
        : level === 1
          ? "0"
          : formatUsageTokens(Math.round(threshold));
    const cells = days
      .map((day) => (day.totalTokens >= threshold ? "#" : " "))
      .join("");
    rows.push(
      `${level === 1 || level === BAR_ROWS ? label.padStart(6) : "      "} ${cells}`,
    );
  }
  // Date labels are five cells wide but days may be only one cell apart, so
  // the axis is laid out cell by cell: a label is stamped only where five
  // blank cells are free, and the last one is pinned to the right edge. The
  // row therefore always matches the bar width instead of overhanging it.
  const axisCells: string[] = Array.from({ length: days.length }, () => " ");
  const step = Math.max(1, Math.floor(days.length / 3));
  for (let index = 0; index < days.length; index += 1) {
    if (index !== 0 && index !== days.length - 1 && index % step !== 0)
      continue;
    const label = days[index]!.day.slice(5).replace("-", "/");
    const at =
      index === days.length - 1
        ? Math.max(0, days.length - label.length)
        : index;
    const free = axisCells
      .slice(at, at + label.length)
      .every((cell) => cell === " ");
    if (!free || at + label.length > axisCells.length) continue;
    for (let offset = 0; offset < label.length; offset += 1) {
      axisCells[at + offset] = label[offset] ?? " ";
    }
  }
  const axis = `       ${axisCells.join("")}`;
  rows.push(axis);
  return rows;
}

export interface UsageTabs {
  overview: string[];
  models: string[];
  sessions: string[];
}

/**
 * The same data as `renderUsageReport`, split into the pages the interactive
 * usage screen shows. Overview carries the calendar heatmap, the key stats and
 * the daily bars; Models and Sessions carry their tables.
 */
export function renderUsageTabs(
  summary: UsageSummary,
  options: UsageReportOptions = {},
): UsageTabs {
  const width = Math.max(40, Math.floor(options.width ?? 80));
  const overview: string[] = [];

  if (summary.totals.requests === 0) {
    overview.push(t("usage.empty"));
    return { overview, models: [], sessions: [] };
  }

  overview.push(windowLine(summary, 7), windowLine(summary, 30), "");

  const weeks = Math.min(
    MAX_HEATMAP_WEEKS,
    Math.max(8, Math.floor(width / 2)),
    Math.max(1, Math.floor(summary.daily.length / 7)),
  );
  const grid = buildHeatmapGrid(summary.daily, summary.today, weeks);
  const maxTokens = Math.max(
    0,
    ...summary.daily.map((point) => point.totalTokens),
  );
  overview.push(
    t("usage.heatmapTitle", {
      weeks,
      from: grid.startDay,
      to: grid.endDay,
    }),
  );
  for (let row = 0; row < 7; row += 1) {
    overview.push(
      grid.columns
        .map((column) => {
          const cell = column[row];
          const level = cell ? heatmapLevel(cell.totalTokens, maxTokens) : 0;
          return USAGE_HEATMAP_GLYPHS[level];
        })
        .join(" ")
        .trimEnd(),
    );
  }
  overview.push(
    t("usage.heatmapLegend", {
      glyphs: USAGE_HEATMAP_GLYPHS.slice(1).join(" "),
    }),
    t("usage.heatmapCaption"),
    "",
  );

  const streaks = usageStreaks(summary.daily, summary.today);
  const activeDay = summary.daily.reduce<UsageDaily | null>(
    (best, day) => (day.totalTokens > (best?.totalTokens ?? 0) ? day : best),
    null,
  );
  const topModel = summary.models[0];
  overview.push(
    t("usage.statsTitle"),
    ...renderTable(
      [
        t("usage.table.metric"),
        t("usage.table.value"),
        t("usage.table.metric"),
        t("usage.table.value"),
      ],
      [
        [
          t("usage.stats.topModel"),
          topModel ? topModel.model : "-",
          t("usage.stats.totalTokens"),
          formatUsageTokens(summary.totals.totalTokens),
        ],
        [
          t("usage.stats.requests"),
          String(summary.totals.requests),
          t("usage.stats.activeDays"),
          `${summary.activeDays} / ${summary.daily.length}`,
        ],
        [
          t("usage.stats.longestStreak"),
          String(streaks.longest),
          t("usage.stats.currentStreak"),
          String(streaks.current),
        ],
        [
          t("usage.stats.busiestDay"),
          activeDay && activeDay.totalTokens > 0
            ? `${activeDay.day} (${formatUsageTokens(activeDay.totalTokens)})`
            : "-",
          t("usage.stats.window"),
          `${summary.firstDay} → ${summary.today}`,
        ],
      ],
      [false, true, false, true],
    ),
    "",
    t("usage.dailyBarsTitle"),
    ...renderDailyBars(summary.daily, width),
  );

  const models = [
    t("usage.modelsTitle"),
    ...renderTable(
      [
        t("usage.table.model"),
        t("usage.table.requests"),
        t("usage.table.tokens"),
        t("usage.table.cost"),
      ],
      summary.models
        .slice(0, MAX_MODEL_ROWS)
        .map((model) => [
          model.model.length > 36
            ? `${model.model.slice(0, 33)}...`
            : model.model,
          String(model.requests),
          formatUsageTokens(model.totalTokens),
          formatUsageCost(model.cost),
        ]),
      [false, true, true, true],
    ),
  ];

  const sessions = [
    t("usage.sessionsTitle", {
      shown: Math.min(summary.sessions.length, MAX_SESSION_ROWS),
      total: summary.sessions.length,
    }),
    ...renderTable(
      [
        t("usage.table.session"),
        t("usage.table.requests"),
        t("usage.table.tokens"),
        t("usage.table.cost"),
      ],
      summary.sessions
        .slice(0, MAX_SESSION_ROWS)
        .map((session) => [
          shortSessionId(session.sessionId),
          String(session.requests),
          formatUsageTokens(session.totalTokens),
          formatUsageCost(session.cost),
        ]),
      [false, true, true, true],
    ),
  ];

  return { overview, models, sessions };
}
