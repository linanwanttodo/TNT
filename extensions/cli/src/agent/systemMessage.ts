import { t } from "core/i18n/index.js";
import {
  loadAllPlugins,
  selectForcedOutputStyle,
  type PluginOutputStyle,
} from "core/plugins/loader.js";
import type { PromptProfile } from "core/prompt/promptProfiles.js";
import { collectSharedRuleSources } from "core/prompt/ruleSources.js";
import {
  defaultEnvironmentSection,
  buildSystemMessageSections as assembleSystemMessageSections,
  basePromptText,
  constructSystemMessage as assembleSystemMessage,
  type RuleSource,
  type SystemMessageSection,
} from "core/prompt/systemMessage.js";
import {
  readSettingsBoolean,
  readSettingsString,
} from "core/settings/settingsFiles.js";
import { env } from "core/util/env.js";
import { logger } from "core/util/log.js";
import { workspaceRoot as currentWorkspaceRoot } from "core/util/workspaceScope.js";

import { processRule } from "../config/hubLoader.js";
import type { OutputFormat } from "../config/outputFormat.js";
import { PermissionMode } from "../permissions/types.js";
import { serviceContainer } from "../services/ServiceContainer.js";
import { SERVICE_NAMES, type ModelServiceState } from "../services/types.js";
import {
  getSessionActiveTeam,
  getSessionGoal,
  getSessionOutputStyle,
} from "../session/index.js";
import { getTeam } from "../team/loader.js";
import {
  isMemoryEnabled,
  isMemoryRecallEnabled,
  memoryMaxRecall,
} from "../utils/memoryState.js";
import { findRtkBinary, RTK_GUIDANCE } from "../utils/rtk.js";

import {
  getConfigYamlRules,
  loadMarkdownRulesWithMetadata,
} from "./markdownRules.js";
import { memoryRuleSources } from "./memorySections.js";

/**
 * The model answering in this session, as the service container holds it. A
 * surface that never initialized the model service (tests, the first prompt of
 * a hosted run) has no answer here and the environment block omits the line.
 */
function activeModelIdentity(): { model?: string; provider?: string } {
  try {
    if (
      typeof serviceContainer.has !== "function" ||
      !serviceContainer.has(SERVICE_NAMES.MODEL)
    ) {
      return {};
    }
    const model = serviceContainer.getSync<ModelServiceState>(
      SERVICE_NAMES.MODEL,
    ).value?.model;
    if (!model) return {};
    return { model: model.model, provider: model.provider };
  } catch {
    return {};
  }
}

export function environmentSection(): string {
  return defaultEnvironmentSection(
    currentWorkspaceRoot(),
    activeModelIdentity(),
  );
}

function selectOutputStyle(
  styles: readonly PluginOutputStyle[],
): PluginOutputStyle | undefined {
  for (const candidate of [
    { name: getSessionOutputStyle(), source: "session" },
    { name: readSettingsString("outputStyle"), source: "settings" },
  ]) {
    if (!candidate.name) continue;
    const match = styles.find((style) => style.name === candidate.name);
    if (match) return match;
    logger.warn(
      `Output style ${candidate.name} from ${candidate.source} is not installed; trying the next source`,
    );
  }
  return selectForcedOutputStyle(styles);
}

export {
  buildOutputStyleSection,
  SYSTEM_SECTION_MARKERS,
  describeSystemMessageChange,
  describeSystemMessageTextChange,
  joinSystemMessageSections,
  splitSystemMessageBySections,
  formatGitStatus,
  RULES_PREAMBLE,
  SECTION_REGISTRY,
} from "core/prompt/systemMessage.js";
export type {
  SystemMessageSection,
  RuleSource,
} from "core/prompt/systemMessage.js";
export {
  getConfigYamlRules,
  loadMarkdownRulesWithMetadata,
  managedRulesDir,
} from "./markdownRules.js";

function memoryLayers(profile?: PromptProfile): RuleSource[] {
  if (!isMemoryEnabled()) return [];
  return memoryRuleSources({
    cwd: currentWorkspaceRoot(),
    home: env.continueHome,
    activeTeam: getSessionActiveTeam(),
    goal: getSessionGoal(),
    profile,
    recall: isMemoryRecallEnabled(),
    maxRecall: memoryMaxRecall(),
  });
}

function activeTeamLeadBlock(): string | undefined {
  const activeTeamName = getSessionActiveTeam();
  const activeTeam = activeTeamName
    ? getTeam(activeTeamName, currentWorkspaceRoot())
    : undefined;
  if (!activeTeam) return undefined;
  return `<context name="team-reception" source="${activeTeam.name}">\n${t(
    "agent.receptionistDiscipline",
    { team: activeTeam.name },
  )}\n</context>`;
}

function goalAlignmentBlock(): string | undefined {
  const goal = getSessionGoal();
  if (!goal) return undefined;
  return `<context name="goal-align">\n${t("agent.goalAlignmentLine", {
    goal: goal.trim(),
  })}\n</context>`;
}

function autoConvokeBlock(): string | undefined {
  if (readSettingsBoolean("team.autoConvoke") !== true) return undefined;
  return `<context name="team-convoke">\n${t("agent.autoConvoke")}\n</context>`;
}

async function collectRuleMaterial(
  additionalRules?: string[],
  profile?: PromptProfile,
): Promise<RuleSource[]> {
  const trailing: RuleSource[] = [];
  const goalBlock = goalAlignmentBlock();
  if (goalBlock) trailing.push({ id: "userRules:goal", text: goalBlock });
  const convokeBlock = autoConvokeBlock();
  if (convokeBlock) {
    trailing.push({ id: "userRules:convoke", text: convokeBlock });
  }
  const teamLeadBlock = activeTeamLeadBlock();
  if (teamLeadBlock) {
    trailing.push({ id: "userRules:team", text: teamLeadBlock });
  }

  return collectSharedRuleSources({
    cwd: currentWorkspaceRoot(),
    leadingSources: memoryLayers(profile),
    trailingSources: trailing,
    additionalRules,
    processRule,
    configYamlRules: getConfigYamlRules,
    markdownRules: loadMarkdownRulesWithMetadata,
    rtkGuidance: findRtkBinary() ? RTK_GUIDANCE : null,
  });
}

export async function buildSystemMessageSections(
  mode: PermissionMode,
  additionalRules?: string[],
  format?: OutputFormat,
  headless?: boolean,
  profile?: PromptProfile,
): Promise<SystemMessageSection[]> {
  return assembleSystemMessageSections({
    mode,
    format,
    headless,
    profile,
    baseText: basePromptText(isMemoryEnabled()),
    environmentText: environmentSection(),
    outputStyle: selectOutputStyle(loadAllPlugins().outputStyles),
    ruleSources: await collectRuleMaterial(additionalRules, profile),
  });
}

export async function constructSystemMessage(
  mode: PermissionMode,
  additionalRules?: string[],
  format?: OutputFormat,
  headless?: boolean,
  profile?: PromptProfile,
): Promise<string> {
  return assembleSystemMessage({
    mode,
    format,
    headless,
    profile,
    baseText: basePromptText(isMemoryEnabled()),
    environmentText: environmentSection(),
    outputStyle: selectOutputStyle(loadAllPlugins().outputStyles),
    ruleSources: await collectRuleMaterial(additionalRules, profile),
  });
}
