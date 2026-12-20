import {
  clampFimHostSettings,
  FimHostSettings,
  FimIdeSettings,
} from "core/autocomplete/fimSettings";
import { EXTENSION_NAME } from "core/util/constants";
import * as vscode from "vscode";

/**
 * 编辑器设置与补全引擎之间的桥：
 * - tnt.enableTabAutocomplete  启用开关
 * - tnt.models.fim             指定补全模型 title，空 = 跟随 autocomplete 角色
 * - tnt.fim.debounceDelayMs / maxPromptTokens / prefixPercentage
 *   数值设置，null/未填 = 沿用配置文件，模型自身选项优先级更高
 *   （完整优先级见 core/autocomplete/fimSettings.ts）。
 */

function fimConfiguration(): vscode.WorkspaceConfiguration {
  return vscode.workspace.getConfiguration(EXTENSION_NAME);
}

export function readFimIdeSettings(): FimIdeSettings {
  const config = fimConfiguration();
  const clamped = clampFimHostSettings({
    modelTitle: config.get<string>("models.fim", ""),
    debounceDelayMs: config.get<number | null>("fim.debounceDelayMs", null),
    maxPromptTokens: config.get<number | null>("fim.maxPromptTokens", null),
    prefixPercentage: config.get<number | null>("fim.prefixPercentage", null),
  });
  return {
    enabled: config.get<boolean>("enableTabAutocomplete", true),
    modelTitle: clamped.modelTitle ?? "",
    debounceDelayMs: clamped.debounceDelayMs ?? null,
    maxPromptTokens: clamped.maxPromptTokens ?? null,
    prefixPercentage: clamped.prefixPercentage ?? null,
  };
}

/** 传给 core CompletionProvider 的宿主设置（未填项不出现，不覆盖下层）。 */
export function getFimHostSettings(): FimHostSettings {
  const settings = readFimIdeSettings();
  return {
    modelTitle: settings.modelTitle,
    debounceDelayMs: settings.debounceDelayMs,
    maxPromptTokens: settings.maxPromptTokens,
    prefixPercentage: settings.prefixPercentage,
  };
}

/**
 * 写入补全设置到用户级配置，返回写入后实际生效的值（已 clamp）。
 * 数值传 null 表示清除该项、恢复沿用配置文件。
 */
export async function updateFimIdeSettings(
  patch: Partial<FimIdeSettings>,
): Promise<FimIdeSettings> {
  const config = fimConfiguration();
  const target = vscode.ConfigurationTarget.Global;
  const clamped = clampFimHostSettings({
    modelTitle: patch.modelTitle,
    debounceDelayMs: patch.debounceDelayMs,
    maxPromptTokens: patch.maxPromptTokens,
    prefixPercentage: patch.prefixPercentage,
  });

  if (typeof patch.enabled === "boolean") {
    await config.update("enableTabAutocomplete", patch.enabled, target);
  }
  if (typeof patch.modelTitle === "string") {
    await config.update("models.fim", clamped.modelTitle ?? "", target);
  }
  if ("debounceDelayMs" in patch) {
    await config.update("fim.debounceDelayMs", clamped.debounceDelayMs, target);
  }
  if ("maxPromptTokens" in patch) {
    await config.update("fim.maxPromptTokens", clamped.maxPromptTokens, target);
  }
  if ("prefixPercentage" in patch) {
    await config.update(
      "fim.prefixPercentage",
      clamped.prefixPercentage,
      target,
    );
  }
  return readFimIdeSettings();
}
