/**
 * Static list of built-in tool names, shared by every host.
 *
 * It stays a list of strings rather than a re-export of the tool table because
 * the permission layer reads it without loading the tools: in the CLI the
 * import chain would run allBuiltIns -> runTerminalCommand -> services/index ->
 * ToolPermissionService and close a cycle on itself.
 *
 * When adding a new built-in tool, update both this list and the host registry
 * (the CLI's `tools/allBuiltIns.ts`).
 */
export const BUILT_IN_TOOL_NAMES = [
  "ApplyPatch",
  "Archive",
  "AskQuestion",
  "Advisor",
  "AstSearch",
  "Browser",
  "CallHierarchy",
  "Completion",
  "Computer",
  "Debug",
  "Definition",
  "Delete",
  "Diagnostics",
  "DocumentSymbol",
  "Edit",
  "Exit",
  "Fetch",
  "FindSymbol",
  "GenerateImage",
  "Hover",
  "ImportGraph",
  "List",
  "MultiEdit",
  "NotebookEdit",
  "Read",
  "References",
  "ReportFailure",
  "Bash",
  "Search",
  "CodebaseSearch",
  "Status",
  "Todo",
  "ToolSearch",
  "Subagent",
  "ListSubagents",
  "TaskCreate",
  "TaskGet",
  "TaskList",
  "TaskUpdate",
  "TaskOutput",
  "TaskStop",
  "SendMessage",
  "AssignTeamModel",
  "SummonTeam",
  "Peer",
  "Skills",
  "Sqlite",
  "UploadArtifact",
  "Diff",
  "Checklist",
  "Write",
  "WebSearch",
  "Workflow",
  "Code",
  // The four the request assembles from `src/tools/index.tsx`; they were outside
  // this sweep until 2026-10-20, which left them ungoverned by default-deny.
  "CheckBackgroundJob",
  "EnterPlanMode",
  "ExitPlanMode",
  "UpdatePlan",
  "Glob",
] as const;
