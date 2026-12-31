import { test } from "node:test"
import assert from "node:assert/strict"
import { createHash } from "node:crypto"
import { existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, statSync, writeFileSync } from "node:fs"
import { createServer } from "node:http"
import { tmpdir } from "node:os"
import { dirname, join } from "node:path"
import { gzipSync } from "node:zlib"
import {
  AcpClient,
  AcpError,
  type AcpHandlers,
  type RequestPermissionParams,
  type RequestPermissionResponse,
} from "../src/acp/client"
import { ensureAcpConfigFile, parseAcpConfig, readAcpConfig } from "../src/acp/config"
import {
  DEFAULT_AGENT_ID,
  DEFAULT_ENABLED_AGENTS,
  allRegistryAgentsInfo,
  binaryInstallPath,
  binaryTarget,
  platformKey,
  registryEntry,
  resolveRegistryAgent,
} from "../src/acp/registry"
import { REGISTRY_AGENTS, type RegistryEntry } from "../src/acp/registry.generated"
import { ensureBinaryAgentInstalled } from "../src/acp/install"

const MOCK_AGENT = join(__dirname, "mock-agent.cjs")

function tempDir(): string {
  return mkdtempSync(join(tmpdir(), "tnt-acp-test-"))
}

function createClient(cwd: string, handlers?: AcpHandlers, env?: Record<string, string>): AcpClient {
  return new AcpClient(process.execPath, [MOCK_AGENT], { cwd, env, handlers })
}

function waitFor(check: () => boolean, timeoutMs = 5000): Promise<void> {
  return new Promise((resolve, reject) => {
    const started = Date.now()
    const tick = () => {
      if (check()) return resolve()
      if (Date.now() - started > timeoutMs) return reject(new Error("timed out waiting for condition"))
      setTimeout(tick, 10)
    }
    tick()
  })
}

test("registry resolves npx, uvx and binary entries", () => {
  assert.ok(REGISTRY_AGENTS.length > 0)
  assert.equal(registryEntry(DEFAULT_AGENT_ID)?.id, DEFAULT_AGENT_ID)
  for (const id of DEFAULT_ENABLED_AGENTS) {
    const agent = resolveRegistryAgent(id)
    assert.ok(agent, `${id} should resolve`)
    assert.equal(agent.source, "registry")
    assert.ok(agent.command.length > 0)
  }

  const npxEntry = REGISTRY_AGENTS.find((entry) => entry.distribution.npx)
  assert.ok(npxEntry, "registry should contain an npx agent")
  const npxAgent = resolveRegistryAgent(npxEntry!.id)
  assert.ok(npxAgent?.args.includes(npxEntry!.distribution.npx!.package))

  const uvxEntry = REGISTRY_AGENTS.find((entry) => entry.distribution.uvx)
  assert.ok(uvxEntry, "registry should contain a uvx agent")
  const uvxAgent = resolveRegistryAgent(uvxEntry!.id)
  assert.equal(uvxAgent?.command, "uvx")
  assert.equal(uvxAgent?.args[0], uvxEntry!.distribution.uvx!.package)

  const binaryEntry = REGISTRY_AGENTS.find((entry) => entry.distribution.binary)
  assert.ok(binaryEntry, "registry should contain a binary agent")
  const binaryAgent = resolveRegistryAgent(binaryEntry!.id)
  assert.ok(binaryAgent && !binaryAgent.command.includes("/"))
  assert.equal(resolveRegistryAgent("does-not-exist"), undefined)
  assert.ok(allRegistryAgentsInfo().every((agent) => agent.id && agent.name))
})

