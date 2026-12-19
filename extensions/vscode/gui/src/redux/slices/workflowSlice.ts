import { createSlice, PayloadAction } from "@reduxjs/toolkit";
import {
  isTerminalRunStatus,
  SavedWorkflowInfo,
  WorkflowEventPush,
  WorkflowListResult,
  WorkflowPlan,
  WorkflowRunStatus,
  WorkflowRunSummary,
} from "../../components/workflow/types";

export type WorkflowAgentStatus =
  "pending" | "running" | "completed" | "failed" | "cancelled";

export type WorkflowPhaseStatus = WorkflowAgentStatus;

export interface WorkflowAgentState {
  id: string;
  label?: string;
  phase?: string;
  agentType?: string;
  model?: string;
  sessionId?: string;
  status: WorkflowAgentStatus;
  startedAt?: number;
  finishedAt?: number;
  error?: string;
  usage?: {
    promptTokens?: number;
    completionTokens?: number;
    costUsd?: number;
  };
}

export interface WorkflowPhaseState {
  title: string;
  status: WorkflowPhaseStatus;
  /** True once a `phase` event (or an agent in this phase) has been seen. */
  visited: boolean;
  agentIds: string[];
}

export interface WorkflowRunState {
  runId: string;
  name?: string;
  description?: string;
  status: WorkflowRunStatus;
  startedAt: number;
  finishedAt?: number;
  agentsStarted: number;
  phases: WorkflowPhaseState[];
  agents: Record<string, WorkflowAgentState>;
  /** Agent ids in start order (agents map alone loses ordering). */
  agentOrder: string[];
  currentPhase?: string;
  logs: { message: string; timestamp: number }[];
  usage: { promptTokens: number; completionTokens: number; costUsd: number };
  resultPreview?: string;
  error?: string;
  /** Plan awaiting confirmation, while status is awaiting_confirmation. */
  plan?: WorkflowPlan;
  stopRequested?: boolean;
  /** Card hidden from the chat stream by the user (run keeps its state). */
  dismissed?: boolean;
}

/**
 * Local completion entry injected into the chat stream when a background
 * run finishes. Deliberately NOT part of session history: it never enters
 * the model context, it is only a GUI-side summary row.
 */
export interface WorkflowNotice {
  id: string;
  runId: string;
  name?: string;
  status: WorkflowRunStatus;
  finishedAt: number;
  durationMs?: number;
  agentsStarted: number;
  phaseCount: number;
  promptTokens: number;
  completionTokens: number;
  costUsd: number;
  resultPreview?: string;
  error?: string;
}

export interface WorkflowState {
  runs: Record<string, WorkflowRunState>;
  /** Run ids in first-seen order. */
  runOrder: string[];
  /** Run ids awaiting confirmation, oldest first. */
  confirmQueue: string[];
  saved: SavedWorkflowInfo[];
  notices: WorkflowNotice[];
  panelOpen: boolean;
  listLoaded: boolean;
  listError?: string;
}

export const INITIAL_WORKFLOW_STATE: WorkflowState = {
  runs: {},
  runOrder: [],
  confirmQueue: [],
  saved: [],
  notices: [],
  panelOpen: false,
  listLoaded: false,
};

const MAX_LOGS_PER_RUN = 100;
const MAX_NOTICES = 20;

function emptyRun(runId: string, startedAt: number): WorkflowRunState {
  return {
    runId,
    status: "running",
    startedAt,
    agentsStarted: 0,
    phases: [],
    agents: {},
    agentOrder: [],
    logs: [],
    usage: { promptTokens: 0, completionTokens: 0, costUsd: 0 },
  };
}

function ensureRun(
  state: WorkflowState,
  runId: string,
  startedAt: number,
): WorkflowRunState {
  let run = state.runs[runId];
  if (!run) {
    run = emptyRun(runId, startedAt);
    state.runs[runId] = run;
    state.runOrder.push(runId);
  }
  return run;
}

function ensurePhase(run: WorkflowRunState, title: string): WorkflowPhaseState {
  let phase = run.phases.find((p) => p.title === title);
  if (!phase) {
    phase = { title, status: "pending", visited: false, agentIds: [] };
    run.phases.push(phase);
  }
  return phase;
}

function seedPhases(run: WorkflowRunState, titles?: string[]) {
  for (const title of titles ?? []) {
    ensurePhase(run, title);
  }
}

/**
 * Phase status is derived, never stored from the wire:
 * - any agent still running (or the phase is current) -> running
 * - all its agents settled -> failed if any failed, else completed
 * - visited but no agents -> completed once another phase is current or the
 *   run is over, running while it is the current phase
 * - never visited -> pending
 */
