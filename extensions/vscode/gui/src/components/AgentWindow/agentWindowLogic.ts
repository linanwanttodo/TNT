import type { BaseSessionMetadata, ChatHistoryItem } from "core";
import {
  collectEditedFiles,
  editedFileTotals,
} from "../../util/collectEditedFiles";

/**
 * Pure logic for the Agent window shell: session grouping/filtering,
 * tab management and per-turn change statistics. No React, no I/O —
 * everything here is unit-tested and derives only from real store data.
 */

export type SessionRunStatus =
  | "running"
  | "completed"
  | "failed"
  | "interrupted";

export interface SessionRunState {
  status: SessionRunStatus;
  updatedAt: number;
}

export function parseSessionDate(value: string): number {
  const asDate = new Date(value).getTime();
  if (!Number.isNaN(asDate)) {
    return asDate;
  }
  const asNumber = parseInt(value, 10);
  return Number.isNaN(asNumber) ? 0 : asNumber;
}

/** Compact age label like the reference rail ("9d", "3h", "now"). */
export function formatSessionAge(value: string, now = Date.now()): string {
  const then = parseSessionDate(value);
  if (!then) {
    return "";
  }
  const seconds = Math.max(0, Math.floor((now - then) / 1000));
  if (seconds < 60) {
    return "now";
  }
  const minutes = Math.floor(seconds / 60);
  if (minutes < 60) {
    return `${minutes}m`;
  }
  const hours = Math.floor(minutes / 60);
  if (hours < 24) {
    return `${hours}h`;
  }
  const days = Math.floor(hours / 24);
  if (days < 30) {
    return `${days}d`;
  }
  const months = Math.floor(days / 30);
  if (months < 12) {
    return `${months}mo`;
  }
  return `${Math.floor(months / 12)}y`;
}

