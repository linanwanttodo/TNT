// Peer 工具元数据：静态描述与参数 schema（位于缓存提示词前缀，不含会话状态）。
// 来源：core/tools/peerMeta.ts
package tools

// PEER_TOOL_META 是 Peer 工具定义；实际运行逻辑由 peer.go 的 peerTool 覆盖。
var PEER_TOOL_META = Tool{
	Name:          "Peer",
	DisplayName:   "Peer Exploration",
	Description:   "Explore one question with several replicas of your own model in parallel, then get back a lead synthesis. Use it when a question benefits from independent angles at once - comparing approaches, hunting how an answer breaks, checking a design from several sides - and a single line of investigation would anchor on the first plausible answer. Each replica explores read-only from a different angle, posts only its conclusion to a shared board (capped per message; tool output never crosses), reads the others' conclusions in the next round, and a lead replica synthesizes agreement, disagreement and a recommendation. Replicas cannot modify files or delegate further. Cost is replicas x rounds + 1 model calls, checked against max_total_calls before anything runs; the result is a compact digest, not the replica transcripts. Prefer a single Subagent for one well-scoped task, and SummonTeam when named experts with different personas or models should do the work. /peer is the user-triggered form of this tool.",
	Readonly:      false,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilitySelf,
	Parameters: ToolParametersSchema{
		Type:     "object",
		Required: []string{"task"},
		Properties: map[string]ParameterSchema{
			"task": {
				Type:        "string",
				Description: "The question every replica explores. State the question, the constraints and what is already ruled out; replicas start from this text, not from the conversation.",
			},
			"angles": {
				Type:        "array",
				Items:       &ParameterSchemaItems{Type: "string"},
				Description: "Optional per-replica angles, cycled if fewer than replicas. Defaults to direct approach, alternatives, risks, verification, prior art.",
			},
			"replicas": {
				Type:        "number",
				Description: "Replica count, 2-5. Defaults to 3.",
			},
			"rounds": {
				Type:        "number",
				Description: "Exploration rounds, 1-3. Round 1 is independent; later rounds read the board and refine. Defaults to 2.",
			},
			"max_steps_per_replica": {
				Type:        "number",
				Description: "Model/tool step cap for each replica call (and the lead). Defaults to 40, at most 200.",
			},
			"max_total_calls": {
				Type:        "number",
				Description: "Budget ceiling on dispatched model calls, lead included. A plan over the ceiling is refused before any call is made.",
			},
		},
	},
	Run: func(args map[string]any, ctx *ToolRunContext) (ToolRunResult, error) {
		return "", nil
	},
}
