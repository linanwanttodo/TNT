import type { ModelConfig } from "@tnt/config-yaml";
import type { BaseLlmApi } from "@tnt/openai-adapters";

import { ModelService } from "./ModelService.js";
import type { ModelServiceState } from "./types.js";

/**
 * Roles that may run on a different model than the main loop.
 *
 * Summaries, titles, the auto-mode classifier and delegated work are each a
 * deliberate routing choice: an operator can point them at a cheaper model
 * while the conversation keeps the strong one. An unconfigured role changes
 * nothing, and a role that resolves to the caller's own model is not a second
 * route - it would only rebuild the same client.
 */
export type RoutableRole = "summarize" | "title" | "classify" | "subagent";

export interface RoleModel {
  model: ModelConfig;
  llmApi: BaseLlmApi;
}

export function resolveRoleModel(
  role: RoutableRole,
  fallback: RoleModel,
  getModelState: () => ModelServiceState | null | undefined,
): RoleModel {
  let match: ReturnType<typeof ModelService.findModelByRole> = null;
  try {
    match = ModelService.findModelByRole(
      getModelState() as ModelServiceState,
      role,
    );
  } catch {
    return fallback;
  }
  if (!match?.model || !match.llmApi) return fallback;
  const marked = match.model.name ?? match.model.model;
  const current = fallback.model.name ?? fallback.model.model;
  if (marked === current) return fallback;
  return { model: match.model, llmApi: match.llmApi };
}