test("acp.json parsing expands workspace variables and reports shape errors", () => {
  const root = "/tmp/my-work"
  const result = parseAcpConfig(
    `\uFEFF{
      "agents": [
        {
          "id": "claude-acp",
          "name": "Custom",
          "command": "\${workspaceFolder}/bin/agent",
          "args": ["--cwd", "\${workspaceFolder}"],
          "cwd": "\${workspaceFolder}/sub",
          "env": { "ROOT": "\${workspaceFolder}" }
        }
      ]
    }`,
    root,
    new Set(["claude-acp"]),
  )
  assert.equal(result.error, undefined)
  assert.equal(result.agents.length, 1)
  const agent = result.agents[0]
  assert.equal(agent.id, "claude-acp-1")
  assert.equal(agent.command, `${root}/bin/agent`)
  assert.deepEqual(agent.args, ["--cwd", root])
  assert.equal(agent.cwd, `${root}/sub`)
  assert.equal(agent.env?.ROOT, root)

  assert.match(parseAcpConfig("not json", root).error ?? "", /./)
  assert.match(parseAcpConfig('{"agents":{}}', root).error ?? "", /./)
  assert.deepEqual(parseAcpConfig('{"agents":[{"name":"no command"}]}', root).agents, [])
})

test("ensureAcpConfigFile writes a readable template once", () => {
  const dir = tempDir()
  try {
    const path = join(dir, "acp.json")
    ensureAcpConfigFile(path)
    const created = readAcpConfig(path, dir)
    assert.equal(created.exists, true)
    assert.equal(created.agents.length, 1)
    writeFileSync(path, '{"agents":[]}', "utf8")
    ensureAcpConfigFile(path)
    assert.equal(readFileSync(path, "utf8"), '{"agents":[]}')
  } finally {
    rmSync(dir, { recursive: true, force: true })
  }
})

test("client completes an ACP turn with updates and permission", async () => {
  const dir = tempDir()
  const updates: Record<string, unknown>[] = []
  const permissions: RequestPermissionParams[] = []
  const client = createClient(dir, {
    onSessionUpdate: (params) => updates.push((params.update as Record<string, unknown>) ?? params),
    onPermission: async (params): Promise<RequestPermissionResponse> => {
      permissions.push(params)
      return { outcome: { outcome: "selected", optionId: "allow-once" } }
    },
  })
  try {
    await client.start()
    assert.equal(client.isRunning, true)
    const init = await client.initialize({ protocolVersion: 1, clientCapabilities: {}, clientInfo: { name: "test" } })
    assert.equal(init.protocolVersion, 1)

    const session = await client.newSession({ cwd: dir, mcpServers: [] })
    assert.equal(session.sessionId, "mock-session-1")
    assert.equal((session.configOptions as unknown[]).length, 2)

    const config = await client.setConfigOption("mock-session-1", "model", "mock-large")
    assert.ok(Array.isArray(config.configOptions))
    await client.setMode("mock-session-1", "plan")

    const result = await client.prompt("mock-session-1", [{ type: "text", text: "hello" }])
    assert.equal(result.stopReason, "end_turn")
    assert.equal(permissions.length, 1)
    assert.equal(permissions[0].toolCall?.toolCallId, "mock-tool-1")
    const kinds = updates.map((update) => update.sessionUpdate)
    assert.ok(kinds.includes("agent_thought_chunk"))
    assert.ok(kinds.includes("plan"))
    assert.ok(kinds.includes("tool_call"))
    assert.ok(kinds.includes("tool_call_update"))
    assert.ok(kinds.includes("config_option_update"))
    assert.ok(kinds.includes("current_mode_update"))
    const finalText = updates
      .filter((update) => update.sessionUpdate === "agent_message_chunk")
      .map((update) => (update.content as { text?: string } | undefined)?.text ?? "")
      .join("")
    assert.equal(finalText, "Hello world")
  } finally {
    client.dispose()
    rmSync(dir, { recursive: true, force: true })
  }
})

test("client answers permission with cancelled when no handler is set", async () => {
  const dir = tempDir()
  const updates: Record<string, unknown>[] = []
  const client = createClient(dir, {
    onSessionUpdate: (params) => updates.push((params.update as Record<string, unknown>) ?? params),
  })
  try {
    await client.start()
    await client.initialize({ protocolVersion: 1 })
    await client.newSession({ cwd: dir, mcpServers: [] })
    const result = await client.prompt("mock-session-1", [{ type: "text", text: "hello" }])
    assert.equal(result.stopReason, "end_turn")
    const finalText = updates
      .filter((update) => update.sessionUpdate === "agent_message_chunk")
      .map((update) => (update.content as { text?: string } | undefined)?.text ?? "")
      .join("")
    assert.equal(finalText, "Hello denied")
  } finally {
    client.dispose()
    rmSync(dir, { recursive: true, force: true })
  }
})

