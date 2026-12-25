import type { ToolPolicy } from "@tnt/terminal-security";

// JSON Schema compatible parameter definition
export interface ParameterSchema {
  type: string;
  description: string;
  enum?: string[];
  required?: string[];
  properties?: Record<string, ParameterSchema>;
  /** An array schema may bound its length; the reader validates the type. */
  maxItems?: number;
  items?: {
    type: string;
    properties?: Record<string, ParameterSchema>;
    required?: string[];
  };
}

export interface ToolParametersSchema {
  type: "object";
  required?: string[];
  anyOf?: Array<{ required: string[] }>;
  properties: Record<string, ParameterSchema>;
}

export interface ToolCallPreview {
  type: "text" | "diff" | "checklist";
  content: string;
  color?: string;
  paddingLeft?: number;
}

export interface PreprocessToolCallResult {
  preview?: ToolCallPreview[];
  args: Record<string, any>;
  context?: { toolCallId: string };
}

/**
 * How a tool's run ended when it did not end normally.
 *
 * A command that times out, is stopped or is killed still resolves, and its
 * text alone cannot be told apart from a real result. The tool says which
 * happened here, so a caller does not have to guess from the output.
 */
export type ToolRunStatus = "timeout" | "aborted" | "terminated" | "background";

export interface ToolRunOutcome {
  status: ToolRunStatus;
  /** A short sentence naming the cause, shown where the result is reported. */
  reason: string;
}

export interface ToolRunContext {
  toolCallId: string;
  /**
   * Number of tool calls being executed in parallel.
   * Tools should divide their output limits by this number to avoid context overflow.
   */
  parallelToolCallCount: number;
  /**
   * The model's context window in tokens, when the caller knows it. Tools
   * scale their output character caps against it; unset keeps the defaults
   * tuned for a 200k window.
   */
  contextWindow?: number;
  /**
   * Aborts when the run's deadline fires. Cooperative tools stop what they are
   * doing and return; a tool that ignores it finishes under its own timeout,
   * which is why the run reads this at the next round boundary instead of
   * assuming the tool died with the deadline.
   */
  signal?: AbortSignal;
  /**
   * Reports how the run ended when it did not end normally. The tool still
   * resolves with its text, so the outcome would otherwise be invisible: a
   * timeout and a success look alike in the output alone.
   */
  reportOutcome?: (outcome: ToolRunOutcome) => void;
}

/**
 * A child abort handle that follows the parent turn's signal. Foreground
 * delegation must use this instead of a fresh controller: an unlinked
 * controller means stopping the parent turn leaves the child running its
 * full loop, which is exactly the runaway the stop button exists to end.
 */
export function linkedAbortController(
  parent: AbortSignal | undefined,
): AbortController {
  const controller = new AbortController();
  if (parent?.aborted) {
    controller.abort(parent.reason);
  } else {
    parent?.addEventListener("abort", () => controller.abort(parent.reason), {
      once: true,
    });
  }
  return controller;
}

/** A bitmap a tool wants the model to see, encoded for a data URL. */
export interface ToolImage {
  mimeType: string;
  /** Base64 payload, without the data-URL prefix. */
  data: string;
}

/**
 * Most tools answer with text. A tool whose result is only useful when looked
 * at - a desktop screenshot - adds images, which the host publishes as an
 * observation the model can see.
 */
export interface ToolResult {
  content: string;
  images?: ToolImage[];
}

export type ToolRunResult = string | ToolResult;

/**
 * How a tool reacts to the run's abort signal.
 *
 * - `signal`: cooperates with `context.signal` and returns once it aborts.
 * - `self`: owns its cancellation (a user answer, a client timeout); the run's
 *   signal cannot stop it early, so the deadline is enforced on its own terms.
 * - `never`: finishes without a cancellation window; there is nothing to abort.
 */
export type ToolInterruptibility = "signal" | "self" | "never";

export interface Tool {
  name: string;
  displayName: string;
  description: string;
  parameters: ToolParametersSchema;
  /** Required so a new tool cannot ship without stating how it stops. */
  interruptible: ToolInterruptibility;
  preprocess?: (args: any) => Promise<PreprocessToolCallResult>;
  run: (args: any, context?: ToolRunContext) => Promise<ToolRunResult>;
  readonly?: boolean; // Indicates if the tool is readonly
  isBuiltIn: boolean;
  evaluateToolCallPolicy?: (
    basePolicy: ToolPolicy,
    parsedArgs: Record<string, unknown>,
  ) => ToolPolicy;
}

export interface ToolCall {
  id: string;
  name: string;
  arguments: any;
  argumentsStr: string;
  startNotified: boolean;
  /**
   * The structural position reached in the streamed arguments, carried between
   * fragments so each one is read once instead of re-reading the whole buffer.
   */
  argScan?: { depth: number; inString: boolean; escaped: boolean };
  extra_content?: Record<string, unknown>;
}

export interface PreprocessedToolCall extends ToolCall {
  tool: Tool;
  preprocessResult?: PreprocessToolCallResult;
}
