import { describe, expect, it } from "vitest";

import {
  ACP_PLAN_TOOL_CALL_ID,
  mapSessionUpdate,
  normalizeConfigOptions,
  normalizeModes,
  toolCallContentToText,
} from "./updateMapping";

describe("mapSessionUpdate", () => {
  it("carries mid-edit segments on tool progress updates", () => {
    const { events } = mapSessionUpdate({
      sessionUpdate: "tool_call_update",
      toolCallId: "edit-1",
      name: "Write",
      status: "in_progress",
      content: [
        {
          type: "diff",
          path: "/w/a.ts",
          oldText: "a",
          newText: "ab",
        },
      ],
      _meta: {
        tnt: {
          edit: {
            editId: "edit-1",
            path: "/w/a.ts",
            phase: "segment",
            tool: "Write",
            seq: 7,
          },
        },
      },
    });
    expect(events).toHaveLength(1);
    expect(events[0]).toMatchObject({
      type: "tool.updated",
      toolCallId: "edit-1",
      toolName: "Write",
      status: "calling",
      edit: {
        editId: "edit-1",
        path: "/w/a.ts",
        phase: "segment",
        oldText: "a",
        newText: "ab",
        toolName: "Write",
        seq: 7,
      },
    });
  });

  it("maps agent message text to content.delta", () => {
    const { events } = mapSessionUpdate({
      sessionUpdate: "agent_message_chunk",
      content: { type: "text", text: "hello" },
    });
    expect(events).toEqual([{ type: "content.delta", delta: "hello" }]);
  });

  it("turns non-text message blocks into a notice naming the type", () => {
    const { events } = mapSessionUpdate({
      sessionUpdate: "agent_message_chunk",
      content: { type: "image", data: "…", mimeType: "image/png" },
    });
    expect(events).toHaveLength(1);
    expect(events[0].type).toBe("notice");
    expect(events[0]).toMatchObject({
      message: expect.stringContaining("image"),
    });
  });

  it("maps thought chunks to reasoning.delta", () => {
    const { events } = mapSessionUpdate({
      sessionUpdate: "agent_thought_chunk",
      content: { type: "text", text: "thinking" },
    });
    expect(events).toEqual([{ type: "reasoning.delta", delta: "thinking" }]);
  });

  it("ignores user_message_chunk (already shown locally)", () => {
    expect(
      mapSessionUpdate({
        sessionUpdate: "user_message_chunk",
        content: { type: "text", text: "hi" },
      }).events,
    ).toEqual([]);
  });

  it("maps tool_call to tool.started, preferring name over title", () => {
    const { events } = mapSessionUpdate({
      sessionUpdate: "tool_call",
      toolCallId: "tc1",
      title: "Read file",
      name: "Read",
      rawInput: { path: "a.ts" },
    });
    expect(events).toEqual([
      {
        type: "tool.started",
        toolCallId: "tc1",
        toolName: "Read",
        args: { path: "a.ts" },
      },
    ]);
  });

  it("emits started+finished for an already-completed tool_call", () => {
    const { events } = mapSessionUpdate({
      sessionUpdate: "tool_call",
      toolCallId: "tc1",
      title: "Read file",
      status: "completed",
      content: [{ type: "content", content: { type: "text", text: "body" } }],
    });
    expect(events.map((e) => e.type)).toEqual([
      "tool.started",
      "tool.finished",
    ]);
    expect(events[1]).toMatchObject({ status: "done", result: "body" });
  });

  it.each([
    ["pending", "generated"],
    ["in_progress", "calling"],
  ])("maps tool_call_update %s to tool.updated %s", (status, mapped) => {
    const { events } = mapSessionUpdate(
      { sessionUpdate: "tool_call_update", toolCallId: "tc1", status },
      new Map([["tc1", "Read"]]),
    );
    expect(events).toEqual([
      {
        type: "tool.updated",
        toolCallId: "tc1",
        toolName: "Read",
        status: mapped,
      },
    ]);
  });

  it.each([
    ["completed", "done"],
    ["failed", "errored"],
  ])("maps tool_call_update %s to tool.finished %s", (status, mapped) => {
    const { events } = mapSessionUpdate({
      sessionUpdate: "tool_call_update",
      toolCallId: "tc1",
      title: "Edit",
      status,
      content: [
        {
          type: "diff",
          path: "a.ts",
          oldText: "old",
          newText: "new",
        },
      ],
    });
    expect(events).toHaveLength(1);
    expect(events[0]).toMatchObject({
      type: "tool.finished",
      status: mapped,
      toolName: "Edit",
    });
    const result = (events[0] as { result: string }).result;
    expect(result).toContain("a.ts");
    expect(result).toContain("old");
    expect(result).toContain("new");
  });

  it("falls back to rawOutput text when content is empty", () => {
    const { events } = mapSessionUpdate({
      sessionUpdate: "tool_call_update",
      toolCallId: "tc1",
      status: "completed",
      rawOutput: { ok: true },
    });
    expect(events[0]).toMatchObject({
      result: expect.stringContaining('"ok": true'),
    });
  });

  it("reports unknown tool statuses instead of guessing silently", () => {
    const { events } = mapSessionUpdate({
      sessionUpdate: "tool_call_update",
      toolCallId: "tc1",
      status: "exploded",
    });
    expect(events[0].type).toBe("notice");
    expect(events[1]).toMatchObject({
      type: "tool.updated",
      status: "calling",
    });
  });

  it("maps plan to a started+finished Plan card", () => {
    const { events } = mapSessionUpdate({
      sessionUpdate: "plan",
      entries: [
        { content: "step one", priority: "high", status: "completed" },
        { content: "step two", priority: "low", status: "in_progress" },
        { content: "step three", priority: "medium", status: "pending" },
      ],
    });
    expect(events.map((e) => e.type)).toEqual([
      "tool.started",
      "tool.finished",
    ]);
    expect(events[0]).toMatchObject({
      toolCallId: ACP_PLAN_TOOL_CALL_ID,
      toolName: "Plan",
    });
    const result = (events[1] as { result: string }).result;
    expect(result).toContain("[x] step one");
    expect(result).toContain("[~] step two");
    expect(result).toContain("[ ] step three");
  });

  it("returns config_option_update as kernel state, not events", () => {
    const mapped = mapSessionUpdate({
      sessionUpdate: "config_option_update",
      configOptions: [
        {
          type: "select",
          id: "model",
          name: "Model",
          category: "model",
          currentValue: "a",
          options: [{ value: "a", name: "A" }],
        },
      ],
    });
    expect(mapped.events).toEqual([]);
    expect(mapped.configOptions).toHaveLength(1);
    expect(mapped.configOptions?.[0]).toMatchObject({ id: "model" });
  });

  it("returns current_mode_update as kernel state, not events", () => {
    const mapped = mapSessionUpdate({
      sessionUpdate: "current_mode_update",
      currentModeId: "plan",
    });
    expect(mapped).toEqual({ events: [], currentModeId: "plan" });
  });

  it("summarizes available commands, usage, session info and notices", () => {
    const commands = mapSessionUpdate({
      sessionUpdate: "available_commands_update",
      availableCommands: [{ name: "compact", description: "Compact" }],
    }).events;
    expect(commands[0]).toMatchObject({
      type: "notice",
      message: expect.stringContaining("/compact"),
    });

    const usage = mapSessionUpdate({
      sessionUpdate: "usage_update",
      used: 10,
      size: 100,
      cost: { amount: 0.5, currency: "USD" },
    }).events;
    expect(usage[0]).toMatchObject({
      message: expect.stringContaining("10/100"),
    });

    const info = mapSessionUpdate({
      sessionUpdate: "session_info_update",
      title: "My session",
    }).events;
    expect(info[0]).toMatchObject({
      message: expect.stringContaining("My session"),
    });

    const notice = mapSessionUpdate({
      sessionUpdate: "notice",
      severity: "warning",
      title: "Heads up",
      description: "details",
    }).events;
    expect(notice[0]).toMatchObject({
      message: expect.stringContaining("[warning] Heads up: details"),
    });
  });

  it("maps compaction updates to compaction events and notices", () => {
    expect(
      mapSessionUpdate({
        sessionUpdate: "compaction_update",
        compactionId: "c1",
        status: "in_progress",
      }).events,
    ).toEqual([{ type: "compaction.started" }]);

    const done = mapSessionUpdate({
      sessionUpdate: "compaction_update",
      compactionId: "c1",
      status: "completed",
      summary: [{ type: "text", text: "we did things" }],
    }).events;
    expect(done[0]).toEqual({ type: "compaction.finished" });
    expect(done[1]).toMatchObject({
      type: "notice",
      message: expect.stringContaining("we did things"),
    });

    const chunk = mapSessionUpdate({
      sessionUpdate: "compaction_summary_chunk",
      compactionId: "c1",
      content: { type: "text", text: "partial" },
    }).events;
    expect(chunk[0]).toMatchObject({
      message: expect.stringContaining("partial"),
    });
  });

  it("names unknown update types in a notice", () => {
    const { events } = mapSessionUpdate({ sessionUpdate: "teleport" });
    expect(events[0]).toMatchObject({
      type: "notice",
      message: expect.stringContaining("teleport"),
    });
  });

  it("handles malformed updates", () => {
    expect(mapSessionUpdate(null).events[0].type).toBe("notice");
    expect(mapSessionUpdate({}).events[0].type).toBe("notice");
  });
});

