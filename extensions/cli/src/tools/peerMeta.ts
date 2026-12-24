import type { Tool } from "core/tools/types.js";

/**
 * Peer exploration as a tool the main agent reaches for on its own judgment.
 *
 * The description is static text: it sits in the cached prompt prefix, so it
 * names the limits as constants of the mechanism rather than anything about
 * the current session. The numbers here mirror PEER_LIMITS in ../peer/engine.ts.
 */
export const PEER_TOOL_META: Tool = {
  name: "Peer",
  displayName: "Peer Exploration",
  description:
    "Explore one question with several replicas of your own model in parallel, then get back a lead synthesis. Use it when a question benefits from independent angles at once - comparing approaches, hunting how an answer breaks, checking a design from several sides - and a single line of investigation would anchor on the first plausible answer. Each replica explores read-only from a different angle, posts only its conclusion to a shared board (capped per message; tool output never crosses), reads the others' conclusions in the next round, and a lead replica synthesizes agreement, disagreement and a recommendation. Replicas cannot modify files or delegate further. Cost is replicas x rounds + 1 model calls, checked against max_total_calls before anything runs; the result is a compact digest, not the replica transcripts. Prefer a single Subagent for one well-scoped task, and SummonTeam when named experts with different personas or models should do the work. /peer is the user-triggered form of this tool.",
  readonly: false,
  isBuiltIn: true,
  interruptible: "self",
  parameters: {
    type: "object",
    required: ["task"],
    properties: {
      task: {
        type: "string",
        description:
          "The question every replica explores. State the question, the constraints and what is already ruled out; replicas start from this text, not from the conversation.",
      },
      angles: {
        type: "array",
        items: { type: "string" },
        description:
          "Optional per-replica angles, cycled if fewer than replicas. Defaults to direct approach, alternatives, risks, verification, prior art.",
      },
      replicas: {
        type: "number",
        description: "Replica count, 2-5. Defaults to 3.",
      },
      rounds: {
        type: "number",
        description:
          "Exploration rounds, 1-3. Round 1 is independent; later rounds read the board and refine. Defaults to 2.",
      },
      max_steps_per_replica: {
        type: "number",
        description:
          "Model/tool step cap for each replica call (and the lead). Defaults to 40, at most 200.",
      },
      max_total_calls: {
        type: "number",
        description:
          "Budget ceiling on dispatched model calls, lead included. A plan over the ceiling is refused before any call is made.",
      },
    },
  },
  run: async () => "",
};
