import { RequestOptions } from "@tnt/config-types";
import * as followRedirects from "follow-redirects";
import { HttpProxyAgent } from "http-proxy-agent";
import { HttpsProxyAgent } from "https-proxy-agent";
import { BodyInit, RequestInit, Response } from "node-fetch";
import { getAgentOptions } from "./getAgentOptions.js";
import patchedFetch from "./node-fetch-patch.js";
import { getProxy, shouldBypassProxy } from "./util.js";

const { http, https } = (followRedirects as any).default;

const SENSITIVE_HEADER_PATTERN =
  /authorization|cookie|api[_-]?key|token|secret|password/i;
const SENSITIVE_QUERY_PATTERN =
  /^(?:api[_-]?key|key|token|access_token|secret)$/i;

const REDIRECT_STATUSES = new Set([301, 302, 303, 307, 308]);
const DEFAULT_MAX_REDIRECTS = 20;
const CONTENT_HEADER_PATTERN =
  /^content-(?:length|type|encoding|language|location)$/i;
const SENSITIVE_REDIRECT_HEADER_PATTERN =
  /^(?:(?:proxy-)?authorization|(?:www-)?authenticate|cookie2?)$|(?:^|[-_])(?:api[-_]?key|auth(?:orization|entication)?|token|secret|password)(?:$|[-_])/i;

/**
 * Returns true when two URLs share the same scheme, host, and effective port.
 * URL.origin normalizes host casing and default ports.
 */
export function isSameOriginUrl(from: URL, to: URL): boolean {
  return from.origin === to.origin;
}

/**
 * Resolves and validates a redirect Location against the current request URL.
 * Only http(s) targets without embedded credentials are allowed.
 */
export function resolveRedirectUrl(location: string, baseUrl: URL): URL {
  let target: URL;
  try {
    target = new URL(location, baseUrl);
  } catch {
    throw new TypeError(`Invalid redirect URL: ${location}`);
  }

  if (target.protocol !== "http:" && target.protocol !== "https:") {
    throw new TypeError(
      `Unsupported redirect URL protocol: ${target.protocol}`,
    );
  }

  if (target.username || target.password) {
    throw new TypeError("Redirect URL must not contain embedded credentials");
  }

  return target;
}

/**
 * Builds headers for a redirect hop. Host is always dropped so Node derives it
 * from the target URL, and sensitive headers are dropped whenever the redirect
 * crosses origins (scheme, host, or port).
 */
export function prepareRedirectHeaders(
  headers: { [key: string]: string },
  sameOrigin: boolean,
): { [key: string]: string } {
  const next: { [key: string]: string } = {};
  for (const [name, value] of Object.entries(headers)) {
    if (name.toLowerCase() === "host") {
      continue;
    }
    if (!sameOrigin && SENSITIVE_REDIRECT_HEADER_PATTERN.test(name)) {
      continue;
    }
    next[name] = value;
  }
  return next;
}

function omitHeadersMatching(
  headers: { [key: string]: string },
  pattern: RegExp,
): { [key: string]: string } {
  const next: { [key: string]: string } = {};
  for (const [name, value] of Object.entries(headers)) {
    if (!pattern.test(name)) {
      next[name] = value;
    }
  }
  return next;
}

function shouldChangeRedirectMethod(status: number, method: string): boolean {
  const upperMethod = method.toUpperCase();
  return (
    (status === 303 && upperMethod !== "GET" && upperMethod !== "HEAD") ||
    ((status === 301 || status === 302) && upperMethod === "POST")
  );
}

function isReadableStreamBody(body: BodyInit | null | undefined): boolean {
  return (
    body !== null &&
    body !== undefined &&
    typeof (body as { pipe?: unknown }).pipe === "function"
  );
}

function createRequestAgent(
  url: URL,
  agentOptions: { [key: string]: any },
  requestOptions?: RequestOptions,
) {
  const proxy = getProxy(url.protocol, requestOptions);
  const shouldBypass = shouldBypassProxy(url.hostname, requestOptions);
  const protocol = url.protocol === "https:" ? https : http;
  const agent =
    proxy && !shouldBypass
      ? protocol === https
        ? new HttpsProxyAgent(proxy, agentOptions)
        : new HttpProxyAgent(proxy, agentOptions)
      : new protocol.Agent(agentOptions);
  return { agent, proxy, shouldBypass };
}

function drainResponseBody(response: Response): void {
  try {
    const body = response.body as {
      resume?: () => unknown;
      destroy?: () => unknown;
    } | null;
    if (body && typeof body.resume === "function") {
      body.resume();
    } else if (body && typeof body.destroy === "function") {
      body.destroy();
    }
  } catch {
    // Ignore cleanup failures on redirect responses.
  }
}

function discardResponseBody(response: Response): void {
  try {
    const body = response.body as {
      destroy?: () => unknown;
      resume?: () => unknown;
    } | null;
    if (body && typeof body.destroy === "function") {
      body.destroy();
    } else if (body && typeof body.resume === "function") {
      body.resume();
    }
  } catch {
    // Ignore cleanup failures on redirect responses.
  }
}

