import type { ChatHistoryItem } from "core/index.js";
import { describe, expect, it, vi } from "vitest";

import {
  applyInterrupt,
  applyRollback,
  planInterruptedSettle,
} from "./useChat.interrupt.js";

function effects() {
  return {
    clearQueue: vi.fn(),
    rejectPendingPermission: vi.fn(),
    recordPendingIntent: vi.fn(),
  };
}

function item(role: string, content: string): ChatHistoryItem {
  return {
    message: { role, content },
    contextItems: [],
  } as unknown as ChatHistoryItem;
}

describe("applyInterrupt", () => {
  it("aborts the turn controller without settling display state", () => {
    const turnController = new AbortController();
    const fx = effects();

    const outcome = applyInterrupt(
      {
        compactionController: null,
        turnController,
        turnRunning: true,
        compactionRunning: false,
      },
      fx,
    );

    expect(outcome).toBe("turn");
    expect(turnController.signal.aborted).toBe(true);
    expect(fx.clearQueue).toHaveBeenCalledTimes(1);
    expect(fx.rejectPendingPermission).not.toHaveBeenCalled();
  });

  it("a second Esc forces: re-aborts and rejects a pending permission", () => {
    const turnController = new AbortController();
    const abortSpy = vi.spyOn(turnController, "abort");
    const fx = effects();
    const input = {
      compactionController: null,
      turnController,
      turnRunning: true,
      compactionRunning: false,
    };

    expect(applyInterrupt(input, fx)).toBe("turn");
    // The engine has not unwound; the controller is still registered, so
    // the second press reaches it instead of being gated away.
    expect(applyInterrupt(input, fx)).toBe("force");
    expect(abortSpy).toHaveBeenCalledTimes(2);
    expect(fx.rejectPendingPermission).toHaveBeenCalledTimes(1);
    expect(fx.clearQueue).toHaveBeenCalledTimes(2);
  });

  it("compaction outranks the turn and a second Esc forces it too", () => {
    const compactionController = new AbortController();
    const turnController = new AbortController();
    const fx = effects();
    const input = {
      compactionController,
      turnController,
      turnRunning: true,
      compactionRunning: true,
    };

    expect(applyInterrupt(input, fx)).toBe("compaction");
    expect(compactionController.signal.aborted).toBe(true);
    expect(turnController.signal.aborted).toBe(true);
    expect(applyInterrupt(input, fx)).toBe("force");
  });

  it("records intent when work runs but no controller exists yet", () => {
    const fx = effects();
    const outcome = applyInterrupt(
      {
        compactionController: null,
        turnController: null,
        turnRunning: true,
        compactionRunning: false,
      },
      fx,
    );
    expect(outcome).toBe("pending");
    expect(fx.recordPendingIntent).toHaveBeenCalledTimes(1);
  });

  it("does nothing when idle", () => {
    const fx = effects();
    expect(
      applyInterrupt(
        {
          compactionController: null,
          turnController: null,
          turnRunning: false,
          compactionRunning: false,
        },
        fx,
      ),
    ).toBe("none");
    expect(fx.clearQueue).not.toHaveBeenCalled();
  });
});

describe("planInterruptedSettle", () => {
  it("rolls back a turn that produced nothing", () => {
    const history = [item("system", "sys"), item("user", "hello")];
    const plan = planInterruptedSettle(
      history,
      { text: "", reasoning: "" },
      "hello",
    );
    expect(plan).toEqual({ rollbackText: "hello", keepPartial: false });
    expect(applyRollback(history)).toEqual([item("system", "sys")]);
  });

  it("rolls back past an empty assistant placeholder", () => {
    const history = [item("user", "hello"), item("assistant", "")];
    const plan = planInterruptedSettle(
      history,
      { text: "", reasoning: "" },
      null,
    );
    expect(plan.rollbackText).toBe("hello");
    expect(applyRollback(history)).toEqual([]);
  });

  it("rolls back a hidden reminder with the turn that followed it", () => {
    const reminder = item("user", "[time reminder]");
    reminder.hidden = true;
    const history = [item("system", "sys"), item("user", "hello"), reminder];
    const plan = planInterruptedSettle(
      history,
      { text: "", reasoning: "" },
      "hello",
    );
    expect(plan).toEqual({ rollbackText: "hello", keepPartial: false });
    expect(applyRollback(history)).toEqual([item("system", "sys")]);
  });

  it("rolls back an empty assistant placeholder past a hidden reminder", () => {
    const reminder = item("user", "[time reminder]");
    reminder.hidden = true;
    const history = [
      item("system", "sys"),
      item("user", "hello"),
      reminder,
      item("assistant", ""),
    ];
    const plan = planInterruptedSettle(
      history,
      { text: "", reasoning: "" },
      "hello",
    );
    expect(plan.rollbackText).toBe("hello");
    expect(applyRollback(history)).toEqual([item("system", "sys")]);
  });

  it("keeps a partial answer", () => {
    const history = [item("user", "hello"), item("assistant", "partial")];
    const plan = planInterruptedSettle(
      history,
      { text: "partial", reasoning: "" },
      "hello",
    );
    expect(plan).toEqual({ keepPartial: true });
  });

  it("keeps a tool-only turn", () => {
    const assistant = item("assistant", "");
    assistant.toolCallStates = [
      { toolCallId: "t1" },
    ] as ChatHistoryItem["toolCallStates"];
    const history = [item("user", "hello"), assistant];
    const plan = planInterruptedSettle(
      history,
      { text: "", reasoning: "" },
      "hello",
    );
    expect(plan.keepPartial).toBe(true);
  });
});