function recomputePhaseStatuses(run: WorkflowRunState) {
  const terminal = isTerminalRunStatus(run.status);
  for (const phase of run.phases) {
    const agents = phase.agentIds.map((id) => run.agents[id]).filter(Boolean);
    const isCurrent = run.currentPhase === phase.title && !terminal;
    if (agents.some((a) => a.status === "running")) {
      phase.status = "running";
    } else if (agents.length > 0) {
      if (isCurrent) {
        phase.status = "running";
      } else if (agents.some((a) => a.status === "failed")) {
        phase.status = "failed";
      } else if (agents.every((a) => a.status === "cancelled")) {
        phase.status = "cancelled";
      } else {
        phase.status = "completed";
      }
    } else if (isCurrent) {
      phase.status = "running";
    } else if (phase.visited) {
      phase.status = "completed";
    } else {
      phase.status = "pending";
    }
  }
}

function maybeAddNotice(state: WorkflowState, run: WorkflowRunState) {
  if (!isTerminalRunStatus(run.status)) {
    return;
  }
  if (state.notices.some((n) => n.runId === run.runId)) {
    return;
  }
  const finishedAt = run.finishedAt ?? Date.now();
  state.notices.push({
    id: `workflow-notice-${run.runId}`,
    runId: run.runId,
    name: run.name,
    status: run.status,
    finishedAt,
    durationMs:
      run.startedAt && finishedAt >= run.startedAt
        ? finishedAt - run.startedAt
        : undefined,
    agentsStarted: run.agentsStarted,
    phaseCount: run.phases.length,
    promptTokens: run.usage.promptTokens,
    completionTokens: run.usage.completionTokens,
    costUsd: run.usage.costUsd,
    resultPreview: run.resultPreview,
    error: run.error,
  });
  if (state.notices.length > MAX_NOTICES) {
    state.notices = state.notices.slice(-MAX_NOTICES);
  }
}

function applySummary(
  state: WorkflowState,
  summary: WorkflowRunSummary,
  options: { noticeIfTerminal: boolean },
) {
  const run = ensureRun(state, summary.runId, summary.startedAt);
  const wasTerminal = isTerminalRunStatus(run.status);
  run.name = summary.name ?? run.name;
  run.status = summary.status;
  run.startedAt = summary.startedAt || run.startedAt;
  run.finishedAt = summary.finishedAt ?? run.finishedAt;
  run.agentsStarted = Math.max(run.agentsStarted, summary.agentsStarted);
  seedPhases(run, summary.phases);
  run.usage = { ...summary.usage };
  run.resultPreview = summary.resultPreview ?? run.resultPreview;
  run.error = summary.error ?? run.error;
  if (summary.status !== "awaiting_confirmation") {
    state.confirmQueue = state.confirmQueue.filter(
      (id) => id !== summary.runId,
    );
    if (isTerminalRunStatus(summary.status)) {
      run.plan = undefined;
    }
  }
  recomputePhaseStatuses(run);
  // A summary first seen already-terminal (e.g. from workflow/list on load)
  // is history, not a fresh background completion: no notice for it.
  if (options.noticeIfTerminal && !wasTerminal) {
    maybeAddNotice(state, run);
  }
}

