import type { TeamRunMode } from "core/index.js";
import type { WorkflowLimits } from "core/workflow/index.js";

import type { TeamDefinition, TeamMember } from "../team/loader.js";

/**
 * SummonTeam's orchestration, as a generated workflow script.
 *
 * The roster is a preset, not a second orchestration engine: this module
 * turns (team, goal, mode, members) into a deterministic script for the
 * core workflow runtime, and the existing CLI dispatch
 * (`workflow/host.ts`) runs every `agent()` as an ordinary subagent, roster
 * restrictions and model assignments included. The lead no longer holds the
 * plan in its context and dispatches members turn by turn; the plan is the
 * script's structure, member reports live in script variables, and only the
 * lead's synthesis returns to the main agent.
 *
 * Mode semantics are structural now, not instructions to a model:
 * - `auto`: the lead plans first (one schema-validated `agent()` call that
 *   picks a subset of the selected members and gives each a task), then the
 *   assignments run in parallel. This keeps auto's old meaning — the lead
 *   decides who is needed — without the lead holding the dispatch loop.
 * - `parallel`: every selected member is dispatched together (`parallel`
 *   barrier, because synthesis needs every report).
 * - `serial`: members run one at a time in the given order, each handed the
 *   previous reports explicitly. `pipeline` cannot express this: it has no
 *   ordering between items, only between one item's stages.
 *
 * Member intercom is frozen on this path: members are told they cannot
 * message each other, no briefs are injected at dispatch (that injection
 * lives in the Subagent tool, which this path bypasses), and everything a
 * member finds must land in its report for the synthesis.
 */

export interface TeamWorkflowPlan {
  /** Script source for the core runtime (async function body + meta). */
  script: string;
  /** JSON value exposed to the script as `args`. */
  args: {
    team: string;
    goal: string;
    mode: TeamRunMode;
    lead: { name: string; description: string };
    members: { name: string; description: string }[];
  };
  /** Run name for the confirmation card and the workflow ledger. */
  name: string;
  /** Concurrency / agent-count / budget caps for the run. */
  limits: WorkflowLimits;
}

/**
 * The legacy lead-driven dispatch stays available behind an explicit opt-in
 * while the workflow path beds in. Read at call time, not module load, so a
 * long-lived process can be flipped by its environment only at startup —
 * and so tests can flip it per case.
 */
export function isLegacyTeamDispatch(
  env: NodeJS.ProcessEnv = process.env,
): boolean {
  const raw = (env.TNT_TEAM_LEGACY ?? "").trim().toLowerCase();
  return raw === "1" || raw === "true" || raw === "yes";
}

function positiveEnvNumber(raw: string | undefined): number | undefined {
  if (raw === undefined || raw.trim() === "") {
    return undefined;
  }
  const value = Number(raw);
  return Number.isFinite(value) && value > 0 ? value : undefined;
}

/**
 * Budget and concurrency go through the workflow limits mechanism (W0):
 * concurrency defaults to the member count capped at the workflow default
 * of 8 (1 in serial mode, where the script is sequential anyway), the
 * agent-count cap is tight — selected members plus the lead's plan and
 * synthesis calls — and a money/token budget can be set process-wide with
 * TNT_TEAM_BUDGET_USD / TNT_TEAM_BUDGET_TOKENS. There is no per-call budget
 * argument: SummonTeam's parameters are unchanged for the model.
 */
export function teamWorkflowLimits(options: {
  mode: TeamRunMode;
  memberCount: number;
  env?: NodeJS.ProcessEnv;
}): WorkflowLimits {
  const env = options.env ?? process.env;
  const concurrencyOverride = positiveEnvNumber(env.TNT_TEAM_CONCURRENCY);
  return {
    concurrency:
      options.mode === "serial"
        ? 1
        : Math.max(
            1,
            Math.floor(concurrencyOverride ?? Math.min(8, options.memberCount)),
          ),
    maxAgents: options.memberCount + 2,
    budgetUsd: positiveEnvNumber(env.TNT_TEAM_BUDGET_USD),
    budgetTokens: positiveEnvNumber(env.TNT_TEAM_BUDGET_TOKENS),
  };
}

/**
 * The generated script. Roster data travels in `args`, never interpolated
 * into the source, so a goal or description containing quotes or backticks
 * cannot break (or inject into) the script; only the meta declaration —
 * name, description, phases, all derived from the team name and mode — is
 * embedded, via JSON.stringify.
 */
