import * as fs from "node:fs";
import * as os from "node:os";
import * as path from "node:path";

import type { AgentEventInput } from "core/protocol/agentEvents.js";
import { afterEach, describe, expect, it } from "vitest";

import { runWithEngineServices } from "../engine/context.js";
import { ToolPermissionManager } from "core/permissions/permissionManager.js";
import type { ToolPermissionPolicy } from "core/permissions/types.js";

import {
  CODE_MODE_TOOLS,
  codeTool,
  isCodeModeEnabled,
} from "core/tools/codeMode.js";

describe("code mode pilot", () => {
  afterEach(() => {
    delete process.env.TNT_CODE_MODE;
  });

  it("is off by default and env can enable it", () => {
    process.env.TNT_CODE_MODE = "0";
    expect(isCodeModeEnabled()).toBe(false);
    process.env.TNT_CODE_MODE = "1";
    expect(isCodeModeEnabled()).toBe(true);
  });

  it("exposes exactly ten read-only tools", () => {
    expect(CODE_MODE_TOOLS).toHaveLength(10);
    expect(CODE_MODE_TOOLS.every((t) => t.readonly)).toBe(true);
    expect(codeTool.readonly).toBe(true);
  });
});

/**
 * The IDE host runs the same Code tool with interactive permissions: an
 * inner call the policy marks "ask" must surface as a permission request
 * the surface can answer, not a silent denial, and every inner call is
 * reported as a child event of the Code call.
 */
describe("code mode inner-call permissions (IDE host shape)", () => {
  const dirs: string[] = [];

  afterEach(() => {
    for (const dir of dirs.splice(0)) {
      fs.rmSync(dir, { recursive: true, force: true });
    }
  });

  function fixture(policies: ToolPermissionPolicy[], interactive = true) {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-code-ide-"));
    dirs.push(dir);
    const filepath = path.join(dir, "note.txt");
    fs.writeFileSync(filepath, "hello code mode\n");
    const events: AgentEventInput[] = [];
    const permissionManager = new ToolPermissionManager();
    const services = {
      toolPermissions: {
        isHeadless: () => false,
        getState: () => ({
          permissions: { policies },
          currentMode: "default",
          isHeadless: false,
          modePolicyCount: 0,
        }),
        getCurrentMode: () => "default",
      },
      permissionManager,
      interactivePermissions: interactive,
      publishEvent: (event: AgentEventInput) => events.push(event),
    };
    const run = (script: string) =>
      runWithEngineServices(services as never, () =>
        codeTool.run({ script }, { toolCallId: "code-1" } as never),
      ) as Promise<string>;
    return { dir, filepath, events, permissionManager, run };
  }

  async function answerWhenAsked(
    manager: ToolPermissionManager,
    approve: boolean,
  ): Promise<void> {
    for (let i = 0; i < 200; i++) {
      const [requestId] = manager.getPendingRequestIds();
      if (requestId) {
        if (approve) {
          manager.approveRequest(requestId);
        } else {
          manager.rejectRequest(requestId);
        }
        return;
      }
      await new Promise((resolve) => setTimeout(resolve, 10));
    }
    throw new Error("permission was never requested");
  }

  it("asks per inner call and runs it after approval", async () => {
    const { filepath, events, permissionManager, run } = fixture([
      { tool: "Read", permission: "ask" },
    ]);
    const pending = run(
      `const text = await tools.Read({ filepath: ${JSON.stringify(filepath)} }); return text.trim();`,
    );
    await answerWhenAsked(permissionManager, true);
    const result = await pending;

    expect(result).toContain("hello code mode");
    const asked = events.find((e) => e.type === "permission.requested");
    expect(asked).toMatchObject({
      toolName: "Read",
      toolCallId: "code-1-0",
      parentToolCallId: "code-1",
    });
    expect(events.map((e) => e.type)).toEqual([
      "tool.started",
      "permission.requested",
      "permission.resolved",
      "tool.finished",
    ]);
    expect(events.at(-1)).toMatchObject({
      status: "done",
      parentToolCallId: "code-1",
    });
  });

  it("a denied inner call throws a catchable PermissionDenied", async () => {
    const { filepath, events, permissionManager, run } = fixture([
      { tool: "Read", permission: "ask" },
    ]);
    const pending = run(
      `try { await tools.Read({ filepath: ${JSON.stringify(filepath)} }); return "ran"; } catch (e) { return e.name; }`,
    );
    await answerWhenAsked(permissionManager, false);

    expect(await pending).toContain("PermissionDenied");
    expect(events.at(-1)).toMatchObject({
      type: "tool.finished",
      status: "canceled",
      parentToolCallId: "code-1",
    });
  });

  it("an excluded inner tool is denied without a prompt", async () => {
    const { filepath, events, run } = fixture([
      { tool: "Read", permission: "exclude" },
    ]);
    const result = await run(
      `try { await tools.Read({ filepath: ${JSON.stringify(filepath)} }); return "ran"; } catch (e) { return e.name; }`,
    );

    expect(result).toContain("PermissionDenied");
    expect(events.some((e) => e.type === "permission.requested")).toBe(false);
  });

  it("without an interactive surface an ask stays fail-closed", async () => {
    const { filepath, events, run } = fixture(
      [{ tool: "Read", permission: "ask" }],
      false,
    );
    const result = await run(
      `try { await tools.Read({ filepath: ${JSON.stringify(filepath)} }); return "ran"; } catch (e) { return e.name; }`,
    );

    expect(result).toContain("PermissionDenied");
    expect(events.some((e) => e.type === "permission.requested")).toBe(false);
  });

  it("scripts cannot reach write tools, agent(), or host globals", async () => {
    const { dir, run } = fixture([{ tool: "*", permission: "allow" }]);
    const target = path.join(dir, "pwned.txt");
    const result = await run(`
      const seen = [];
      seen.push(typeof tools.Write);
      seen.push(typeof tools.Bash);
      seen.push(typeof agent);
      try { await agent("do something"); seen.push("agent-ran"); }
      catch { seen.push("agent-blocked"); }
      return seen.join(",");
    `);

    expect(result).toContain("undefined,undefined,undefined,agent-blocked");
    expect(fs.existsSync(target)).toBe(false);
  });

  it("escape-shaped scripts are rejected before running", async () => {
    const { run } = fixture([{ tool: "*", permission: "allow" }]);
    await expect(
      run(`return this.constructor.constructor("return process")();`),
    ).rejects.toThrow(/rejected|failed/);
    await expect(run(`return require("node:fs");`)).rejects.toThrow(
      /rejected|failed/,
    );
  });
});
