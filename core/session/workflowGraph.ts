/**
 * The bounded causality-graph payload a SummonTeam tool row paints, as plain
 * TypeScript. This used to be a zod schema in the vendored ZCode protocol
 * tree; that tree is gone, and the CLI only ever needs the inferred shape to
 * build and carry the graph, so the shape is declared here instead.
 *
 * The graph is structural: a lane is an actor, a step is one ask, a
 * participant is that actor in a phase, and a phase is one dispatch wave.
 */

/** Stable ids keep the graph independent of member-name length and charset. */
export interface WorkflowNamePattern {
  head?: string;
  tail?: string;
}

export interface WorkflowEdge {
  from: string;
  to: string;
  /** Marks a loop-back edge only; drawn like any other edge. */
  back?: true;
}

export interface WorkflowStep {
  id: string;
  kind: "ask" | "world-read" | "hole";
  label: string;
  labelPattern?: WorkflowNamePattern;
  line?: number;
  column?: number;
  lane: string;
  lanes?: string[];
  source?: string;
  phase?: string;
  repeat?: "stack" | "serial";
  fill?: string;
}

export interface WorkflowLane {
  id: string;
  name?: string;
  namePattern?: WorkflowNamePattern;
  line?: number;
  column?: number;
}

export interface WorkflowParticipant {
  id: string;
  phase: string;
  lane: string;
  steps: string[];
  member?: { index: number; of: number };
  many?: true;
}

export interface WorkflowHandoff extends WorkflowEdge {
  types?: string[];
}

export interface WorkflowPhase {
  id: string;
  name?: string;
  line?: number;
  column?: number;
  alongside?: string[];
  fill?: string;
}

export interface WorkflowHole {
  siteId: string;
  name: string;
  type: string;
  phase?: string;
  tail?: boolean;
}

export interface ToolCallCreateWorkflowCausalityGraph {
  steps: WorkflowStep[];
  lanes: WorkflowLane[];
  participants: WorkflowParticipant[];
  handoffs: WorkflowHandoff[];
  phases?: WorkflowPhase[];
  phaseEdges?: WorkflowEdge[];
  phaseStreams?: Array<{ from: string; to: string }>;
  holes?: WorkflowHole[];
  exits?: string[];
  sink?: string[];
  truncated?: boolean;
}

export interface WorkflowDiagnostic {
  line: number;
  column: number;
  code: number;
  message: string;
}

export interface WorkflowDisplayFill {
  siteId: string;
  name: string;
  draftPath?: string;
  line?: number;
}

/**
 * The `create_workflow` display wrapper a SummonTeam tool row carries. `ok` is
 * the run's own outcome: a failed run keeps the graph but marks the card.
 */
export interface ToolCallCreateWorkflowDisplay {
  kind: "create_workflow";
  ok: boolean;
  errorCount: number;
  diagnostics: WorkflowDiagnostic[];
  causalityGraph?: ToolCallCreateWorkflowCausalityGraph;
  truncated?: boolean;
  fill?: WorkflowDisplayFill;
}
