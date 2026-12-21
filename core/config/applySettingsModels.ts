import type { ModelRole } from "@tnt/config-yaml";

import type { IDE, ILLMLogger, TntConfig } from "../index.js";
import { mergeSettingsModelsIntoConfig } from "../settings/settingsModels.js";
import { getTntGlobalPath } from "../util/paths.js";
import { getCleanUriPath } from "../util/uri.js";

import { llmsFromModelConfig } from "./yaml/models.js";

/**
 * Settings models in the editor runtime: a model added on the settings
 * page (or written into settings.json by hand, or selected in the CLI)
 * joins `modelsByRole` here, so the picker offers it, selection persists
 * by title like any config model, and a turn runs on the resolved key.
 * Applied once in doLoadConfig, after either config loader, so the YAML
 * and legacy JSON paths behave identically. Settings entries win by
 * title over config-file entries, matching the CLI merge.
 */

const DEFAULT_MODEL_ROLES: ModelRole[] = ["chat", "summarize", "apply", "edit"];

export interface ApplySettingsModelsResult {
  warnings: string[];
  /** settings.model: the cross-surface default chat model, when set. */
  defaultModelName?: string;
}

export async function applySettingsModelsToConfig(
  config: TntConfig,
  options: {
    ide: IDE;
    uniqueId: string;
    llmLogger: ILLMLogger;
    /** Test seam; defaults to the global config directory. */
    globalDir?: string;
  },
): Promise<ApplySettingsModelsResult> {
  let cwd: string | undefined;
  try {
    const dirs = await options.ide.getWorkspaceDirs();
    cwd = dirs[0] ? getCleanUriPath(dirs[0]) : undefined;
  } catch {
    cwd = undefined;
  }

  const merged = await mergeSettingsModelsIntoConfig(
    { name: "settings", models: [] } as never,
    { globalDir: options.globalDir ?? getTntGlobalPath(), cwd },
  );
  const warnings = [...merged.warnings];

  for (const model of merged.config.models ?? []) {
    if (!model) continue;
    const roles = (model.roles ?? DEFAULT_MODEL_ROLES) as ModelRole[];
    try {
      const llms = await llmsFromModelConfig({
        model: { ...model, roles },
        uniqueId: options.uniqueId,
        llmLogger: options.llmLogger,
        config,
      });
      if (llms.length === 0 && model.provider !== "transformers.js") {
        warnings.push(
          `Settings model "${model.name}" uses unknown provider "${model.provider}" and cannot run.`,
        );
        continue;
      }
      // Settings win by title: drop same-title config models from every
      // role before inserting, so the picker never shows a shadow pair.
      for (const roleModels of Object.values(config.modelsByRole)) {
        if (!Array.isArray(roleModels)) continue;
        for (let i = roleModels.length - 1; i >= 0; i--) {
          if (roleModels[i]?.title === model.name) {
            roleModels.splice(i, 1);
          }
        }
      }
      for (const role of roles) {
        const roleModels = config.modelsByRole[role];
        if (!Array.isArray(roleModels)) continue;
        if (role === "embed" && model.provider === "transformers.js") {
          const { default: TransformersJsEmbeddingsProvider } =
            await import("../llm/llms/TransformersJsEmbeddingsProvider");
          roleModels.push(
            new TransformersJsEmbeddingsProvider({ title: model.name }),
          );
        } else {
          roleModels.push(...llms);
        }
      }
    } catch (error) {
      warnings.push(
        `Failed to load settings model "${model.name}": ${
          error instanceof Error ? error.message : String(error)
        }`,
      );
    }
  }

  return { warnings, defaultModelName: merged.defaultModelName };
}
