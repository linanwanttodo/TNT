/**
 * A chat-completions endpoint that plays a fixed script of assistant turns.
 *
 * The point is a deterministic transport: every task is a sequence of tool
 * calls and answers chosen by the benchmark, so a failure says the engine
 * dropped a call, refused one it should have run, or lost an argument - not
 * that a model felt creative that day. A live-model track can sit on top of the
 * same harness later.
 */
import * as http from "http";

import type { ScriptedTurn } from "./types.js";

export interface ScriptedRequest {
  body: any;
  /** The main turn requests are streamed; the session-title call is not. */
  streaming: boolean;
}

export interface ScriptedLlm {
  url: string;
  requests: ScriptedRequest[];
  /** True when the engine asked for a turn the script did not have. */
  exhausted: boolean;
  close: () => Promise<void>;
}

/** The id the harness uses to find this call's tool result. */
export function scriptedCallId(turnIndex: number, callIndex: number): string {
  return `call_${turnIndex}_${callIndex}`;
}

function writeEvent(res: http.ServerResponse, payload: unknown): void {
  res.write(`data: ${JSON.stringify(payload)}\n\n`);
}

function writeText(res: http.ServerResponse, text: string): void {
  for (const chunk of text.split(/(\s+)/)) {
    if (chunk === "") continue;
    writeEvent(res, { choices: [{ index: 0, delta: { content: chunk } }] });
  }
}

function writeToolCalls(
  res: http.ServerResponse,
  turnIndex: number,
  toolCalls: NonNullable<ScriptedTurn["toolCalls"]>,
): void {
  for (const [callIndex, call] of toolCalls.entries()) {
    const id = scriptedCallId(turnIndex, callIndex);
    // OpenAI streams the name and id first, then the arguments, which is the
    // shape the CLI's aggregator expects.
    writeEvent(res, {
      choices: [
        {
          index: 0,
          delta: {
            tool_calls: [
              {
                index: callIndex,
                id,
                type: "function",
                function: { name: call.name, arguments: "" },
              },
            ],
          },
        },
      ],
    });
    writeEvent(res, {
      choices: [
        {
          index: 0,
          delta: {
            tool_calls: [
              {
                index: callIndex,
                function: { arguments: JSON.stringify(call.arguments) },
              },
            ],
          },
        },
      ],
    });
  }
}

/**
 * Start the scripted endpoint. `turns` is played in order for every streamed
 * chat completion; the non-streamed session-title call is answered separately
 * so it never consumes a scripted turn.
 */
export async function createScriptedLlm(
  turns: ScriptedTurn[],
): Promise<ScriptedLlm> {
  const requests: ScriptedRequest[] = [];
  let mainTurn = 0;
  let exhausted = false;

  const server = http.createServer((req, res) => {
    if (req.method === "OPTIONS") {
      res.writeHead(200);
      res.end();
      return;
    }
    if (req.method !== "POST" || req.url !== "/chat/completions") {
      res.writeHead(404, { "Content-Type": "application/json" });
      res.end(JSON.stringify({ error: "Not found" }));
      return;
    }

    let body = "";
    req.on("data", (chunk) => {
      body += chunk.toString();
    });
    req.on("end", () => {
      let parsed: any;
      try {
        parsed = JSON.parse(body);
      } catch {
        parsed = null;
      }
      const streaming = parsed?.stream !== false;
      requests.push({ body: parsed, streaming });

      if (!streaming) {
        // The title request: a normal completion, never a scripted turn.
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

      let turn = turns[mainTurn];
      mainTurn += 1;
      if (!turn) {
        // Answer with text rather than silence so the CLI loop ends instead of
        // running to its step ceiling. The harness reports `exhausted`.
        exhausted = true;
        turn = { text: "Script exhausted before the run finished." };
      }

      if (turn.text) writeText(res, turn.text);
      if (turn.toolCalls?.length) {
        writeToolCalls(res, mainTurn - 1, turn.toolCalls);
      }
      res.write("data: [DONE]\n\n");
      res.end();
    });

    req.on("error", () => {
      if (!res.headersSent) {
        res.writeHead(500);
        res.end("Internal Server Error");
      }
    });
  });

  server.keepAliveTimeout = 1000;
  server.headersTimeout = 2000;

  await new Promise<void>((resolve, reject) => {
    server.listen(0, "127.0.0.1", () => resolve());
    server.once("error", reject);
  });

  const address = server.address();
  if (!address || typeof address === "string") {
    throw new Error("scripted LLM server did not get a port");
  }

  return {
    url: `http://127.0.0.1:${address.port}`,
    requests,
    get exhausted() {
      return exhausted;
    },
    async close() {
      server.closeAllConnections?.();
      await new Promise<void>((resolve) => server.close(() => resolve()));
    },
  };
}
