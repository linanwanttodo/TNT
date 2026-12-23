import type { ModelConfig } from "@tnt/config-yaml";

import { findAdvisorModel, isSameModel } from "./advisorModels.js";

/**
 * How the advisor picks the model that reviews the work.
 *
 * - `session`: the model doing the work reviews it.
 * - `model`: a model named in settings reviews it.
 * - `agent`: the model doing the work may name the reviewer per call.
 */
export type AdvisorMode = "session" | "model" | "agent";

export const ADVISOR_MODES: readonly AdvisorMode[] = [
  "session",
  "model",
  "agent",
];

export function isAdvisorMode(value: unknown): value is AdvisorMode {
  return (
    typeof value === "string" &&
    (ADVISOR_MODES as readonly string[]).includes(value)
  );
}

/** The advisor section of unified settings. */
export interface AdvisorSettings {
  mode?: AdvisorMode;
  /** The configured model that reviews, when the mode names one. */
  model?: string;
  [key: string]: unknown;
}

/** Where the reviewer came from. */
export type AdvisorSelectionSource =
  "session" | "configured-role" | "explicit" | "agent-picked";

/** Why a requested model was not used. */
export type AdvisorSelectionFallback = "model-missing" | "agent-model-missing";

export interface AdvisorSelection {
  model: ModelConfig;
  source: AdvisorSelectionSource;
  /** Whether the reviewer is a different model than the session's own. */
  separate: boolean;
  fallback?: AdvisorSelectionFallback;
  /** The model name the caller asked for, when it asked for one. */
  requested?: string;
}

export interface AdvisorSelectionInput {
  sessionModel?: ModelConfig | null;
  /** Every model the session can run, with the roles it declares. */
  configuredModels?: readonly (ModelConfig | null | undefined)[] | null;
  settings?: AdvisorSettings | null;
  /**
   * The reviewer the model doing the work named for this call. Read only in
   * the `agent` mode; the mode itself may stay unset.
   */
  agentModel?: string | null;
}

function normalized(value: string | null | undefined): string {
  return typeof value === "string" ? value.trim().toLowerCase() : "";
}

/**
 * The configured model an operator named, by the entry's name first and by
 * its model id second. The name is what the settings table shows; the model
 * id lets a caller name a model the table only knows by id.
 */
export function findConfiguredModel(
  models: readonly (ModelConfig | null | undefined)[] | null | undefined,
  name: string | null | undefined,
): ModelConfig | undefined {
  const wanted = normalized(name);
  if (!wanted) return undefined;
  const entries = (models ?? []).filter(
    (entry): entry is ModelConfig => !!entry,
  );
  return (
    entries.find((entry) => normalized(entry.name) === wanted) ??
    entries.find((entry) => normalized(entry.model) === wanted)
  );
}

/**
 * The configured models a reviewer may be picked from, in configured order.
 * A model without a name is listed by its model id; repeats appear once.
 */
export function configuredReviewerNames(
  models: readonly (ModelConfig | null | undefined)[] | null | undefined,
): string[] {
  const names: string[] = [];
  for (const entry of models ?? []) {
    const name = entry && (entry.name || entry.model);
    if (name && !names.includes(name)) names.push(name);
  }
  return names;
}

/**
 * The model that should review this session's work, and where it came from.
 *
 * With no mode set the long-standing rule stands: a model declaring the
 * advisor role reviews, otherwise the session reviews itself. The modes then
 * refine it - `session` always self-reviews, `model` names the reviewer,
 * `agent` lets the model doing the work name one per call. A named model that
 * is not configured falls back to the session model and says so rather than
 * failing the review.
 */
export function selectAdvisorModel(
  input: AdvisorSelectionInput,
): AdvisorSelection | null {
  const session = input.sessionModel ?? undefined;
  const models = input.configuredModels ?? [];
  const mode = input.settings?.mode;

  const pick = (
    model: ModelConfig,
    source: AdvisorSelectionSource,
    fallback?: AdvisorSelectionFallback,
    requested?: string,
  ): AdvisorSelection => ({
    model,
    source,
    separate: !session || !isSameModel(model, session),
    ...(fallback ? { fallback } : {}),
    ...(requested ? { requested } : {}),
  });

  const sessionPick = (
    source: AdvisorSelectionSource,
    fallback?: AdvisorSelectionFallback,
    requested?: string,
  ): AdvisorSelection | null =>
    session ? pick(session, source, fallback, requested) : null;

  if (mode === "session") {
    return sessionPick("session");
  }

  if (mode === "model") {
    const requested = input.settings?.model?.trim();
    const configured = findConfiguredModel(models, requested);
    if (configured) return pick(configured, "explicit", undefined, requested);
    return sessionPick("session", "model-missing", requested);
  }

  if (mode === "agent") {
    const requested = input.agentModel?.trim();
    if (requested) {
      const chosen = findConfiguredModel(models, requested);
      if (chosen) return pick(chosen, "agent-picked", undefined, requested);
      return sessionPick("session", "agent-model-missing", requested);
    }
    // A call that names no reviewer keeps the default choice.
  }

  const roleModel = findAdvisorModel(models);
  if (roleModel) return pick(roleModel, "configured-role");
  return sessionPick("session");
}
