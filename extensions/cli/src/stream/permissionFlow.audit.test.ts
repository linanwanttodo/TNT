import fs from "fs";
import os from "os";
import path from "path";

import { readPermissionAudit } from "core/permissions/auditLog.js";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { resetAutoDenialState } from "core/permissions/autoModeBindings.js";
import { services } from "../services/index.js";

import { checkToolPermissionApproval } from "core/stream/streamChatResponse.helpers.js";

const writeCall = (path = "notes.txt") => ({
  id: "call-1",
  name: "Write",
  arguments: { filepath: path, content: "hello" },
});

const autoContextWith = (content: string) => ({
  llmApi: {
    chatCompletionNonStream: vi.fn(async () => ({
      choices: [{ message: { content } }],
    })),
  },
  model: { model: "test-model" },
  history: [],
});

let previousGlobalDir: string | undefined;
let testRoot: string;

beforeEach(async () => {
  previousGlobalDir = process.env.TNT_GLOBAL_DIR;
  testRoot = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-permission-audit-"));
  process.env.TNT_GLOBAL_DIR = testRoot;
  resetAutoDenialState();
  await services.toolPermissions.doInitialize({ mode: "auto" });
});

afterEach(() => {
  fs.rmSync(testRoot, { recursive: true, force: true });
  if (previousGlobalDir === undefined) delete process.env.TNT_GLOBAL_DIR;
  else process.env.TNT_GLOBAL_DIR = previousGlobalDir;
});

describe("automatic permission decisions in the audit trail", () => {
  it("records an auto-mode approval and denial with the classifier source", async () => {
    const writeAskPolicies = {
      policies: [{ tool: "Write", permission: "ask" as const }],
    };

    const allowed = await checkToolPermissionApproval(
      writeAskPolicies as any,
      writeCall("../outside.txt") as any,
      undefined,
      false,
      {
        autoContext: autoContextWith(
          '{"allow": true, "reason": "writes the file the user asked for"}',
        ),
      },
    );
    expect(allowed.approved).toBe(true);

    const denied = await checkToolPermissionApproval(
      writeAskPolicies as any,
      writeCall("../outside.txt") as any,
      undefined,
      false,
      {
        autoContext: autoContextWith(
          '{"allow": false, "reason": "overwrites a file outside the workspace"}',
        ),
      },
    );
    expect(denied.approved).toBe(false);

    const entries = readPermissionAudit();
    expect(entries).toHaveLength(2);
    expect(entries[0]).toMatchObject({
      toolName: "Write",
      decision: "approved",
      source: "auto",
      mode: "auto",
    });
    expect(entries[0]?.arguments).toContain("../outside.txt");
    expect(entries[1]).toMatchObject({
      toolName: "Write",
      decision: "denied",
      source: "auto",
      mode: "auto",
    });
    expect(entries[1]?.reason).toContain(
      "overwrites a file outside the workspace",
    );
  });

  it("records a policy exclusion as a policy denial", async () => {
    const result = await checkToolPermissionApproval(
      { policies: [{ tool: "Bash", permission: "exclude" }] } as any,
      {
        id: "call-2",
        name: "Bash",
        arguments: { command: "rm -rf build" },
      } as any,
      undefined,
      false,
    );

    expect(result.approved).toBe(false);
    const entries = readPermissionAudit();
    expect(entries).toHaveLength(1);
    expect(entries[0]).toMatchObject({
      toolName: "Bash",
      decision: "denied",
      source: "policy",
      mode: "auto",
    });
    expect(entries[0]?.arguments).toContain("rm -rf build");
  });

  it("records a headless ask refusal as a policy denial", async () => {
    await services.toolPermissions.doInitialize({ mode: "default" });

    const result = await checkToolPermissionApproval(
      { policies: [{ tool: "Write", permission: "ask" }] } as any,
      writeCall() as any,
      undefined,
      true,
    );

    expect(result.approved).toBe(false);
    const entries = readPermissionAudit();
    expect(entries).toHaveLength(1);
    expect(entries[0]).toMatchObject({
      toolName: "Write",
      decision: "denied",
      source: "policy",
      mode: "default",
    });
  });
});
