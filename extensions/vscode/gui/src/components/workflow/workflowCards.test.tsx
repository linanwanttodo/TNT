import { configureStore } from "@reduxjs/toolkit";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { Provider } from "react-redux";
import { describe, expect, it, vi } from "vitest";
import { IdeMessengerContext } from "../../context/IdeMessenger";
import workflowReducer, {
  setWorkflowPanelOpen,
  workflowEventReceived,
  workflowListReceived,
} from "../../redux/slices/workflowSlice";
import { parseWorkflowScriptInfo } from "./scriptInfo";
import { WorkflowPanel } from "./WorkflowPanel";
import { WorkflowStream } from "./WorkflowStream";

const SCRIPT = [
  "export const meta = { name: 'repo-audit', phases: ['Scan', 'Fix'] };",
  "phase('Scan');",
  "await parallel([",
  "  () => agent('scan src', { label: 'scan-src', agentType: 'Explore', model: 'deepseek-flash' }),",
  "  () => agent('scan tests', { label: 'scan-tests', agentType: 'Explore' }),",
  "]);",
  "phase('Fix');",
  "await agent('apply fixes', { label: 'fixer', agentType: 'general-purpose', phase: 'Fix' });",
].join("\n");

function makeStore() {
  return configureStore({ reducer: { workflow: workflowReducer } });
}

function renderWithStore(
  store: ReturnType<typeof makeStore>,
  request: ReturnType<typeof vi.fn>,
  ui: React.ReactNode,
) {
  return render(
    <Provider store={store}>
      <IdeMessengerContext.Provider value={{ request } as any}>
        {ui}
      </IdeMessengerContext.Provider>
    </Provider>,
  );
}

function seedConfirm(store: ReturnType<typeof makeStore>) {
  store.dispatch(
    workflowEventReceived({
      runId: "r1",
      event: {
        type: "confirm_requested",
        plan: {
          meta: {
            name: "repo-audit",
            description: "Audit then fix",
            phases: ["Scan", "Fix"],
          },
          limits: { concurrency: 4, maxAgents: 50, budgetUsd: 2 },
          scriptPreview: SCRIPT.slice(0, 60),
          script: SCRIPT,
        },
      },
    }),
  );
}

describe("parseWorkflowScriptInfo", () => {
  it("extracts literal roles/models per phase and nothing invented", () => {
    const info = parseWorkflowScriptInfo(SCRIPT);
    expect(info.agentTypes).toEqual(["Explore", "general-purpose"]);
    expect(info.models).toEqual(["deepseek-flash"]);
    expect(info.rolesByPhase.Scan).toEqual(["Explore"]);
    expect(info.rolesByPhase.Fix).toEqual(["general-purpose"]);
    expect(info.modelsByPhase.Scan).toEqual(["deepseek-flash"]);
    expect(info.labels).toEqual(["scan-src", "scan-tests", "fixer"]);
  });

  it("returns empty info for a script without literals", () => {
    const info = parseWorkflowScriptInfo("await agent(task, opts);");
    expect(info.agentTypes).toEqual([]);
    expect(info.models).toEqual([]);
    expect(info.rolesByPhase).toEqual({});
  });
});

