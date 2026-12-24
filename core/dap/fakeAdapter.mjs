// A minimal Debug Adapter Protocol server over stdio, used by the DAP tests.
// It is deliberately independent of core/dap so the tests exercise the client
// against the wire protocol rather than against its own parser.
//
// Behaviour switches are read from the program arguments of `launch`:
//   --no-stop   continue/step never emit `stopped` (drives timeout paths)
//   --crash     exit(3) right after acknowledging `continue`
//   --pending   report every breakpoint as unverified

import process from "node:process";

const argv = process.argv.slice(2);
const crashedAfterInit = argv.includes("--crash-on-start");
const silent = argv.includes("--silent");

let buffer = Buffer.alloc(0);
let outgoing = 0;
const breakpoints = new Map();
let program = "/workspace/fake.py";
let currentLine = 1;
let stopOnEntry = false;
let launchArgs = {};
let pendingLaunch = null;
let noStop = false;
let crashOnContinue = false;
let allPending = false;

function send(message) {
  const body = Buffer.from(JSON.stringify({ seq: ++outgoing, ...message }));
  process.stdout.write(
    Buffer.concat([
      Buffer.from(`Content-Length: ${body.length}\r\n\r\n`, "ascii"),
      body,
    ]),
  );
}

function respond(request, body) {
  send({
    type: "response",
    request_seq: request.seq,
    success: true,
    command: request.command,
    ...(body === undefined ? {} : { body }),
  });
}

function fail(request, message) {
  send({
    type: "response",
    request_seq: request.seq,
    success: false,
    command: request.command,
    message,
  });
}

function event(name, body) {
  send({ type: "event", event: name, ...(body === undefined ? {} : { body }) });
}

function firstBreakpointLine() {
  for (const [, lines] of breakpoints) {
    if (lines.length > 0) return lines[0];
  }
  return undefined;
}

function stop(reason) {
  event("stopped", { reason, description: `fake ${reason}`, threadId: 1 });
}

function sendRequest(command, args) {
  const seq = ++outgoing;
  send({ seq, type: "request", command, arguments: args });
  return seq;
}

let reversePending = 0;

