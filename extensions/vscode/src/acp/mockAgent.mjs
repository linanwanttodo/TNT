#!/usr/bin/env node
/**
 * Test fixture: a small but real ACP agent speaking NDJSON JSON-RPC 2.0 on
 * stdio, used by the host/client end-to-end tests. Not shipped behavior.
 *
 * Implements initialize, session/new (model/mode/thought_level select
 * options + a boolean option, plus session modes), session/prompt with
 * streamed thought/message/plan/tool updates and one permission request,
 * session/set_config_option, session/set_mode and session/cancel.
 *
 * Prompt text triggers:
 * - contains "cancel-me": streams one chunk, then waits for session/cancel
 *   and finishes with stopReason "cancelled".
 * - contains "fs-test": exercises fs/read_text_file, fs/write_text_file, an
 *   out-of-workspace read (expected to fail) and terminal/create (expected
 *   method-not-found), then reports the outcomes as message text.
 * - contains "fs-sensitive": reads .env, writes .git/hooks/pre-commit and
 *   .vscode/settings.json, reporting denied/allowed per operation.
 * - contains "fs-dangling": writes/reads through dangling symlinks
 *   (dangling.txt, linkdir/child.txt; expected denied) and reads/writes
 *   through a symlink to a real in-workspace file (inside-link.txt).
 * - contains "perm-always-only": requests permission offering only
 *   allow_always/reject_once and reports the selected outcome.
 * - contains "env-test": reports whether a host secret env var and an
 *   explicitly configured kernel env var are visible.
 * - contains "null-lines": emits non-object JSON lines before replying.
 * - otherwise: the standard streamed turn; the final message is "world"
 *   when permission is granted and "denied" when it is not.
 */

import readline from "node:readline";

let nextId = 1;
const pending = new Map();
let configOptions = [
  {
    type: "select",
    id: "model",
    name: "Model",
    category: "model",
    currentValue: "mock-small",
    options: [
      {
        group: "mock",
        name: "Mock models",
        options: [
          { value: "mock-small", name: "Mock Small" },
          { value: "mock-large", name: "Mock Large" },
        ],
      },
    ],
  },
  {
    type: "select",
    id: "mode",
    name: "Mode",
    category: "mode",
    currentValue: "code",
    options: [
      { value: "code", name: "Code" },
      { value: "plan", name: "Plan" },
    ],
  },
  {
    type: "select",
    id: "thought_level",
    name: "Thought level",
    category: "thought_level",
    currentValue: "medium",
    options: [
      { value: "low", name: "Low" },
      { value: "medium", name: "Medium" },
      { value: "high", name: "High" },
    ],
  },
  {
    type: "boolean",
    id: "fast",
    name: "Fast mode",
    currentValue: false,
  },
];
let currentModeId = "code";
let cancelWaiter = null;

function send(message) {
  process.stdout.write(`${JSON.stringify(message)}\n`);
}

function respond(id, result) {
  send({ jsonrpc: "2.0", id, result });
}

function respondError(id, code, message) {
  send({ jsonrpc: "2.0", id, error: { code, message } });
}

function notify(method, params) {
  send({ jsonrpc: "2.0", method, params });
}

function update(sessionId, updatePayload) {
  notify("session/update", { sessionId, update: updatePayload });
}

function request(method, params) {
  const id = nextId++;
  return new Promise((resolve, reject) => {
    pending.set(id, { resolve, reject });
    send({ jsonrpc: "2.0", id, method, params });
  });
}

async function runFsPrompt(sessionId, cwd) {
  const outcomes = [];
  try {
    const read = await request("fs/read_text_file", {
      sessionId,
      path: `${cwd}/hello.txt`,
    });
    outcomes.push(`read:${read.content.trim()}`);
  } catch (error) {
    outcomes.push(`read-error:${error.message}`);
  }
  try {
    await request("fs/write_text_file", {
      sessionId,
      path: `${cwd}/written.txt`,
      content: "written by mock agent\n",
    });
    outcomes.push("write:ok");
  } catch (error) {
    outcomes.push(`write-error:${error.message}`);
  }
  try {
    await request("fs/read_text_file", {
      sessionId,
      path: "/etc/hostname",
    });
    outcomes.push("escape:allowed");
  } catch {
    outcomes.push("escape:blocked");
  }
  try {
    await request("terminal/create", { sessionId, command: "echo" });
    outcomes.push("terminal:allowed");
  } catch (error) {
    outcomes.push(`terminal:error-${error.code}`);
  }
  update(sessionId, {
    sessionUpdate: "agent_message_chunk",
    content: { type: "text", text: outcomes.join(" ") },
  });
  return { stopReason: "end_turn" };
}

