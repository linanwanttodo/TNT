import type { ChatHistoryItem } from "core/index.js";

/**
 * The session as a tree rather than one line.
 *
 * The transcript has always recorded a `parentId` per message record, and a
 * divergence was stored as a rewind plus the new tail, so the bodies of the
 * abandoned turns stay in the log. What was missing is a reader that keeps them
 * as nodes instead of projecting only the visible chain.
 *
 * This module is that reader and the tree math around it. It holds no I/O: the
 * store replays records into a tracker, and both the projection and the picker
 * read the result from there.
 */

/** One entry as the picker and a branch switch see it. */
export interface SessionTreeNode {
  id: string;
  parentId: string | null;
  /** `message.role` of the entry. */
  role: string;
  /** First line of the entry's text, clipped, for a picker row. */
  preview: string;
  timestamp: string;
  /** A compaction summary; the entries before it stay on disk. */
  compaction: boolean;
  /** A summary written when the conversation left this branch. */
  branchSummary: boolean;
  /** Model-only context the surfaces do not render. */
  hidden: boolean;
}

export interface SessionTreeView {
  /** Every entry, in the order the log introduced it. */
  nodes: SessionTreeNode[];
  /** The entry the conversation would continue from. */
  leafId: string | null;
}

/** The fields replay needs from a record; the v2 union is assignable. */
export interface TreeRecordLike {
  type: string;
  timestamp?: string;
  messageId?: string;
  parentId?: string | null;
  item?: ChatHistoryItem;
  history?: ChatHistoryItem[];
  leafId?: string | null;
  branch?: { messageId: string; entries: number; fromLeafId: string | null };
}

interface TreeEntry {
  id: string;
  parentId: string | null;
  /** The latest version of the entry; dropped when previews are enough. */
  item?: ChatHistoryItem;
  role: string;
  preview: string;
  timestamp: string;
  compaction: boolean;
  branchSummary: boolean;
  hidden: boolean;
}

const PREVIEW_LIMIT = 120;

function textOf(content: unknown): string {
  if (typeof content === "string") return content;
  if (!Array.isArray(content)) return "";
  return content
    .map((part) => {
      if (typeof part === "string") return part;
      if (part && typeof part === "object" && "text" in part) {
        const text = (part as { text?: unknown }).text;
        return typeof text === "string" ? text : "";
      }
      return "";
    })
    .join(" ");
}

/** The one line a picker shows for an entry. */
export function previewOf(item: ChatHistoryItem): string {
  const text = textOf(item.message.content).replace(/\s+/gu, " ").trim();
  return text.length > PREVIEW_LIMIT ? text.slice(0, PREVIEW_LIMIT) : text;
}

export function isCompactionEntry(item: ChatHistoryItem): boolean {
  return (
    item.conversationSummary !== undefined ||
    item.compactionCheckpoint?.kind === "compact-checkpoint"
  );
}

export function messageIdOf(item: ChatHistoryItem): string | undefined {
  const id = (item as ChatHistoryItem & { messageId?: string }).messageId;
  return typeof id === "string" && id.length > 0 ? id : undefined;
}

/**
 * Replays records into a tree index.
 *
 * With `keepItems` the tracker also holds the latest version of every entry,
 * which is what a projection needs to rebuild the history at any entry.
 * Without it the tracker keeps only what a picker row shows, so listing the
 * tree of a very large transcript does not pay for every body.
 */
export class SessionTreeTracker {
  private readonly entries = new Map<string, TreeEntry>();
  private readonly order: string[] = [];
  private currentLeaf: string | null = null;

  constructor(private readonly keepItems: boolean = true) {}

  get leafId(): string | null {
    return this.currentLeaf;
  }

  get size(): number {
    return this.order.length;
  }

  has(id: string): boolean {
    return this.entries.has(id);
  }

  /** Chains items that arrived as a visible history and were never nodes. */
  seed(history: readonly ChatHistoryItem[], timestamp: string): void {
    let parent = this.currentLeaf;
    for (const item of history) {
      const id = messageIdOf(item);
      if (!id) continue;
      if (this.entries.has(id)) {
        this.update(id, item, timestamp);
      } else {
        this.add(id, parent, item, timestamp);
      }
      parent = id;
    }
    this.currentLeaf = parent;
  }

  /**
   * One `message` record. A record without `parentId` predates the tree fields
   * or came from a producer that only knew the chain, so it hangs off the
   * current leaf.
   */
  message(
    id: string,
    parentId: string | null | undefined,
    item: ChatHistoryItem,
    timestamp: string,
  ): void {
    if (this.entries.has(id)) {
      this.update(id, item, timestamp);
    } else {
      this.add(
        id,
        parentId === undefined ? this.currentLeaf : parentId,
        item,
        timestamp,
      );
    }
    this.currentLeaf = id;
  }

