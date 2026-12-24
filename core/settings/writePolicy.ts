/**
 * Write policy for unified settings (audit #15).
 *
 * Leaf module (no Node imports) so the VS Code host handlers, the core
 * service and the GUI can all enforce the exact same rules.
 *
 * Threat model: the webview channel (`settings/update`) is reachable from
 * rendered content, so it gets a strict allowlist — permission rules,
 * hooks, env, plugin/MCP enablement and model/provider definitions (which
 * carry apiKeys and apiBase URLs) can never be written from the GUI; those
 * change through host-owned flows (permission "Always", plugin manager,
 * settings UI forms with their own validation) or by hand-editing the file.
 * The one preference-shaped key with permission-widening power,
 * `permissions.defaultMode`, may be written from the GUI only to a
 * non-bypass mode: `bypassPermissions` (every tool runs without asking)
 * must never be reachable from rendered content, so setting it requires
 * hand-editing the settings file or an internal (host/CLI) flow — the
 * same explicit-opt-in bar the CLI puts on `--dangerously-skip-permissions`.
 * Internal (host/CLI) writes keep full access except for the rules that
 * apply to every channel:
 *  - prototype-pollution path segments / nested keys are always rejected;
 *  - plaintext apiKeys never land in project/local layers (committable /
 *    shareable files; use $env/$secret refs);
 *  - `env` never lands in the project layer (values may be secrets).
 */

import { contextWindowValueError } from "./contextWindow.js";

export type SettingsWriteLayerName = "user" | "project" | "local";
export type SettingsWriteChannel = "gui" | "internal";

/**
 * The permission-mode enum a settings write may carry. Mirrors the CLI's
 * mode table; kept here (leaf module) so GUI, host and core validate the
 * exact same set. An unknown mode must be rejected at write time instead
 * of persisted and then failing (or being misread) at every startup.
 */
export const SETTINGS_PERMISSION_MODES = [
  "default",
  "acceptEdits",
  "plan",
  "auto",
  "bypassPermissions",
  "dontAsk",
] as const;

export type SettingsPermissionMode = (typeof SETTINGS_PERMISSION_MODES)[number];

export function isSettingsPermissionMode(
  value: unknown,
): value is SettingsPermissionMode {
  return (
    typeof value === "string" &&
    (SETTINGS_PERMISSION_MODES as readonly string[]).includes(value)
  );
}

const DANGEROUS_SEGMENTS = new Set(["__proto__", "constructor", "prototype"]);

function isRecord(value: unknown): value is Record<string, unknown> {
  return !!value && typeof value === "object" && !Array.isArray(value);
}

/** Reject `__proto__`/`constructor`/`prototype` anywhere in a dot path. */
export function assertSafeSettingsKey(key: string): string[] {
  if (typeof key !== "string" || key.trim() === "") {
    throw new Error("settings key must be a non-empty string");
  }
  const parts = key.split(".");
  if (parts.some((part) => part.length === 0)) {
    throw new Error(`invalid settings key: ${key}`);
  }
  for (const part of parts) {
    if (DANGEROUS_SEGMENTS.has(part)) {
      throw new Error(`refusing to write dangerous settings key: ${key}`);
    }
  }
  return parts;
}

/**
 * Deep-scan a value about to be written: dangerous object keys anywhere in
 * the tree (a nested `{"__proto__": {...}}` must not survive a later merge)
 * and, when `rejectPlaintextApiKey`, string `apiKey` values.
 */
export function assertSafeSettingsValue(
  key: string,
  value: unknown,
  opts?: { rejectPlaintextApiKey?: boolean },
): void {
  const seen = new Set<unknown>();
  const visit = (node: unknown, path: string): void => {
    if (!node || typeof node !== "object") return;
    if (seen.has(node)) {
      throw new Error(`refusing to write circular settings value at ${path}`);
    }
    seen.add(node);
    if (Array.isArray(node)) {
      node.forEach((entry, index) => visit(entry, `${path}[${index}]`));
      return;
    }
    for (const [childKey, childValue] of Object.entries(
      node as Record<string, unknown>,
    )) {
      if (DANGEROUS_SEGMENTS.has(childKey)) {
        throw new Error(
          `refusing to write dangerous settings key: ${path}.${childKey}`,
        );
      }
      if (
        opts?.rejectPlaintextApiKey &&
        childKey === "apiKey" &&
        typeof childValue === "string" &&
        childValue.length > 0
      ) {
        throw new Error(
          `plaintext apiKey is not allowed in project/local settings (${path}.apiKey); use {"$env": "NAME"} or {"$secret": "name"}`,
        );
      }
      visit(childValue, `${path}.${childKey}`);
    }
  };
  // The key itself may end in `.apiKey` with a plain string value.
  if (
    opts?.rejectPlaintextApiKey &&
    (key === "apiKey" || key.endsWith(".apiKey")) &&
    typeof value === "string" &&
    value.length > 0
  ) {
    throw new Error(
      `plaintext apiKey is not allowed in project/local settings (${key}); use {"$env": "NAME"} or {"$secret": "name"}`,
    );
  }
  visit(value, key);
}

/**
 * GUI-channel allowlist. Returns true only for preference-shaped keys.
 * `permissions.defaultMode` (and its top-level alias) is allowed in the
 * user/local layers only — a committable project file must not silently
 * widen the mode for everyone who clones the repo. The value is further
 * restricted in `assertSettingsWriteAllowed`: the GUI channel can never
 * set it to `bypassPermissions`.
 */
