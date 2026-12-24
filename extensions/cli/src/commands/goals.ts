import {
  AutonomousGoalError,
  remainingBudgetSummary,
  type AutonomousGoal,
  type AutonomousGoalBudget,
  type AutonomousReport,
  type AutonomousGoalStore,
} from "core/autonomous/index.js";
import { t } from "core/i18n/index.js";

import { autonomousGoalStore } from "../autonomous/host.js";

type GoalOptions = Record<string, string | boolean | undefined>;

function parseNumber(value: unknown): number | undefined {
  if (value === undefined || value === null || value === "") {
    return undefined;
  }
  const parsed = Number(value);
  return Number.isFinite(parsed) ? parsed : undefined;
}

function buildBudget(options: GoalOptions): AutonomousGoalBudget {
  const budget: AutonomousGoalBudget = {};
  const map: Array<[keyof AutonomousGoalBudget, string]> = [
    ["maxRuns", "maxRuns"],
    ["maxTokens", "maxTokens"],
    ["maxCostUsd", "maxCost"],
    ["maxWallMinutes", "maxWallMinutes"],
  ];
  for (const [key, option] of map) {
    const value = parseNumber(options[option]);
    if (value !== undefined) {
      budget[key] = value;
    }
  }
  return budget;
}

function latestReport(store: AutonomousGoalStore, id: string) {
  return store.listReports(id, 1)[0];
}

function formatBudget(goal: AutonomousGoal): string {
  return t("goals.budget", {
    tokens: goal.spent.tokens,
    cost: goal.spent.costUsd.toFixed(4),
    runs: goal.spent.runs,
    remaining: remainingBudgetSummary(goal, Date.now()),
  });
}

function formatReportLine(report: AutonomousReport): string {
  const marker = report.progress ? "progress" : "no progress";
  return t("goals.lastReport", {
    marker,
    summary: report.summary,
  });
}

function formatReportDetail(report: AutonomousReport): string {
  const marker = report.progress ? "progress" : "no progress";
  const lines = [
    t("goals.reportLine", {
      at: report.at,
      marker,
      summary: report.summary,
    }),
  ];
  if (report.evidence.length > 0) {
    lines.push(
      t("goals.reportEvidence", { evidence: report.evidence.join("; ") }),
    );
  }
  if (report.nextStep) {
    lines.push(t("goals.reportNextStep", { next: report.nextStep }));
  }
  if (report.blockers && report.blockers.length > 0) {
    lines.push(
      t("goals.reportBlockers", { blockers: report.blockers.join("; ") }),
    );
  }
  return lines.join("\n");
}

function formatGoal(
  store: AutonomousGoalStore,
  goal: AutonomousGoal,
  detailed: boolean,
): string {
  const reason =
    goal.blockers.length > 0 ? ` (${goal.blockers.join("; ")})` : "";
  const lines = [
    t("goals.goalLine", {
      marker: goal.status === "active" ? "●" : "○",
      title: goal.title,
      id: goal.id,
    }),
    t("goals.statusLine", { status: goal.status, reason }),
    t("goals.meta", { source: goal.source, priority: goal.priority }),
    t("goals.workspace", { workspace: goal.workspace }),
    formatBudget(goal),
    t("goals.times", {
      next: goal.nextRunAt ?? "-",
      last: goal.lastReportAt ?? "-",
    }),
  ];
  const report = latestReport(store, goal.id);
  if (report) {
    lines.push(formatReportLine(report));
    if (report.evidence.length > 0) {
      lines.push(
        t("goals.reportEvidence", { evidence: report.evidence.join("; ") }),
      );
    }
  }
  if (detailed) {
    const reports = store.listReports(goal.id, 5);
    if (reports.length > 0) {
      lines.push(t("goals.reportsHeader"));
      lines.push(...reports.map(formatReportDetail));
    }
  }
  return lines.join("\n");
}

function withLastReport(store: AutonomousGoalStore, goal: AutonomousGoal) {
  return { ...goal, lastReport: latestReport(store, goal.id) ?? null };
}

function runList(
  store: AutonomousGoalStore,
  json: boolean,
  detailed: boolean,
): void {
  const goals = store.listGoals();
  if (json) {
    console.log(
      JSON.stringify(
        goals.map((goal) => withLastReport(store, goal)),
        null,
        2,
      ),
    );
    return;
  }
  if (goals.length === 0) {
    console.log(t("goals.empty"));
    return;
  }
  console.log(
    goals.map((goal) => formatGoal(store, goal, detailed)).join("\n\n"),
  );
}

function runAdd(store: AutonomousGoalStore, options: GoalOptions): void {
  const goal = store.addGoal({
    title: String(options.title ?? ""),
    detail: String(options.detail ?? ""),
    workspace: String(options.workspace ?? process.cwd()),
    priority: parseNumber(options.priority) ?? 0,
    budget: buildBudget(options),
    status: options.queued ? "queued" : "active",
  });
  console.log(t("goals.created"));
  console.log(formatGoal(store, goal, false));
  console.log(t("goals.hostNote"));
}

function reportMissingGoal(id: string | undefined): void {
  console.error(t("goals.notFound", { id: id ?? "(missing)" }));
  process.exitCode = 1;
}

function runAction(
  store: AutonomousGoalStore,
  action: string,
  args: string[],
): void {
  const id = args[0];
  const goal = id ? store.getGoal(id) : null;
  if (!goal) {
    reportMissingGoal(id);
    return;
  }
  if (action === "pause") {
    store.pauseGoal(goal.id);
    console.log(t("goals.paused", { id: goal.id }));
    return;
  }
  if (action === "resume") {
    store.resumeGoal(goal.id);
    console.log(t("goals.resumed", { id: goal.id }));
    return;
  }
  if (action === "approve") {
    store.approveGoal(goal.id);
    console.log(t("goals.approved", { id: goal.id }));
    return;
  }
  store.dropGoal(goal.id);
  console.log(t("goals.dropped", { id: goal.id }));
}

export async function goalsCommand(
  action: string,
  args: string[],
  options: GoalOptions,
): Promise<void> {
  const store = autonomousGoalStore();
  try {
    switch (action) {
      case "list":
        runList(store, Boolean(options.json), false);
        return;
      case "show": {
        const id = args[0];
        const goal = id ? store.getGoal(id) : null;
        if (!goal) {
          reportMissingGoal(id);
          return;
        }
        if (options.json) {
          console.log(JSON.stringify(withLastReport(store, goal), null, 2));
        } else {
          console.log(formatGoal(store, goal, true));
        }
        return;
      }
      case "add":
        runAdd(store, options);
        return;
      case "pause":
      case "resume":
      case "approve":
      case "drop":
        runAction(store, action, args);
        return;
      case "stop-all": {
        const stopped = store.stopAll();
        console.log(t("goals.stopAll", { count: stopped.length }));
        return;
      }
      default:
        console.error(t("goals.usage"));
        process.exitCode = 1;
    }
  } catch (error) {
    if (error instanceof AutonomousGoalError) {
      console.error(t("goals.error", { message: error.message }));
      process.exitCode = 1;
      return;
    }
    throw error;
  }
}
