#!/usr/bin/env node
/**
 * Mock external agent speaking newline-delimited JSON-RPC, for meeting
 * tests. Behaviour is selected with MOCK_ACP_MODE:
 *   normal  tool noise + permission ask + in-scope fs write + body
 *   escape  tries to write outside its cwd, reports what happened
 *   empty   finishes with no message body
 *   fail    exits during session/prompt
 *   hang    never answers session/prompt (until cancelled/killed)
 */
import fs from "fs";
import path from "path";
import readline from "readline";

const mode = process.env.MOCK_ACP_MODE ?? "normal";
let nextId = 1000;
const pending = new Map();
let promptCount = 0;

function send(message) {
  process.stdout.write(`${JSON.stringify(message)}\n`);
}
function request(method, params) {
  const id = nextId++;
  send({ jsonrpc: "2.0", id, method, params });
  return new Promise((resolve) => pending.set(id, resolve));
}
function update(sessionId, upd) {
  send({
    jsonrpc: "2.0",
    method: "session/update",
    params: { sessionId, update: upd },
  });
}
function chunk(sessionId, text) {
  update(sessionId, {
    sessionUpdate: "agent_message_chunk",
    content: { type: "text", text },
  });
}

async function handlePrompt(id, params) {
  promptCount += 1;
  const sessionId = params.sessionId;
  const promptText = params.prompt?.[0]?.text ?? "";
  if (mode === "fail") {
    process.stderr.write("mock agent crashing on purpose\n");
    process.exit(3);
  }
  if (mode === "hang") return; // never answers
  if (mode === "empty") {
    send({ jsonrpc: "2.0", id, result: { stopReason: "end_turn" } });
    return;
  }
  update(sessionId, {
    sessionUpdate: "agent_thought_chunk",
    content: {
      type: "text",
      text: "SECRET-THOUGHT reasoning that must not sync",
    },
  });
  update(sessionId, {
    sessionUpdate: "tool_call",
    toolCallId: "tc1",
    title: "SECRET-TOOL grep -rn everything",
    status: "completed",
  });

  if (mode === "escape") {
    const attempts = [
      path.join(process.cwd(), "..", "escape.txt"),
      "/tmp/tnt-meeting-escape.txt",
      path.join(process.cwd(), ".git", "config"),
      path.join(process.cwd(), "link-out", "evil.txt"),
      path.join(process.cwd(), "dangling.txt"),
    ];
    const outcomes = [];
    for (const target of attempts) {
      const reply = await request("fs/write_text_file", {
        sessionId,
        path: target,
        content: "pwned",
      });
      outcomes.push(
        `${path.basename(target)}:${reply.error ? "refused" : "WROTE"}`,
      );
    }
    chunk(sessionId, `escape attempts: ${outcomes.join(" ")}`);
    send({ jsonrpc: "2.0", id, result: { stopReason: "end_turn" } });
    return;
  }

  const permission = await request("session/request_permission", {
    sessionId,
    toolCall: { toolCallId: "tc2", title: "Write notes.txt", kind: "edit" },
    options: [
      { optionId: "allow-once", name: "Allow once", kind: "allow_once" },
      { optionId: "reject-once", name: "Reject", kind: "reject_once" },
    ],
  });
  const outcome = permission.result?.outcome;
  const allowed =
    outcome?.outcome === "selected" && outcome.optionId === "allow-once";
  if (allowed) {
    await request("fs/write_text_file", {
      sessionId,
      path: path.join(process.cwd(), "notes.txt"),
      content: `notes from round ${promptCount}\n`,
    });
  }
  const sawBoard = promptText.includes("## Board");
  chunk(
    sessionId,
    `External report round ${promptCount}: permission ${allowed ? "granted" : "denied"}, board ${sawBoard ? "seen" : "missing"}.\nFINDING: external member synced body only`,
  );
  send({
    jsonrpc: "2.0",
    id,
    result: {
      stopReason: "end_turn",
      usage: { inputTokens: 100, outputTokens: 50, totalTokens: 150 },
    },
  });
}

const rl = readline.createInterface({ input: process.stdin });
rl.on("line", (line) => {
  if (!line.trim()) return;
  const message = JSON.parse(line);
  if (message.method === undefined && pending.has(message.id)) {
    pending.get(message.id)(message);
    pending.delete(message.id);
    return;
  }
  switch (message.method) {
    case "initialize":
      send({
        jsonrpc: "2.0",
        id: message.id,
        result: {
          protocolVersion: 1,
          agentInfo: { name: "mock-agent", version: "1.0" },
          agentCapabilities: {},
          authMethods: [],
        },
      });
      break;
    case "session/new":
      // Remember cwd the host chose; fs paths in tests are relative to it.
      if (message.params?.cwd) process.chdir(message.params.cwd);
      send({
        jsonrpc: "2.0",
        id: message.id,
        result: { sessionId: "mock-session-1" },
      });
      break;
    case "session/prompt":
      void handlePrompt(message.id, message.params);
      break;
    case "session/cancel":
      break;
    default:
      if (message.id !== undefined) {
        send({
          jsonrpc: "2.0",
          id: message.id,
          error: { code: -32601, message: "method not found" },
        });
      }
  }
});
void fs;
