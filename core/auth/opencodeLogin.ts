/**
 * OpenCode Console sign-in (shared by Zen and Go) using the OAuth 2.0 device
 * authorization grant. The browser shows a short user code, the terminal polls
 * for the token, and the session is stored next to the config so the CLI and
 * the quota panel can read it on the next run.
 */
import fs from "fs";
import path from "path";

import { t } from "../i18n/index.js";
import { writeFileAtomically } from "../util/atomicWrite.js";
import { env } from "../util/env.js";

export const OPENCODE_CONSOLE_SERVER = "https://opencode.ai/console";
export const OPENCODE_CLIENT_ID = "opencode-cli";

export interface DeviceCodeInfo {
  userCode: string;
  verificationUrl: string;
  expiresAt: number;
}

export interface OpenCodeLoginSession {
  accessToken: string;
  refreshToken: string;
  /** Epoch milliseconds at which the access token stops working. */
  expiresAt: number;
  accountId?: string;
  email?: string;
  orgId?: string;
  server: string;
}

export interface OpenCodeDeviceCode extends DeviceCodeInfo {
  deviceCode: string;
  intervalMs: number;
  server: string;
}

export interface LoginOptions {
  onDeviceCode?: (info: DeviceCodeInfo) => void;
  signal?: AbortSignal;
  timeoutMs?: number;
  fetcher?: typeof fetch;
  sleep?: (ms: number, signal?: AbortSignal) => Promise<void>;
  server?: string;
}

type Json = Record<string, unknown>;

const DEFAULT_TIMEOUT_MS = 10 * 60 * 1000;

function stringField(value: Json | undefined, key: string): string | undefined {
  const field = value?.[key];
  return typeof field === "string" && field.length > 0 ? field : undefined;
}

function numberField(
  value: Json | undefined,
  key: string,
  fallback: number,
): number {
  const field = value?.[key];
  return typeof field === "number" && field > 0 ? field : fallback;
}

const defaultSleep = (ms: number, signal?: AbortSignal): Promise<void> =>
  new Promise((resolve, reject) => {
    const timer = setTimeout(resolve, ms);
    signal?.addEventListener(
      "abort",
      () => {
        clearTimeout(timer);
        reject(new Error(t("setup.opencodeLoginCancelled")));
      },
      { once: true },
    );
  });

/**
 * The API answers an origin-absolute `/console/device?...` path. Resolve it
 * against the origin so a caller on a self-hosted console still gets one URL.
 */
export function resolveVerificationUrl(
  server: string,
  verification: string,
): string {
  const base = new URL(server.replace(/\/+$/, "") + "/");
  const url = new URL(verification, base.origin + "/");
  return url.toString();
}

export async function requestOpenCodeDeviceCode(
  server: string = OPENCODE_CONSOLE_SERVER,
  fetcher: typeof fetch = fetch,
): Promise<OpenCodeDeviceCode> {
  const normalized = server.replace(/\/+$/, "");
  const response = await fetcher(`${normalized}/auth/device/code`, {
    method: "POST",
    headers: {
      Accept: "application/json",
      "Content-Type": "application/json",
    },
    body: JSON.stringify({
      client_id: OPENCODE_CLIENT_ID,
      supports_org_scope: true,
    }),
  });
  if (!response.ok) {
    throw new Error(
      t("setup.opencodeLoginFailed", { status: response.status }),
    );
  }
  const body = (await response.json()) as Json;
  const deviceCode = stringField(body, "device_code");
  const userCode = stringField(body, "user_code");
  const verification =
    stringField(body, "verification_uri_complete") ??
    stringField(body, "verification_uri");
  if (!deviceCode || !userCode || !verification) {
    throw new Error(t("setup.opencodeLoginIncomplete"));
  }
  const expiresIn = numberField(body, "expires_in", 600);
  return {
    deviceCode,
    userCode,
    verificationUrl: resolveVerificationUrl(normalized, verification),
    expiresAt: Date.now() + expiresIn * 1000,
    intervalMs: Math.max(1, numberField(body, "interval", 5)) * 1000,
    server: normalized,
  };
}

async function readAccount(
  server: string,
  accessToken: string,
  fetcher: typeof fetch,
  signal?: AbortSignal,
): Promise<{ accountId?: string; email?: string; orgId?: string }> {
  try {
    const response = await fetcher(`${server}/api/user`, {
      headers: {
        Accept: "application/json",
        Authorization: `Bearer ${accessToken}`,
      },
      signal,
    });
    if (!response.ok) return {};
    const body = (await response.json()) as Json;
    return {
      accountId: stringField(body, "id"),
      email: stringField(body, "email"),
    };
  } catch {
    return {};
  }
}

