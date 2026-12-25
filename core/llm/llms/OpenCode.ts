import { LLMOptions } from "../../index.js";
import { LlmApiRequestType } from "../openaiTypeConverters.js";

import OpenAI from "./OpenAI.js";

/**
 * OpenCode Zen (and its Go subscription tier) is an OpenAI-compatible
 * endpoint. Requests go through the adapter in
 * `packages/openai-adapters/src/apis/OpenCode.ts`, which adds the
 * `x-opencode-session` header the free tier counts its per-device daily
 * quota against; this class only declares the provider identity and defaults.
 */
class OpenCode extends OpenAI {
  static providerName = "opencode";
  static defaultOptions: Partial<LLMOptions> = {
    apiBase: "https://opencode.ai/zen/v1/",
    model: "grok-code",
    useLegacyCompletionsEndpoint: false,
  };

  protected useOpenAIAdapterFor: (LlmApiRequestType | "*")[] = ["*"];
}

export default OpenCode;