export const workflowSlice = createSlice({
  name: "workflow",
  initialState: INITIAL_WORKFLOW_STATE,
  reducers: {
    workflowListReceived: (
      state,
      { payload }: PayloadAction<WorkflowListResult>,
    ) => {
      state.listLoaded = true;
      state.listError = undefined;
      state.saved = payload.saved ?? [];
      for (const summary of payload.runs ?? []) {
        applySummary(state, summary, { noticeIfTerminal: false });
      }
    },
    workflowListFailed: (state, { payload }: PayloadAction<string>) => {
      state.listLoaded = true;
      state.listError = payload;
    },
    savedWorkflowsReceived: (
      state,
      { payload }: PayloadAction<SavedWorkflowInfo[]>,
    ) => {
      state.saved = payload ?? [];
    },
    workflowEventReceived: (
      state,
      { payload }: PayloadAction<WorkflowEventPush>,
    ) => {
      const { runId, event } = payload;
      if (!runId || !event) {
        return;
      }
      switch (event.type) {
        case "confirm_requested": {
          const run = ensureRun(state, runId, Date.now());
          run.status = "awaiting_confirmation";
          run.plan = event.plan;
          run.name = event.plan.meta?.name ?? run.name;
          run.description = event.plan.meta?.description ?? run.description;
          seedPhases(run, event.plan.meta?.phases);
          if (!state.confirmQueue.includes(runId)) {
            state.confirmQueue.push(runId);
          }
          recomputePhaseStatuses(run);
          break;
        }
        case "run_started": {
          const run = ensureRun(state, runId, event.timestamp);
          run.status = "running";
          run.startedAt = event.timestamp || run.startedAt;
          run.name = event.meta?.name ?? run.name;
          run.description = event.meta?.description ?? run.description;
          seedPhases(run, event.meta?.phases);
          state.confirmQueue = state.confirmQueue.filter((id) => id !== runId);
          recomputePhaseStatuses(run);
          break;
        }
        case "phase": {
          const run = ensureRun(state, runId, event.timestamp);
          const phase = ensurePhase(run, event.title);
          phase.visited = true;
          run.currentPhase = event.title;
          recomputePhaseStatuses(run);
          break;
        }
        case "log": {
          const run = ensureRun(state, runId, event.timestamp);
          run.logs.push({ message: event.message, timestamp: event.timestamp });
          if (run.logs.length > MAX_LOGS_PER_RUN) {
            run.logs = run.logs.slice(-MAX_LOGS_PER_RUN);
          }
          break;
        }
        case "agent_started": {
          const run = ensureRun(state, runId, event.timestamp);
          const phaseTitle = event.phase ?? run.currentPhase;
          const existing = run.agents[event.id];
          run.agents[event.id] = {
            ...existing,
            id: event.id,
            label: event.label ?? existing?.label,
            phase: phaseTitle ?? existing?.phase,
            agentType: event.agentType ?? existing?.agentType,
            model: event.model ?? existing?.model,
            sessionId: event.sessionId ?? existing?.sessionId,
            status: "running",
            startedAt: event.timestamp,
          };
          if (!existing) {
            run.agentOrder.push(event.id);
            run.agentsStarted += 1;
          }
          if (phaseTitle) {
            const phase = ensurePhase(run, phaseTitle);
            phase.visited = true;
            if (!phase.agentIds.includes(event.id)) {
              phase.agentIds.push(event.id);
            }
          }
          recomputePhaseStatuses(run);
          break;
        }
        case "agent_finished":
        case "agent_failed": {
          const run = ensureRun(state, runId, event.timestamp);
          const existing = run.agents[event.id];
          const agent: WorkflowAgentState = existing ?? {
            id: event.id,
            status: "running",
          };
          if (!existing) {
            run.agentOrder.push(event.id);
            run.agentsStarted += 1;
          }
          agent.status =
            event.type === "agent_finished" ? "completed" : "failed";
          agent.finishedAt = event.timestamp;
          if (event.sessionId) {
            agent.sessionId = event.sessionId;
          }
          if (event.type === "agent_failed") {
            agent.error = event.error;
          } else if (event.usage) {
            agent.usage = event.usage;
            run.usage.promptTokens += event.usage.promptTokens ?? 0;
            run.usage.completionTokens += event.usage.completionTokens ?? 0;
            run.usage.costUsd += event.usage.costUsd ?? 0;
          }
          run.agents[event.id] = agent;
          recomputePhaseStatuses(run);
          break;
        }
        case "run_finished": {
          const run = ensureRun(state, runId, event.timestamp);
          const wasTerminal = isTerminalRunStatus(run.status);
          run.status = event.status;
          run.finishedAt = event.timestamp;
          run.plan = undefined;
          state.confirmQueue = state.confirmQueue.filter((id) => id !== runId);
          // Agents still marked running when the run ends never settled:
          // cancelled runs cancel them, other endings fail them honestly.
          for (const agent of Object.values(run.agents)) {
            if (agent.status === "running") {
              agent.status =
                event.status === "cancelled" ? "cancelled" : "failed";
              agent.finishedAt = event.timestamp;
            }
          }
          recomputePhaseStatuses(run);
          if (!wasTerminal) {
            maybeAddNotice(state, run);
          }
          break;
        }
        case "run_summary": {
          applySummary(state, event.summary, { noticeIfTerminal: true });
          break;
        }
      }
    },
    /** Optimistic local echo after the user answers a confirm card. */
    confirmResponded: (
      state,
      { payload }: PayloadAction<{ runId: string; approved: boolean }>,
    ) => {
      const run = state.runs[payload.runId];
      state.confirmQueue = state.confirmQueue.filter(
        (id) => id !== payload.runId,
      );
      if (!run) {
        return;
      }
      if (payload.approved) {
        if (run.status === "awaiting_confirmation") {
          run.status = "running";
        }
      } else {
        run.status = "rejected";
        run.finishedAt = Date.now();
        run.plan = undefined;
        recomputePhaseStatuses(run);
      }
    },
    stopRequested: (state, { payload }: PayloadAction<{ runId: string }>) => {
      const run = state.runs[payload.runId];
      if (run) {
        run.stopRequested = true;
      }
    },
    dismissRunCard: (state, { payload }: PayloadAction<{ runId: string }>) => {
      const run = state.runs[payload.runId];
      if (run) {
        run.dismissed = true;
      }
    },
    dismissNotice: (state, { payload }: PayloadAction<{ id: string }>) => {
      state.notices = state.notices.filter((n) => n.id !== payload.id);
    },
    setWorkflowPanelOpen: (state, { payload }: PayloadAction<boolean>) => {
      state.panelOpen = payload;
    },
  },
});

export const {
  workflowListReceived,
  workflowListFailed,
  savedWorkflowsReceived,
  workflowEventReceived,
  confirmResponded,
  stopRequested,
  dismissRunCard,
  dismissNotice,
  setWorkflowPanelOpen,
} = workflowSlice.actions;

export default workflowSlice.reducer;