test("client serves fs requests and rejects unknown agent methods", async () => {
  const dir = tempDir()
  writeFileSync(join(dir, "hello.txt"), "hi there\n", "utf8")
  const updates: Record<string, unknown>[] = []
  const client = createClient(dir, {
    onSessionUpdate: (params) => updates.push((params.update as Record<string, unknown>) ?? params),
  })
  try {
    await client.start()
    await client.initialize({ protocolVersion: 1 })
    await client.newSession({ cwd: dir, mcpServers: [] })
    const result = await client.prompt("mock-session-1", [{ type: "text", text: "fs" }])
    assert.equal(result.stopReason, "end_turn")
    const text = updates
      .filter((update) => update.sessionUpdate === "agent_message_chunk")
      .map((update) => (update.content as { text?: string } | undefined)?.text ?? "")
      .join("")
    assert.match(text, /read:hi there/)
    assert.match(text, /write:ok/)
    assert.match(text, /terminal:error--32601/)
    assert.equal(readFileSync(join(dir, "written.txt"), "utf8"), "written by mock\n")
  } finally {
    client.dispose()
    rmSync(dir, { recursive: true, force: true })
  }
})

test("client cancels an active prompt", async () => {
  const dir = tempDir()
  let sawWaiting = false
  const client = createClient(dir, {
    onSessionUpdate: (params) => {
      const update = (params.update as Record<string, unknown>) ?? params
      const content = update.content as { text?: string } | undefined
      if (update.sessionUpdate === "agent_message_chunk" && content?.text === "waiting") sawWaiting = true
    },
  })
  try {
    await client.start()
    await client.initialize({ protocolVersion: 1 })
    await client.newSession({ cwd: dir, mcpServers: [] })
    const pending = client.prompt("mock-session-1", [{ type: "text", text: "cancel-me" }])
    await waitFor(() => sawWaiting)
    client.cancel("mock-session-1")
    const result = await pending
    assert.equal(result.stopReason, "cancelled")
  } finally {
    client.dispose()
    rmSync(dir, { recursive: true, force: true })
  }
})

test("client reports agent errors and process crashes", async () => {
  const dir = tempDir()
  const exits: { requested: boolean; code: number | null }[] = []
  const client = createClient(dir, { onExit: (info) => exits.push({ requested: info.requested, code: info.code }) })
  try {
    await client.start()
    await client.initialize({ protocolVersion: 1 })
    await client.newSession({ cwd: dir, mcpServers: [] })
    await assert.rejects(
      client.setConfigOption("mock-session-1", "missing", "x"),
      (error: unknown) => error instanceof AcpError && error.code === -32602,
    )
    await assert.rejects(
      client.request("no/such/method"),
      (error: unknown) => error instanceof AcpError && error.code === -32601,
    )
    await assert.rejects(
      client.prompt("mock-session-1", [{ type: "text", text: "crash" }]),
      /Agent process exited/,
    )
    await waitFor(() => exits.some((info) => info.code === 3 && !info.requested))
    assert.equal(client.isRunning, false)
  } finally {
    client.dispose()
    rmSync(dir, { recursive: true, force: true })
  }
})

test("client refuses to start a missing command and stops on dispose", async () => {
  const dir = tempDir()
  const missing = new AcpClient("tnt-acp-command-that-does-not-exist", [], { cwd: dir })
  try {
    await assert.rejects(missing.start(), /ENOENT|not found/i)
    assert.equal(missing.isRunning, false)
    await assert.rejects(missing.initialize({ protocolVersion: 1 }), /not running/)
    missing.dispose()
  } finally {
    rmSync(dir, { recursive: true, force: true })
  }

  const startedDir = tempDir()
  let exited = false
  const client = createClient(startedDir, {
    onExit: (info) => {
      if (info.requested) exited = true
    },
  })
  try {
    await client.start()
    await client.initialize({ protocolVersion: 1 })
    client.dispose()
    assert.equal(client.isRunning, false)
    await waitFor(() => exited)
  } finally {
    client.dispose()
    rmSync(startedDir, { recursive: true, force: true })
  }
})


