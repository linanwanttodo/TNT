import { getLocalStorage, setLocalStorage } from "./localStorage";

/**
 * GUI side of the unified-settings channel (design §2.5/§3.1.3, S2).
 *
 * - On startup the legacy localStorage preferences (`language`, `fontSize`,
 *   surviving `agentSettingsPrefs` fields) are reported to the host,
 *   which merges them into settings.json fill-only (existing settings
 *   values win), so re-reporting on every launch is idempotent and prefs
 *   created later still migrate. The legacy keys are NOT cleared yet:
 *   until S3 re-points the settings pages at the mirror they remain the
 *   UI's source, and clearing them would reset language/font size.
 * - The latest merged settings pushed by the host (`settings/changed`, or
 *   seeded via `settings/get`) are kept in a simple module-level mirror.
 *   The settings pages still read localStorage until S3 re-points them at
 *   this mirror; nothing here re-renders UI yet.
 */

export interface SettingsSourceView {
  scope: "user" | "project" | "local";
  kind: string;
  path: string;
  readonly: boolean;
}
export interface SettingsLayerView extends SettingsSourceView {
  exists: boolean;
}

export interface SettingsMirror {
  settings: Record<string, unknown>;
  sources: Record<string, SettingsSourceView>;
  layers: SettingsLayerView[];
  changedKeys: string[];
  /**
   * Load problems reported by the host (e.g. a malformed settings.json).
   * While present, writes to that file are refused host-side; the
   * settings page renders these so the refusal is never a silent dead
   * control (re-audit #20). Empty when every layer parsed.
   */
  errors: string[];
}

let mirror: SettingsMirror = {
  settings: {},
  sources: {},
  layers: [],
  changedKeys: [],
  errors: [],
};
const listeners = new Set<(mirror: SettingsMirror) => void>();

export function getSettingsMirror(): SettingsMirror {
  return mirror;
}

export function setSettingsMirror(
  settings: Record<string, unknown>,
  changedKeys: string[],
  sources: Record<string, SettingsSourceView> = mirror.sources,
  layers: SettingsLayerView[] = mirror.layers,
  errors: string[] = [],
): void {
  mirror = { settings, changedKeys, sources, layers, errors };
  for (const listener of listeners) {
    listener(mirror);
  }
}

