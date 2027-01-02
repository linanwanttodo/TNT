// 喂给摘要器的输入清洗：工具输出按成功/失败分流压缩成要点，大输出落盘只留引用；
// 摘要本身走结构化模板与字段校验，旧摘要作为固定前缀只增量总结新增区间。
package compaction

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
)

const (
	summaryToolOutputMaxChars = 2000
	summaryFailureTailLines   = 20
	summaryFailureTailChars   = 1500
	summaryRefLimit           = 12
	maxSummaryChars           = 16000
)

var (
	exitCodeRe = regexp.MustCompile(`(?i)exit code[ :=]*(-?\d+)`)
	pathRefRe  = regexp.MustCompile(`(?:[A-Za-z]:)?[A-Za-z0-9_./\\-]+\.[A-Za-z0-9]+(?::\d+)?|/[^\s:]+(?::\d+)?`)
)

// requiredSummarySections 是结构化交接简报必须出现的字段（按顺序）。
var requiredSummarySections = []string{
	"Goal",
	"Done & Verified",
	"Pending",
	"Key Decisions & Constraints",
	"Changed Files & Test Status",
	"Key Commands & Results",
	"Do Not Re-check",
}

// toolOutputFailed 判断一条工具输出是否失败（状态、退出码或首行错误）。
func toolOutputFailed(status, content string) bool {
	loweredStatus := strings.ToLower(status)
	if strings.Contains(loweredStatus, "error") || strings.Contains(loweredStatus, "fail") {
		return true
	}
	if match := exitCodeRe.FindStringSubmatch(content); match != nil {
		return strings.TrimLeft(match[1], "0") != "" && match[1] != "0"
	}
	firstLine := strings.TrimSpace(firstLineOf(content))
	return strings.Contains(strings.ToLower(firstLine), "error (") || strings.HasPrefix(strings.ToLower(firstLine), "error")
}

func firstLineOf(text string) string {
	if index := strings.IndexByte(text, '\n'); index >= 0 {
		return text[:index]
	}
	return text
}

func truncateRunes(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit]) + "…"
}

func tailLines(text string, lines, maxChars int) string {
	all := strings.Split(strings.TrimRight(text, "\n"), "\n")
	if len(all) > lines {
		all = all[len(all)-lines:]
	}
	tail := strings.Join(all, "\n")
	if len(tail) > maxChars {
		tail = "…" + string([]rune(tail)[len([]rune(tail))-maxChars:])
	}
	return tail
}

func artifactRefs(content string) []string {
	seen := map[string]bool{}
	refs := []string{}
	for _, match := range pathRefRe.FindAllString(content, -1) {
		if seen[match] {
			continue
		}
		seen[match] = true
		refs = append(refs, match)
		if len(refs) >= summaryRefLimit {
			break
		}
	}
	return refs
}

func spillToolOutput(toolName, content string) string {
	dir := filepath.Join(coreutil.GlobalDir(""), "compaction-output")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return ""
	}
	sum := sha1.Sum([]byte(toolName + "\n" + content))
	path := filepath.Join(dir, hex.EncodeToString(sum[:])+".txt")
	if _, err := os.Stat(path); err == nil {
		return path
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		return ""
	}
	return path
}

// summarizeToolOutput 把一条工具输出压成成功/失败要点；大输出完整落盘后只给引用。
func summarizeToolOutput(toolName, status, content string) string {
	if strings.TrimSpace(content) == "" {
		return ""
	}
	spillRef := ""
	if len([]rune(content)) > summaryToolOutputMaxChars {
		if path := spillToolOutput(toolName, content); path != "" {
			spillRef = fmt.Sprintf("\nfull output (%d chars): %s", len([]rune(content)), path)
		}
	}
	if toolOutputFailed(status, content) {
		lines := []string{
			fmt.Sprintf("tool=%s failed", toolName),
			"error: " + truncateRunes(strings.TrimSpace(firstLineOf(content)), 200),
			"stderr tail:",
			tailLines(content, summaryFailureTailLines, summaryFailureTailChars),
		}
		return strings.Join(lines, "\n") + spillRef
	}
	lines := []string{fmt.Sprintf("tool=%s exit=0", toolName)}
	if refs := artifactRefs(content); len(refs) > 0 {
		lines = append(lines, "paths: "+strings.Join(refs, ", "))
	}
	if preview := strings.TrimSpace(firstLineOf(content)); preview != "" {
		lines = append(lines, "preview: "+truncateRunes(preview, 160))
	}
	return strings.Join(lines, "\n") + spillRef
}