export async function completeOpenCodeDeviceSignIn(
  device: OpenCodeDeviceCode,
  options: Pick<
    LoginOptions,
    "signal" | "timeoutMs" | "fetcher" | "sleep"
  > = {},
): Promise<OpenCodeLoginSession> {
  const fetcher = options.fetcher ?? fetch;
  const sleep = options.sleep ?? defaultSleep;
  const deadline = Math.min(
    device.expiresAt,
    Date.now() + (options.timeoutMs ?? DEFAULT_TIMEOUT_MS),
  );
  let intervalMs = device.intervalMs;
  while (Date.now() < deadline) {
    if (options.signal?.aborted) {
      throw new Error(t("setup.opencodeLoginCancelled"));
    }
    await sleep(intervalMs, options.signal);
    const response = await fetcher(`${device.server}/auth/device/token`, {
      method: "POST",
      headers: {
        Accept: "application/json",
        "Content-Type": "application/json",
      },
      body: JSON.stringify({
        grant_type: "urn:ietf:params:oauth:grant-type:device_code",
        device_code: device.deviceCode,
        client_id: OPENCODE_CLIENT_ID,
      }),
      signal: options.signal,
    });
    const body = (await response.json().catch(() => ({}))) as Json;
    const error = stringField(body, "error");
    if (error === "authorization_pending") continue;
    if (error === "slow_down") {
      intervalMs += 5000;
      continue;
    }
    if (error === "expired_token") {
      throw new Error(t("setup.opencodeLoginExpired"));
    }
    if (error === "access_denied") {
      throw new Error(t("setup.opencodeLoginDenied"));
    }
    if (error) {
      throw new Error(t("setup.opencodeLoginError", { error }));
    }
    const accessToken = stringField(body, "access_token");
    const refreshToken = stringField(body, "refresh_token");
    if (!response.ok || !accessToken || !refreshToken) {
      throw new Error(
        t("setup.opencodeLoginFailed", { status: response.status }),
      );
    }
    const account = await readAccount(
      device.server,
      accessToken,
      fetcher,
      options.signal,
    );
    return {
      accessToken,
      refreshToken,
      expiresAt: Date.now() + numberField(body, "expires_in", 3600) * 1000,
      ...account,
      orgId: stringField(body, "org_id") ?? account.orgId,
      server: device.server,
    };
  }
  throw new Error(t("setup.opencodeLoginExpired"));
}

export function opencodeLoginPath(continueHome = env.continueHome): string {
  return path.resolve(path.join(continueHome, "opencode-login.json"));
}

export function loadOpenCodeLogin(
  continueHome = env.continueHome,
): OpenCodeLoginSession | undefined {
  try {
    const raw = fs.readFileSync(opencodeLoginPath(continueHome), "utf8");
    const parsed = JSON.parse(raw) as Partial<OpenCodeLoginSession>;
    if (
      typeof parsed.accessToken !== "string" ||
      parsed.accessToken.length === 0 ||
      typeof parsed.refreshToken !== "string"
    ) {
      return undefined;
    }
    return {
      accessToken: parsed.accessToken,
      refreshToken: parsed.refreshToken,
      expiresAt: typeof parsed.expiresAt === "number" ? parsed.expiresAt : 0,
      accountId: parsed.accountId,
      email: parsed.email,
      orgId: parsed.orgId,
      server: parsed.server ?? OPENCODE_CONSOLE_SERVER,
    };
  } catch {
    return undefined;
  }
}

export function saveOpenCodeLogin(
  session: OpenCodeLoginSession,
  continueHome = env.continueHome,
): void {
  const file = opencodeLoginPath(continueHome);
  fs.mkdirSync(path.dirname(file), { recursive: true });
  writeFileAtomically(file, JSON.stringify(session, null, 2));
  try {
    if (process.platform !== "win32") fs.chmodSync(file, 0o600);
  } catch {
    // Filesystems that reject chmod keep the closest mode umask allows.
  }
}

export function clearOpenCodeLogin(continueHome = env.continueHome): void {
  try {
    fs.rmSync(opencodeLoginPath(continueHome), { force: true });
  } catch {
    // Nothing to clear is the state we wanted either way.
  }
}

/**
 * Token endpoint for a refresh. Kept separate from the device poll so a stored
 * session can be renewed without opening a browser.
 */
export async function refreshOpenCodeLogin(
  session: OpenCodeLoginSession,
  fetcher: typeof fetch = fetch,
  signal?: AbortSignal,
): Promise<OpenCodeLoginSession> {
  const response = await fetcher(`${session.server}/auth/device/token`, {
    method: "POST",
    headers: {
      Accept: "application/json",
      "Content-Type": "application/json",
    },
    body: JSON.stringify({
      grant_type: "refresh_token",
      refresh_token: session.refreshToken,
      client_id: OPENCODE_CLIENT_ID,
    }),
    signal,
  });
  if (!response.ok) {
    throw new Error(
      t("setup.opencodeLoginFailed", { status: response.status }),
    );
  }
  const body = (await response.json()) as Json;
  const accessToken = stringField(body, "access_token");
  if (!accessToken) {
    throw new Error(t("setup.opencodeLoginIncomplete"));
  }
  return {
    ...session,
    accessToken,
    refreshToken: stringField(body, "refresh_token") ?? session.refreshToken,
    expiresAt: Date.now() + numberField(body, "expires_in", 3600) * 1000,
    orgId: stringField(body, "org_id") ?? session.orgId,
  };
}

/**
 * Run the whole device sign-in: request a code, hand it to the UI, poll until
 * the browser approves it, then persist the session for later runs.
 */
export async function loginOpenCodeConsole(
  options: LoginOptions = {},
): Promise<OpenCodeLoginSession> {
  const fetcher = options.fetcher ?? fetch;
  const device = await requestOpenCodeDeviceCode(options.server, fetcher);
  options.onDeviceCode?.({
    userCode: device.userCode,
    verificationUrl: device.verificationUrl,
    expiresAt: device.expiresAt,
  });
  const session = await completeOpenCodeDeviceSignIn(device, options);
  saveOpenCodeLogin(session);
  return session;
}
