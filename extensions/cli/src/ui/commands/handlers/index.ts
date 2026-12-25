import { t } from "core/i18n/index.js";

import { handleInit } from "../../../commands/init.js";
import { handleInfoSlashCommand } from "../../../startup/infoScreen.js";
import type { CommandHandler } from "../types.js";

import { handleBrief } from "./brief.js";
import { handleCheckpoint } from "./checkpoint.js";
import { handleIndex } from "./codebaseIndex.js";
import { handleConfig } from "./config.js";
import { handleCost } from "./cost.js";
import { handleDebug } from "./debug.js";
import { handleDiagnostics } from "./diagnostics.js";
import { handleHelp } from "./help.js";
import { handleIdeCommand } from "./ide.js";
import { handleLanguage } from "./language.js";
import { handleLoop } from "./loop.js";
import { handleLsp } from "./lsp.js";
import {
  handleAgents,
  handleContext,
  handleHooks,
  handleMemory,
  handlePermissions,
} from "./management.js";
import { handleMcp } from "./mcp.js";
import { handleMeeting } from "./meeting.js";
import { handleJobs, handleTodos } from "./misc.js";
import { handleOutputStyle } from "./outputStyle.js";
import { handlePeerCommand } from "./peer.js";
import { handlePlan } from "./plan.js";
import { handlePlugins } from "./plugins.js";
import { handleProfile } from "./profile.js";
import {
  handleBackToParent,
  handleFork,
  handleGoal,
  handleSessions,
  handleSubagents,
  handleTitle,
  handleTree,
} from "./sessions.js";
import { handleExport, handleImport } from "./sessionTransfer.js";
import { handleImportSkill, handleSkills } from "./skills.js";
import { handleSsh } from "./ssh.js";
import { handleTaskBoard } from "./taskBoard.js";
import { handleThink } from "./think.js";
import { handleUsage } from "./usage.js";
import { handleVim } from "./vim.js";
import { handleWorkflow, handleWorkflows } from "./workflow.js";
import { handleWorktree } from "./worktree.js";

/**
 * Built-in commands that run in-process. Commands contributed by prompts,
 * rules, skills and plugins are resolved by name in the dispatcher instead.
 */
export function createCommandHandlers(): Record<string, CommandHandler> {
  return {
    help: handleHelp,
    clear: () => {
      return { clear: true, output: t("session.cleared") };
    },
    exit: () => {
      return { exit: true, output: t("session.goodbye") };
    },
    info: handleInfoSlashCommand,
    model: () => ({ openModelSelector: true }),
    brief: (args) => handleBrief(args),
    think: (args) => handleThink(args),
    vim: (args) => handleVim(args),
    debug: () => handleDebug(),
    theme: () => ({ openThemeSelector: true }),
    config: (args) => handleConfig(args),
    compact: () => {
      return { compact: true };
    },
    checkpoint: handleCheckpoint,
    mcp: (args) => handleMcp(args),
    resume: () => {
      return { openSessionSelector: true };
    },
    fork: handleFork,
    tree: handleTree,
    title: handleTitle,
    rename: handleTitle,
    goal: handleGoal,
    plugins: handlePlugins,
    worktree: handleWorktree,
    "output-style": handleOutputStyle,
    meeting: handleMeeting,
    peer: (args) => handlePeerCommand(args),
    loop: handleLoop,
    ide: (args) => handleIdeCommand(args),
    lsp: (args) => handleLsp(args),
    profile: handleProfile,
    plan: (args) => handlePlan(args),
    diagnostics: (args) => handleDiagnostics(args),
    index: (args) => handleIndex(args),
    init: (args, assistant) => {
      return handleInit(args, assistant);
    },
    update: () => {
      return { openUpdateSelector: true };
    },
    jobs: handleJobs,
    tasks: handleTaskBoard,
    cost: handleCost,
    usage: handleUsage,
    ssh: (args) => handleSsh(args),
    todos: handleTodos,
    skills: (args) => handleSkills(args),
    "import-skill": (args) => handleImportSkill(args),
    sessions: handleSessions,
    subagents: handleSubagents,
    workflow: (args) => handleWorkflow(args),
    workflows: () => handleWorkflows(),
    back: handleBackToParent,
    parent: handleBackToParent,
    export: handleExport,
    import: handleImport,
    language: handleLanguage,
    context: (args) => handleContext(args),
    permissions: (args) => handlePermissions(args),
    memory: (args) => handleMemory(args),
    hooks: (args) => handleHooks(args),
    agents: (args) => handleAgents(args),
  };
}