// SanitizeHistoryForSummary 返回只用于摘要器的历史副本；原历史不变。
func SanitizeHistoryForSummary(history []core.ChatHistoryItem) []core.ChatHistoryItem {
	result := make([]core.ChatHistoryItem, len(history))
	copy(result, history)
	for index := range result {
		item := result[index]
		if item.ConversationSummary != "" {
			continue
		}
		if len(item.ToolCallStates) > 0 {
			states := make([]core.ToolCallState, len(item.ToolCallStates))
			copy(states, item.ToolCallStates)
			for i := range states {
				output := states[i].Output
				if len(output) == 0 {
					continue
				}
				parts := make([]string, 0, len(output))
				for _, entry := range output {
					if entry.Content != "" {
						parts = append(parts, entry.Content)
					}
				}
				toolName := states[i].ToolCall.Function.Name
				if toolName == "" {
					toolName = "tool"
				}
				sanitized := summarizeToolOutput(toolName, states[i].Status, strings.Join(parts, "\n"))
				nextOutput := make([]core.ContextItem, len(output))
				copy(nextOutput, output)
				nextOutput[0].Content = sanitized
				for j := 1; j < len(nextOutput); j++ {
					nextOutput[j].Content = ""
				}
				states[i].Output = nextOutput
			}
			item.ToolCallStates = states
		}
		if item.Message.Role == "tool" {
			if text, ok := item.Message.Content.(string); ok && text != "" {
				item.Message.Content = summarizeToolOutput("tool", "", text)
			}
		}
		result[index] = item
	}
	return result
}

// ValidateCompactionSummary 校验结构化交接简报：必需字段齐全且非空，长度不过长。
func ValidateCompactionSummary(text string) error {
	if strings.TrimSpace(text) == "" {
		return fmt.Errorf("summary is empty")
	}
	if len([]rune(text)) > maxSummaryChars {
		return fmt.Errorf("summary is too long (%d chars, limit %d)", len([]rune(text)), maxSummaryChars)
	}
	required := map[string]string{}
	for _, section := range requiredSummarySections {
		required[strings.ToLower(section)] = section
	}
	sections := map[string]string{}
	current := ""
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		heading := ""
		if index := strings.Index(trimmed, ":"); index > 0 {
			name := strings.TrimSpace(strings.TrimLeft(trimmed[:index], "#* "))
			if canonical, ok := required[strings.ToLower(name)]; ok {
				heading = canonical
			}
		}
		if heading != "" {
			current = heading
			sections[current] += strings.TrimSpace(trimmed[strings.Index(trimmed, ":")+1:]) + "\n"
			continue
		}
		if current != "" {
			sections[current] += trimmed + "\n"
		}
	}
	missing := []string{}
	for _, section := range requiredSummarySections {
		if strings.TrimSpace(sections[section]) == "" {
			missing = append(missing, section)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("missing or empty sections: %s", strings.Join(missing, ", "))
	}
	return nil
}

func summarySectionsInstruction() string {
	var builder strings.Builder
	builder.WriteString("\n\nReturn the handoff brief as plain text using exactly these section headings, each on its own line, with a non-empty value after the colon (write \"None\" when nothing applies):\n")
	for _, section := range requiredSummarySections {
		builder.WriteString(section)
		builder.WriteString(":\n")
	}
	return builder.String()
}

func previousSummaryText(history []core.ChatHistoryItem) string {
	for _, item := range history {
		if item.ConversationSummary != "" {
			return item.ConversationSummary
		}
	}
	return ""
}