export function subscribeSettingsMirror(
  listener: (mirror: SettingsMirror) => void,
): () => void {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

/** agentSettingsPrefs fields that survive into settings `ui.*`. */
export const LIVE_AGENT_SETTINGS_PREF_KEYS = [
  "submitWithCtrlEnter",
  "newMessages",
  "queuedMessages",
  "usageSummary",
] as const;

export interface LocalStoragePrefsReport {
  language?: string;
  fontSize?: number;
  agentSettingsPrefs?: Record<string, unknown>;
}

/**
 * Collect the reportable legacy preferences. Dead agentSettingsPrefs
 * switches are dropped here (never reported). Returns undefined when
 * there is nothing to report.
 */
export function collectLocalStoragePrefs():
  LocalStoragePrefsReport | undefined {
  const report: LocalStoragePrefsReport = {};

  const language = getLocalStorage("language");
  if (typeof language === "string" && language.length > 0) {
    report.language = language;
  }

  const fontSize = getLocalStorage("fontSize");
  if (typeof fontSize === "number" && Number.isFinite(fontSize)) {
    report.fontSize = fontSize;
  }

  const prefs = getLocalStorage("agentSettingsPrefs");
  if (prefs && typeof prefs === "object") {
    const live: Record<string, unknown> = {};
    for (const key of LIVE_AGENT_SETTINGS_PREF_KEYS) {
      if (prefs[key] !== undefined) {
        live[key] = prefs[key];
      }
    }
    if (Object.keys(live).length > 0) {
      report.agentSettingsPrefs = live;
    }
  }

  return Object.keys(report).length > 0 ? report : undefined;
}

let reportInFlight: Promise<boolean> | undefined;

/**
 * Report legacy prefs to the host (idempotent fill-only merge). `request` resolves with
 * the host ack, or undefined on transport/host error — in that case the
 * legacy keys and marker are left untouched so a later launch retries.
 * Returns true when the report is settled (acked, already reported, or
 * nothing to report).
 */
export function reportLocalStoragePrefs(
  request: (
    report: LocalStoragePrefsReport,
  ) => Promise<{ applied: string[]; ignored: string[] } | undefined>,
): Promise<boolean> {
  if (reportInFlight) {
    return reportInFlight;
  }

  const promise = (async () => {
    try {
      const report = collectLocalStoragePrefs();
      if (!report) {
        // Nothing legacy to migrate right now. Don't set the marker: the
        // pre-S3 settings pages still write these keys, so prefs created
        // after this launch must still be reported on a later one.
        return true;
      }
      const ack = await request(report);
      if (!ack) {
        return false;
      }
      // Only legacy keys the host actually settled may be deleted
      // (external audit I16): a malformed settings.json ack is
      // {applied: [], ignored: [...everything]}, and deleting on any
      // truthy ack destroyed the user's only copy of those prefs.
      // A reported key absent from `ignored` is settled — applied now,
      // or already present in settings (fill-only merge) and therefore
      // superseded. Ignored keys stay for a later retry once the
      // settings file is fixed, and the marker is not set.
      const ignored = new Set(ack.ignored ?? []);
      const remove = (key: string) => {
        try {
          localStorage.removeItem(key);
        } catch {
          // Storage may be unavailable in some webview contexts.
        }
      };
      if (report.language !== undefined && !ignored.has("language")) {
        remove("language");
      }
      if (report.fontSize !== undefined && !ignored.has("ui.fontSize")) {
        remove("fontSize");
      }
      if (report.agentSettingsPrefs) {
        const ignoredFields = Object.keys(report.agentSettingsPrefs).filter(
          (field) => ignored.has(`agentSettingsPrefs.${field}`),
        );
        if (ignoredFields.length === 0) {
          remove("agentSettingsPrefs");
        } else {
          // Keep only the ignored fields (plus any unreported keys in
          // the blob) so settled fields are not re-reported and the
          // ignored ones survive for the retry.
          const blob = getLocalStorage("agentSettingsPrefs");
          if (blob && typeof blob === "object") {
            const kept: Record<string, unknown> = { ...blob };
            for (const field of Object.keys(report.agentSettingsPrefs)) {
              if (!ignoredFields.includes(field)) delete kept[field];
            }
            // The blob may carry unreported legacy keys beyond the
            // typed prefs shape; preserve them verbatim.
            setLocalStorage("agentSettingsPrefs", kept as never);
          }
        }
      }
      if (ignored.size > 0) {
        return false;
      }
      setLocalStorage("settingsLocalStorageReportedV1", true);
      return true;
    } catch (error) {
      console.error("Failed to report localStorage prefs to settings", error);
      return false;
    }
  })();

  reportInFlight = promise;
  // Clear after settlement (not in a finally inside the async body, which
  // would run before this assignment on the synchronous-return paths).
  void promise.then(() => {
    if (reportInFlight === promise) {
      reportInFlight = undefined;
    }
  });
  return promise;
}

import { useEffect, useState } from "react";

/** React binding for the settings mirror (S3 settings page). */
export function useSettingsMirror(): SettingsMirror {
  const [value, setValue] = useState<SettingsMirror>(getSettingsMirror);
  useEffect(() => subscribeSettingsMirror(setValue), []);
  return value;
}

/**
 * Unified defaults for ui.* switches (audit #20): the settings page,
 * the editor, the chat surface and core /config must agree. Consumers
 * read the mirror (host-pushed unified settings), never localStorage —
 * legacy agentSettingsPrefs are migrated once and then cleared.
 */
export const UI_SETTING_DEFAULTS = {
  submitWithCtrlEnter: true,
  usageSummary: "auto",
} as const;

export function uiSubmitWithCtrlEnter(): boolean {
  const ui = getSettingsMirror().settings.ui as
    Record<string, unknown> | undefined;
  return typeof ui?.submitWithCtrlEnter === "boolean"
    ? ui.submitWithCtrlEnter
    : UI_SETTING_DEFAULTS.submitWithCtrlEnter;
}

export function uiUsageSummary(): string {
  const ui = getSettingsMirror().settings.ui as
    Record<string, unknown> | undefined;
  return typeof ui?.usageSummary === "string"
    ? ui.usageSummary
    : UI_SETTING_DEFAULTS.usageSummary;
}

export function settingsValueAt(
  settings: Record<string, unknown>,
  key: string,
): unknown {
  let cursor: unknown = settings;
  for (const part of key.split(".")) {
    if (!cursor || typeof cursor !== "object") return undefined;
    cursor = (cursor as Record<string, unknown>)[part];
  }
  return cursor;
}
