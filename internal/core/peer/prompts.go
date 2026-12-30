// peer 复制体与 lead 收到的提示词。措辞即协议：守住角度、只给结论、无证据不成立。
// 与引擎分离，便于调整措辞而不触碰调度/预算/停止逻辑。
// 来源：core/peer/prompts.ts
package peer

import (
	"fmt"
	"strings"
)

// ReplicaPromptOptions 是复制体提示词参数。
type ReplicaPromptOptions struct {
	Task            string
	Angle           string
	Replicas        int
	Replica         int
	Round           int
	MessageCapBytes int
	OwnPrevious     string
	BoardSnapshot   string
}

// ReplicaPrompt 生成第 replica 个复制体（0 基）在某一轮的提示词。
func ReplicaPrompt(options ReplicaPromptOptions) string {
	parts := []string{
		fmt.Sprintf("You are peer-%d, one of %d replicas of the same model exploring one question in parallel. You cannot modify files; explore and report.", options.Replica+1, options.Replicas),
		"Question:\n" + options.Task,
		fmt.Sprintf("Your angle: %s. Stay on this angle; other replicas cover the others.", options.Angle),
	}
	if options.Round > 1 {
		if options.OwnPrevious != "" {
			parts = append(parts, "Your conclusion from the previous round:\n"+options.OwnPrevious)
		}
		if options.BoardSnapshot != "" {
			parts = append(parts, "Conclusions the other replicas posted to the shared board (conclusions only - their tool output is not shared, and neither is yours):\n\n"+options.BoardSnapshot)
		}
		parts = append(parts, "Refine your conclusion: adopt what the others evidenced, challenge what they asserted without evidence, and say plainly where you now disagree. Do not repeat your previous text unchanged.")
	}
	parts = append(parts, fmt.Sprintf("Reply with your conclusion only, in at most %d bytes: the finding, the evidence for it (file:line or command output), and what remains unknown. This text is posted to the shared board verbatim and is all the other replicas and the lead will see of your work.", options.MessageCapBytes))
	return strings.Join(parts, "\n\n")
}

// LeadPromptOptions 是 lead 提示词参数。
type LeadPromptOptions struct {
	Task          string
	Replicas      int
	BoardSnapshot string
	Failures      []string
}

// LeadPrompt 生成 lead 合成提示词。
func LeadPrompt(options LeadPromptOptions) string {
	parts := []string{
		fmt.Sprintf("You are the lead synthesizing %d peer replicas that explored one question in parallel from different angles. You cannot modify files.", options.Replicas),
		"Question:\n" + options.Task,
		"The replicas' final conclusions from the shared board:\n\n" + options.BoardSnapshot,
	}
	if len(options.Failures) > 0 {
		parts = append(parts, "Replicas that failed or were cut short (their absence is part of the result - do not paper over it):\n"+strings.Join(options.Failures, "\n"))
	}
	parts = append(parts, "Write the synthesis the main agent will act on: where the replicas agree, where they disagree and which side the evidence favors, the recommended course, and what is still unknown. Attribute claims to replicas (peer-1, peer-2, ...) so the main agent can weigh them. Do not invent evidence none of them reported.")
	return strings.Join(parts, "\n\n")
}
