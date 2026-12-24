import { describe, expect, it } from "vitest";

import { DapFramer, encodeDapMessage } from "./framing";

function drain(framer: DapFramer): string[] {
  const bodies: string[] = [];
  for (;;) {
    const body = framer.next();
    if (body === undefined) break;
    bodies.push(body);
  }
  return bodies;
}

describe("encodeDapMessage", () => {
  it("writes a Content-Length header in bytes, not characters", () => {
    const encoded = encodeDapMessage({ type: "event", event: "\u00e9\u00e9" });
    const header = encoded.subarray(0, encoded.indexOf("\r\n\r\n")).toString();
    const body = encoded.subarray(encoded.indexOf("\r\n\r\n") + 4);
    expect(header).toBe(`Content-Length: ${body.length}`);
    expect(JSON.parse(body.toString("utf8")).event).toBe("\u00e9\u00e9");
  });
});

describe("DapFramer", () => {
  it("parses two messages that arrive in one chunk", () => {
    const framer = new DapFramer();
    framer.push(
      Buffer.concat([
        encodeDapMessage({ seq: 1, type: "event", event: "a" }),
        encodeDapMessage({ seq: 2, type: "event", event: "b" }),
      ]),
    );
    expect(drain(framer).map((body) => JSON.parse(body).event)).toEqual([
      "a",
      "b",
    ]);
  });

  it("parses a message split at every possible point", () => {
    const message = encodeDapMessage({ seq: 1, type: "response", body: {} });
    for (let cut = 1; cut < message.length; cut += 1) {
      const framer = new DapFramer();
      framer.push(message.subarray(0, cut));
      expect(framer.next()).toBeUndefined();
      framer.push(message.subarray(cut));
      expect(JSON.parse(framer.next() ?? "{}")).toEqual({
        seq: 1,
        type: "response",
        body: {},
      });
    }
  });

  it("skips a junk line printed before a real frame", () => {
    const framer = new DapFramer();
    framer.push(
      Buffer.concat([
        Buffer.from("adapter banner: listening\n\n", "utf8"),
        encodeDapMessage({ seq: 3, type: "event", event: "ok" }),
      ]),
    );
    const bodies = drain(framer);
    expect(bodies.map((body) => JSON.parse(body).event)).toEqual(["ok"]);
    expect(framer.skipped.length).toBeGreaterThan(0);
  });

  it("skips a header block without Content-Length and keeps going", () => {
    const framer = new DapFramer();
    framer.push(
      Buffer.concat([
        Buffer.from("Content-Type: text/plain\r\n\r\n{}", "utf8"),
        encodeDapMessage({ seq: 4, type: "event", event: "after" }),
      ]),
    );
    const bodies = drain(framer);
    expect(bodies.map((body) => JSON.parse(body).event)).toContain("after");
    expect(framer.skipped.join("")).toContain("Content-Type");
  });

  it("waits for the whole body when the header claims more bytes", () => {
    const full = encodeDapMessage({ seq: 5, type: "event", event: "big" });
    const framer = new DapFramer();
    framer.push(full.subarray(0, full.length - 2));
    expect(framer.next()).toBeUndefined();
    framer.push(full.subarray(full.length - 2));
    expect(JSON.parse(framer.next() ?? "{}").event).toBe("big");
  });
});