describe("WorkflowConfirmCard", () => {
  it("shows name, phases with roles, model, concurrency, budget and script", async () => {
    const store = makeStore();
    seedConfirm(store);
    const request = vi.fn(async () => ({
      status: "success",
      content: undefined,
    }));
    renderWithStore(store, request, <WorkflowStream />);

    expect(screen.getByText("repo-audit")).toBeTruthy();
    expect(screen.getByText("Scan")).toBeTruthy();
    expect(screen.getAllByText(/Explore/).length).toBeGreaterThan(0);
    expect(screen.getByText(/general-purpose/)).toBeTruthy();
    expect(screen.getAllByText("deepseek-flash").length).toBeGreaterThan(0);
    expect(screen.getByText("4")).toBeTruthy();
    expect(screen.getByText("50")).toBeTruthy();
    expect(screen.getByText("$2")).toBeTruthy();
    // Budget declaration matches the CLI card: dispatches reserve
    // budget up front, one agent may still cross the cap.
    expect(screen.getByText(/reserve budget up front|预占预算/)).toBeTruthy();
    expect(screen.getByText(/reserve budget up front|预占预算/)).toBeTruthy();

    // Full script is folded until requested.
    expect(screen.queryByText(/scan tests/)).toBeNull();
    fireEvent.click(
      screen.getByRole("button", { name: /view full script|查看完整脚本/i }),
    );
    expect(screen.getByText(/scan tests/)).toBeTruthy();

    fireEvent.click(
      screen.getByRole("button", { name: /run workflow|运行工作流/i }),
    );
    await waitFor(() =>
      expect(request).toHaveBeenCalledWith("workflow/confirmResponse", {
        runId: "r1",
        approved: true,
      }),
    );
    await waitFor(() =>
      expect(store.getState().workflow.runs.r1.status).toBe("running"),
    );
    expect(store.getState().workflow.confirmQueue).toEqual([]);
  });

  it("declares when no budget cap is set", () => {
    const store = makeStore();
    store.dispatch(
      workflowEventReceived({
        runId: "r-no-budget",
        event: {
          type: "confirm_requested",
          plan: {
            meta: { name: "no-budget", phases: ["Scan"] },
            limits: { concurrency: 2, maxAgents: 10 },
            scriptPreview: SCRIPT.slice(0, 60),
            script: SCRIPT,
          },
        },
      }),
    );
    const request = vi.fn(async () => ({
      status: "success",
      content: undefined,
    }));
    renderWithStore(store, request, <WorkflowStream />);
    expect(
      screen.getByText(/No budget cap is set|未设置预算上限/),
    ).toBeTruthy();
    expect(screen.queryByText(/reserve budget up front|预占预算/)).toBeNull();
  });

  it("reject sends approved=false and settles the run", async () => {
    const store = makeStore();
    seedConfirm(store);
    const request = vi.fn(async () => ({
      status: "success",
      content: undefined,
    }));
    renderWithStore(store, request, <WorkflowStream />);
    fireEvent.click(screen.getByRole("button", { name: /reject|拒绝/i }));
    await waitFor(() =>
      expect(request).toHaveBeenCalledWith("workflow/confirmResponse", {
        runId: "r1",
        approved: false,
      }),
    );
    await waitFor(() =>
      expect(store.getState().workflow.runs.r1.status).toBe("rejected"),
    );
  });
});

describe("WorkflowRunCard timeline", () => {
  it("renders phase stations, agent chips, stop and completion summary", async () => {
    const store = makeStore();
    seedConfirm(store);
    const send = (event: any) =>
      store.dispatch(workflowEventReceived({ runId: "r1", event }));
    send({
      type: "run_started",
      runId: "r1",
      meta: { name: "repo-audit", phases: ["Scan", "Fix"] },
      timestamp: Date.now() - 5000,
    });
    send({ type: "phase", title: "Scan", timestamp: Date.now() - 4900 });
    send({
      type: "agent_started",
      id: "a1",
      label: "scan-src",
      agentType: "Explore",
      model: "deepseek-flash",
      timestamp: Date.now() - 4800,
    });
    send({
      type: "agent_started",
      id: "a2",
      label: "scan-tests",
      timestamp: Date.now() - 4700,
    });
    send({
      type: "agent_finished",
      id: "a1",
      usage: { promptTokens: 1000, completionTokens: 200, costUsd: 0.02 },
      timestamp: Date.now() - 1000,
    });

    const request = vi.fn(async () => ({
      status: "success",
      content: undefined,
    }));
    renderWithStore(store, request, <WorkflowStream />);

    expect(screen.getByText("Scan")).toBeTruthy();
    expect(screen.getByText("Fix")).toBeTruthy();
    expect(screen.getByText("scan-src")).toBeTruthy();
    expect(screen.getByText("scan-tests")).toBeTruthy();

    // No sessionId on the agent: clicking shows honest details, no fake open.
    fireEvent.click(screen.getByText("scan-src"));
    expect(screen.getAllByText(/Explore/).length).toBeGreaterThan(0);
    expect(
      screen.queryByRole("button", {
        name: /open subagent session|打开子智能体会话/i,
      }),
    ).toBeNull();

    fireEvent.click(screen.getByRole("button", { name: /stop|停止/i }));
    await waitFor(() =>
      expect(request).toHaveBeenCalledWith("workflow/stop", { runId: "r1" }),
    );

    send({
      type: "run_summary",
      summary: {
        runId: "r1",
        name: "repo-audit",
        status: "completed",
        startedAt: Date.now() - 5000,
        finishedAt: Date.now(),
        agentsStarted: 2,
        phases: ["Scan", "Fix"],
        usage: { promptTokens: 1000, completionTokens: 200, costUsd: 0.02 },
        resultPreview: '{"fixed":3}',
      },
    });
    await waitFor(() =>
      expect(screen.getAllByText('{"fixed":3}').length).toBeGreaterThan(0),
    );
    // Local completion notice is injected into the stream.
    expect(screen.getByText(/repo-audit.*(completed|已完成)/)).toBeTruthy();
  });
});