export function buildTeamWorkflow(options: {
  team: TeamDefinition;
  goal: string;
  mode: TeamRunMode;
  members: readonly TeamMember[];
  env?: NodeJS.ProcessEnv;
}): TeamWorkflowPlan {
  const { team, goal, mode, members } = options;
  const lead = team.lead;
  if (!lead) {
    throw new Error(`Team ${team.name} has no lead`);
  }
  const name = `team-${team.name}`;
  const meta = {
    name,
    description: `SummonTeam ${team.name} (${mode}): roster members dispatched by a generated workflow script, lead synthesizes.`,
    phases:
      mode === "auto"
        ? ["plan", "members", "synthesis"]
        : ["members", "synthesis"],
  };

  const script = `export const meta = ${JSON.stringify(meta)};

const { team: teamName, goal, mode, lead, members } = args;
const REPORT_CAP = 12000;
const cap = (text) =>
  text.length > REPORT_CAP
    ? text.slice(0, REPORT_CAP) + "\\n[... report truncated for synthesis]"
    : text;
const goalText = goal
  ? "Goal from the main agent:\\n" + goal
  : "The main agent did not state a separate goal. Do your role's standard pass over the current state of the work and report what you find; do not invent a larger task.";
const noIntercom =
  "You cannot message the other members during this run and they cannot see your work in progress: everything the lead needs must be in your final report.";

function memberPrompt(member, task, prior) {
  const lines = [
    "You are " + member.name + " on the " + teamName + " team.",
    "Your role: " + member.description,
    goalText,
  ];
  if (task) {
    lines.push("Your assignment from the lead:\\n" + task);
  }
  if (prior && prior.length) {
    lines.push(
      "Reports from the members who ran before you:\\n" +
        prior
          .map((entry) => "## " + entry.member + "\\n" + cap(entry.report))
          .join("\\n\\n"),
    );
  }
  lines.push(
    "Do your part of the work, verify what you claim, and report back: what you did or found, the evidence, and anything still open. " +
      noIntercom,
  );
  return lines.join("\\n\\n");
}

let assignments;
if (mode === "auto") {
  phase("plan");
  const roster = members
    .map((member) => "- " + member.name + ": " + member.description)
    .join("\\n");
  const plan = await agent(
    [
      "You are the lead of the " + teamName + " team. Your role: " + lead.description,
      goalText,
      "Team members in scope for this run:\\n" + roster,
      "Plan the work: choose only the members this goal actually needs and give each a self-contained assignment (they have not seen the main conversation and cannot message each other). Do not assign work to yourself. Return the assignments as structured output.",
    ].join("\\n\\n"),
    {
      agentType: lead.name,
      label: lead.name + " (plan)",
      retries: 1,
      schema: {
        type: "object",
        required: ["assignments"],
        properties: {
          assignments: {
            type: "array",
            items: {
              type: "object",
              required: ["member", "task"],
              properties: {
                member: { type: "string" },
                task: { type: "string" },
              },
            },
          },
        },
      },
    },
  );
  const byName = new Map(members.map((member) => [member.name, member]));
  const seen = new Set();
  assignments = [];
  for (const entry of plan.assignments ?? []) {
    const member = byName.get(entry.member);
    if (!member || seen.has(member.name)) continue;
    seen.add(member.name);
    assignments.push({ member, task: String(entry.task ?? "") });
  }
  if (!assignments.length) {
    throw new Error(
      "The lead's plan assigned no in-scope members, so the team run dispatched nobody.",
    );
  }
  log("lead assigned " + assignments.map((a) => a.member.name).join(", "));
} else {
  assignments = members.map((member) => ({ member, task: "" }));
}

phase("members");
let reports;
if (mode === "serial") {
  reports = [];
  for (const assignment of assignments) {
    try {
      const report = await agent(
        memberPrompt(
          assignment.member,
          assignment.task,
          reports.filter((entry) => entry.report),
        ),
        { agentType: assignment.member.name, label: assignment.member.name },
      );
      reports.push({ member: assignment.member.name, report });
    } catch (error) {
      reports.push({
        member: assignment.member.name,
        report: null,
        error: String(error && error.message ? error.message : error),
      });
    }
  }
} else {
  const results = await parallel(
    assignments.map(
      (assignment) => () =>
        agent(memberPrompt(assignment.member, assignment.task, null), {
          agentType: assignment.member.name,
          label: assignment.member.name,
        }),
    ),
  );
  // parallel yields null for a failed item instead of throwing: a member
  // failure degrades the synthesis, it does not sink the whole run.
  reports = assignments.map((assignment, index) => ({
    member: assignment.member.name,
    report: results[index] ?? null,
    error: results[index] == null ? "member dispatch failed" : undefined,
  }));
}

const failed = reports.filter((entry) => !entry.report);
if (failed.length === reports.length) {
  throw new Error(
    "Every dispatched member failed: " +
      failed.map((entry) => entry.member).join(", "),
  );
}

phase("synthesis");
const synthesis = await agent(
  [
    "You are the lead of the " + teamName + " team. Your role: " + lead.description,
    goalText,
    "Member reports:\\n" +
      reports
        .map(
          (entry) =>
            "## " +
            entry.member +
            "\\n" +
            (entry.report ? cap(entry.report) : "[failed: " + entry.error + "]"),
        )
        .join("\\n\\n"),
    "Report back to the main agent with the result: what was done, what verification found, and what still needs a decision. Name any member whose work failed or is missing instead of papering over it. If the goal was to verify work, end with a stand-alone VERDICT: PASS, VERDICT: FAIL or VERDICT: PARTIAL line.",
  ].join("\\n\\n"),
  { agentType: lead.name, label: lead.name + " (synthesis)" },
);

return {
  report: synthesis,
  dispatched: assignments.map((assignment) => assignment.member.name),
  failed: failed.map((entry) => entry.member),
};
`;

  return {
    script,
    args: {
      team: team.name,
      goal,
      mode,
      lead: { name: lead.name, description: lead.description },
      members: members.map((member) => ({
        name: member.name,
        description: member.description,
      })),
    },
    name,
    limits: teamWorkflowLimits({
      mode,
      memberCount: members.length,
      env: options.env,
    }),
  };
}