describe("normalizeConfigOptions", () => {
  it("keeps select (flat and grouped) and boolean options", () => {
    const options = normalizeConfigOptions([
      {
        type: "select",
        id: "model",
        name: "Model",
        category: "model",
        currentValue: "a",
        options: [
          {
            group: "g1",
            name: "Group",
            options: [{ value: "a", name: "A", description: "first" }],
          },
        ],
      },
      {
        type: "boolean",
        id: "fast",
        name: "Fast",
        currentValue: true,
      },
    ]);
    expect(options).toHaveLength(2);
    expect(options[0]).toMatchObject({
      type: "select",
      options: [{ group: "g1", options: [{ value: "a" }] }],
    });
    expect(options[1]).toMatchObject({ type: "boolean", currentValue: true });
  });

  it("skips malformed entries and unknown types", () => {
    const options = normalizeConfigOptions([
      { type: "select", id: "x" },
      { type: "slider", id: "y", name: "Y", currentValue: 3 },
      "nope",
      { type: "boolean", id: "ok", name: "OK", currentValue: false },
    ]);
    expect(options.map((o) => o.id)).toEqual(["ok"]);
    expect(normalizeConfigOptions("nope")).toEqual([]);
  });
});

describe("normalizeModes", () => {
  it("validates mode state", () => {
    expect(
      normalizeModes({
        currentModeId: "code",
        availableModes: [{ id: "code", name: "Code" }],
      }),
    ).toEqual({
      currentModeId: "code",
      availableModes: [{ id: "code", name: "Code", description: null }],
    });
    expect(normalizeModes(null)).toBeNull();
    expect(normalizeModes({ availableModes: [] })).toBeNull();
  });
});

