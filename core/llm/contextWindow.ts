import { validContextWindow } from "../settings/contextWindow.js";

/**
 * Process-wide context window override, fed from the unified settings.
 *
 * One value serves both hosts: the CLI registers it while loading settings,
 * and the VS Code host (through the same SettingsService) registers it on
 * every settings load. An explicit per-model `contextLength` always wins;
 * this sits between the model metadata and the per-model override.
 */
let configuredContextWindow: number | undefined;

export function setGlobalContextWindow(value: unknown): void {
  configuredContextWindow = validContextWindow(value);
}

export function getGlobalContextWindow(): number | undefined {
  return configuredContextWindow;
}

function positive(value: number | undefined): number | undefined {
  return value !== undefined && Number.isFinite(value) && value > 0
    ? value
    : undefined;
}

/**
 * Resolve a window with the one precedence every surface shares:
 * per-model override, then the global setting, then the model metadata,
 * then the fallback.
 */
export function resolveContextWindowLength(input: {
  declaredContextLength?: number;
  globalContextWindow?: number;
  catalogueContextLength?: number;
  fallbackTokens: number;
}): number {
  return (
    positive(input.declaredContextLength) ??
    positive(input.globalContextWindow ?? configuredContextWindow) ??
    positive(input.catalogueContextLength) ??
    input.fallbackTokens
  );
}