export function isGuiWritableSettingsKey(
  key: string,
  layer: SettingsWriteLayerName,
): boolean {
  let parts: string[];
  try {
    parts = assertSafeSettingsKey(key);
  } catch {
    return false;
  }
  const [top, second, third] = parts;

  // Whole-object writes are only safe for the pure-preference `ui` bag;
  // every other object must be written leaf by leaf so a sensitive sibling
  // (tools.alwaysAllow, permissions.allow, ...) cannot ride along.
  if (parts.length === 1) {
    if (top === "ui") return true;
    if (top === "defaultMode") return layer !== "project";
    return [
      "model",
      "language",
      "locale",
      "outputStyle",
      "reasoningEffort",
      "userBrief",
      "codeMode",
    ].includes(top);
  }

  switch (top) {
    case "ui":
    case "autocomplete":
    case "modelRoles":
      return true;
    case "permissions":
      return (
        second === "defaultMode" && parts.length === 2 && layer !== "project"
      );
    case "indexing":
    case "telemetry":
    case "memory":
      return second === "enabled" && parts.length === 2;
    case "team":
      return second === "autoConvoke" && parts.length === 2;
    case "advisor":
      return parts.length === 2 && (second === "mode" || second === "model");
    case "context":
      return second === "contextWindow" && parts.length === 2;
    case "tools":
    case "commands":
    case "skills":
      // Disabling is the safe direction; alwaysAllow is not GUI-writable.
      return second === "disabled" && parts.length === 2;
    case "subagents":
      return parts.length === 3 && (third === "enabled" || third === "model");
    default:
      return false;
  }
}

const GUI_STRING_KEYS = new Set([
  "model",
  "language",
  "locale",
  "outputStyle",
  "reasoningEffort",
  "defaultMode",
  "permissions.defaultMode",
  "advisor.mode",
  "advisor.model",
]);

const GUI_ADVISOR_MODES: Record<string, true> = {
  session: true,
  model: true,
  agent: true,
};

/**
 * Enforce the write policy for one key/value/layer/channel. Throws with a
 * user-visible message on rejection; callers must not write on throw.
 * `undefined` (delete) is allowed for allowlisted keys.
 */
export function assertSettingsWriteAllowed(opts: {
  key: string;
  value: unknown;
  layer: SettingsWriteLayerName;
  channel: SettingsWriteChannel;
}): void {
  const { key, value, layer, channel } = opts;
  if (layer !== "user" && layer !== "project" && layer !== "local") {
    throw new Error(`invalid settings layer: ${String(layer)}`);
  }
  assertSafeSettingsKey(key);
  assertSafeSettingsValue(key, value, {
    rejectPlaintextApiKey: layer !== "user",
  });
  if (layer === "project" && (key === "env" || key.startsWith("env."))) {
    throw new Error(
      "env values may be secrets and must not be written to the project settings layer; use the user or local layer",
    );
  }
  // defaultMode is an enum on every channel (external audit G4): the GUI
  // used to persist arbitrary strings ("AutoBad") because only the
  // bypassPermissions literal was checked. Whole-object `permissions`
  // writes carry the same field and get the same check.
  const modeValue =
    key === "defaultMode" || key === "permissions.defaultMode"
      ? value
      : key === "permissions" && isRecord(value)
        ? value.defaultMode
        : undefined;
  if (modeValue !== undefined && !isSettingsPermissionMode(modeValue)) {
    throw new Error(
      `settings key ${key} has an invalid permission mode: ${JSON.stringify(modeValue)}; ` +
        `expected one of: ${SETTINGS_PERMISSION_MODES.join(", ")}`,
    );
  }
  if (value !== undefined && key === "context.contextWindow") {
    const windowError = contextWindowValueError(value);
    if (windowError) {
      throw new Error(`settings key ${key} ${windowError}`);
    }
  }
  if (
    value !== undefined &&
    key === "context" &&
    isRecord(value) &&
    value.contextWindow !== undefined
  ) {
    const windowError = contextWindowValueError(value.contextWindow);
    if (windowError) {
      throw new Error(`settings key context.contextWindow ${windowError}`);
    }
  }
  if (channel === "gui") {
    if (!isGuiWritableSettingsKey(key, layer)) {
      throw new Error(
        `settings key is not writable from the GUI channel: ${key} (layer: ${layer})`,
      );
    }
    if (value !== undefined) {
      if (GUI_STRING_KEYS.has(key) && typeof value !== "string") {
        throw new Error(`settings key ${key} must be a string`);
      }
      if (
        (key === "defaultMode" || key === "permissions.defaultMode") &&
        typeof value === "string" &&
        // Normalize so case/whitespace variants cannot slip past if a
        // downstream reader ever compares loosely.
        value.trim().toLowerCase() === "bypasspermissions"
      ) {
        throw new Error(
          `settings key ${key} cannot be set to bypassPermissions from the GUI channel; ` +
            "edit the settings file by hand or use a host/CLI flow to opt in explicitly",
        );
      }
      if (
        (key === "userBrief" || key === "codeMode") &&
        typeof value !== "boolean"
      ) {
        throw new Error(`settings key ${key} must be a boolean`);
      }
      if (
        (key.endsWith(".enabled") || key === "team.autoConvoke") &&
        typeof value !== "boolean"
      ) {
        throw new Error(`settings key ${key} must be a boolean`);
      }
      if (key.endsWith(".disabled")) {
        if (
          !Array.isArray(value) ||
          value.some((entry) => typeof entry !== "string")
        ) {
          throw new Error(`settings key ${key} must be an array of strings`);
        }
      }
      if (
        key === "advisor.mode" &&
        typeof value === "string" &&
        !GUI_ADVISOR_MODES[value]
      ) {
        throw new Error(
          `settings key ${key} has an invalid advisor mode: ${JSON.stringify(value)}; ` +
            "expected one of: session, model, agent",
        );
      }
    }
  }
}
