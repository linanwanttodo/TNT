/** The subset of the DAP wire types this client reads or writes. */

export interface DapRequestMessage {
  seq: number;
  type: "request";
  command: string;
  arguments?: unknown;
}

export interface DapResponseMessage {
  seq: number;
  type: "response";
  request_seq: number;
  success: boolean;
  command: string;
  message?: string;
  body?: unknown;
}

export interface DapEventMessage {
  seq: number;
  type: "event";
  event: string;
  body?: unknown;
}

export type DapIncomingMessage =
  DapResponseMessage | DapEventMessage | DapRequestMessage;

export interface DapCapabilities {
  supportsConfigurationDoneRequest?: boolean;
  supportsTerminateRequest?: boolean;
  supportsRestartRequest?: boolean;
  supportsConditionalBreakpoints?: boolean;
  supportsEvaluateForHovers?: boolean;
  supportsSetVariable?: boolean;
  supportsExceptionInfoRequest?: boolean;
  exceptionBreakpointFilters?: Array<{ filter: string; label: string }>;
}

export interface DapSource {
  name?: string;
  path?: string;
  sourceReference?: number;
}

export interface DapThread {
  id: number;
  name: string;
}

export interface DapStackFrame {
  id: number;
  name: string;
  source?: DapSource;
  line: number;
  column: number;
}

export interface DapScope {
  name: string;
  variablesReference: number;
  expensive?: boolean;
  presentationHint?: string;
}

export interface DapVariable {
  name: string;
  value: string;
  type?: string;
  variablesReference: number;
  evaluateName?: string;
  namedVariables?: number;
}

export interface DapBreakpoint {
  id?: number;
  verified: boolean;
  line?: number;
  source?: DapSource;
  message?: string;
}

export interface DapStoppedEventBody {
  reason: string;
  description?: string;
  threadId?: number;
  allThreadsStopped?: boolean;
  text?: string;
}

export interface DapOutputEventBody {
  category?: string;
  output?: string;
}

export interface DapExitedEventBody {
  exitCode?: number;
}

export interface DapEvaluateResponse {
  result: string;
  type?: string;
  variablesReference?: number;
}

/** A breakpoint as TNT tracks it, independent of the adapter's ids. */
export interface DebugBreakpoint {
  file: string;
  line: number;
  condition?: string;
  verified: boolean;
  message?: string;
}

export type DebugSessionStatus =
  "launching" | "configuring" | "running" | "stopped" | "exited" | "terminated";

export interface DebugLocation {
  file?: string;
  line?: number;
  column?: number;
  functionName?: string;
}

export interface DebugSessionSummary {
  id: string;
  adapter: string;
  status: DebugSessionStatus;
  cwd: string;
  program?: string;
  stopReason?: string;
  location?: DebugLocation;
  exitCode?: number;
  breakpoints: DebugBreakpoint[];
  startedAt: number;
  outputBytes: number;
}

export type DebugContinueState =
  "stopped" | "exited" | "terminated" | "running";

export interface DebugContinueOutcome {
  state: DebugContinueState;
  timedOut: boolean;
  summary: DebugSessionSummary;
}