describe("WorkflowRunCard phase axis", () => {
  it("folds agents past five per phase and shows counts and artifacts", async () => {
    const store = makeStore();
    const send = (event: any) =>
      store.dispatch(workflowEventReceived({ runId: "r2", event }));
    send({
      type: "run_started",
      runId: "r2",
      meta: { name: "全面分析", phases: ["并行评审", "汇总"] },
      timestamp: Date.now() - 60_000,
    });
    send({ type: "phase", title: "并行评审", timestamp: Date.now() - 59_000 });
    for (let i = 1; i <= 8; i++) {
      send({
        type: "agent_started",
        id: `a${i}`,
        label: `评审员${i}`,
        agentType: "Explore",
        timestamp: Date.now() - 58_000 + i,
      });
      if (i <= 6) {
        send({
          type: "agent_finished",
          id: `a${i}`,
          usage: { promptTokens: 100, completionTokens: 10 },
          timestamp: Date.now() - 30_000 + i,
        });
      }
    }
    send({
      type: "log",
      message: "发现清单已写入 docs/audit/findings.md",
      timestamp: Date.now() - 20_000,
    });

    const request = vi.fn(async () => ({
      status: "success",
      content: undefined,
    }));
    const post = vi.fn();
    render(
      <Provider store={store}>
        <IdeMessengerContext.Provider value={{ request, post } as any}>
          <WorkflowStream />
        </IdeMessengerContext.Provider>
      </Provider>,
    );

    // Header: status + script subtitle + phase/agent counts.
    expect(screen.getByText(/workflow running|工作流运行中/i)).toBeTruthy();
    expect(screen.getAllByText(/2 (phases|个阶段)/).length).toBeGreaterThan(0);
    // Phase count is done/total.
    expect(screen.getByText("6/8")).toBeTruthy();
    // Five chips visible, the rest folded.
    expect(screen.getByText("评审员5")).toBeTruthy();
    expect(screen.queryByText("评审员6")).toBeNull();
    fireEvent.click(screen.getByText(/3 more|还有 3 个/));
    expect(screen.getByText("评审员8")).toBeTruthy();
    fireEvent.click(screen.getByText(/show less|收起/i));
    expect(screen.queryByText("评审员8")).toBeNull();

    // Artifact button opens the file named in the log; nothing invented.
    fireEvent.click(screen.getByText("findings.md"));
    expect(post).toHaveBeenCalledWith("openFile", {
      path: "docs/audit/findings.md",
    });
  });

  it("extracts only literal artifact paths from result and logs", async () => {
    const { extractArtifactPaths } = await import("./artifacts");
    expect(
      extractArtifactPaths([
        '{"report":"docs/audit/report.md","count":3}',
        "清单见 findings.csv，镜像 https://example.com/x/report.md 不算",
        undefined,
        "no files here",
      ]),
    ).toEqual(["docs/audit/report.md"]);
    expect(extractArtifactPaths(['{"fixed":3}'])).toEqual([]);
  });
});

