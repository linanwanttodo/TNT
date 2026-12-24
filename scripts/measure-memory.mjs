#!/usr/bin/env node
// Memory and startup benchmark for the CLI with a scripted model endpoint.
//
// Build first: cd extensions/cli && npm run build
// Run: node scripts/measure-memory.mjs <scenario> [--limit=1g] [--cpu=100%]
//
// Scenarios:
//   quick            one headless text-only turn
//   long-<N>         N turns of a Read tool call on a 64 KB file
//   subagent-<N>     N subagents in parallel, each making three Read calls
//   subagent-seq-<N> N subagents dispatched one after another
//
// The script starts a local OpenAI-compatible server that answers every turn
// on its own, runs the built CLI in a temporary TNT_HOME, samples the process
// tree RSS from /proc and the CLI's own process.memoryUsage() through a
// preload, and prints one JSON summary. With --limit the CLI runs under a
// systemd user scope with MemoryMax and CPUQuota set, which is how the 1 vCPU
// / 1 GB check is measured.
import fs from "node:fs";
import http from "node:http";
import os from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { spawn } from "node:child_process";

const repoRoot = path.resolve(
  path.dirname(fileURLToPath(import.meta.url)),
  "..",
);
const cliPath = path.join(repoRoot, "extensions/cli/dist/tnt.js");

const args = process.argv.slice(2);
const scenarioName = args.find((arg) => !arg.startsWith("--")) || "quick";
const limitArg = args
  .find((arg) => arg.startsWith("--limit="))
  ?.slice("--limit=".length);

/** systemd-run wants bytes; accept 512m, 1g or a plain number of bytes. */
function parseLimit(value) {
  if (!value) return undefined;
  const match = /^(\d+)([mg])$/i.exec(value);
  if (!match) return value;
  const unit = match[2].toLowerCase() === "g" ? 1073741824 : 1048576;
  return String(Number(match[1]) * unit);
}

const limit = parseLimit(limitArg);
const cpuQuota =
  args.find((arg) => arg.startsWith("--cpu="))?.slice("--cpu=".length) ||
  "100%";

function parseScenario(name) {
  if (name === "quick") {
    return { desc: "one headless turn, text only", kind: "quick" };
  }
  const long = /^long-(\d+)$/.exec(name);
  if (long) {
    return {
      desc: `${long[1]} turns of tool calls with 64KB outputs`,
      kind: "long",
      turns: Number(long[1]),
    };
  }
  const seq = /^subagent-seq-(\d+)$/.exec(name);
  if (seq) {
    return {
      desc: `${seq[1]} sequential subagents`,
      kind: "subagents-seq",
      n: Number(seq[1]),
      subTurns: 1,
    };
  }
  const sub = /^subagent-(\d+)$/.exec(name);
  if (sub) {
    return {
      desc: `${sub[1]} parallel subagents, 3 tool calls each`,
      kind: "subagents",
      n: Number(sub[1]),
      subTurns: 3,
    };
  }
  throw new Error(`unknown scenario ${name}`);
}

const SAMPLER = `
import fs from "node:fs";
import { monitorEventLoopDelay } from "node:perf_hooks";
const out = process.env.MEM_SAMPLE_FILE;
if (out) {
  const h = monitorEventLoopDelay({ resolution: 20 });
  h.enable();
  const write = () => {
    const m = process.memoryUsage();
    fs.appendFileSync(out, JSON.stringify({ t: Date.now(), rss: m.rss, heapUsed: m.heapUsed, heapTotal: m.heapTotal, external: m.external, arrayBuffers: m.arrayBuffers, elMaxMs: h.max / 1e6, elP99Ms: h.percentile(99) / 1e6 }) + "\\n");
    h.reset();
  };
  write();
  const timer = setInterval(write, 200);
  timer.unref();
  process.on("exit", () => { write(); });
}
`;

function sseText(res, text) {
  for (const chunk of text.split(/(\s+)/)) {
    if (!chunk) continue;
    res.write(
      `data: ${JSON.stringify({ choices: [{ index: 0, delta: { content: chunk } }] })}\n\n`,
    );
  }
}

function toolCallEvent(res, call, index) {
  const id = `call_${Math.random().toString(36).slice(2, 10)}_${index}`;
  res.write(
    `data: ${JSON.stringify({ choices: [{ index: 0, delta: { tool_calls: [{ index, id, type: "function", function: { name: call.name, arguments: "" } }] } }] })}\n\n`,
  );
  res.write(
    `data: ${JSON.stringify({ choices: [{ index: 0, delta: { tool_calls: [{ index, function: { arguments: JSON.stringify(call.arguments) } }] } }] })}\n\n`,
  );
}

