import { ModelProvider } from "../types.js";

// DeepSeek declares a 1M-token context and a 384K (393216) maximum output
// for its chat models; without a max_tokens the provider defaults to 8K
// (non-thinking) / 64K (thinking), capped at 128K, so the client must ask
// for what it wants instead of inheriting the small default.
// https://api-docs.deepseek.com/quick_start/pricing
export const DeepSeek: ModelProvider = {
  models: [
    {
      model: "deepseek-chat",
      displayName: "DeepSeek Chat",
      contextLength: 1_000_000,
      maxCompletionTokens: 393_216,
      regex: /^deepseek-chat$/i,
      recommendedFor: ["chat"],
    },
    {
      model: "deepseek-reasoner",
      displayName: "DeepSeek Reasoner",
      contextLength: 1_000_000,
      maxCompletionTokens: 393_216,
      regex: /^deepseek-reasoner$/i,
      recommendedFor: ["chat"],
    },
  ],
  id: "deepseek",
  displayName: "DeepSeek",
};
