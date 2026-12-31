/**
 * Minimal ACP agent fixture speaking NDJSON JSON-RPC 2.0 over stdio.
 * Prompt text drives the scenario:
 * - "cancel-me": streams one chunk, waits for session/cancel, returns "cancelled".
 * - "fs": exercises fs/read_text_file, fs/write_text_file and an unknown method.
 * - "crash": exits the process without replying.
 * - anything else: streams thought/message/plan/tool updates and asks for permission.
 */
import readline from "node:readline"

let nextId = 1
const pending = new Map()
const options = [
  {
    type: "select",
    id: "model",
    name: "Model",
    category: "model",
    currentValue: "mock-small",
    options: [
      { value: "mock-small", name: "Mock Small" },
      { value: "mock-large", name: "Mock Large" },
    ],
  },
  {
    type: "boolean",
    id: "fast",
    name: "Fast mode",
    currentValue: false,
  },
]
let currentModeId = "code"
let cancelWaiter

function send(message) {
  process.stdout.write(`${JSON.stringify(message)}\n`)
}

function respond(id, result) {
  send({ jsonrpc: "2.0", id, result })
}

function respondError(id, code, message) {
  send({ jsonrpc: "2.0", id, error: { code, message } })
}

function notify(method, params) {
  send({ jsonrpc: "2.0", method, params })
}

function update(sessionId, payload) {
  notify("session/update", { sessionId, update: payload })
}

function request(method, params) {
  const id = nextId++
  return new Promise((resolve, reject) => {
    pending.set(id, { resolve, reject })
    send({ jsonrpc: "2.0", id, method, params })
  })
}

async function runFs(sessionId, cwd) {
  const outcomes = []
  try {
    const read = await request("fs/read_text_file", { sessionId, path: `${cwd}/hello.txt` })
    outcomes.push(`read:${read.content.trim()}`)
  } catch (error) {
    outcomes.push(`read-error:${error.message}`)
  }
  try {
    await request("fs/write_text_file", { sessionId, path: `${cwd}/written.txt`, content: "written by mock\n" })
    outcomes.push("write:ok")
  } catch (error) {
    outcomes.push(`write-error:${error.message}`)
  }
  try {
    await request("terminal/create", { sessionId, command: "echo" })
    outcomes.push("terminal:allowed")
  } catch (error) {
    outcomes.push(`terminal:error-${error.code}`)
  }
  update(sessionId, { sessionUpdate: "agent_message_chunk", content: { type: "text", text: outcomes.join(" ") } })
  return { stopReason: "end_turn" }
}

async function runPrompt(sessionId, blocks, cwd) {
  const text = blocks
    .filter((block) => block.type === "text")
    .map((block) => block.text)
    .join("")

  if (text.includes("cancel-me")) {
    update(sessionId, { sessionUpdate: "agent_message_chunk", content: { type: "text", text: "waiting" } })
    await new Promise((resolve) => {
      cancelWaiter = resolve
    })
    return { stopReason: "cancelled" }
  }
  if (text.includes("crash")) {
    process.exit(3)
  }
  if (text.includes("fs")) {
    return runFs(sessionId, cwd)
  }

  update(sessionId, { sessionUpdate: "agent_thought_chunk", content: { type: "text", text: "thinking" } })
  update(sessionId, { sessionUpdate: "agent_message_chunk", content: { type: "text", text: "Hello " } })
  update(sessionId, {
    sessionUpdate: "plan",
    entries: [
      { content: "read the file", priority: "high", status: "in_progress" },
      { content: "report back", priority: "medium", status: "pending" },
    ],
  })
  update(sessionId, {
    sessionUpdate: "tool_call",
    toolCallId: "mock-tool-1",
    title: "Read hello.txt",
    kind: "read",
    status: "pending",
  })
  const permission = await request("session/request_permission", {
    sessionId,
    toolCall: { toolCallId: "mock-tool-1", title: "Read hello.txt", kind: "read" },
    options: [
      { optionId: "allow-once", name: "Allow once", kind: "allow_once" },
      { optionId: "reject-once", name: "Reject", kind: "reject_once" },
    ],
  })
  const granted = permission.outcome?.outcome === "selected" && permission.outcome.optionId.startsWith("allow")
  update(sessionId, { sessionUpdate: "tool_call_update", toolCallId: "mock-tool-1", status: granted ? "completed" : "failed" })
  update(sessionId, {
    sessionUpdate: "available_commands_update",
    availableCommands: [{ name: "compact", description: "Compact the conversation" }],
  })
  update(sessionId, { sessionUpdate: "usage_update", used: 42, size: 1000 })
  update(sessionId, { sessionUpdate: "agent_message_chunk", content: { type: "text", text: granted ? "world" : "denied" } })
  return { stopReason: "end_turn" }
}

let sessionCwd = process.cwd()

const rl = readline.createInterface({ input: process.stdin })
rl.on("line", (line) => {
  if (!line.trim()) return
  let message
  try {
    message = JSON.parse(line)
  } catch {
    return
  }

  if (message.method === undefined && pending.has(message.id)) {
    const { resolve, reject } = pending.get(message.id)
    pending.delete(message.id)
    if (message.error) {
      const error = new Error(message.error.message)
      error.code = message.error.code
      reject(error)
    } else {
      resolve(message.result)
    }
    return
  }

  const { id, method, params } = message
  switch (method) {
    case "initialize":
      respond(id, {
        protocolVersion: 1,
        agentCapabilities: { loadSession: true },
        agentInfo: { name: "mock-acp-agent", version: "0.0.1" },
        authMethods: [],
      })
      break
    case "session/new":
      sessionCwd = params.cwd
      respond(id, {
        sessionId: "mock-session-1",
        modes: { currentModeId, availableModes: [{ id: "code", name: "Code" }, { id: "plan", name: "Plan" }] },
        configOptions: options,
      })
      break
    case "session/prompt":
      runPrompt(params.sessionId, params.prompt ?? [], sessionCwd).then(
        (result) => respond(id, result),
        (error) => respondError(id, -32603, String(error?.message ?? error)),
      )
      break
    case "session/cancel":
      if (cancelWaiter) {
        const resolve = cancelWaiter
        cancelWaiter = null
        resolve()
      }
      break
    case "session/set_config_option": {
      const option = options.find((entry) => entry.id === params.configId)
      if (!option) {
        respondError(id, -32602, `unknown config option ${params.configId}`)
        break
      }
      option.currentValue = params.value
      respond(id, { configOptions: options })
      update(params.sessionId, { sessionUpdate: "config_option_update", configOptions: options })
      break
    }
    case "session/set_mode":
      currentModeId = params.modeId
      respond(id, {})
      update(params.sessionId, { sessionUpdate: "current_mode_update", currentModeId })
      break
    default:
      if (id !== undefined && id !== null) respondError(id, -32601, `method not found: ${method}`)
  }
})