function wrapRedirectedResponse(
  response: Response,
  url: URL,
  redirectCount: number,
): Response {
  if (redirectCount === 0) {
    return response;
  }
  return new Response(response.body, {
    status: response.status,
    statusText: response.statusText,
    headers: response.headers,
    url: url.toString(),
    counter: redirectCount,
  } as any);
}

/** Copies headers with credential-bearing values replaced for logging. */
export function maskSensitiveHeaders(headers: { [key: string]: string }): {
  [key: string]: string;
} {
  const masked: { [key: string]: string } = {};
  for (const [key, value] of Object.entries(headers)) {
    masked[key] = SENSITIVE_HEADER_PATTERN.test(key) ? "[REDACTED]" : value;
  }
  return masked;
}

/** Hides credential query parameters and tokens in a logged request URL. */
export function maskSensitiveUrl(raw: string): string {
  try {
    const parsed = new URL(raw);
    for (const key of [...parsed.searchParams.keys()]) {
      if (SENSITIVE_QUERY_PATTERN.test(key)) {
        parsed.searchParams.set(key, "[REDACTED]");
      }
    }
    return parsed.toString();
  } catch {
    return raw
      .replace(
        /([?&](?:api[_-]?key|key|token|access_token|secret)=)[^&\s"'#]+/gi,
        "$1[REDACTED]",
      )
      .replace(/\b(Bearer|Basic)\s+[A-Za-z0-9._~+/=-]{8,}/gi, "$1 [REDACTED]");
  }
}

/** Hides credential-looking values in a logged request body. */
export function maskSensitiveBody(body: BodyInit | null | undefined): string {
  const text = String(body ?? "");
  return text
    .replace(
      /("(?:api[_-]?key|token|secret|password|authorization|key)"\s*:\s*")[^"]*(")/gi,
      "$1[REDACTED]$2",
    )
    .replace(
      /((?:api[_-]?key|token|secret|password)=)[^&\s"']+/gi,
      "$1[REDACTED]",
    );
}

function logRequest(
  method: string,
  url: URL,
  headers: { [key: string]: string },
  body: BodyInit | null | undefined,
  proxy?: string,
  shouldBypass?: boolean,
) {
  const safeHeaders = maskSensitiveHeaders(headers);
  const safeUrl = maskSensitiveUrl(url.toString());
  const safeBody = body ? maskSensitiveBody(body) : body;

  console.log("=== FETCH REQUEST ===");
  console.log(`Method: ${method}`);
  console.log(`URL: ${safeUrl}`);

  // Log headers in curl format
  console.log("Headers:");
  for (const [key, value] of Object.entries(safeHeaders)) {
    console.log(`  -H '${key}: ${value}'`);
  }

  // Log proxy information
  if (proxy && !shouldBypass) {
    console.log(`Proxy: ${proxy}`);
  }

  // Log body
  if (safeBody) {
    console.log(`Body: ${safeBody}`);
  }

  // Generate equivalent curl command
  let curlCommand = `curl -X ${method}`;
  for (const [key, value] of Object.entries(safeHeaders)) {
    curlCommand += ` -H '${key}: ${value}'`;
  }
  if (safeBody) {
    curlCommand += ` -d '${safeBody}'`;
  }
  if (proxy && !shouldBypass) {
    curlCommand += ` --proxy '${proxy}'`;
  }
  curlCommand += ` '${safeUrl}'`;
  console.log(`Equivalent curl: ${curlCommand}`);
  console.log("=====================");
}

async function logResponse(resp: Response) {
  console.log("=== FETCH RESPONSE ===");
  console.log(`Status: ${resp.status} ${resp.statusText}`);
  console.log("Response Headers:");
  resp.headers.forEach((value, key) => {
    console.log(
      `  ${key}: ${SENSITIVE_HEADER_PATTERN.test(key) ? "[REDACTED]" : value}`,
    );
  });

  // TODO: For streamed responses, this caused the response to be consumed and the connection would just hang open
  // Clone response to read body without consuming it
  // const respClone = resp.clone();
  // try {
  //   const responseText = await respClone.text();
  //   console.log(`Response Body: ${responseText}`);
  // } catch (e) {
  //   console.log("Could not read response body:", e);
  // }
  console.log("======================");
}

function logError(error: unknown) {
  console.log("=== FETCH ERROR ===");
  console.log(`Error: ${maskSensitiveUrl(String(error))}`);
  console.log("===================");
}

export async function fetchwithRequestOptions(
  url_: URL | string,
  init?: RequestInit,
  requestOptions?: RequestOptions,
): Promise<Response> {
  const url = typeof url_ === "string" ? new URL(url_) : url_;
  if (url.host === "localhost") {
    url.host = "127.0.0.1";
  }

  const agentOptions = await getAgentOptions(requestOptions);

  // Resolve proxy and agent configuration for the initial origin.
  const initialConnection = createRequestAgent(
    url,
    agentOptions,
    requestOptions,
  );
  const { proxy, shouldBypass } = initialConnection;
  let currentAgent: any = initialConnection.agent;

  let headers: { [key: string]: string } = {};

  // Handle different header formats
  if (init?.headers) {
    const headersSource = init.headers as any;

    // Check if it's a Headers-like object (OpenAI v5 HeadersList, standard Headers)
    if (headersSource && typeof headersSource.forEach === "function") {
      // Use forEach method which works reliably on Headers objects
      headersSource.forEach((value: string, key: string) => {
        headers[key] = value;
      });
    } else if (Array.isArray(headersSource)) {
      // This is an array of [key, value] tuples
      for (const [key, value] of headersSource) {
        headers[key] = value as string;
      }
    } else if (headersSource && typeof headersSource === "object") {
      // This is a plain object
      for (const [key, value] of Object.entries(headersSource)) {
        headers[key] = value as string;
      }
    }
  }

  headers = {
    ...headers,
    ...requestOptions?.headers,
  };

  // Replace localhost with 127.0.0.1
  if (url.hostname === "localhost") {
    url.hostname = "127.0.0.1";
  }

  // add extra body properties if provided
  let updatedBody: string | undefined = undefined;
  try {
    if (requestOptions?.extraBodyProperties && typeof init?.body === "string") {
      const parsedBody = JSON.parse(init.body);
      updatedBody = JSON.stringify({
        ...parsedBody,
        ...requestOptions.extraBodyProperties,
      });
    }
  } catch (e) {
    console.log("Unable to parse HTTP request body: ", e);
  }

  const finalBody = updatedBody ?? init?.body;
  const method = init?.method || "GET";
  const redirectMode = init?.redirect ?? "follow";
  const maxRedirects = init?.follow ?? DEFAULT_MAX_REDIRECTS;

  // Verbose logging for debugging - log request details
  if (process.env.VERBOSE_FETCH) {
    logRequest(method, url, headers, finalBody, proxy, shouldBypass);
  }

  // Follow redirects in this wrapper so header stripping and redirect target
  // validation do not depend on the underlying fetch implementation.
  try {
    let response: Response | undefined;
    let currentUrl = url;
    let currentHeaders = { ...headers };
    let currentMethod = method;
    let currentBody: BodyInit | null | undefined = finalBody;
    let redirectCount = 0;

    while (true) {
      const resp = await patchedFetch(currentUrl, {
        ...init,
        body: currentBody,
        headers: currentHeaders,
        agent: currentAgent,
        redirect: redirectMode === "follow" ? "manual" : redirectMode,
      });

      if (redirectMode !== "follow" || !REDIRECT_STATUSES.has(resp.status)) {
        response = wrapRedirectedResponse(resp, currentUrl, redirectCount);
        break;
      }

      const location = resp.headers.get("location");
      if (location === null) {
        response = wrapRedirectedResponse(resp, currentUrl, redirectCount);
        break;
      }

      if (redirectCount >= maxRedirects) {
        discardResponseBody(resp);
        throw new Error(
          `Maximum redirect reached at: ${currentUrl.toString()}`,
        );
      }

      let nextUrl: URL;
      try {
        nextUrl = resolveRedirectUrl(location, currentUrl);
      } catch (error) {
        discardResponseBody(resp);
        throw error;
      }

      const sameOrigin = isSameOriginUrl(currentUrl, nextUrl);
      const changesMethod = shouldChangeRedirectMethod(
        resp.status,
        currentMethod,
      );

      if (!changesMethod && isReadableStreamBody(currentBody)) {
        discardResponseBody(resp);
        throw new TypeError(
          "Cannot follow redirect with a stream request body",
        );
      }

      let nextHeaders = prepareRedirectHeaders(currentHeaders, sameOrigin);
      let nextMethod = currentMethod;
      let nextBody = currentBody;

      if (changesMethod) {
        nextMethod = "GET";
        nextBody = undefined;
        nextHeaders = omitHeadersMatching(nextHeaders, CONTENT_HEADER_PATTERN);
      }

      drainResponseBody(resp);

      if (!sameOrigin) {
        currentAgent = createRequestAgent(
          nextUrl,
          agentOptions,
          requestOptions,
        ).agent;
      }

      redirectCount += 1;
      currentUrl = nextUrl;
      currentHeaders = nextHeaders;
      currentMethod = nextMethod;
      currentBody = nextBody;
    }

    if (!response) {
      throw new Error("Fetch completed without a response");
    }

    // Verbose logging for debugging - log response details
    if (process.env.VERBOSE_FETCH) {
      await logResponse(response);
    }

    if (!response.ok) {
      const requestId = response.headers.get("x-request-id");
      if (requestId) {
        console.log(`Request ID: ${requestId}, Status: ${response.status}`);
      }
    }

    return response;
  } catch (error) {
    // Verbose logging for errors
    if (process.env.VERBOSE_FETCH) {
      logError(error);
    }

    if (error instanceof Error && error.name === "AbortError") {
      // Return a Response object that streamResponse etc can handle
      return new Response(null, {
        status: 499, // Client Closed Request
        statusText: "Client Closed Request",
      });
    }
    throw error;
  }
}
