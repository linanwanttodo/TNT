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
});