function startServer(scenario, projectDir) {
  const bigPath = path.join(projectDir, "big.txt");
  fs.writeFileSync(bigPath, "0123456789abcdef\n".repeat(3900));
  const server = http.createServer((req, res) => {
    if (req.method === "OPTIONS") {
      res.writeHead(200);
      res.end();
      return;
    }
    let body = "";
    req.on("data", (chunk) => {
      body += chunk;
    });
    req.on("end", () => {
      let parsed;
      try {
        parsed = JSON.parse(body);
      } catch {
        parsed = null;
      }
      if (!parsed || parsed.stream === false) {
        res.writeHead(200, { "Content-Type": "application/json" });
        res.end(
          JSON.stringify({
            choices: [
              {
                index: 0,
                message: { role: "assistant", content: "Session title" },
                finish_reason: "stop",
              },
            ],
          }),
        );
        return;
      }
      res.writeHead(200, {
        "Content-Type": "text/event-stream",
        "Cache-Control": "no-cache",
        Connection: "keep-alive",
      });
      const messages = Array.isArray(parsed.messages) ? parsed.messages : [];
      const toolResults = messages.filter((m) => m.role === "tool").length;
      const firstUser = String(
        messages.find((m) => m.role === "user")?.content ?? "",
      );
      if (firstUser.includes("MAIN-PROBE")) {
        if (scenario.kind === "quick") {
          sseText(res, "ok");
        } else if (scenario.kind === "long") {
          if (toolResults < scenario.turns) {
            toolCallEvent(
              res,
              { name: "Read", arguments: { file_path: bigPath } },
              0,
            );
          } else {
            sseText(res, "done");
          }
        } else if (scenario.kind === "subagents") {
          if (toolResults === 0) {
            for (let i = 0; i < scenario.n; i += 1) {
              toolCallEvent(
                res,
                {
                  name: "Subagent",
                  arguments: {
                    description: `probe ${i}`,
                    prompt: `SUBAGENT-PROBE ${i}`,
                    subagent_name: "explore",
                    run_in_background: false,
                  },
                },
                i,
              );
            }
          } else {
            sseText(res, "done");
          }
        } else if (toolResults < scenario.n) {
          toolCallEvent(
            res,
            {
              name: "Subagent",
              arguments: {
                description: `seq ${toolResults}`,
                prompt: `SUBAGENT-PROBE SEQ-${toolResults}`,
                subagent_name: "explore",
                run_in_background: false,
              },
            },
            0,
          );
        } else {
          sseText(res, "done");
        }
      } else if (toolResults < scenario.subTurns) {
        toolCallEvent(
          res,
          { name: "Read", arguments: { file_path: bigPath } },
          0,
        );
      } else {
        sseText(res, `subagent done: ${"x".repeat(200)}`);
      }
      res.write("data: [DONE]\n\n");
      res.end();
    });
  });
  server.keepAliveTimeout = 1000;
  server.headersTimeout = 5000;
  return new Promise((resolve) => {
    server.listen(0, "127.0.0.1", () => resolve(server));
  });
}

function treeRssMb(rootPid) {
  let total = 0;
  const stats = new Map();
  for (const entry of fs.readdirSync("/proc")) {
    if (!/^\d+$/.test(entry)) continue;
    try {
      const status = fs.readFileSync(`/proc/${entry}/status`, "utf8");
      const ppid = Number(/PPid:\s+(\d+)/.exec(status)?.[1]);
      const rssKb = Number(/VmRSS:\s+(\d+)/.exec(status)?.[1] ?? 0);
      stats.set(Number(entry), { ppid, rssKb });
    } catch {
      // A process that exited mid-scan is skipped.
    }
  }
  const seen = new Set();
  const stack = [rootPid];
  while (stack.length > 0) {
    const pid = stack.pop();
    if (seen.has(pid)) continue;
    seen.add(pid);
    total += stats.get(pid)?.rssKb ?? 0;
    for (const [child, status] of stats) {
      if (status.ppid === pid) stack.push(child);
    }
  }
  return { rssMb: total / 1024, pids: seen.size };
}

