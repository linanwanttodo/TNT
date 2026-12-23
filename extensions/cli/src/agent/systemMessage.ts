import * as fs from "fs";
import * as path from "path";

import {
  defaultEnvironmentSection,
  buildSystemMessageSections as assembleSystemMessageSections,
  basePromptText,
  constructSystemMessage as assembleSystemMessage,
  RULES_PREAMBLE,
  type RuleSource,
  type SystemMessageSection,
} from "core/prompt/systemMessage.js";
import { loadInstructionFile } from "core/prompt/instructionIncludes.js";
import { collectSharedRuleSources } from "core/prompt/ruleSources.js";
import type { PromptProfile } from "core/prompt/promptProfiles.js";

import { env } from "../config/env.js";
import { processRule } from "../config/hubLoader.js";
import type { OutputFormat } from "../config/outputFormat.js";
import {
  readSettingsBoolean,
  readSettingsString,
} from "../config/settingsFiles.js";
import { t } from "../i18n/index.js";
import { PermissionMode } from "../permissions/types.js";
import {
  loadAllPlugins,
  selectForcedOutputStyle,
  type PluginOutputStyle,
} from "../plugins/loader.js";
import {
  getSessionActiveTeam,
  getSessionGoal,
  getSessionOutputStyle,
} from "../session/index.js";
import { getTeam } from "../team/loader.js";
import { logger } from "../utils/logger.js";
import { isMemoryEnabled } from "../utils/memoryState.js";
import { findRtkBinary, RTK_GUIDANCE } from "../utils/rtk.js";
import { workspaceRoot as currentWorkspaceRoot } from "../utils/workspaceScope.js";

import {
  getConfigYamlRules,
  loadMarkdownRulesWithMetadata,
  managedRulesDir,
} from "./markdownRules.js";

export function environmentSection(): string {
  return defaultEnvironmentSection(currentWorkspaceRoot());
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

function memoryLayers(): RuleSource[] {
  const layers: RuleSource[] = [];
  if (!isMemoryEnabled()) return layers;
  const globalMemory = path.join(env.continueHome, "TNT.md");
  if (fs.existsSync(globalMemory)) {
    layers.push({
      id: "userRules:memory:global",
      text: `Global memory from TNT.md:\n${loadInstructionFile(globalMemory)}`,
    });
  }
  const projectMemory = path.join(currentWorkspaceRoot(), ".tnt", "TNT.md");
  if (fs.existsSync(projectMemory)) {
    layers.push({
      id: "userRules:memory:project",
      text: `Project memory from TNT.md:\n${loadInstructionFile(projectMemory)}`,
    });
  }
  return layers;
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
    leadingSources: memoryLayers(),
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
    ruleSources: await collectRuleMaterial(additionalRules),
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
    ruleSources: await collectRuleMaterial(additionalRules),
  });
}
