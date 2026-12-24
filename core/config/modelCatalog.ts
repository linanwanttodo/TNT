import type { ModelDescription, ILLM } from "../index.js";
import { serializePromptTemplates } from "./util.js";

/**
 * The configured model catalog shared by every surface. One LLM may sit in
 * several role buckets; the catalog keeps each instance once and carries the
 * union of its roles, so a model the CLI configured is listed in the editor
 * whatever roles it declared.
 */

export function llmToSerializedModelDescription(llm: ILLM): ModelDescription {
  return {
    provider: llm.providerName,
    underlyingProviderName: llm.underlyingProviderName,
    model: llm.model,
    title: llm.title ?? llm.model,
    // A settings-sourced model's resolved key ($secret, $env, or
    // plaintext) never enters the webview; hasApiKey carries the
    // only fact the picker needs. Config-file models keep the
    // historical serialization.
    apiKey: llm.sourceFile === "settings.json" ? "" : llm.apiKey,
    hasApiKey: !!llm.apiKey,
    apiBase: llm.apiBase,
    contextLength: llm.contextLength,
    template: llm.template,
    completionOptions: llm.completionOptions,
    baseAgentSystemMessage: llm.baseAgentSystemMessage,
    basePlanSystemMessage: llm.basePlanSystemMessage,
    baseChatSystemMessage: llm.baseChatSystemMessage,
    requestOptions: llm.requestOptions,
    promptTemplates: serializePromptTemplates(llm.promptTemplates),
    capabilities: llm.capabilities,
    roles: llm.roles,
    configurationStatus: llm.getConfigurationStatus(),
    apiKeyLocation: llm.apiKeyLocation,
    envSecretLocations: llm.envSecretLocations,
    sourceFile: llm.sourceFile,
    isFromAutoDetect: llm.isFromAutoDetect,
    toolOverrides: llm.toolOverrides,
  };
}

export function dedupeRoleModels(
  modelsByRole: Readonly<Partial<Record<string, readonly ILLM[]>>>,
): ILLM[] {
  const seen = new Set<ILLM>();
  const models: ILLM[] = [];
  for (const roleModels of Object.values(modelsByRole)) {
    for (const llm of roleModels ?? []) {
      if (seen.has(llm)) continue;
      seen.add(llm);
      models.push(llm);
    }
  }
  return models;
}

/** Serialized catalog for the webview: each model once, no secrets. */
export function serializedModelCatalog(
  modelsByRole: Readonly<Partial<Record<string, readonly ILLM[]>>>,
): ModelDescription[] {
  return dedupeRoleModels(modelsByRole).map(llmToSerializedModelDescription);
}

/**
 * Host-side catalog with the live objects' fields (keys included) for
 * role-scoped engine calls; the same dedupe and shape as the webview list.
 */
export function configuredModelDescriptions(
  modelsByRole: Readonly<Partial<Record<string, readonly ILLM[]>>>,
): ModelDescription[] {
  return dedupeRoleModels(modelsByRole).map((llm) => ({
    title: llm.title ?? llm.model,
    provider: llm.providerName,
    underlyingProviderName: llm.underlyingProviderName,
    model: llm.model,
    apiKey: llm.apiKey,
    apiBase: llm.apiBase,
    roles: llm.roles,
    contextLength: llm.knownContextLength,
    completionOptions: llm.completionOptions,
    requestOptions: llm.requestOptions,
    baseAgentSystemMessage: llm.baseAgentSystemMessage,
    basePlanSystemMessage: llm.basePlanSystemMessage,
    baseChatSystemMessage: llm.baseChatSystemMessage,
  }));
}