function tarEntry(name: string, content: Buffer, mode: number): Buffer {
  const header = Buffer.alloc(512)
  header.write(name, 0, 100, "utf8")
  header.write(`${mode.toString(8).padStart(7, "0")}\0`, 100, "ascii")
  header.write("0000000\0", 108, "ascii")
  header.write("0000000\0", 116, "ascii")
  header.write(`${content.length.toString(8).padStart(11, "0")}\0`, 124, "ascii")
  header.write("00000000000\0", 136, "ascii")
  header.fill(0x20, 148, 156)
  header.write("0", 156, "ascii")
  header.write("ustar\0", 257, "ascii")
  header.write("00", 263, "ascii")
  let sum = 0
  for (const byte of header) sum += byte
  header.write(`${sum.toString(8).padStart(6, "0")}\0 `, 148, "ascii")
  const data = Buffer.alloc(Math.ceil(content.length / 512) * 512)
  content.copy(data)
  return Buffer.concat([header, data])
}

test("binary installer verifies checksums, extracts and caches the executable", async () => {
  const content = Buffer.from("#!/bin/sh\necho ok\n")
  const archive = gzipSync(Buffer.concat([tarEntry("mock-agent", content, 0o755), Buffer.alloc(1024)]))
  const sha256 = createHash("sha256").update(archive).digest("hex")
  let requests = 0
  const server = createServer((_request, response) => {
    requests++
    response.writeHead(200, { "content-type": "application/gzip" })
    response.end(archive)
  })
  await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", resolve))
  const address = server.address()
  const port = typeof address === "object" && address ? address.port : 0
  const makeEntry = (id: string, expected: string): RegistryEntry => ({
    id,
    name: id,
    description: "",
    repository: "",
    version: "1.0.0",
    distribution: {
      binary: {
        [platformKey()]: {
          archive: `http://127.0.0.1:${port}/mock-agent.tar.gz`,
          cmd: "./mock-agent",
          args: ["--acp"],
          sha256: expected,
        },
      },
    },
  })
  const root = tempDir()
  try {
    const entry = makeEntry("mock-installer", sha256)
    const installed = await ensureBinaryAgentInstalled(entry, root)
    assert.equal(installed, binaryInstallPath(root, entry, binaryTarget(entry)!))
    assert.equal(readFileSync(installed, "utf8"), content.toString())
    if (process.platform !== "win32") assert.equal(statSync(installed).mode & 0o777, 0o755)
    assert.equal(requests, 1)

    assert.equal(await ensureBinaryAgentInstalled(entry, root), installed)
    assert.equal(requests, 1)

    const bad = makeEntry("mock-bad", "0".repeat(64))
    await assert.rejects(ensureBinaryAgentInstalled(bad, root), /Checksum mismatch/)
    assert.equal(existsSync(binaryInstallPath(root, bad, binaryTarget(bad)!)), false)
  } finally {
    server.close()
    rmSync(root, { recursive: true, force: true })
  }
})

test("registry resolution points at an installed binary when present", () => {
  const entry = REGISTRY_AGENTS.find((candidate) => candidate.distribution.binary)
  assert.ok(entry)
  const target = binaryTarget(entry!)
  assert.ok(target)
  const root = tempDir()
  try {
    const installed = binaryInstallPath(root, entry!, target!)
    mkdirSync(dirname(installed), { recursive: true })
    writeFileSync(installed, "")
    const agent = resolveRegistryAgent(entry!.id, root)
    assert.equal(agent?.command, installed)
    assert.deepEqual(agent?.args, target!.args)
  } finally {
    rmSync(root, { recursive: true, force: true })
  }
})