describe("workflow direction + flowchart lines", () => {
  it("defaults horizontal, persists ui.workflowDirection, draws fork/join paths", async () => {
    localStorage.removeItem("ui.workflowDirection");
    const store = makeStore();
    const send = (event: any) =>
      store.dispatch(workflowEventReceived({ runId: "r3", event }));
    send({
      type: "run_started",
      runId: "r3",
      meta: { name: "flow", phases: ["A", "B"] },
      timestamp: Date.now() - 10_000,
    });
    send({ type: "phase", title: "A", timestamp: Date.now() - 9_000 });
    send({
      type: "agent_started",
      id: "a1",
      label: "one",
      timestamp: Date.now() - 8_000,
    });
    send({
      type: "agent_started",
      id: "a2",
      label: "two",
      timestamp: Date.now() - 8_000,
    });
    store.dispatch(workflowListReceived({ runs: [], saved: [] }));
    store.dispatch(setWorkflowPanelOpen(true));

    const request = vi.fn(async () => ({
      status: "success",
      content: undefined,
    }));
    const { container } = renderWithStore(
      store,
      request,
      <>
        <WorkflowPanel />
        <WorkflowStream />
      </>,
    );

    // Default direction is horizontal (reference panel).
    expect(
      container
        .querySelector(".agent-workflow-axis")
        ?.getAttribute("data-direction"),
    ).toBe("horizontal");
    // Fork paths node->chips exist (join needs a next phase with the
    // chips in phase A, so fork+join paths are both drawn).
    await waitFor(() =>
      expect(
        container.querySelectorAll(".agent-workflow-flow-lines path").length,
      ).toBeGreaterThanOrEqual(4),
    );

    // Panel toggle switches instantly and persists the unified key name.
    fireEvent.click(
      screen.getByRole("button", { name: /top to bottom|自上而下/i }),
    );
    await waitFor(() =>
      expect(
        container
          .querySelector(".agent-workflow-axis")
          ?.getAttribute("data-direction"),
      ).toBe("vertical"),
    );
    expect(JSON.parse(localStorage.getItem("ui.workflowDirection")!)).toBe(
      "vertical",
    );
    localStorage.removeItem("ui.workflowDirection");
  });
});

describe("WorkflowPanel", () => {
  it("lists saved workflows and runs one with JSON args", async () => {
    const store = makeStore();
    store.dispatch(
      workflowListReceived({
        runs: [],
        saved: [
          {
            name: "repo-audit",
            scope: "project",
            filePath: ".tnt/workflows/repo-audit.js",
            description: "Audit then fix",
            phases: ["Scan", "Fix"],
          },
          {
            name: "nightly",
            scope: "global",
            filePath: "~/.tnt/workflows/nightly.js",
          },
        ],
      }),
    );
    store.dispatch(setWorkflowPanelOpen(true));
    const request = vi.fn(async () => ({
      status: "success",
      content: { runId: "r9" },
    }));
    renderWithStore(store, request, <WorkflowPanel />);

    expect(screen.getByText("repo-audit")).toBeTruthy();
    expect(screen.getByText("nightly")).toBeTruthy();
    // Project scope can promote; global scope can move to project.
    expect(
      screen.getByRole("button", { name: /promote to global|提升为全局/i }),
    ).toBeTruthy();
    expect(
      screen.getByRole("button", { name: /move to project|移到项目/i }),
    ).toBeTruthy();

    const argsInputs = screen.getAllByPlaceholderText(/args|参数/i);
    fireEvent.change(argsInputs[0], { target: { value: '{"depth":2}' } });
    fireEvent.click(
      screen.getAllByRole("button", { name: /^run$|^运行$/i })[0],
    );
    await waitFor(() =>
      expect(request).toHaveBeenCalledWith("workflow/start", {
        savedName: "repo-audit",
        savedScope: "project",
        args: { depth: 2 },
      }),
    );
  });
});

describe("WorkflowPanel inline delete confirmation", () => {
  it("asks in-component before deleting (no window.confirm)", async () => {
    const store = makeStore();
    store.dispatch(
      workflowListReceived({
        runs: [],
        saved: [
          {
            name: "repo-audit",
            scope: "project",
            filePath: ".tnt/workflows/repo-audit.ts",
          },
        ],
      }),
    );
    store.dispatch(setWorkflowPanelOpen(true));
    const request = vi.fn(async () => ({
      status: "success",
      content: { saved: [] },
    }));
    renderWithStore(store, request, <WorkflowPanel />);

    fireEvent.click(screen.getByRole("button", { name: /^delete$|^删除$/i }));
    // First click only arms the confirmation; nothing is sent yet.
    expect(request).not.toHaveBeenCalled();
    expect(screen.getByRole("alertdialog")).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: /^cancel$|^取消$/i }));
    expect(screen.queryByRole("alertdialog")).toBeNull();
    expect(request).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole("button", { name: /^delete$|^删除$/i }));
    const confirmButtons = screen.getAllByRole("button", {
      name: /^delete$|^删除$/i,
    });
    fireEvent.click(confirmButtons[confirmButtons.length - 1]);
    await waitFor(() =>
      expect(request).toHaveBeenCalledWith("workflow/savedManage", {
        action: "delete",
        name: "repo-audit",
        scope: "project",
      }),
    );
  });
});