  patch(id: string, item: ChatHistoryItem): void {
    if (!this.entries.has(id)) return;
    this.update(id, item);
  }

  /**
   * A visible history that replaced the chain: compaction, snapshot, import.
   *
   * The array is the chain from here on, so the entries after the first hang
   * off the one before them rather than off their old parents - a compacted
   * session continues from its summary, not from the turns the summary
   * replaced. The first entry keeps an existing parent, because a history that
   * opens with a system message did not re-root that message.
   */
  replace(history: readonly ChatHistoryItem[], timestamp: string): void {
    const parent = insertionPointOf(history, this.currentLeaf, this.entries);
    let previous = parent;
    for (const item of history) {
      const id = messageIdOf(item);
      if (!id) continue;
      const existing = this.entries.get(id);
      if (existing) {
        this.update(id, item, timestamp);
        existing.parentId = previous;
      } else {
        this.add(id, previous, item, timestamp);
      }
      previous = id;
    }
    this.currentLeaf = previous;
  }

  rewind(id: string | null): void {
    this.currentLeaf = id !== null && this.entries.has(id) ? id : null;
  }

  /** A `checkout` record: the position moved, the entries did not. */
  checkout(leafId: string | null): void {
    this.currentLeaf =
      leafId !== null && this.entries.has(leafId) ? leafId : null;
  }

  markBranchSummary(id: string): void {
    const entry = this.entries.get(id);
    if (entry) entry.branchSummary = true;
  }

  private add(
    id: string,
    parentId: string | null,
    item: ChatHistoryItem,
    timestamp: string,
  ): void {
    const entry: TreeEntry = {
      id,
      parentId: parentId ?? null,
      role: item.message.role,
      preview: previewOf(item),
      timestamp,
      compaction: isCompactionEntry(item),
      branchSummary: false,
      hidden: item.hidden === true,
    };
    if (this.keepItems) entry.item = item;
    this.entries.set(id, entry);
    this.order.push(id);
  }

  private update(id: string, item: ChatHistoryItem, timestamp?: string): void {
    const entry = this.entries.get(id);
    if (!entry) return;
    if (this.keepItems) entry.item = item;
    entry.role = item.message.role;
    entry.preview = previewOf(item);
    entry.compaction = isCompactionEntry(item);
    entry.hidden = item.hidden === true;
    if (timestamp !== undefined) entry.timestamp = timestamp;
  }

  item(id: string): ChatHistoryItem | undefined {
    return this.entries.get(id)?.item;
  }

  parentOf(id: string): string | null | undefined {
    return this.entries.get(id)?.parentId;
  }

  /** Ids from the root to `leafId` (default: the current position). */
  pathIds(leafId: string | null = this.currentLeaf): string[] | null {
    if (leafId === null) return [];
    const ids: string[] = [];
    const seen = new Set<string>();
    let current: string | null = leafId;
    while (current !== null) {
      if (seen.has(current)) return null;
      seen.add(current);
      const entry = this.entries.get(current);
      if (!entry) return null;
      ids.push(current);
      current = entry.parentId;
    }
    ids.reverse();
    return ids;
  }

  /**
   * The chain at `leafId` with the last compaction applied: the summary plus
   * what it kept, which is the history a session standing there holds.
   */
  historyAt(
    leafId: string | null = this.currentLeaf,
  ): ChatHistoryItem[] | null {
    if (!this.keepItems) return null;
    const ids = this.pathIds(leafId);
    if (!ids) return null;
    const items: ChatHistoryItem[] = [];
    for (const id of ids) {
      const item = this.item(id);
      if (!item) return null;
      items.push(item);
    }
    return collapseAtCompaction(items);
  }

  view(): SessionTreeView {
    const nodes: SessionTreeNode[] = [];
    for (const id of this.order) {
      const entry = this.entries.get(id);
      if (!entry) continue;
      nodes.push({
        id: entry.id,
        parentId: entry.parentId,
        role: entry.role,
        preview: entry.preview,
        timestamp: entry.timestamp,
        compaction: entry.compaction,
        branchSummary: entry.branchSummary,
        hidden: entry.hidden,
      });
    }
    return { nodes, leafId: this.currentLeaf };
  }
}

