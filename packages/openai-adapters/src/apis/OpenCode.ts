import crypto from "crypto";
import os from "os";

import { OpenAIConfig } from "../types.js";
import { OpenAIApi } from "./OpenAI.js";

export const OPENCODE_ZEN_BASE_URL = "https://opencode.ai/zen/v1/";
export const OPENCODE_GO_BASE_URL = "https://opencode.ai/zen/go/v1/";

/**
 * The per-install identifier OpenCode's free tier counts its daily quota
 * against. It is stable for the machine so the free allowance is not reset by
 * restarting TNT, and can be overridden with TNT_INSTALL_ID.
 */
export function openCodeSessionId(): string {
  if (process.env.TNT_INSTALL_ID) {
    return process.env.TNT_INSTALL_ID;
  }
  let user = "tnt";
  try {
    user = os.userInfo().username;
  } catch {
    // A container without a passwd entry still needs an id.
  }
  return crypto
    .createHash("sha256")
    .update(`${os.hostname()}:${user}`)
    .digest("hex")
    .slice(0, 32);
}

export function openCodeHeaders(): Record<string, string> {
  return {
    "x-opencode-session": openCodeSessionId(),
  };
}

/**
 * OpenCode Zen is an OpenAI-compatible endpoint. Without an API key it serves
 * the free models, rate limited per device per day; a key (Go subscription or
 * paid credits) lifts the cap.
 */
export class OpenCodeApi extends OpenAIApi {
  constructor(config: OpenAIConfig, baseUrl: string = OPENCODE_ZEN_BASE_URL) {
    super({
      ...config,
      apiKey: config.apiKey ?? "opencode",
      apiBase: config.apiBase ?? baseUrl,
      requestOptions: {
        ...config.requestOptions,
        headers: {
          ...openCodeHeaders(),
          ...config.requestOptions?.headers,
        },
      },
    });
  }
}
