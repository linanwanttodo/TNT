import { browserTool } from "core/tools/browser.js";
import { codebaseSearchTool } from "core/tools/codebaseSearch.js";
import { computerTool } from "core/tools/computer.js";
import { debugTool } from "core/tools/debug.js";
import { fetchTool } from "core/tools/fetch.js";
import { importGraphTool } from "core/tools/importGraph.js";
import { listFilesTool } from "core/tools/listFiles.js";
import { readFileTool } from "core/tools/readFile.js";
import { viewDiffTool } from "core/tools/viewDiff.js";
import { webSearchTool } from "core/tools/webSearch.js";
import { writeChecklistTool } from "core/tools/writeChecklist.js";

import {
  ASSIGN_TEAM_MODEL_TOOL_META,
  LIST_SUBAGENTS_TOOL_META,
  SEND_MESSAGE_TOOL_META,
  SUBAGENT_TOOL_META,
  SUMMON_TEAM_TOOL_META,
  TASK_OUTPUT_TOOL_META,
  TASK_STOP_TOOL_META,
} from "../subagent/index.js";

import { advisorTool } from "./advisor.js";
import { applyPatchTool } from "./applyPatch.js";
import { askQuestionTool } from "./askQuestion.js";
import { astSearchTool } from "./astSearch.js";
import { callHierarchyTool } from "./callHierarchy.js";
import { checkBackgroundJobTool } from "./checkBackgroundJob.js";
import { codeTool } from "./codeMode.js";
import { completionTool } from "./completion.js";
import { definitionTool } from "./definition.js";
import { deleteFileTool } from "./deleteFile.js";
import { diagnosticsTool } from "./diagnostics.js";
import { documentSymbolTool } from "./documentSymbol.js";
import { editTool } from "./edit.js";
import { exitTool } from "./exit.js";
import { findSymbolTool } from "./findSymbol.js";
import { globFilesTool } from "./globFiles.js";
import { hoverTool } from "./hover.js";
import { multiEditTool } from "./multiEdit.js";
import { notebookEditTool } from "./notebookEdit.js";
import { PEER_TOOL_META } from "./peerMeta.js";
import { enterPlanModeTool, exitPlanModeTool } from "./planMode.js";
import { referencesTool } from "./references.js";
import { reportFailureTool } from "./reportFailure.js";
import { runTerminalCommandTool } from "./runTerminalCommand.js";
import { searchCodeTool } from "./searchCode.js";
import { toolSearchTool } from "./selection/search.js";
import { SKILLS_TOOL_META } from "./skills.js";
import { statusTool } from "./status.js";
import {
  TASK_CREATE_TOOL_META,
  TASK_GET_TOOL_META,
  TASK_LIST_TOOL_META,
  TASK_UPDATE_TOOL_META,
} from "./teamTaskMeta.js";
import { todoTool } from "./todo.js";
import { uploadArtifactTool } from "./uploadArtifact.js";
import { WORKFLOW_TOOL_META } from "./workflow.js";
import { writeFileTool } from "./writeFile.js";

// putting in here for circular import issue
export const ALL_BUILT_IN_TOOLS = [
  advisorTool,
  applyPatchTool,
  askQuestionTool,
  astSearchTool,
  browserTool,
  callHierarchyTool,
  checkBackgroundJobTool,
  codebaseSearchTool,
  completionTool,
  computerTool,
  debugTool,
  definitionTool,
  deleteFileTool,
  diagnosticsTool,
  documentSymbolTool,
  editTool,
  exitTool,
  fetchTool,
  findSymbolTool,
  globFilesTool,
  enterPlanModeTool,
  exitPlanModeTool,
  hoverTool,
  importGraphTool,
  listFilesTool,
  multiEditTool,
  notebookEditTool,
  readFileTool,
  referencesTool,
  reportFailureTool,
  runTerminalCommandTool,
  searchCodeTool,
  statusTool,
  todoTool,
  toolSearchTool,
  SUBAGENT_TOOL_META,
  LIST_SUBAGENTS_TOOL_META,
  ASSIGN_TEAM_MODEL_TOOL_META,
  SUMMON_TEAM_TOOL_META,
  PEER_TOOL_META,
  TASK_OUTPUT_TOOL_META,
  TASK_STOP_TOOL_META,
  TASK_CREATE_TOOL_META,
  TASK_GET_TOOL_META,
  TASK_LIST_TOOL_META,
  TASK_UPDATE_TOOL_META,
  SEND_MESSAGE_TOOL_META,
  SKILLS_TOOL_META,
  uploadArtifactTool,
  viewDiffTool,
  webSearchTool,
  WORKFLOW_TOOL_META,
  codeTool,
  writeChecklistTool,
  writeFileTool,
];
