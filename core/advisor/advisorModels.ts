import type { ModelConfig, ModelRole } from "@tnt/config-yaml";

/**
 * The role a model declares to be the one that reviews the work.
 *
 * The advisor is worth having only when a second, different model looks at the
 * work, so the reviewer is a model configured for this role. An operator who
 * wants a stronger reviewer on a weaker session model declares one: the
 * session model keeps the conversation and the reviewer answers in its place.
 */
export const ADVISOR_MODEL_ROLE: ModelRole = "advisor";

/**
 * The configured model that should review the work: the first one that
 * declares the advisor role.
 */
export function findAdvisorModel(
  models: readonly (ModelConfig | null | undefined)[] | undefined,
  role: ModelRole = ADVISOR_MODEL_ROLE,
): ModelConfig | undefined {
  for (const model of models ?? []) {
    if (!model) continue;
    if (model.roles?.includes(role)) return model;
  }
  return undefined;
}

/**
 * Whether two entries are the same model.
 *
 * A model configured for the advisor role that is also the session's own model
 * is not a second opinion, and the review has to say so rather than count as
 * one. The name is the identity an operator gave the entry; the model id is
 * the fallback for an entry that has no name.
 */
export function isSameModel(
  first: ModelConfig | null | undefined,
  second: ModelConfig | null | undefined,
): boolean {
  if (!first || !second) return false;
  const id = (model: ModelConfig) => model.name || model.model;
  return id(first) === id(second);
}
