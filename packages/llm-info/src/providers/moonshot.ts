import { ModelProvider } from "../types.js";

// Only models whose window is already declared elsewhere in the product
// are listed, and no output cap is claimed for them: an unknown Kimi
// model falls back to the generic defaults (and the user's own
// contextLength/maxTokens) instead of inheriting invented numbers.
// https://platform.moonshot.cn/docs/introduction
export const Moonshot: ModelProvider = {
  models: [
    {
      model: "kimi-k2.5",
      displayName: "Kimi K2.5",
      contextLength: 200_000,
      regex: /^kimi-k2\.5$/i,
      recommendedFor: ["chat"],
    },
  ],
  id: "moonshot",
  displayName: "Moonshot",
};