describe("WorkflowConfirmCard disclosures and save entry", () => {
  it("declares the read-only tool subset including Fetch network access", () => {
    const store = makeStore();
    seedConfirm(store);
    const request = vi.fn(async () => ({
      status: "success",
      content: undefined,
    }));
    renderWithStore(store, request, <WorkflowStream />);
    expect(screen.getByText(/Fetch/)).toBeTruthy();
    expect(screen.getByText(/read-only tools only|只有只读工具/i)).toBeTruthy();
  });

  it("saves the confirmed script via workflow/savedManage", async () => {
    const store = makeStore();
    seedConfirm(store);
    const request = vi.fn(async () => ({
      status: "success",
      content: {
        saved: [
          {
            name: "repo-audit",
            scope: "project",
            filePath: ".tnt/workflows/repo-audit.ts",
          },
        ],
      },
    }));
    renderWithStore(store, request, <WorkflowStream />);

    const nameInput = screen.getByLabelText(
      /saved workflow name|保存的工作流名称/i,
    ) as HTMLInputElement;
    expect(nameInput.value).toBe("repo-audit");
    fireEvent.click(
      screen.getByRole("button", { name: /save workflow|保存工作流/i }),
    );
    await waitFor(() =>
      expect(request).toHaveBeenCalledWith("workflow/savedManage", {
        action: "save",
        name: "repo-audit",
        scope: "project",
        script: SCRIPT,
      }),
    );
    await waitFor(() =>
      expect(
        screen.getByRole("button", { name: /^saved$|^已保存$/i }),
      ).toBeTruthy(),
    );
    expect(store.getState().workflow.saved).toHaveLength(1);
  });
});

describe("WorkflowRunCard agent detail", () => {
  it("shows phase/agent summaries and a detail layer with tools + output", async () => {
    const store = makeStore();
    const send = (event: any) =>
      store.dispatch(workflowEventReceived({ runId: "r7", event }));
    const t0 = Date.now() - 88_000;
    send({
      type: "run_started",
      runId: "r7",
      meta: { name: "audit", phases: ["Review", "Verify"] },
      timestamp: t0,
    });
    send({ type: "phase", title: "Review", timestamp: t0 + 1000 });
    send({
      type: "agent_started",
      id: "a1",
      label: "review:pr10",
      timestamp: t0 + 2000,
    });
    send({
      type: "agent_started",
      id: "a2",
      label: "review:pr11",
      timestamp: t0 + 2000,
    });
    send({
      type: "agent_progress",
      id: "a1",
      model: "resolved-model",
      sessionId: "child-1",
      timestamp: t0 + 3000,
    });
    send({
      type: "agent_progress",
      id: "a1",
      toolCall: { id: "t1", name: "Read", status: "completed" },
      outputDelta: "checking permission paths",
      timestamp: t0 + 4000,
    });
    send({
      type: "agent_finished",
      id: "a1",
      model: "resolved-model",
      sessionId: "child-1",
      toolCalls: [{ id: "t1", name: "Read", status: "completed" }],
      usage: { promptTokens: 50_000, completionTokens: 6_900 },
      timestamp: t0 + 60_000,
    });
    // a2 reported a model then went silent: idle, no token segment.
    send({
      type: "agent_progress",
      id: "a2",
      model: "resolved-model",
      timestamp: t0 + 3000,
    });

    const request = vi.fn(async () => ({
      status: "success",
      content: undefined,
    }));
    renderWithStore(store, request, <WorkflowStream />);

    // Header + phase summary: settled/total and reported tokens.
    expect(screen.getAllByText(/1\/2/).length).toBeGreaterThan(0);
    expect(screen.getAllByText(/56\.9K/).length).toBeGreaterThan(0);
    // Chip meta: model + tokens for the settled agent, idle for a2.
    expect(screen.getAllByText(/resolved-model/).length).toBeGreaterThan(0);
    expect(screen.getByText(/idle|空闲/)).toBeTruthy();

    // Detail layer: status/model/tokens/tool list/live output.
    fireEvent.click(screen.getByText("review:pr10"));
    expect(screen.getByText(/checking permission paths/)).toBeTruthy();
    expect(screen.getByText(/tool calls \(1\)|工具调用（1）/i)).toBeTruthy();
    expect(screen.getByText("Read")).toBeTruthy();
    // Ephemeral session id is shown but never offered as openable.
    expect(screen.getByText("child-1")).toBeTruthy();
    expect(
      screen.queryByRole("button", {
        name: /open subagent session|打开子智能体会话/i,
      }),
    ).toBeNull();
  });
});
