import * as http from "node:http";
import { afterEach, describe, expect, it } from "vitest";

import {
  fetchwithRequestOptions,
  isSameOriginUrl,
  prepareRedirectHeaders,
  resolveRedirectUrl,
} from "./fetch.js";

const SENSITIVE_HEADERS = {
  Authorization: "Bearer secret-token",
  "Proxy-Authorization": "Basic cHJveHktc2VjcmV0",
  Cookie: "session=secret-cookie",
  Cookie2: "session2=secret-cookie-2",
  "X-API-Key": "secret-api-key",
  "X-Custom-Header": "custom-value",
};

const SENSITIVE_HEADER_NAMES = [
  "authorization",
  "proxy-authorization",
  "cookie",
  "cookie2",
  "x-api-key",
];

const requestOptions = { noProxy: ["127.0.0.1", "localhost"] };

const servers: http.Server[] = [];

afterEach(async () => {
  await Promise.all(
    servers.splice(0).map(
      (server) =>
        new Promise<void>((resolve) => {
          server.close(() => resolve());
          server.closeAllConnections?.();
        }),
    ),
  );
});

interface TestServer {
  port: number;
  origin: string;
}

async function startServer(handler: http.RequestListener): Promise<TestServer> {
  const server = http.createServer(handler);
  await new Promise<void>((resolve, reject) => {
    server.once("error", reject);
    server.listen(0, () => resolve());
  });
  servers.push(server);
  const address = server.address();
  if (!address || typeof address === "string") {
    throw new Error("Test server did not expose a TCP port");
  }
  return { port: address.port, origin: `http://127.0.0.1:${address.port}` };
}

function sendHeaders(
  req: http.IncomingMessage,
  res: http.ServerResponse,
  status = 200,
) {
  res.writeHead(status, {
    "Content-Type": "application/json",
    "X-Request-Id": "test-request-id",
  });
  res.end(
    JSON.stringify({
      method: req.method,
      url: req.url,
      headers: req.headers,
    }),
  );
}

function redirect(res: http.ServerResponse, location: string, status = 302) {
  res.writeHead(status, { Location: location });
  res.end();
}

async function startTestServers(): Promise<{
  origin: TestServer;
  destination: TestServer;
}> {
  let originPort = 0;
  let destinationPort = 0;

  const destination = await startServer((req, res) => {
    sendHeaders(req, res);
  });

  const origin = await startServer((req, res) => {
    const path = new URL(req.url ?? "/", "http://test.local").pathname;

    if (path === "/same-origin/start") {
      redirect(res, "/target");
      return;
    }
    if (path === "/dir/relative-start") {
      redirect(res, "../target");
      return;
    }
    if (path === "/cross-port/start") {
      redirect(res, `http://127.0.0.1:${destinationPort}/target`);
      return;
    }
    if (path === "/cross-host/start") {
      redirect(res, `http://localhost:${originPort}/target`);
      return;
    }
    if (path === "/invalid-location") {
      redirect(res, "http://[::1");
      return;
    }
    if (path === "/unsupported-scheme") {
      redirect(res, "file:///etc/passwd");
      return;
    }
    if (path === "/credentials") {
      redirect(res, `http://user:pass@127.0.0.1:${originPort}/target`);
      return;
    }
    if (path === "/target") {
      sendHeaders(req, res);
      return;
    }

    res.writeHead(404);
    res.end();
  });

  originPort = origin.port;
  destinationPort = destination.port;
  return { origin, destination };
}

async function readJson(response: { json(): Promise<unknown> }) {
  return (await response.json()) as {
    method: string;
    url: string;
    headers: http.IncomingHttpHeaders;
  };
}

function expectSensitiveHeadersPresent(headers: http.IncomingHttpHeaders) {
  expect(headers.authorization).toBe(SENSITIVE_HEADERS.Authorization);
  expect(headers["proxy-authorization"]).toBe(
    SENSITIVE_HEADERS["Proxy-Authorization"],
  );
  expect(headers.cookie).toBe(SENSITIVE_HEADERS.Cookie);
  expect(headers.cookie2).toBe(SENSITIVE_HEADERS.Cookie2);
  expect(headers["x-api-key"]).toBe(SENSITIVE_HEADERS["X-API-Key"]);
  expect(headers["x-custom-header"]).toBe(SENSITIVE_HEADERS["X-Custom-Header"]);
}

function expectSensitiveHeadersAbsent(headers: http.IncomingHttpHeaders) {
  for (const name of SENSITIVE_HEADER_NAMES) {
    expect(headers[name]).toBeUndefined();
  }
  expect(headers["x-custom-header"]).toBe(SENSITIVE_HEADERS["X-Custom-Header"]);
}