function handle(request) {
  const args = request.arguments ?? {};
  switch (request.command) {
    case "initialize":
      respond(request, {
        supportsConfigurationDoneRequest: true,
        supportsTerminateRequest: true,
        supportsConditionalBreakpoints: true,
      });
      event("initialized");
      // Reverse traffic a client must answer even though it does not support
      // running the debuggee in a terminal.
      reversePending = sendRequest("runInTerminal", {
        kind: "integrated",
        args: ["python", "prog.py"],
      });
      if (crashedAfterInit) {
        process.stderr.write("fake adapter: crashed on request\n");
        process.exit(3);
      }
      return;
    case "launch":
      program = args.program ?? program;
      launchArgs = args;
      stopOnEntry = args.stopOnEntry === true;
      const extra = args.args ?? [];
      noStop = extra.includes("--no-stop");
      crashOnContinue = extra.includes("--crash");
      allPending = extra.includes("--pending");
      pendingLaunch = request;
      return;
    case "attach":
      program = args.cwd ? `${args.cwd}/attached.py` : program;
      stopOnEntry = true;
      pendingLaunch = request;
      return;
    case "setBreakpoints": {
      const path = args.source?.path ?? program;
      const lines = (args.breakpoints ?? []).map((entry) => entry.line);
      breakpoints.set(path, lines);
      respond(request, {
        breakpoints: lines.map((line) => ({
          verified: !allPending && line !== 999,
          line,
          ...(line === 999 ? { message: "no code at this line" } : {}),
        })),
      });
      return;
    }
    case "configurationDone":
      respond(request);
      if (pendingLaunch) {
        const launch = pendingLaunch;
        pendingLaunch = null;
        respond(launch, {});
        if (stopOnEntry) {
          currentLine = 1;
          stop("entry");
        }
      }
      return;
    case "continue": {
      if (crashOnContinue) {
        respond(request, { allThreadsContinued: true });
        process.stderr.write("fake adapter: crashed on continue\n");
        process.exit(3);
      }
      respond(request, { allThreadsContinued: true });
      if (noStop) return;
      const next = firstBreakpointLine();
      if (next !== undefined && next > currentLine) {
        currentLine = next;
        setTimeout(() => stop("breakpoint"), 5);
      } else {
        setTimeout(() => {
          event("exited", { exitCode: 0 });
          event("terminated");
        }, 5);
      }
      return;
    }
    case "next":
    case "stepIn":
    case "stepOut":
      respond(request);
      if (noStop) return;
      currentLine += 1;
      setTimeout(() => stop("step"), 5);
      return;
    case "pause":
      respond(request);
      setTimeout(() => stop("pause"), 5);
      return;
    case "stackTrace": {
      const levels = args.levels ?? 20;
      const frames = [
        {
          id: 100,
          name: "main",
          source: { path: program, name: program.split("/").pop() },
          line: currentLine,
          column: 3,
        },
        {
          id: 101,
          name: "caller",
          source: { path: program },
          line: 1,
          column: 1,
        },
      ].slice(0, levels);
      respond(request, { stackFrames: frames, totalFrames: frames.length });
      return;
    }
    case "threads":
      respond(request, { threads: [{ id: 1, name: "main" }] });
      return;
    case "scopes":
      respond(request, {
        scopes: [
          { name: "Locals", variablesReference: 2000, expensive: false },
          { name: "Globals", variablesReference: 2100, expensive: true },
        ],
      });
      return;
    case "variables":
      if (args.variablesReference === 2000) {
        respond(request, {
          variables: [
            { name: "x", value: "42", type: "int", variablesReference: 0 },
            {
              name: "items",
              value: "list",
              type: "list",
              variablesReference: 2001,
            },
          ],
        });
      } else if (args.variablesReference === 2001) {
        respond(request, {
          variables: [
            { name: "0", value: '"a"', type: "str", variablesReference: 0 },
            { name: "1", value: '"b"', type: "str", variablesReference: 0 },
          ],
        });
      } else if (args.variablesReference === 2100) {
        respond(request, { variables: [] });
      } else {
        fail(request, `unknown variablesReference ${args.variablesReference}`);
      }
      return;
    case "evaluate":
      if (args.expression === "boom") {
        fail(request, "NameError: name 'boom' is not defined");
        return;
      }
      respond(request, {
        result: args.expression === "x" ? "42" : `eval(${args.expression})`,
        type: "str",
        variablesReference: 0,
      });
      return;
    case "disconnect":
      respond(request);
      process.exit(0);
      return;
    case "terminate":
      respond(request);
      event("terminated");
      return;
    default:
      fail(request, `Unsupported request: ${request.command}`);
  }
}

process.stdin.on("data", (chunk) => {
  buffer = Buffer.concat([buffer, chunk]);
  for (;;) {
    const headerEnd = buffer.indexOf("\r\n\r\n");
    if (headerEnd < 0) return;
    const header = buffer.subarray(0, headerEnd).toString("ascii");
    const match = /content-length:\s*(\d+)/i.exec(header);
    if (!match) {
      buffer = buffer.subarray(headerEnd + 4);
      continue;
    }
    const length = Number(match[1]);
    if (buffer.length < headerEnd + 4 + length) return;
    const body = buffer
      .subarray(headerEnd + 4, headerEnd + 4 + length)
      .toString("utf8");
    buffer = buffer.subarray(headerEnd + 4 + length);
    try {
      const message = JSON.parse(body);
      if (silent) continue;
      if (message.type === "response") {
        if (message.request_seq === reversePending) {
          reversePending = 0;
          event("reverse-response", {
            success: message.success,
            message: message.message,
          });
        }
        continue;
      }
      handle(message);
    } catch (error) {
      process.stderr.write(`fake adapter error: ${error}\n`);
    }
  }
});

process.stdin.on("end", () => process.exit(0));
