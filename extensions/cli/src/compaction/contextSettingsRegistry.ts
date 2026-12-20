/**
 * Compaction tuning registered by config/settings when it loads.
 *
 * A registry rather than an import: settings pulls in the permission
 * loaders, and compaction sits under the engine's hot path - importing
 * settings here would drag that graph into every token count. Until
 * settings load, the dynamic window rule alone decides.
 */
export interface CompactionSettingsOverrides {
  reserveTokens?: number;
  keepRecentTokens?: number;
  compactCeilingTokens?: number;
  retainCeilingTokens?: number;
  /** Explicit settings ratios; replace the clamped tenth-of-window rule. */
  compactRatio?: number;
  retainRatio?: number;
}

let registered: CompactionSettingsOverrides = {};

export function setCompactionSettingsOverrides(
  overrides: CompactionSettingsOverrides,
): void {
  registered = { ...overrides };
}

export function compactionSettingsOverrides(): CompactionSettingsOverrides {
  return registered;
}
