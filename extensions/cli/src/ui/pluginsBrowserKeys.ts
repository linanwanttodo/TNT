import type { Key } from "ink";

import type { DetailTarget, ListRow } from "./pluginsBrowserModel.js";

// Discover / Installed / Marketplaces / Errors first, matching the
// reference panel. TNT has no built-in plugin concept, so no Built-in
// tab; Services/Stats are TNT extras kept after the shared four.
export const BROWSER_TABS = [
  "discover",
  "installed",
  "marketplaces",
  "errors",
  "services",
  "stats",
] as const;
export type BrowserTab = (typeof BROWSER_TABS)[number];

type Setter<T> = (value: T | ((prev: T) => T)) => void;

export interface ListKeyContext {
  addingMarketplace: boolean;
  marketplaceSource: string;
  query: string;
  rows: ListRow[];
  selected: number;
  tab: BrowserTab;
  onCancel: () => void;
  cycleTab: (delta: number) => void;
  setAddingMarketplace: Setter<boolean>;
  setMarketplaceSource: Setter<string>;
  addMarketplaceSource: (source: string) => Promise<boolean>;
  setSelected: Setter<number>;
  setQuery: Setter<string>;
  setDetail: Setter<DetailTarget | null>;
  refreshMarketplaceRow: (row: ListRow) => Promise<void>;
  removeMarketplaceRow: (row: ListRow) => void;
}

function handleMarketplaceAddInput(
  input: string,
  key: Key,
  ctx: ListKeyContext,
): void {
  if (key.escape) {
    ctx.setAddingMarketplace(false);
    ctx.setMarketplaceSource("");
    return;
  }
  if (key.return) {
    void ctx.addMarketplaceSource(ctx.marketplaceSource).then((added) => {
      if (added) {
        ctx.setAddingMarketplace(false);
        ctx.setMarketplaceSource("");
      }
    });
    return;
  }
  if (key.backspace || key.delete) {
    ctx.setMarketplaceSource((prev) => Array.from(prev).slice(0, -1).join(""));
    return;
  }
  if (!key.ctrl && !key.meta && input) {
    ctx.setMarketplaceSource((prev) => prev + input);
  }
}

function handleListNavigation(
  input: string,
  key: Key,
  ctx: ListKeyContext,
): boolean {
  if (key.escape || (key.ctrl && input === "c")) {
    ctx.onCancel();
    return true;
  }
  // Left/right switch tabs the way the reference panel does; Tab cycles.
  if (key.leftArrow) {
    ctx.cycleTab(-1);
    return true;
  }
  if (key.rightArrow) {
    ctx.cycleTab(1);
    return true;
  }
  if (key.tab) {
    ctx.cycleTab(1);
    return true;
  }
  if (key.upArrow) {
    ctx.setSelected((prev) => Math.max(prev - 1, 0));
    return true;
  }
  if (key.downArrow) {
    ctx.setSelected((prev) =>
      Math.min(prev + 1, Math.max(ctx.rows.length - 1, 0)),
    );
    return true;
  }
  return false;
}

function handleListRowAction(
  input: string,
  key: Key,
  ctx: ListKeyContext,
): boolean {
  if (key.return) {
    const row = ctx.rows[ctx.selected];
    if (row === undefined) return true;
    if (ctx.tab === "marketplaces") {
      if (row.kind === "add-marketplace") {
        ctx.setAddingMarketplace(true);
        return true;
      }
      void ctx.refreshMarketplaceRow(row);
      return true;
    }
    if (ctx.tab === "services" || ctx.tab === "errors" || ctx.tab === "stats") {
      return true;
    }
    ctx.setDetail({ name: row.name, marketplace: row.marketplace });
    return true;
  }
  if (
    ctx.tab === "marketplaces" &&
    ctx.query === "" &&
    (input === "d" || input === "x")
  ) {
    const row = ctx.rows[ctx.selected];
    if (row && row.kind !== "add-marketplace") {
      ctx.removeMarketplaceRow(row);
    }
    return true;
  }
  return false;
}

function handleQueryInput(input: string, key: Key, ctx: ListKeyContext): void {
  if (key.backspace || key.delete) {
    ctx.setQuery((prev) => Array.from(prev).slice(0, -1).join(""));
    return;
  }
  if (!key.ctrl && !key.meta && input && input.trim() !== "") {
    ctx.setQuery((prev) => prev + input);
    ctx.setSelected(0);
  }
}

export function handleListKey(
  input: string,
  key: Key,
  ctx: ListKeyContext,
): void {
  if (ctx.addingMarketplace) {
    handleMarketplaceAddInput(input, key, ctx);
    return;
  }
  if (handleListNavigation(input, key, ctx)) return;
  if (handleListRowAction(input, key, ctx)) return;
  handleQueryInput(input, key, ctx);
}