async function main() {
  if (!fs.existsSync(cliPath)) {
    throw new Error(
      `CLI bundle not found at ${cliPath}; run npm run build in extensions/cli`,
    );
  }
  const scenario = parseScenario(scenarioName);
  const dir = fs.mkdtempSync(
    path.join(os.tmpdir(), `tnt-mem-${scenarioName}-`),
  );
  const projectDir = path.join(dir, "proj");
  fs.mkdirSync(projectDir, { recursive: true });
  const server = await startServer(scenario, projectDir);
  const port = server.address().port;
  const configPath = path.join(dir, "config.yaml");
  fs.writeFileSync(
    configPath,
    [
      "name: Memory Bench",
      "schema: v1",
      "version: 0.0.1",
      "models:",
      "  - name: bench-model",
      "    model: gpt-4",
      "    contextLength: 128000",
      "    maxTokens: 4096",
      "    provider: openai",
      '    apiKey: "local"',
      `    apiBase: http://127.0.0.1:${port}`,
      "    roles:",
      "      - chat",
      "",
    ].join("\n"),
  );
  const samplerPath = path.join(dir, "sampler.mjs");
  fs.writeFileSync(samplerPath, SAMPLER);
  const sampleFile = path.join(dir, "samples.jsonl");
  const cliArgs = [cliPath, "-p", "--config", configPath];
  if (scenario.kind !== "quick") cliArgs.push("--permission-mode", "auto");
  cliArgs.push("MAIN-PROBE run the benchmark");

  const launcher = limit
    ? [
        "systemd-run",
        "--user",
        "--scope",
        "--quiet",
        "-p",
        `MemoryMax=${limit}`,
        "-p",
        `CPUQuota=${cpuQuota}`,
        process.execPath,
      ]
    : [process.execPath];
  const started = Date.now();
  const child = spawn(launcher[0], [...launcher.slice(1), ...cliArgs], {
    cwd: projectDir,
    env: {
      ...process.env,
      TNT_TEST: "true",
      HOME: dir,
      TNT_GLOBAL_DIR: path.join(dir, ".tnt"),
      FORCE_NO_TTY: "true",
      LANG: "en_US.UTF-8",
      LANGUAGE: "en_US",
      MEM_SAMPLE_FILE: sampleFile,
      NODE_OPTIONS: `--import=file://${samplerPath}`,
    },
    stdio: ["ignore", "pipe", "pipe"],
  });
  let stdout = "";
  let stderr = "";
  child.stdout.on("data", (chunk) => {
    stdout += chunk;
  });
  child.stderr.on("data", (chunk) => {
    stderr += chunk;
  });
  let peak = { rssMb: 0, pids: 0 };
  const timer = setInterval(() => {
    const tree = treeRssMb(child.pid);
    if (tree.rssMb > peak.rssMb) peak = tree;
  }, 100);
  const result = await new Promise((resolve) => {
    const killer = setTimeout(() => {
      try {
        child.kill("SIGKILL");
      } catch {
        // Already gone.
      }
      resolve({ code: "timeout" });
    }, 300000);
    killer.unref();
    child.on("exit", (code) => {
      clearTimeout(killer);
      resolve({ code });
    });
  });
  clearInterval(timer);
  server.close();

  let heapPeak = 0;
  let heapFinal = 0;
  let rssPeak = 0;
  let elMax = 0;
  if (fs.existsSync(sampleFile)) {
    for (const line of fs.readFileSync(sampleFile, "utf8").split("\n")) {
      if (!line.trim()) continue;
      const sample = JSON.parse(line);
      heapPeak = Math.max(heapPeak, sample.heapUsed);
      heapFinal = sample.heapUsed;
      rssPeak = Math.max(rssPeak, sample.rss);
      elMax = Math.max(elMax, sample.elMaxMs || 0);
    }
  }
  console.log(
    JSON.stringify(
      {
        scenario: scenarioName,
        desc: scenario.desc,
        limit: limit ?? null,
        exitCode: result.code,
        elapsedMs: Date.now() - started,
        peakTreeRssMb: Number(peak.rssMb.toFixed(1)),
        peakProcessCount: peak.pids,
        selfReportedRssPeakMb: Number((rssPeak / 1048576).toFixed(1)),
        heapUsedPeakMb: Number((heapPeak / 1048576).toFixed(1)),
        heapUsedFinalMb: Number((heapFinal / 1048576).toFixed(1)),
        eventLoopMaxMs: Number(elMax.toFixed(1)),
        stdoutTail: stdout.slice(-200),
        stderrTail: stderr.slice(-300),
      },
      null,
      2,
    ),
  );
  fs.rmSync(dir, { recursive: true, force: true });
}

main()
  .then(() => process.exit(0))
  .catch((error) => {
    console.error(error);
    process.exit(1);
  });
