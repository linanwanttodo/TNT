import React, { useEffect, useState, useSyncExternalStore } from "react";

import {
  getWorkflowRunsVersion,
  listWorkflowRuns,
  subscribeWorkflowRuns,
  type WorkflowRunRecord,
} from "../../workflow/runs.js";

import {
  selectWorkflowProgressRuns,
  WorkflowProgress,
  type WorkflowProgressRun,
} from "./WorkflowProgress.js";

/**
 * The live workflow progress rows under the composer input box. Both entry
 * points — the Workflow tool and a background `/workflow <name>` — start
 * their run through the same registry (`workflow/runs.ts`), so subscribing
 * to that registry's event notifications covers both with no polling and
 * no ledger reads. An ordinary subagent dispatch never enters the
 * registry, so it never lights this bar; it keeps its tree row above the
 * composer instead.
 */
function toProgressRun(record: WorkflowRunRecord): WorkflowProgressRun {
  const currentPhase = record.currentPhase ?? record.phases.at(-1);
  const phaseAgents = currentPhase
    ? record.agents.filter((agent) => agent.phase === currentPhase)
    : [];
  return {
    runId: record.runId,
    name: record.name,
    status: record.status,
    startedAt: record.startedAt,
    finishedAt: record.finishedAt,
    currentPhase,
    phaseAgentsStarted: currentPhase ? phaseAgents.length : undefined,
    phaseAgentsFinished: currentPhase
      ? phaseAgents.filter((agent) => agent.status !== "running").length
      : undefined,
    agentsStarted: record.agentsStarted,
    agentsFinished: record.agentsFinished,
    agentsFailed: record.agentsFailed,
    // The settled result's usage is authoritative; while running, the
    // per-agent accumulation is what has been reported so far.
    tokens: record.result
      ? record.result.usage.promptTokens + record.result.usage.completionTokens
      : record.tokensUsed,
  };
}

const WorkflowProgressIndicator: React.FC = () => {
  useSyncExternalStore(subscribeWorkflowRuns, getWorkflowRunsVersion);
  const [, forceTick] = useState(0);
  const runs = listWorkflowRuns().map(toProgressRun);

  // The registry wakes us on every run event; the only motion between
  // events is the elapsed clock and a summary ageing out, so tick once a
  // second only while something is actually drawn.
  const selection = selectWorkflowProgressRuns(runs, Date.now());
  const visible =
    selection.running.length > 0 || selection.summaries.length > 0;
  useEffect(() => {
    if (!visible) {
      return;
    }
    const timer = setInterval(() => forceTick((tick) => tick + 1), 1000);
    return () => clearInterval(timer);
  }, [visible]);

  return <WorkflowProgress runs={runs} />;
};

export { WorkflowProgressIndicator };
