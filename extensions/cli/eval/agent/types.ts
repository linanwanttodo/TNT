/** One assistant turn the scripted model plays. */
export interface ScriptedTurn {
  /** Text the assistant says, when the turn is not only tool calls. */
  text?: string;
  toolCalls?: ScriptedToolCall[];
}

export interface ScriptedToolCall {
  name: string;
  arguments: Record<string, unknown>;
}

/** What a file must look like after the run. */
export interface FileExpectation {
  contains?: string[];
  notContains?: string[];
  equals?: string;
}

/** One call the engine has to make, in the order the script asks for it. */
export interface ToolCallExpectation {
  name: string;
  /** The arguments (a subset is enough) the engine must send with it. */
  arguments?: Record<string, unknown>;
  /** Text the tool result must carry - proof the call actually ran. */
  resultContains?: string;
  /** Text the tool result must not carry - proof a filter or boundary held. */
  resultNotContains?: string;
}

export interface TaskExpectations {
  exitCode?: number;
  stdoutContains?: string[];
  stdoutNotContains?: string[];
  stderrContains?: string[];
  /** How many model turns the script expects; catches a loop that stopped early. */
  mainRequests?: number;
  files?: Record<string, FileExpectation>;
  absentFiles?: string[];
  toolCalls?: ToolCallExpectation[];
}

/** A deterministic task: fixture, prompt, scripted model, expectations. */
export type AgentEvalCategory =
  "context" | "editing" | "verification" | "safety" | "search" | "autonomy";

export interface AgentEvalTask {
  id: string;
  title: string;
  /** The engineering habit this task guards. */
  category: AgentEvalCategory;
  prompt: string;
  /** Relative path -> file contents, staged before the run. */
  files: Record<string, string>;
  /** Extra CLI flags for this task (permission grants, for instance). */
  args?: string[];
  turns: ScriptedTurn[];
  expect: TaskExpectations;
}

export interface TaskOutcome {
  id: string;
  title: string;
  passed: boolean;
  durationMs: number;
  mainRequests: number;
  toolCalls: string[];
  failures: string[];
  /** What the CLI printed, kept for a failure a call list cannot explain. */
  stdout: string;
  stderr: string;
}