/**
 * Where a replacing history hangs from.
 *
 * A compaction writes `[summary, ...kept]`, and the kept entries already had
 * parents: the summary belongs where the first kept entry came from, not after
 * the last entry in the array - the array is not in chain order with respect to
 * what came before it. A history with no kept entry at all hangs off the
 * current leaf.
 */
function insertionPointOf(
  history: readonly ChatHistoryItem[],
  leafId: string | null,
  entries: ReadonlyMap<string, TreeEntry>,
): string | null {
  for (let index = 1; index < history.length; index += 1) {
    const id = messageIdOf(history[index]);
    if (!id) continue;
    const existing = entries.get(id);
    if (existing) return existing.parentId;
  }
  return leafId;
}

/** Drops what a compaction summarized, keeping the summary itself. */
export function collapseAtCompaction(
  path: readonly ChatHistoryItem[],
): ChatHistoryItem[] {
  for (let index = path.length - 1; index >= 0; index -= 1) {
    if (isCompactionEntry(path[index])) return path.slice(index);
  }
  return [...path];
}

export function parentsOf(view: SessionTreeView): Map<string, string | null> {
  return new Map(view.nodes.map((node) => [node.id, node.parentId]));
}

/**
 * The entries `fromLeafId` is leaving behind when the conversation moves to
 * `targetId`: oldest first, excluding the shared ancestor. This is the stretch
 * a branch summary has to describe.
 */
export function abandonedIds(
  parents: ReadonlyMap<string, string | null>,
  fromLeafId: string | null,
  targetId: string | null,
): string[] {
  if (fromLeafId === null || fromLeafId === targetId) return [];
  const from = chainIds(parents, fromLeafId);
  if (from.length === 0) return [];
  const target = new Set(targetId === null ? [] : chainIds(parents, targetId));
  let cut = from.length - 1;
  while (cut >= 0 && !target.has(from[cut])) cut -= 1;
  return from.slice(cut + 1);
}

function chainIds(
  parents: ReadonlyMap<string, string | null>,
  leafId: string,
): string[] {
  const ids: string[] = [];
  const seen = new Set<string>();
  let current: string | null | undefined = leafId;
  while (current !== null && current !== undefined) {
    if (seen.has(current)) return [];
    seen.add(current);
    ids.push(current);
    current = parents.get(current) ?? null;
  }
  ids.reverse();
  return ids;
}

export interface SessionTreeRow {
  id: string;
  depth: number;
  /** Trunk drawn before the row, e.g. `│  ├─ ` or `   └─ `. */
  prefix: string;
  node: SessionTreeNode;
  /** The entry the conversation continues from. */
  current: boolean;
  hasChildren: boolean;
}

/**
 * The rows the picker draws: the tree in log order, minus entries the surfaces
 * never render. A hidden entry's children hang off its nearest visible
 * ancestor, so folding harness reminders out does not drop the turns under
 * them.
 */
export function treeRows(view: SessionTreeView): SessionTreeRow[] {
  const byId = new Map(view.nodes.map((node) => [node.id, node]));
  const parents = new Map<string, string | null>();
  const children = new Map<string | null, string[]>();

  for (const node of view.nodes) {
    if (node.hidden) continue;
    const parent = nearestVisibleAncestor(byId, node.parentId);
    parents.set(node.id, parent);
    const siblings = children.get(parent);
    if (siblings) siblings.push(node.id);
    else children.set(parent, [node.id]);
  }

  const rows: SessionTreeRow[] = [];
  const walk = (id: string, depth: number, trunk: readonly boolean[]): void => {
    const node = byId.get(id);
    if (!node) return;
    const siblings = children.get(parents.get(id) ?? null) ?? [id];
    const last = siblings[siblings.length - 1] === id;
    rows.push({
      id,
      depth,
      prefix: `${trunk.map((closed) => (closed ? "   " : "│  ")).join("")}${
        last ? "└─ " : "├─ "
      }`,
      node,
      current: id === view.leafId,
      hasChildren: (children.get(id)?.length ?? 0) > 0,
    });
    for (const child of children.get(id) ?? []) {
      walk(child, depth + 1, [...trunk, last]);
    }
  };
  for (const root of children.get(null) ?? []) walk(root, 0, []);
  return rows;
}

function nearestVisibleAncestor(
  byId: ReadonlyMap<string, SessionTreeNode>,
  parentId: string | null,
): string | null {
  const seen = new Set<string>();
  let current: string | null = parentId;
  while (current !== null) {
    if (seen.has(current)) return null;
    seen.add(current);
    const node = byId.get(current);
    if (!node) return null;
    if (!node.hidden) return node.id;
    current = node.parentId;
  }
  return null;
}