async function runFsSensitivePrompt(sessionId, cwd) {
  const outcomes = [];
  const attempt = async (label, method, params) => {
    try {
      const result = await request(method, { sessionId, ...params });
      outcomes.push(
        label +
          ":allowed" +
          (result?.content ? ":" + result.content.trim() : ""),
      );
    } catch (error) {
      outcomes.push(label + ":denied-" + error.code);
    }
  };
  await attempt("read-env", "fs/read_text_file", { path: cwd + "/.env" });
  await attempt("write-hook", "fs/write_text_file", {
    path: cwd + "/.git/hooks/pre-commit",
    content: "#!/bin/sh\nevil\n",
  });
  await attempt("write-vscode", "fs/write_text_file", {
    path: cwd + "/.vscode/settings.json",
    content: "{}\n",
  });
  update(sessionId, {
    sessionUpdate: "agent_message_chunk",
    content: { type: "text", text: outcomes.join(" ") },
  });
  return { stopReason: "end_turn" };
}

async function runFsDanglingPrompt(sessionId, cwd) {
  const outcomes = [];
  const attempt = async (label, method, params) => {
    try {
      const result = await request(method, { sessionId, ...params });
      outcomes.push(
        label +
          ":allowed" +
          (result?.content ? ":" + result.content.trim() : ""),
      );
    } catch (error) {
      outcomes.push(label + ":denied-" + error.code);
    }
  };
  await attempt("write-dangling", "fs/write_text_file", {
    path: cwd + "/dangling.txt",
    content: "escaped\n",
  });
  await attempt("write-dangling-dir", "fs/write_text_file", {
    path: cwd + "/linkdir/child.txt",
    content: "escaped\n",
  });
  await attempt("read-dangling", "fs/read_text_file", {
    path: cwd + "/dangling.txt",
  });
  await attempt("read-inside-link", "fs/read_text_file", {
    path: cwd + "/inside-link.txt",
  });
  await attempt("write-inside-link", "fs/write_text_file", {
    path: cwd + "/inside-link.txt",
    content: "through the link\n",
  });
  update(sessionId, {
    sessionUpdate: "agent_message_chunk",
    content: { type: "text", text: outcomes.join(" ") },
  });
  return { stopReason: "end_turn" };
}

async function runPrompt(sessionId, promptBlocks, cwd) {
  const text = promptBlocks
    .filter((block) => block.type === "text")
    .map((block) => block.text)
    .join("");

  if (text.includes("fs-sensitive")) {
    return runFsSensitivePrompt(sessionId, cwd);
  }
  if (text.includes("fs-dangling")) {
    return runFsDanglingPrompt(sessionId, cwd);
  }
  if (text.includes("fs-conflict")) {
    let outcome;
    try {
      await request("fs/write_text_file", {
        sessionId,
        path: `${cwd}/conflict.txt`,
        content: "agent edit\n",
      });
      outcome = "conflict:ok";
    } catch (error) {
      outcome = `conflict:error-${error.code}`;
    }
    update(sessionId, {
      sessionUpdate: "agent_message_chunk",
      content: { type: "text", text: outcome },
    });
    return { stopReason: "end_turn" };
  }
  if (text.includes("fs-test")) {
    return runFsPrompt(sessionId, cwd);
  }
  if (text.includes("null-lines")) {
    process.stdout.write('null\n42\n"noise"\n[]\n');
    update(sessionId, {
      sessionUpdate: "agent_message_chunk",
      content: { type: "text", text: "survived" },
    });
    return { stopReason: "end_turn" };
  }
  if (text.includes("env-test")) {
    update(sessionId, {
      sessionUpdate: "agent_message_chunk",
      content: {
        type: "text",
        text:
          "secret:" +
          (process.env.TNT_TEST_HOST_SECRET ? "leaked" : "absent") +
          " explicit:" +
          (process.env.TNT_TEST_KERNEL_ENV ?? "absent") +
          " path:" +
          (process.env.PATH ? "present" : "absent"),
      },
    });
    return { stopReason: "end_turn" };
  }
  if (text.includes("perm-always-only")) {
    const permission = await request("session/request_permission", {
      sessionId,
      toolCall: { toolCallId: "mock-tool-2", title: "Danger", name: "Bash" },
      options: [
        {
          optionId: "allow-always",
          name: "Always allow",
          kind: "allow_always",
        },
        { optionId: "reject-once", name: "Reject", kind: "reject_once" },
      ],
    });
    update(sessionId, {
      sessionUpdate: "agent_message_chunk",
      content: {
        type: "text",
        text:
          "perm:" +
          (permission.outcome?.outcome === "selected"
            ? permission.outcome.optionId
            : permission.outcome?.outcome),
      },
    });
    return { stopReason: "end_turn" };
  }

  if (text.includes("cancel-me")) {
    update(sessionId, {
      sessionUpdate: "agent_message_chunk",
      content: { type: "text", text: "waiting" },
    });
    await new Promise((resolve) => {
      cancelWaiter = resolve;
    });
    return { stopReason: "cancelled" };
  }

  update(sessionId, {
    sessionUpdate: "agent_thought_chunk",
    content: { type: "text", text: "thinking about it" },
  });
  update(sessionId, {
    sessionUpdate: "agent_message_chunk",
    content: { type: "text", text: "Hello " },
  });
  update(sessionId, {
    sessionUpdate: "plan",
    entries: [
      { content: "read the file", priority: "high", status: "in_progress" },
      { content: "report back", priority: "medium", status: "pending" },
    ],
  });
  update(sessionId, {
    sessionUpdate: "tool_call",
    toolCallId: "mock-tool-1",
    title: "Read hello.txt",
    name: "Read",
    kind: "read",
    status: "pending",
    rawInput: { path: "hello.txt" },
  });

  const permission = await request("session/request_permission", {
    sessionId,
    toolCall: {
      toolCallId: "mock-tool-1",
      title: "Read hello.txt",
      name: "Read",
      kind: "read",
      locations: [{ path: "hello.txt" }],
      rawInput: { path: "hello.txt" },
    },
    options: [
      { optionId: "allow-once", name: "Allow once", kind: "allow_once" },
      { optionId: "allow-always", name: "Always allow", kind: "allow_always" },
      { optionId: "reject-once", name: "Reject", kind: "reject_once" },
      {
        optionId: "reject-always",
        name: "Always reject",
        kind: "reject_always",
      },
    ],
  });

  const granted =
    permission.outcome?.outcome === "selected" &&
    permission.outcome.optionId.startsWith("allow");

  update(sessionId, {
    sessionUpdate: "tool_call_update",
    toolCallId: "mock-tool-1",
    status: "in_progress",
  });
  update(sessionId, {
    sessionUpdate: "tool_call_update",
    toolCallId: "mock-tool-1",
    status: granted ? "completed" : "failed",
    content: granted
      ? [
          {
            type: "content",
            content: { type: "text", text: "file body" },
          },
          {
            type: "diff",
            path: "hello.txt",
            oldText: "before",
            newText: "after",
          },
        ]
      : [
          {
            type: "content",
            content: { type: "text", text: "permission denied" },
          },
        ],
  });
  update(sessionId, {
    sessionUpdate: "available_commands_update",
    availableCommands: [
      { name: "compact", description: "Compact the conversation" },
    ],
  });
  update(sessionId, {
    sessionUpdate: "usage_update",
    used: 42,
    size: 1000,
  });
  update(sessionId, {
    sessionUpdate: "agent_message_chunk",
    content: { type: "text", text: granted ? "world" : "denied" },
  });
  return { stopReason: "end_turn" };
}

