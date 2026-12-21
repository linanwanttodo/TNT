import { describe, expect, it } from "vitest";
import type { AgentEvent } from "core/protocol/agentEvents";
import {
  projectEngineEvent,
  type ProjectedHistoryItem,
} from "./engineEventProjection";

function base(type: AgentEvent["type"], extra: object = {}): AgentEvent {
  return {
    type,
    sessionId: "s1",
    turnId: "t1",
    seq: 1,
    timestamp: 1000,
    ...extra,
  } as AgentEvent;
}

function emptyAssistant(): ProjectedHistoryItem[] {
  return [
    {
      message: { role: "user", content: "hi", id: "u1" },
      contextItems: [],
    },
    {
      message: { role: "assistant", content: "", id: "a1" },
      contextItems: [],
    },
  ];
}

describe("projectEngineEvent", () => {
  it("appends content deltas to the streaming assistant", () => {
    let history = projectEngineEvent(
      emptyAssistant(),
      base("content.delta", { delta: "Hel" }),
    );
    history = projectEngineEvent(
      history,
      base("content.delta", { delta: "lo" }),
    );
    expect(history[1].message.content).toBe("Hello");
  });

  it("accumulates reasoning on the same item", () => {
    let history = projectEngineEvent(
      emptyAssistant(),
      base("reasoning.delta", { delta: "think" }),
    );
    history = projectEngineEvent(
      history,
      base("reasoning.delta", { delta: "ing" }),
    );
    expect(history[1].reasoning?.text).toBe("thinking");
    expect(history[1].reasoning?.active).toBe(true);
  });

  it("tracks a tool call from start to result", () => {
    let history = projectEngineEvent(
      emptyAssistant(),
      base("tool.started", {
        toolCallId: "call-1",
        toolName: "Read",
        args: { filepath: "a.ts" },
      }),
    );
    history = projectEngineEvent(
      history,
      base("tool.updated", {
        toolCallId: "call-1",
        toolName: "Read",
        status: "calling",
      }),
    );
    history = projectEngineEvent(
      history,
      base("tool.finished", {
        toolCallId: "call-1",
        toolName: "Read",
        status: "done",
        result: "file body",
      }),
    );

    const state = history[1].toolCallStates?.[0];
    expect(state?.toolCallId).toBe("call-1");
    expect(state?.status).toBe("done");
    expect(state?.output?.[0].content).toBe("file body");
  });

  it("marks a permission request for the approval bar", () => {
    const history = projectEngineEvent(
      emptyAssistant(),
      base("permission.requested", {
        requestId: "req-1",
        toolCallId: "call-1",
        toolName: "Bash",
        toolArgs: { command: "ls" },
      }),
    );

    const state = history[1].toolCallStates?.[0];
    expect(state?.status).toBe("generated");
    expect(state?.policy).toBe("allowedWithPermission");
    expect(state?.permissionRequestId).toBe("req-1");
  });

  it("closes streaming reasoning when the turn settles", () => {
    let history = projectEngineEvent(
      emptyAssistant(),
      base("reasoning.delta", { delta: "done thinking" }),
    );
    history = projectEngineEvent(
      history,
      base("turn.completed", { content: "answer" }),
    );
    expect(history[1].reasoning?.endAt).toBe(1000);
    expect(history[1].reasoning?.active).toBe(false);
  });

  it("clears a composite child's prompt when its permission resolves", () => {
    let history = projectEngineEvent(
      emptyAssistant(),
      base("tool.started", {
        toolCallId: "code-1",
        toolName: "Code",
        args: { script: "…" },
      }),
    );
    history = projectEngineEvent(
      history,
      base("tool.started", {
        toolCallId: "code-1-0",
        toolName: "Read",
        args: { filepath: "a.ts" },
        parentToolCallId: "code-1",
      }),
    );
    history = projectEngineEvent(
      history,
      base("permission.requested", {
        requestId: "req-9",
        toolCallId: "code-1-0",
        toolName: "Read",
        toolArgs: { filepath: "a.ts" },
        parentToolCallId: "code-1",
      }),
    );
    history = projectEngineEvent(
      history,
      base("permission.resolved", {
        requestId: "req-9",
        approved: false,
        parentToolCallId: "code-1",
      }),
    );
    const child = history[1].toolCallStates?.[0].childToolCallStates?.[0];
    expect(child?.permissionRequestId).toBeUndefined();
    expect(child?.status).toBe("canceled");
    expect(child?.output?.[0].content).toContain("denied");
  });

  it("nests a composite tool's inner calls under the parent row", () => {
    let history = projectEngineEvent(
      emptyAssistant(),
      base("tool.started", {
        toolCallId: "code-1",
        toolName: "Code",
        args: { script: "…" },
      }),
    );
    history = projectEngineEvent(
      history,
      base("tool.started", {
        toolCallId: "code-1-0",
        toolName: "Read",
        args: { filepath: "a.ts" },
        parentToolCallId: "code-1",
      }),
    );
    history = projectEngineEvent(
      history,
      base("permission.requested", {
        requestId: "req-9",
        toolCallId: "code-1-0",
        toolName: "Read",
        toolArgs: { filepath: "a.ts" },
        parentToolCallId: "code-1",
      }),
    );

    // One top-level row; the inner call is its child, awaiting approval.
    expect(history[1].toolCallStates).toHaveLength(1);
    const child = history[1].toolCallStates?.[0].childToolCallStates?.[0];
    expect(child?.toolCall.function.name).toBe("Read");
    expect(child?.status).toBe("generated");
    expect(child?.policy).toBe("allowedWithPermission");
    expect(child?.permissionRequestId).toBe("req-9");

    history = projectEngineEvent(
      history,
      base("tool.finished", {
        toolCallId: "code-1-0",
        toolName: "Read",
        status: "done",
        result: "body",
        parentToolCallId: "code-1",
      }),
    );
    const done = history[1].toolCallStates?.[0].childToolCallStates?.[0];
    expect(done?.status).toBe("done");
    expect(done?.output?.[0].content).toBe("body");
  });
});