describe("edit lifecycle mapping", () => {
  it("carries ACP diff content and _meta.tnt.edit onto tool events", () => {
    const started = mapSessionUpdate({
      sessionUpdate: "tool_call",
      toolCallId: "edit-1",
      name: "Edit",
      rawInput: { file_path: "a.ts" },
      _meta: {
        tnt: { edit: { editId: "edit-1", path: "a.ts", phase: "begin" } },
      },
    });
    expect(started.events[0]).toMatchObject({
      type: "tool.started",
      edit: {
        editId: "edit-1",
        path: "a.ts",
        phase: "begin",
        toolName: "Edit",
      },
    });
    const finished = mapSessionUpdate({
      sessionUpdate: "tool_call_update",
      toolCallId: "edit-1",
      status: "completed",
      content: [
        { type: "content", content: { type: "text", text: "edited" } },
        { type: "diff", path: "a.ts", oldText: "old", newText: "new" },
      ],
      _meta: {
        tnt: { edit: { editId: "edit-1", path: "a.ts", phase: "end" } },
      },
    });
    expect(finished.events[0]).toMatchObject({
      type: "tool.finished",
      edit: {
        editId: "edit-1",
        path: "a.ts",
        phase: "end",
        oldText: "old",
        newText: "new",
      },
    });
  });
});

describe("toolCallContentToText", () => {
  it("renders text, diff and terminal content honestly", () => {
    const text = toolCallContentToText([
      { type: "content", content: { type: "text", text: "out" } },
      { type: "diff", path: "b.ts", newText: "created" },
      { type: "terminal", terminalId: "t1" },
      { type: "mystery" },
    ]);
    expect(text).toContain("out");
    expect(text).toContain("Diff: b.ts");
    expect(text).toContain("(new file)");
    expect(text).toContain("not captured");
    expect(text).toContain("mystery");
  });
});