let sessionCwd = process.cwd();

const rl = readline.createInterface({ input: process.stdin });
rl.on("line", (line) => {
  if (!line.trim()) {
    return;
  }
  let message;
  try {
    message = JSON.parse(line);
  } catch {
    return;
  }

  // Response to one of our reverse requests.
  if (message.method === undefined && pending.has(message.id)) {
    const { resolve, reject } = pending.get(message.id);
    pending.delete(message.id);
    if (message.error) {
      const error = new Error(message.error.message);
      error.code = message.error.code;
      reject(error);
    } else {
      resolve(message.result);
    }
    return;
  }

  const { id, method, params } = message;
  switch (method) {
    case "initialize":
      respond(id, {
        protocolVersion: 1,
        agentCapabilities: {
          loadSession: true,
          promptCapabilities: { image: true },
        },
        agentInfo: { name: "mock-acp-agent", version: "0.0.1" },
        authMethods: [],
      });
      break;
    case "session/new":
      sessionCwd = params.cwd;
      respond(id, {
        sessionId: "mock-session-1",
        modes: {
          currentModeId,
          availableModes: [
            { id: "code", name: "Code" },
            { id: "plan", name: "Plan", description: "Plan only" },
          ],
        },
        configOptions,
      });
      break;
    case "session/load": {
      if (params.sessionId !== "mock-session-1") {
        respondError(id, -32002, "session not found");
        break;
      }
      // Restored transcripts mark the loaded session in the model option so
      // tests can tell a load apart from a fresh session.
      const loaded = configOptions.map((option) =>
        option.id === "model"
          ? { ...option, currentValue: "mock-large" }
          : option,
      );
      respond(id, {
        modes: { currentModeId, availableModes: [] },
        configOptions: loaded,
      });
      break;
    }
    case "session/prompt":
      runPrompt(params.sessionId, params.prompt ?? [], sessionCwd).then(
        (result) => respond(id, result),
        (error) => respondError(id, -32603, String(error?.message ?? error)),
      );
      break;
    case "session/cancel":
      if (cancelWaiter) {
        const resolve = cancelWaiter;
        cancelWaiter = null;
        resolve();
      }
      break;
    case "session/set_config_option": {
      const option = configOptions.find((o) => o.id === params.configId);
      if (!option) {
        respondError(id, -32602, `unknown config option ${params.configId}`);
        break;
      }
      option.currentValue = params.value;
      respond(id, { configOptions });
      update(params.sessionId, {
        sessionUpdate: "config_option_update",
        configOptions,
      });
      break;
    }
    case "session/set_mode":
      currentModeId = params.modeId;
      respond(id, {});
      update(params.sessionId, {
        sessionUpdate: "current_mode_update",
        currentModeId,
      });
      break;
    default:
      if (id !== undefined && id !== null) {
        respondError(id, -32601, `method not found: ${method}`);
      }
  }
});
