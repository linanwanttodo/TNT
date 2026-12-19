import {
  ArrowsPointingInIcon,
  ArrowsPointingOutIcon,
  CheckIcon,
  DocumentTextIcon,
  Squares2X2Icon,
  XMarkIcon,
} from "@heroicons/react/24/outline";
import {
  useContext,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { IdeMessengerContext } from "../../context/IdeMessenger";
import { useTranslation } from "../../i18n";
import { useAppDispatch } from "../../redux/hooks";
import {
  dismissRunCard,
  stopRequested,
  WorkflowAgentState,
  WorkflowPhaseState,
  WorkflowRunState,
} from "../../redux/slices/workflowSlice";
import { loadSession } from "../../redux/thunks/session";
import { artifactDisplayName, extractArtifactPaths } from "./artifacts";
import { useWorkflowDirection, WorkflowDirection } from "./direction";
import { formatCostUsd, formatDuration, formatTokens } from "./format";
import { agentIdleMs, agentTokens, summarizeAgents } from "./summary";
import { isTerminalRunStatus } from "./types";
import { requestWorkflowStop } from "./workflowClient";

/** Chips shown per phase before folding the rest behind a "N more" chip. */
const MAX_VISIBLE_AGENTS_PER_PHASE = 5;

// Avatar colours are hashed from the role/label so the same role keeps the
// same colour across phases and runs. Hues only — saturation/lightness are
// fixed so avatars read on both light and dark editor themes.
const AVATAR_HUES = [174, 32, 258, 210, 340, 96, 16, 190, 282, 48];

export function avatarColor(seed: string): string {
  let hash = 0;
  for (let i = 0; i < seed.length; i++) {
    hash = (hash * 31 + seed.charCodeAt(i)) >>> 0;
  }
  return `hsl(${AVATAR_HUES[hash % AVATAR_HUES.length]} 55% 42%)`;
}

function agentDisplayName(agent: WorkflowAgentState): string {
  return agent.label ?? agent.agentType ?? agent.id;
}

function AgentAvatar({ agent }: { agent: WorkflowAgentState }) {
  const name = agentDisplayName(agent);
  // Hash the agent's own name (not just its type) so sibling reviewers
  // get distinct colours, like the reference panel.
  const seed = name;
  return (
    <span
      className="agent-workflow-avatar"
      style={{ background: avatarColor(seed) }}
      aria-hidden="true"
    >
      {Array.from(name.trim())[0]?.toUpperCase() ?? "?"}
      <span className="agent-workflow-avatar-badge" data-status={agent.status}>
        {agent.status === "completed" ? (
          <CheckIcon aria-hidden="true" />
        ) : agent.status === "failed" || agent.status === "cancelled" ? (
          <XMarkIcon aria-hidden="true" />
        ) : null}
      </span>
    </span>
  );
}

function AgentChip({
  agent,
  phaseIndex,
  selected,
  now,
  onSelect,
}: {
  agent: WorkflowAgentState;
  phaseIndex: number;
  selected: boolean;
  now: number;
  onSelect: (agent: WorkflowAgentState) => void;
}) {
  const { t } = useTranslation();
  const label = agentDisplayName(agent);
  // Meta segments only for fields the events actually carried: resolved
  // model, reported tokens, derived idle, elapsed. A running agent has
  // no live token source, so tokens appear once usage settles.
  const meta: string[] = [];
  if (agent.model) {
    meta.push(agent.model);
  }
  const tokens = agentTokens(agent);
  if (tokens !== undefined) {
    meta.push(t("workflow.budgetTokens", { amount: formatTokens(tokens) }));
  }
  const idleMs = agentIdleMs(agent, now);
  if (idleMs !== undefined) {
    meta.push(t("workflow.agentIdle", { duration: formatDuration(idleMs) }));
  }
  if (agent.startedAt !== undefined) {
    meta.push(formatDuration((agent.finishedAt ?? now) - agent.startedAt));
  }
  return (
    <button
      type="button"
      className="agent-workflow-agent-chip"
      data-wf-chip=""
      data-phase-index={phaseIndex}
      data-status={agent.status}
      data-selected={selected}
      title={`${label} · ${t(`workflow.agent.${agent.status}`)}`}
      onClick={() => onSelect(agent)}
    >
      <AgentAvatar agent={agent} />
      <span className="agent-workflow-agent-text">
        <span className="agent-workflow-agent-label">{label}</span>
        {meta.length > 0 && (
          <span className="agent-workflow-agent-meta">{meta.join(" · ")}</span>
        )}
      </span>
    </button>
  );
}

function AgentDetail({
  agent,
  now,
}: {
  agent: WorkflowAgentState;
  now: number;
}) {
  const { t } = useTranslation();
  const dispatch = useAppDispatch();
  const outputRef = useRef<HTMLPreElement>(null);
  const output = agent.output;
  useEffect(() => {
    const el = outputRef.current;
    if (el) {
      el.scrollTop = el.scrollHeight;
    }
  }, [output]);
  const rows: [string, string][] = [
    [t("workflow.detail.status"), t(`workflow.agent.${agent.status}`)],
  ];
  if (agent.agentType) {
    rows.push([t("workflow.detail.role"), agent.agentType]);
  }
  if (agent.model) {
    rows.push([t("workflow.detail.model"), agent.model]);
  }
  if (agent.phase) {
    rows.push([t("workflow.detail.phase"), agent.phase]);
  }
  if (agent.startedAt) {
    rows.push([
      t("workflow.elapsed", { duration: "" }).trim(),
      formatDuration((agent.finishedAt ?? now) - agent.startedAt),
    ]);
  }
  const idleMs = agentIdleMs(agent, now);
  if (idleMs !== undefined) {
    rows.push([
      t("workflow.agentIdle", { duration: "" }).trim(),
      formatDuration(idleMs),
    ]);
  }
  if (agent.usage) {
    const prompt = agent.usage.promptTokens ?? 0;
    const completion = agent.usage.completionTokens ?? 0;
    rows.push([
      t("workflow.detail.tokens"),
      t("workflow.detail.tokensValue", {
        total: formatTokens(prompt + completion),
        prompt: formatTokens(prompt),
        completion: formatTokens(completion),
      }),
    ]);
    if (agent.usage.costUsd) {
      rows.push([
        t("workflow.cost", { amount: "" }).trim(),
        `$${formatCostUsd(agent.usage.costUsd)}`,
      ]);
    }
  }
  return (
    <div className="agent-workflow-agent-detail" role="note">
      <div className="agent-workflow-agent-detail-title">
        {agentDisplayName(agent)}
      </div>
      <dl className="agent-workflow-meta-grid">
        {rows.map(([key, value]) => (
          <div key={key}>
            <dt>{key}</dt>
            <dd>{value}</dd>
          </div>
        ))}
        <div>
          <dt>{t("workflow.detail.session")}</dt>
          <dd>{agent.sessionId ?? t("workflow.detail.noSession")}</dd>
        </div>
      </dl>
      {agent.toolCalls && agent.toolCalls.length > 0 && (
        <div className="agent-workflow-agent-tools">
          <div className="agent-workflow-section-label">
            {t("workflow.detail.toolCalls", { n: agent.toolCalls.length })}
          </div>
          <ul>
            {agent.toolCalls.map((call) => (
              <li key={call.id} data-status={call.status}>
                <span className="agent-workflow-tool-name">{call.name}</span>
                <span className="agent-workflow-tool-status">
                  {t(`workflow.tool.${call.status}`)}
                </span>
              </li>
            ))}
          </ul>
        </div>
      )}
      <div className="agent-workflow-agent-output">
        <div className="agent-workflow-section-label">
          {t("workflow.detail.output")}
        </div>
        {output ? (
          <pre ref={outputRef}>{output}</pre>
        ) : (
          <div className="agent-workflow-muted">
            {t("workflow.detail.noOutput")}
          </div>
        )}
      </div>
      {agent.error && <div className="agent-workflow-error">{agent.error}</div>}
      {agent.sessionId && agent.sessionOpenable && (
        <button
          type="button"
          className="agent-workflow-btn"
          onClick={() =>
            void dispatch(
              loadSession({
                sessionId: agent.sessionId!,
                saveCurrentSession: true,
              }),
            )
          }
        >
          {t("workflow.openSession")}
        </button>
      )}
    </div>
  );
}

interface PhaseColumn {
  key: string;
  title: string;
  status: WorkflowPhaseState["status"];
  agents: WorkflowAgentState[];
}

function PhaseColumnView({
  column,
  index,
  selectedAgentId,
  now,
  onSelectAgent,
}: {
  column: PhaseColumn;
  index: number;
  selectedAgentId?: string;
  now: number;
  onSelectAgent: (agent: WorkflowAgentState) => void;
}) {
  const { t } = useTranslation();
  const [expanded, setExpanded] = useState(false);
  const summary = summarizeAgents(column.agents, now);
  const total = summary.total;
  // Settled/total (failures included, named separately below) so the
  // fraction can reach the total; tokens/elapsed only when reported.
  const phaseMeta: string[] = [];
  if (summary.tokensReported) {
    phaseMeta.push(
      t("workflow.budgetTokens", { amount: formatTokens(summary.tokens) }),
    );
  }
  if (summary.elapsedMs !== undefined && total > 0) {
    phaseMeta.push(formatDuration(summary.elapsedMs));
  }
  if (summary.failed > 0) {
    phaseMeta.push(
      `${summary.failed} ${t("workflow.agent.failed").toLowerCase()}`,
    );
  }
  const visible = expanded
    ? column.agents
    : column.agents.slice(0, MAX_VISIBLE_AGENTS_PER_PHASE);
  const hidden = column.agents.slice(MAX_VISIBLE_AGENTS_PER_PHASE);

  return (
    <div className="agent-workflow-phase-col" data-status={column.status}>
      <div className="agent-workflow-phase-rail">
        <span
          className="agent-workflow-phase-dot"
          data-wf-node={index}
          data-status={column.status}
        />
      </div>
      <div className="agent-workflow-phase-head">
        <span className="agent-workflow-phase-name" title={column.title}>
          {column.title}
        </span>
        {total > 0 && (
          <span className="agent-workflow-phase-count">
            {summary.settled}/{total}
          </span>
        )}
      </div>
      {phaseMeta.length > 0 && (
        <div className="agent-workflow-phase-meta">{phaseMeta.join(" · ")}</div>
      )}
      <div className="agent-workflow-phase-agents">
        {visible.map((agent) => (
          <AgentChip
            key={agent.id}
            agent={agent}
            phaseIndex={index}
            selected={agent.id === selectedAgentId}
            now={now}
            onSelect={onSelectAgent}
          />
        ))}
        {hidden.length > 0 && !expanded && (
          <button
            type="button"
            className="agent-workflow-agent-chip agent-workflow-more-chip"
            aria-expanded={false}
            onClick={() => setExpanded(true)}
          >
            <span className="agent-workflow-avatar-stack" aria-hidden="true">
              {hidden.slice(0, 3).map((agent) => (
                <span
                  key={agent.id}
                  className="agent-workflow-avatar agent-workflow-avatar-stacked"
                  style={{
                    background: avatarColor(agentDisplayName(agent)),
                  }}
                >
                  {Array.from(agentDisplayName(agent).trim())[0]?.toUpperCase()}
                </span>
              ))}
            </span>
            <span className="agent-workflow-agent-label">
              {t("workflow.moreAgents", { n: hidden.length })}
            </span>
          </button>
        )}
        {hidden.length > 0 && expanded && (
          <button
            type="button"
            className="agent-workflow-agent-chip agent-workflow-more-chip"
            aria-expanded={true}
            onClick={() => setExpanded(false)}
          >
            <span className="agent-workflow-agent-label">
              {t("workflow.showLessAgents")}
            </span>
          </button>
        )}
      </div>
    </div>
  );
}

/**
 * Fork/join flowchart lines, measured from the laid-out phase nodes and
 * agent chips and drawn as an SVG overlay.
 *
 * Data boundary: the event model only carries phase + agent_started /
 * finished, with no per-item pipeline edges. The honest model from that
 * data is "phases serial, agents within a phase parallel": each phase
 * node forks to its chips, and chips join into the next phase node.
 * Pipeline item-to-item relationships are not in the events and are
 * deliberately not invented here.
 */
function FlowLines({
  container,
  direction,
  signature,
}: {
  container: HTMLDivElement | null;
  direction: WorkflowDirection;
  /** Changes whenever nodes/chips move (agents, folding, direction). */
  signature: string;
}) {
  const [paths, setPaths] = useState<string[]>([]);
  const [size, setSize] = useState({ width: 0, height: 0 });

  useLayoutEffect(() => {
    if (!container) {
      return;
    }
    const measure = () => {
      const base = container.getBoundingClientRect();
      const rel = (el: Element) => {
        const r = el.getBoundingClientRect();
        return {
          left: r.left - base.left,
          right: r.right - base.left,
          top: r.top - base.top,
          bottom: r.bottom - base.top,
          cx: r.left - base.left + r.width / 2,
          cy: r.top - base.top + r.height / 2,
        };
      };
      const nodes = new Map<number, ReturnType<typeof rel>>();
      container
        .querySelectorAll("[data-wf-node]")
        .forEach((el) =>
          nodes.set(Number(el.getAttribute("data-wf-node")), rel(el)),
        );
      const next: string[] = [];
      container.querySelectorAll("[data-wf-chip]").forEach((el) => {
        const phaseIndex = Number(el.getAttribute("data-phase-index"));
        const chip = rel(el);
        const node = nodes.get(phaseIndex);
        const nextNode = nodes.get(phaseIndex + 1);
        if (direction === "horizontal") {
          if (node) {
            // Fork: phase node fans down to the chip's left edge.
            next.push(
              `M ${node.cx} ${node.bottom} C ${node.cx} ${chip.cy}, ${chip.left - 14} ${chip.cy}, ${chip.left} ${chip.cy}`,
            );
          }
          if (nextNode) {
            // Join: chip's right edge merges up into the next phase node.
            next.push(
              `M ${chip.right} ${chip.cy} C ${chip.right + 14} ${chip.cy}, ${nextNode.cx} ${nextNode.cy}, ${nextNode.left} ${nextNode.cy}`,
            );
          }
        } else {
          if (node) {
            // Fork: elbow bus from the phase node across to the chip.
            next.push(
              `M ${node.cx} ${node.bottom} L ${node.cx} ${chip.top - 10} L ${chip.cx} ${chip.top - 10} L ${chip.cx} ${chip.top}`,
            );
          }
          if (nextNode) {
            // Join: elbow bus from the chip down into the next node.
            next.push(
              `M ${chip.cx} ${chip.bottom} L ${chip.cx} ${nextNode.top - 10} L ${nextNode.cx} ${nextNode.top - 10} L ${nextNode.cx} ${nextNode.top}`,
            );
          }
        }
      });
      setPaths((current) =>
        current.join("|") === next.join("|") ? current : next,
      );
      setSize((current) =>
        current.width === container.offsetWidth &&
        current.height === container.offsetHeight
          ? current
          : { width: container.offsetWidth, height: container.offsetHeight },
      );
    };
    measure();
    const observer =
      typeof ResizeObserver !== "undefined"
        ? new ResizeObserver(measure)
        : undefined;
    observer?.observe(container);
    window.addEventListener("resize", measure);
    return () => {
      observer?.disconnect();
      window.removeEventListener("resize", measure);
    };
  }, [container, direction, signature]);

  if (paths.length === 0) {
    return null;
  }
  return (
    <svg
      className="agent-workflow-flow-lines"
      width={size.width}
      height={size.height}
      viewBox={`0 0 ${size.width} ${size.height}`}
      aria-hidden="true"
    >
      {paths.map((d, i) => (
        <path key={i} d={d} />
      ))}
    </svg>
  );
}

/**
 * Timeline card for one run, modelled on a horizontal phase axis: header
 * with run status + phase/agent counts, one column per phase (station dot
 * on a rail, truncated phase name, done/total count, subagent chips with
 * role avatars, folded past five), and an artifact button row when the
 * run's result/logs name output files. Narrow panels scroll the axis
 * horizontally instead of crushing the columns.
 */
export function WorkflowRunCard({ run }: { run: WorkflowRunState }) {
  const { t } = useTranslation();
  const dispatch = useAppDispatch();
  const ideMessenger = useContext(IdeMessengerContext);
  const [selectedAgentId, setSelectedAgentId] = useState<string | undefined>();
  const [expanded, setExpanded] = useState(true);
  const [error, setError] = useState<string | undefined>();
  const [now, setNow] = useState(() => Date.now());
  const [direction] = useWorkflowDirection();
  // Callback-ref state: a child layout effect runs before a parent
  // div's object ref is attached, so FlowLines needs the element itself.
  const [axisEl, setAxisEl] = useState<HTMLDivElement | null>(null);
  const terminal = isTerminalRunStatus(run.status);

  useEffect(() => {
    if (terminal) {
      return;
    }
    const timer = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(timer);
  }, [terminal]);

  const elapsedMs = (run.finishedAt ?? now) - run.startedAt;
  const knownAgents = run.agentOrder
    .map((id) => run.agents[id])
    .filter(Boolean);
  const runSummary = summarizeAgents(knownAgents, now);
  // History loaded from workflow/list knows agentsStarted + usage but
  // not the agents themselves; fall back to those summary fields.
  const totalAgents = Math.max(run.agentsStarted, runSummary.total);
  const settledAgents =
    knownAgents.length > 0 ? runSummary.settled : terminal ? totalAgents : 0;
  const totalTokens = runSummary.tokensReported
    ? runSummary.tokens
    : run.usage.promptTokens + run.usage.completionTokens;
  const tokensKnown = runSummary.tokensReported || totalTokens > 0;
  const phasedAgentIds = new Set(run.phases.flatMap((p) => p.agentIds));
  const unphasedAgents = run.agentOrder
    .map((id) => run.agents[id])
    .filter((a) => a && !phasedAgentIds.has(a.id));
  const columns: PhaseColumn[] = run.phases.map((phase) => ({
    key: phase.title,
    title: phase.title,
    status: phase.status,
    agents: phase.agentIds.map((id) => run.agents[id]).filter(Boolean),
  }));
  if (unphasedAgents.length > 0) {
    columns.push({
      key: "__unphased",
      title: t("workflow.unphased"),
      status: unphasedAgents.some((a) => a.status === "running")
        ? "running"
        : unphasedAgents.some((a) => a.status === "failed")
          ? "failed"
          : "completed",
      agents: unphasedAgents,
    });
  }
  const selectedAgent = selectedAgentId
    ? run.agents[selectedAgentId]
    : undefined;
  const artifacts = useMemo(
    () =>
      extractArtifactPaths([
        run.resultPreview,
        ...run.logs.map((log) => log.message),
      ]),
    [run.resultPreview, run.logs],
  );

  const stop = async () => {
    setError(undefined);
    dispatch(stopRequested({ runId: run.runId }));
    try {
      await requestWorkflowStop(ideMessenger, run.runId);
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  };

  return (
    <div className="agent-workflow-card" data-run-id={run.runId}>
      <div className="agent-workflow-head">
        <Squares2X2Icon
          className="agent-workflow-head-icon"
          aria-hidden="true"
        />
        <span className="agent-workflow-head-status" data-status={run.status}>
          {t(`workflow.headerStatus.${run.status}`)}
        </span>
        <span className="agent-workflow-head-subtitle">
          {t("workflow.scriptSubtitle")}
          {run.name ? ` · ${run.name}` : ""}
        </span>
        <span className="agent-workflow-head-spacer" />
        <span className="agent-workflow-head-count">
          {t("workflow.settledAgents", {
            settled: settledAgents,
            total: totalAgents,
          })}
          {" · "}
          {formatDuration(elapsedMs)}
          {tokensKnown &&
            ` · ${t("workflow.budgetTokens", { amount: formatTokens(totalTokens) })}`}
        </span>
        {!terminal && run.status === "running" && (
          <button
            type="button"
            className="agent-workflow-btn agent-workflow-btn-danger"
            disabled={run.stopRequested}
            onClick={() => void stop()}
          >
            {run.stopRequested ? t("workflow.stopping") : t("workflow.stop")}
          </button>
        )}
        <button
          type="button"
          className="agent-workflow-icon-btn"
          aria-label={
            expanded ? t("workflow.collapseCard") : t("workflow.expandCard")
          }
          aria-expanded={expanded}
          title={
            expanded ? t("workflow.collapseCard") : t("workflow.expandCard")
          }
          onClick={() => setExpanded((v) => !v)}
        >
          {expanded ? (
            <ArrowsPointingInIcon aria-hidden="true" />
          ) : (
            <ArrowsPointingOutIcon aria-hidden="true" />
          )}
        </button>
        {terminal && (
          <button
            type="button"
            className="agent-workflow-icon-btn"
            aria-label={t("workflow.dismiss")}
            title={t("workflow.dismiss")}
            onClick={() => dispatch(dismissRunCard({ runId: run.runId }))}
          >
            <XMarkIcon aria-hidden="true" />
          </button>
        )}
      </div>

      {expanded && (
        <>
          <div className="agent-workflow-muted agent-workflow-run-meta">
            {t("workflow.elapsed", { duration: formatDuration(elapsedMs) })}
            {" · "}
            {t("workflow.settledAgents", {
              settled: settledAgents,
              total: totalAgents,
            })}
            {" · "}
            {t("workflow.phaseAgentCount", {
              phases: run.phases.length,
              agents: totalAgents,
            })}
            {tokensKnown &&
              ` · ${t("workflow.budgetTokens", { amount: formatTokens(totalTokens) })}`}
            {run.usage.costUsd > 0 &&
              ` · ${t("workflow.cost", { amount: formatCostUsd(run.usage.costUsd) })}`}
          </div>
          {run.description && (
            <p className="agent-workflow-desc">{run.description}</p>
          )}

          {columns.length > 0 && (
            <div
              className="agent-workflow-axis-scroll"
              data-direction={direction}
            >
              <div
                ref={setAxisEl}
                className="agent-workflow-axis"
                data-direction={direction}
                style={
                  direction === "horizontal"
                    ? {
                        gridTemplateColumns: `repeat(${columns.length}, minmax(150px, 1fr))`,
                      }
                    : undefined
                }
              >
                <FlowLines
                  container={axisEl}
                  direction={direction}
                  signature={`${direction}:${columns
                    .map(
                      (c) =>
                        `${c.key}=${c.agents.map((a) => a.id + a.status).join(",")}`,
                    )
                    .join(";")}`}
                />
                {columns.map((column, index) => (
                  <PhaseColumnView
                    key={column.key}
                    column={column}
                    index={index}
                    now={now}
                    selectedAgentId={selectedAgentId}
                    onSelectAgent={(a) =>
                      setSelectedAgentId((current) =>
                        current === a.id ? undefined : a.id,
                      )
                    }
                  />
                ))}
              </div>
            </div>
          )}

          {selectedAgent && <AgentDetail agent={selectedAgent} now={now} />}

          {run.logs.length > 0 && (
            <details className="agent-workflow-logs">
              <summary>{t("workflow.logs")}</summary>
              <ul>
                {run.logs.slice(-20).map((log, i) => (
                  <li key={`${log.timestamp}-${i}`}>{log.message}</li>
                ))}
              </ul>
            </details>
          )}

          {terminal && run.resultPreview && (
            <div className="agent-workflow-result">
              <div className="agent-workflow-section-label">
                {t("workflow.resultPreview")}
              </div>
              <pre>{run.resultPreview}</pre>
            </div>
          )}
          {run.error && (
            <div className="agent-workflow-error" role="alert">
              {t("workflow.error")}: {run.error}
            </div>
          )}
          {error && (
            <div className="agent-workflow-error" role="alert">
              {t("workflow.actionFailed", { error })}
            </div>
          )}

          {artifacts.length > 0 && (
            <div className="agent-workflow-artifacts">
              {artifacts.map((path) => (
                <button
                  key={path}
                  type="button"
                  className="agent-workflow-artifact-btn"
                  title={t("workflow.openArtifact", {
                    name: artifactDisplayName(path),
                  })}
                  onClick={() => ideMessenger.post("openFile", { path })}
                >
                  <DocumentTextIcon aria-hidden="true" />
                  <span>{artifactDisplayName(path)}</span>
                </button>
              ))}
            </div>
          )}
        </>
      )}
    </div>
  );
}