export function workspaceLabel(workspaceDirectory: string): string {
  if (!workspaceDirectory) {
    return "Home";
  }
  const cleaned = decodeURIComponent(
    workspaceDirectory.replace(/^file:\/\//, ""),
  ).replace(/[/\\]+$/, "");
  const base = cleaned.split(/[/\\]/).filter(Boolean).pop();
  return base || cleaned || "Home";
}

export interface SessionGroup {
  key: string;
  label: string;
  sessions: BaseSessionMetadata[];
}

function byNewest(a: BaseSessionMetadata, b: BaseSessionMetadata): number {
  return parseSessionDate(b.dateCreated) - parseSessionDate(a.dateCreated);
}

export function filterSessions(
  sessions: BaseSessionMetadata[],
  opts: { search: string; includeArchived: boolean },
): BaseSessionMetadata[] {
  const term = opts.search.trim().toLowerCase();
  return sessions.filter((s) => {
    if (s.archived && !opts.includeArchived) {
      return false;
    }
    if (!term) {
      return true;
    }
    return (
      s.title.toLowerCase().includes(term) ||
      workspaceLabel(s.workspaceDirectory).toLowerCase().includes(term)
    );
  });
}

const DAY_MS = 1000 * 60 * 60 * 24;

function dateGroupLabel(timestamp: number, now: number): string {
  const startOfToday = new Date(now);
  startOfToday.setHours(0, 0, 0, 0);
  const today = startOfToday.getTime();
  if (timestamp >= today) {
    return "Today";
  }
  if (timestamp >= today - DAY_MS) {
    return "Yesterday";
  }
  if (timestamp >= today - 7 * DAY_MS) {
    return "Previous 7 days";
  }
  if (timestamp >= today - 30 * DAY_MS) {
    return "Previous 30 days";
  }
  return "Older";
}

const DATE_GROUP_ORDER = [
  "Today",
  "Yesterday",
  "Previous 7 days",
  "Previous 30 days",
  "Older",
];

/**
 * Rail grouping, mirroring the reference layout:
 * Pinned first; then one section per workspace/repository when sessions
 * span several workspaces, otherwise date sections within the single
 * workspace. Archived sessions only appear when included (filter first).
 */
export function groupSessions(
  sessions: BaseSessionMetadata[],
  now = Date.now(),
): SessionGroup[] {
  const sorted = [...sessions].sort(byNewest);
  const pinned = sorted.filter((s) => s.pinned);
  const rest = sorted.filter((s) => !s.pinned);
  const groups: SessionGroup[] = [];
  if (pinned.length > 0) {
    groups.push({ key: "pinned", label: "Pinned", sessions: pinned });
  }

  const workspaces = new Map<string, BaseSessionMetadata[]>();
  for (const session of rest) {
    const key = session.workspaceDirectory || "";
    const list = workspaces.get(key) ?? [];
    list.push(session);
    workspaces.set(key, list);
  }

  if (workspaces.size > 1) {
    const sections = [...workspaces.entries()].map(([dir, list]) => ({
      key: `ws:${dir}`,
      label: workspaceLabel(dir),
      sessions: list,
      newest: parseSessionDate(list[0].dateCreated),
    }));
    sections.sort((a, b) => b.newest - a.newest);
    for (const section of sections) {
      groups.push({
        key: section.key,
        label: section.label,
        sessions: section.sessions,
      });
    }
    return groups;
  }

  const byDate = new Map<string, BaseSessionMetadata[]>();
  for (const session of rest) {
    const label = dateGroupLabel(parseSessionDate(session.dateCreated), now);
    const list = byDate.get(label) ?? [];
    list.push(session);
    byDate.set(label, list);
  }
  for (const label of DATE_GROUP_ORDER) {
    const list = byDate.get(label);
    if (list && list.length > 0) {
      groups.push({ key: `date:${label}`, label, sessions: list });
    }
  }
  return groups;
}

/** Count of sessions with a turn currently running (real engine events). */
export function countRunning(
  runStates: Record<string, SessionRunState>,
): number {
  return Object.values(runStates).filter((s) => s.status === "running")
    .length;
}

// ── Tabs ────────────────────────────────────────────────────────────────

/** Ensure `sessionId` is an open tab; returns the (possibly same) list. */
export function ensureTab(tabs: string[], sessionId: string): string[] {
  return tabs.includes(sessionId) ? tabs : [...tabs, sessionId];
}

/**
 * Close a tab. Returns the new tab list and which session should become
 * active (null = keep current / nothing to activate).
 */
export function closeTab(
  tabs: string[],
  sessionId: string,
  activeId: string,
): { tabs: string[]; nextActiveId: string | null } {
  const index = tabs.indexOf(sessionId);
  if (index === -1) {
    return { tabs, nextActiveId: null };
  }
  const next = tabs.filter((t) => t !== sessionId);
  if (sessionId !== activeId) {
    return { tabs: next, nextActiveId: null };
  }
  const neighbor = next[Math.min(index, next.length - 1)] ?? null;
  return { tabs: next, nextActiveId: neighbor };
}

// ── Change statistics from tool calls ───────────────────────────────────

export interface ChangeStats {
  fileCount: number;
  additions: number;
  deletions: number;
  files: string[];
}

/**
 * Review-pill statistics: the latest turn (everything after the last
 * user message) and the whole session, from completed edit tool calls.
 */
export function changeStatsFromHistory(history: ChatHistoryItem[]): {
  lastTurn: ChangeStats;
  session: ChangeStats;
} {
  let lastUserIndex = -1;
  for (let i = history.length - 1; i >= 0; i--) {
    if (history[i].message.role === "user") {
      lastUserIndex = i;
      break;
    }
  }
  const toStats = (items: ChatHistoryItem[]): ChangeStats => {
    const files = collectEditedFiles(items);
    const totals = editedFileTotals(files);
    return {
      fileCount: files.length,
      additions: totals.added,
      deletions: totals.removed,
      files: files.map((f) => f.path),
    };
  };
  return {
    lastTurn: toStats(history.slice(lastUserIndex + 1)),
    session: toStats(history),
  };
}
