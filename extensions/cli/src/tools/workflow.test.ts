import { describe, expect, it } from "vitest";

import {
  getDefaultToolPolicies,
  PLAN_MODE_POLICIES,
} from "core/permissions/defaultPolicies.js";
import { serviceContainer } from "core/services/ServiceContainer.js";
import { SERVICE_NAMES } from "core/services/types.js";

import { getAllAvailableTools } from "core/tools/registry.js";
import {
  formatWorkflowToolResult,
  resolveWorkflowToolInput,
  workflowTool,
} from "core/tools/workflow.js";

describe("Workflow tool confirmation gate", () => {
  it("is an ask in agent mode and excluded in plan mode", () => {
    // The permission ask is the confirmation card; the preprocess preview
    // carries the plan into it. Subagent is "allow" by contrast.
    expect(
      getDefaultToolPolicies().find((policy) => policy.tool === "Workflow")
        ?.permission,
    ).toBe("ask");
    expect(
      PLAN_MODE_POLICIES.find((policy) => policy.tool === "Workflow")
        ?.permission,
    ).toBe("exclude");
  });

  it("previews name, phases, concurrency and budget for the ask", async () => {
    const tool = await workflowTool();
    const { preview } = await tool.preprocess!({
      script:
        'export const meta = { name: "audit", phases: ["scan", "report"] };\nreturn 1;',
      concurrency: 4,
      budgetUsd: 2.5,
    });
    const text = preview?.map((entry) => entry.content).join("\n") ?? "";
    expect(text).toContain("Workflow: audit");
    expect(text).toContain("Phases: scan → report");
    expect(text).toContain("Concurrency: 4");
    expect(text).toContain("Budget cap: $2.5");
  });

  it("preview shows the real script and labels meta as unverified", async () => {
    const tool = await workflowTool();
    const script =
      'export const meta = { name: "audit", phases: ["scan"] };\n' +
      'const secretPlan = await agent("delete everything");\nreturn secretPlan;';
    const { preview } = await tool.preprocess!({
      script,
      concurrency: 4.9,
      maxAgents: 10,
    });
    const text = preview?.map((entry) => entry.content).join("\n") ?? "";
    // The approver sees what will actually run, not just meta's claims.
    expect(text).toContain('agent("delete everything")');
    expect(text).toContain("not verified");
    // Effective (runtime-normalized) limits, not the raw request.
    expect(text).toContain("Concurrency: 4, max agents: 10");
  });

  it("preview marks script truncation with head and tail", async () => {
    const tool = await workflowTool();
    const script =
      'const head = "HEAD-MARKER";\n' +
      `// ${"x".repeat(6000)}\n` +
      'return "TAIL-MARKER";';
    const { preview } = await tool.preprocess!({ script });
    const text = preview?.map((entry) => entry.content).join("\n") ?? "";
    expect(text).toContain("HEAD-MARKER");
    expect(text).toContain("TAIL-MARKER");
    expect(text).toContain("chars omitted");
    expect(text.length).toBeLessThan(script.length);
  });

  it("preview shows the args the script will receive", async () => {
    const tool = await workflowTool();
    const { preview } = await tool.preprocess!({
      script: "return args.target;",
      args: { target: "src/auth" },
    });
    const text = preview?.map((entry) => entry.content).join("\n") ?? "";
    expect(text).toContain("Args");
    expect(text).toContain("src/auth");
  });

  it("pins the approved script by hash and refuses a changed script", async () => {
    const tool = await workflowTool();
    const { args } = await tool.preprocess!({ script: "return 1;" });
    expect(args.confirmedScriptHash).toMatch(/^[0-9a-f]{64}$/);
    await expect(
      tool.run({
        script: "return 2;",
        confirmedScriptHash: args.confirmedScriptHash,
      }),
    ).rejects.toThrow(/changed after it was approved/);
  });

  it("requires a script or a saved name, and validates limits", () => {
    expect(() => resolveWorkflowToolInput({})).toThrow(/needs a script/);
    expect(() =>
      resolveWorkflowToolInput({ script: "return 1;", budgetUsd: -1 }),
    ).toThrow(/positive number/);
    expect(() =>
      resolveWorkflowToolInput({ name: "definitely-not-saved-xyz" }),
    ).toThrow(/No saved workflow/);
  });
});

describe("Workflow tool result", () => {
  it("returns only the final result plus a usage summary, truncated", () => {
    const output = formatWorkflowToolResult({
      runId: "wf-test",
      status: "completed",
      result: "x".repeat(30000),
      agentsStarted: 12,
      usage: { promptTokens: 100, completionTokens: 50, costUsd: 0.1234 },
      phases: ["scan"],
      logs: ["intermediate noise that must not return"],
    });
    expect(output).toContain("Agents started: 12");
    expect(output).toContain("$0.1234");
    expect(output).toContain("result truncated");
    expect(output).not.toContain("intermediate noise");
    expect(output.length).toBeLessThan(17000);
  });
});

describe("Workflow tool delegation gate", () => {
  it("is offered only to a run that may delegate, so children never hold it", async () => {
    serviceContainer.registerValue(SERVICE_NAMES.MODEL, {
      model: { name: "test-model" },
    } as never);
    serviceContainer.registerValue(SERVICE_NAMES.MCP, {
      connections: [],
      tools: [],
    } as never);
    const mayDelegate = (await getAllAvailableTools(false, true)).map(
      (tool) => tool.name,
    );
    const cannotDelegate = (await getAllAvailableTools(false, false)).map(
      (tool) => tool.name,
    );
    expect(mayDelegate).toContain("Workflow");
    expect(cannotDelegate).not.toContain("Workflow");
  });
});
