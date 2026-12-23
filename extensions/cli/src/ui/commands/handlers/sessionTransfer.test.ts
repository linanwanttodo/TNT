import type { Session } from "core/index.js";
import { beforeEach, describe, expect, it, vi } from "vitest";

const currentSession: Session = {
  sessionId: "11111111-2222-3333-4444-555555555555",
  title: "Demo session",
  workspaceDirectory: "/work/tnt",
  history: [{ message: { role: "user", content: "hello" }, contextItems: [] }],
};

vi.mock("../../../session/index.js", () => ({
  getCurrentSession: () => currentSession,
}));

vi.mock("../../../session/store.js", () => ({
  sessionStore: {
    readTree: () => ({
      leafId: "msg-2",
      nodes: [
        {
          id: "msg-1",
          parentId: null,
          role: "user",
          preview: "hello",
          timestamp: "2026-01-02T03:04:05.000Z",
          compaction: false,
          branchSummary: false,
          hidden: false,
        },
        {
          id: "msg-2",
          parentId: "msg-1",
          role: "assistant",
          preview: "summary",
          timestamp: "2026-01-02T03:04:06.000Z",
          compaction: false,
          branchSummary: true,
          hidden: false,
        },
      ],
    }),
  },
}));

const writeSessionHtml = vi.fn();

vi.mock("../../../export/htmlExport.js", async () => {
  const actual = await vi.importActual<
    typeof import("../../../export/htmlExport.js")
  >("../../../export/htmlExport.js");
  return {
    ...actual,
    writeSessionHtml: (...args: unknown[]) => writeSessionHtml(...args),
  };
});

import { HtmlExportError } from "../../../export/htmlExport.js";

import { handleExport } from "./sessionTransfer.js";

describe("handleExport", () => {
  beforeEach(() => {
    writeSessionHtml.mockReset();
    writeSessionHtml.mockReturnValue("/work/tnt/tnt-session-demo.html");
  });

  it("opens the JSON picker when no format is given", () => {
    expect(handleExport([])).toEqual({ exit: false, openExportSelector: true });
  });

  it("writes the current session as HTML", () => {
    const result = handleExport(["html"]);
    expect(writeSessionHtml).toHaveBeenCalledTimes(1);
    const [session, target, options] = writeSessionHtml.mock.calls[0];
    expect(session).toBe(currentSession);
    expect(target).toBe("");
    expect(options.branchSummaryIds).toEqual(new Set(["msg-2"]));
    expect(result.output).toContain("/work/tnt/tnt-session-demo.html");
  });

  it("passes a path through, spaces included", () => {
    handleExport(["html", "out", "dir/session.html"]);
    expect(writeSessionHtml.mock.calls[0][1]).toBe("out dir/session.html");
  });

  it("accepts the format in any case", () => {
    handleExport(["HTML", "page.html"]);
    expect(writeSessionHtml.mock.calls[0][1]).toBe("page.html");
  });

  it("opens the picker for the JSON format by name", () => {
    expect(handleExport(["json"])).toEqual({
      exit: false,
      openExportSelector: true,
    });
  });

  it("explains the usage for an unknown format", () => {
    const result = handleExport(["pdf"]);
    expect(writeSessionHtml).not.toHaveBeenCalled();
    expect(result.output).toContain("/export html");
  });

  it("prints the readable reason when the write fails", () => {
    writeSessionHtml.mockImplementation(() => {
      throw new HtmlExportError("Cannot write the export: /x is a directory");
    });
    const result = handleExport(["html", "/x"]);
    expect(result.output).toContain("is a directory");
    expect(result.exit).toBe(false);
  });
});
