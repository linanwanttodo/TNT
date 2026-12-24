import fs from "fs";
import * as net from "net";
import * as os from "os";
import * as path from "path";

import { execaNode } from "execa";

import {
  cleanupTestContext,
  createTestContext,
} from "../test-utils/cli-helpers.js";
import {
  cleanupMockLLMServer,
  setupMockLLMTest,
  type MockLLMServer,
} from "../test-utils/mock-llm-server.js";

/**
 * `tnt serve` is the surface other tools drive, and nothing ran it over HTTP: the
 * route table, the turn it runs for a posted message and the /exit shutdown were
 * only asserted piecemeal through their helpers. This boots the built CLI, talks
 * to it with real requests, and stops it with /exit - the endpoint whose own test
 * had been a stub asserting `true`.
 */
describe("E2E: the serve HTTP surface", () => {
  let context: any;
  let mockServer: MockLLMServer;
  let child: ReturnType<typeof execaNode> | undefined;
  let baseUrl = "";

  async function freePort(): Promise<number> {
    return new Promise((resolve, reject) => {
      const probe = net.createServer();
      probe.listen(0, "127.0.0.1", () => {
        const address = probe.address();
        if (!address || typeof address === "string") {
          reject(new Error("no port"));
          return;
        }
        const { port } = address;
        probe.close(() => resolve(port));
      });
    });
  }

  async function get(path: string): Promise<{ status: number; body: any }> {
    const response = await fetch(`${baseUrl}${path}`);
    const text = await response.text();
    try {
      return { status: response.status, body: JSON.parse(text) };
    } catch {
      return { status: response.status, body: text };
    }
  }

  async function post(
    path: string,
    payload?: unknown,
  ): Promise<{ status: number; body: any }> {
    const response = await fetch(`${baseUrl}${path}`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(payload ?? {}),
    });
    const text = await response.text();
    try {
      return { status: response.status, body: JSON.parse(text) };
    } catch {
      return { status: response.status, body: text };
    }
  }

  async function waitFor<T>(
    describe: string,
    probe: () => Promise<T | undefined>,
    timeoutMs = 20000,
  ): Promise<T> {
    const deadline = Date.now() + timeoutMs;
    for (;;) {
      if (child?.exitCode !== null && child?.exitCode !== undefined) {
        throw new Error(
          `${describe}: the server exited early (${child.exitCode})\n${child.stderr?.toString?.() ?? ""}`,
        );
      }
      const value = await probe().catch(() => undefined);
      if (value !== undefined) return value;
      if (Date.now() > deadline) throw new Error(`${describe}: timed out`);
      await new Promise((resolve) => setTimeout(resolve, 100));
    }
  }

  /**
   * Boots one server per test: the arguments a case needs (`--token` for the
   * gate) go through here, so every test owns its bind.
   */
  async function startServe(extraArgs: string[] = []): Promise<void> {
    const port = await freePort();
    baseUrl = `http://127.0.0.1:${port}`;

    child = execaNode(
      context.cliPath,
      [
        "serve",
        "--config",
        context.configPath,
        "--port",
        String(port),
        ...extraArgs,
      ],
      {
        cwd: context.testDir,
        env: {
          ...process.env,
          TNT_TEST: "true",
          HOME: context.testDir,
          TNT_GLOBAL_DIR: context.testDir + "/.tnt",
        },
        reject: false,
      },
    );
  }

  beforeEach(async () => {
    context = await createTestContext();
    mockServer = await setupMockLLMTest(context, {
      response: "served hello",
    });
  });

  afterEach(async () => {
    if (child && child.exitCode === null && child.pid) {
      // Only the process this test started.
      child.kill("SIGKILL");
    }
    child = undefined;
    await cleanupMockLLMServer(mockServer);
    await cleanupTestContext(context);
  });

  it("accepts a message, runs the turn, and stops on /exit", async () => {
    await startServe();
    await waitFor("GET /state to answer", async () => {
      const state = await get("/state");
      return state.status === 200 ? state : undefined;
    });

    const posted = await post("/message", { message: "Say hello" });
    expect(posted.status).toBe(200);

    // The turn ran through the real engine: the mock provider's answer lands in
    // the state the endpoint serves.
    await waitFor("the assistant answer to appear in /state", async () => {
      const state = await get("/state");
      return JSON.stringify(state.body).includes("served hello")
        ? state
        : undefined;
    });
    expect(mockServer.requests.length).toBeGreaterThan(0);

    // Outside a repository the route says so rather than failing anonymously.
    const diff = await get("/diff");
    expect(diff.status).toBe(404);
    expect(String(diff.body.error ?? diff.body)).toContain("git");

    const exited = await post("/exit");
    expect(exited.status).toBe(200);

    const finished = await child;
    const exitCode = finished?.exitCode;
    if (exitCode === undefined || exitCode === null) {
      throw new Error(
        `the server did not stop after /exit\n${finished?.stderr ?? "no output"}`,
      );
    }
    expect(exitCode).toBe(0);
  }, 60000);

  it("answers the two control endpoints it documents", async () => {
    await startServe();
    await waitFor("GET /state to answer", async () => {
      const state = await get("/state");
      return state.status === 200 ? state : undefined;
    });

    // `spec/wire-format.md` describes these two from the handler, and nothing else in
    // the package calls them, so this is the only place they are actually executed.
    // Idle, they refuse rather than pretend: nothing to pause, nothing to answer.
    const paused = await post("/pause");
    expect(paused.status).toBe(200);
    expect(paused.body.success).toBe(false);
    expect(String(paused.body.message)).toContain(
      "No active processing to pause",
    );

    const permission = await post("/permission", {
      requestId: "req-none",
      approved: true,
    });
    expect(permission.status).toBe(400);
    expect(String(permission.body.error)).toContain(
      "No pending permission request",
    );

    const exited = await post("/exit");
    expect(exited.status).toBe(200);
  }, 60000);

  it("reopens the persisted session with --id", async () => {
    const sessionId = "resume-session-46";
    await startServe(["--id", sessionId]);
    await waitFor("GET /state to answer", async () => {
      const state = await get("/state");
      return state.status === 200 ? state : undefined;
    });

    const posted = await post("/message", { message: "Remember this turn" });
    expect(posted.status).toBe(200);
    await waitFor("the answer to be stored", async () => {
      const state = await get("/state");
      return JSON.stringify(state.body).includes("served hello")
        ? state
        : undefined;
    });

    expect((await post("/exit")).status).toBe(200);
    await child;

    // A second serve on the same id comes back with the earlier history
    // instead of an empty session.
    await startServe(["--id", sessionId, "--timeout", "0"]);
    const resumed = await waitFor("the resumed state", async () => {
      const state = await get("/state");
      if (state.status !== 200) return undefined;
      return JSON.stringify(state.body).includes("Remember this turn")
        ? state
        : undefined;
    });
    expect(resumed.body.session?.sessionId).toBe(sessionId);
    expect(JSON.stringify(resumed.body)).toContain("served hello");
    expect((await post("/exit")).status).toBe(200);
  }, 60000);

  it("offers the remote client command with url and token", async () => {
    const result = await execaNode(context.cliPath, ["remote", "--help"], {
      cwd: context.testDir,
      env: {
        ...process.env,
        TNT_TEST: "true",
        HOME: context.testDir,
        TNT_GLOBAL_DIR: context.testDir + "/.tnt",
      },
      reject: false,
    });
    const output = `${result.stdout}\n${result.stderr}`;
    expect(result.exitCode).toBe(0);
    expect(output).toContain("remote");
    expect(output).toContain("--token");
  }, 60000);

  it("prints the session id and keeps serving with --timeout 0", async () => {
    const chunks: string[] = [];
    const port = await freePort();
    baseUrl = `http://127.0.0.1:${port}`;
    child = execaNode(
      context.cliPath,
      [
        "serve",
        "--config",
        context.configPath,
        "--port",
        String(port),
        "--timeout",
        "0",
      ],
      {
        cwd: context.testDir,
        env: {
          ...process.env,
          TNT_TEST: "true",
          HOME: context.testDir,
          TNT_GLOBAL_DIR: context.testDir + "/.tnt",
        },
        reject: false,
      },
    );
    child.stdout?.on("data", (data) => chunks.push(String(data)));
    child.stderr?.on("data", (data) => chunks.push(String(data)));

    const state = await waitFor("GET /state to answer", async () => {
      const current = await get("/state");
      return current.status === 200 ? current : undefined;
    });
    const sessionId = state.body.session?.sessionId;
    expect(typeof sessionId).toBe("string");

    await waitFor("the banner to print the session id", async () => {
      const output = chunks.join("");
      return output.includes(String(sessionId)) &&
        output.includes("no idle timeout")
        ? output
        : undefined;
    });

    await new Promise((resolve) => setTimeout(resolve, 1500));
    const stillUp = await get("/state");
    expect(stillUp.status).toBe(200);

    const exited = await post("/exit");
    expect(exited.status).toBe(200);
  }, 60000);

  it("binds loopback only by default", async () => {
    await startServe();
    await waitFor("GET /state to answer", async () => {
      const state = await get("/state");
      return state.status === 200 ? state : undefined;
    });

    // The default is loopback because this server is unauthenticated. If any
    // non-loopback address answers here, the default widened without anyone saying so.
    const addresses = nonLoopbackAddresses();
    if (addresses.length === 0) return;
    const port = new URL(baseUrl).port;
    const reachable: string[] = [];
    for (const address of addresses) {
      try {
        const response = await fetch(`http://${address}:${port}/state`, {
          signal: AbortSignal.timeout(1500),
        });
        if (response.status === 200) reachable.push(address);
      } catch {
        // refused or filtered: the expected answer everywhere beside loopback
      }
    }
    expect(reachable).toEqual([]);
  }, 60000);

  it("says nothing is configured instead of exiting on a drained loop", async () => {
    // Without a config and without an API base the CLI used to leave with exit 0 and
    // no output: `program.parse()` did not await the action, the pending promise held
    // no handle, and the loop drained. It now awaits the action and the loader names
    // what is missing instead of letting fetch build a relative URL.
    const globalDir = path.join(context.testDir, ".tnt-unconfigured");
    fs.mkdirSync(globalDir, { recursive: true });
    fs.writeFileSync(
      path.join(globalDir, "settings.json"),
      JSON.stringify({ locale: "en" }),
    );

    const port = await freePort();
    const result = await execaNode(
      context.cliPath,
      ["serve", "--port", String(port)],
      {
        cwd: context.testDir,
        env: {
          ...process.env,
          TNT_TEST: "true",
          HOME: context.testDir,
          TNT_GLOBAL_DIR: globalDir,
          TNT_API_BASE: "",
        },
        reject: false,
      },
    );

    expect(result.exitCode).toBe(1);
    // The wording of this failure is still being located (the platform client builds a
    // relative URL from an empty base); what this case pins is that the run cannot end
    // with exit 0 and no output, which is what a starting script would read as success.
    const output = `${result.stdout}\n${result.stderr}`;
    expect(output.trim().length).toBeGreaterThan(0);
  }, 60000);

  it("reports a bind it cannot make instead of exiting silently", async () => {
    // A `--host` that is not an address of this machine (TEST-NET-3, reserved for
    // documentation) used to end the process with exit 0 and no output: the listen
    // error had no listener, so a script read "started". It has to say so and fail.
    const globalDir = path.join(context.testDir, ".tnt");
    fs.mkdirSync(globalDir, { recursive: true });
    fs.writeFileSync(
      path.join(globalDir, "settings.json"),
      JSON.stringify({ locale: "en" }),
    );

    const port = await freePort();
    const result = await execaNode(
      context.cliPath,
      [
        "serve",
        "--config",
        context.configPath,
        "--port",
        String(port),
        // The token requirement is checked before the bind; carrying one lets
        // this case reach the bind failure it is here to pin.
        "--token",
        "s3cret",
        "--host",
        "203.0.113.7",
      ],
      {
        cwd: context.testDir,
        env: {
          ...process.env,
          TNT_TEST: "true",
          HOME: context.testDir,
          TNT_GLOBAL_DIR: globalDir,
        },
        reject: false,
      },
    );

    expect(result.exitCode).toBe(1);
    const output = `${result.stdout}\n${result.stderr}`;
    expect(output).toContain(`could not bind to 203.0.113.7:${port}`);
  }, 60000);

  it("refuses a non-loopback bind that carries no token", async () => {
    // The server can post prompts and approve tool permissions, so a bind
    // beyond the machine without a token is refused instead of started
    // quietly anonymous.
    const port = await freePort();
    const result = await execaNode(
      context.cliPath,
      [
        "serve",
        "--config",
        context.configPath,
        "--port",
        String(port),
        "--host",
        "0.0.0.0",
      ],
      {
        cwd: context.testDir,
        env: {
          ...process.env,
          TNT_TEST: "true",
          HOME: context.testDir,
          TNT_GLOBAL_DIR: context.testDir + "/.tnt",
        },
        reject: false,
      },
    );

    expect(result.exitCode).toBe(1);
    const output = `${result.stdout}\n${result.stderr}`;
    expect(output).toContain("TNT_SERVE_TOKEN");
  }, 60000);

  it("gates every request once a token is set, on loopback and beyond", async () => {
    const addresses = nonLoopbackAddresses();
    if (addresses.length === 0) return;

    // The documented escape hatch; without it the loopback default would make serve
    // unreachable from another container. The token gate is what makes that
    // escape hatch safe to ask for.
    await startServe(["--host", "0.0.0.0", "--token", "s3cret"]);

    await waitFor("GET /state to answer with the gate's 401", async () => {
      const state = await get("/state");
      return state.status === 401 ? state : undefined;
    });
    expect((await get("/state")).status).toBe(401);

    const port = new URL(baseUrl).port;
    // The exposed interface answers 401 to an anonymous client too: the gate
    // is ahead of every route, not only on the loopback path.
    const exposed = await Promise.all(
      addresses.map(async (address) => {
        try {
          const response = await fetch(`http://${address}:${port}/state`, {
            signal: AbortSignal.timeout(1500),
          });
          return response.status;
        } catch {
          return 0;
        }
      }),
    );
    expect(exposed).toContain(401);

    const withBearer = await fetch(`${baseUrl}/state`, {
      headers: { Authorization: "Bearer s3cret" },
      signal: AbortSignal.timeout(5000),
    });
    expect(withBearer.status).toBe(200);

    const withQuery = await get("/state?token=s3cret");
    expect(withQuery.status).toBe(200);
  }, 90000);
});

function nonLoopbackAddresses(): string[] {
  return Object.values(os.networkInterfaces())
    .flat()
    .filter((entry) => entry && entry.family === "IPv4" && !entry.internal)
    .map((entry) => entry!.address);
}