describe("redirect origin helpers", () => {
  it("compares scheme, host, and port", () => {
    expect(
      isSameOriginUrl(
        new URL("https://example.test:443/a"),
        new URL("https://example.test/b"),
      ),
    ).toBe(true);
    expect(
      isSameOriginUrl(
        new URL("https://example.test/a"),
        new URL("http://example.test/a"),
      ),
    ).toBe(false);
    expect(
      isSameOriginUrl(
        new URL("https://example.test:444/a"),
        new URL("https://example.test/a"),
      ),
    ).toBe(false);
    expect(
      isSameOriginUrl(
        new URL("https://sub.example.test/a"),
        new URL("https://example.test/a"),
      ),
    ).toBe(false);
  });

  it("drops sensitive headers and Host only for cross-origin redirects", () => {
    const sameOrigin = prepareRedirectHeaders(
      {
        ...SENSITIVE_HEADERS,
        Host: "example.test",
      },
      true,
    );
    expect(sameOrigin).not.toHaveProperty("Host");
    expect(sameOrigin.Authorization).toBe(SENSITIVE_HEADERS.Authorization);
    expect(sameOrigin["X-API-Key"]).toBe(SENSITIVE_HEADERS["X-API-Key"]);
    expect(sameOrigin.Cookie).toBe(SENSITIVE_HEADERS.Cookie);

    const crossOrigin = prepareRedirectHeaders(
      {
        ...SENSITIVE_HEADERS,
        Host: "example.test",
      },
      false,
    );
    expect(crossOrigin).not.toHaveProperty("Host");
    expect(crossOrigin.Authorization).toBeUndefined();
    expect(crossOrigin["Proxy-Authorization"]).toBeUndefined();
    expect(crossOrigin.Cookie).toBeUndefined();
    expect(crossOrigin.Cookie2).toBeUndefined();
    expect(crossOrigin["X-API-Key"]).toBeUndefined();
    expect(crossOrigin["X-Custom-Header"]).toBe(
      SENSITIVE_HEADERS["X-Custom-Header"],
    );
  });

  it("resolves relative redirects and rejects unsafe targets", () => {
    const base = new URL("https://example.test/api/v1/start");
    expect(resolveRedirectUrl("../target", base).toString()).toBe(
      "https://example.test/api/target",
    );
    expect(() => resolveRedirectUrl("http://[::1", base)).toThrow(
      /Invalid redirect URL/,
    );
    expect(() => resolveRedirectUrl("file:///etc/passwd", base)).toThrow(
      /Unsupported redirect URL protocol/,
    );
    expect(() =>
      resolveRedirectUrl("https://user:pass@example.test/target", base),
    ).toThrow(/embedded credentials/);
  });
});

describe("fetchwithRequestOptions redirect header handling", () => {
  it("preserves sensitive headers on a same-origin redirect", async () => {
    const { origin } = await startTestServers();

    const response = await fetchwithRequestOptions(
      `${origin.origin}/same-origin/start`,
      { headers: SENSITIVE_HEADERS },
      requestOptions,
    );

    expect(response.status).toBe(200);
    expect(response.redirected).toBe(true);
    expect(response.url).toBe(`${origin.origin}/target`);
    const data = await readJson(response);
    expect(data.url).toBe("/target");
    expectSensitiveHeadersPresent(data.headers);
  });

  it("preserves sensitive headers on a relative redirect", async () => {
    const { origin } = await startTestServers();

    const response = await fetchwithRequestOptions(
      `${origin.origin}/dir/relative-start`,
      { headers: SENSITIVE_HEADERS },
      requestOptions,
    );

    expect(response.status).toBe(200);
    expect(response.redirected).toBe(true);
    expect(response.url).toBe(`${origin.origin}/target`);
    const data = await readJson(response);
    expect(data.url).toBe("/target");
    expectSensitiveHeadersPresent(data.headers);
  });

  it("strips sensitive headers on a cross-port redirect", async () => {
    const { origin, destination } = await startTestServers();

    const response = await fetchwithRequestOptions(
      `${origin.origin}/cross-port/start`,
      { headers: SENSITIVE_HEADERS },
      requestOptions,
    );

    expect(response.status).toBe(200);
    expect(response.redirected).toBe(true);
    expect(response.url).toBe(`${destination.origin}/target`);
    const data = await readJson(response);
    expect(data.url).toBe("/target");
    expectSensitiveHeadersAbsent(data.headers);
  });

  it("strips sensitive headers on a cross-host redirect", async () => {
    const { origin } = await startTestServers();

    const response = await fetchwithRequestOptions(
      `${origin.origin}/cross-host/start`,
      { headers: SENSITIVE_HEADERS },
      requestOptions,
    );

    expect(response.status).toBe(200);
    expect(response.redirected).toBe(true);
    expect(response.url).toBe(`http://localhost:${origin.port}/target`);
    const data = await readJson(response);
    expect(data.url).toBe("/target");
    expectSensitiveHeadersAbsent(data.headers);
  });

  it("rejects invalid, non-http, and credentialed redirect targets", async () => {
    const { origin } = await startTestServers();

    await expect(
      fetchwithRequestOptions(
        `${origin.origin}/invalid-location`,
        {},
        requestOptions,
      ),
    ).rejects.toThrow(/Invalid redirect URL/);
    await expect(
      fetchwithRequestOptions(
        `${origin.origin}/unsupported-scheme`,
        {},
        requestOptions,
      ),
    ).rejects.toThrow(/Unsupported redirect URL protocol/);
    await expect(
      fetchwithRequestOptions(
        `${origin.origin}/credentials`,
        {},
        requestOptions,
      ),
    ).rejects.toThrow(/embedded credentials/);
  });
});
