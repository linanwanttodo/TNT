// 其他代理的用户级指令文件（.codex/AGENTS.md、.claude/CLAUDE.md、.gemini/GEMINI.md
// 及独立 RTK.md）。读取它们让 CLI 能注意到为其他代理装的工具指引。
//
// 来源：core/prompt/externalRules.ts
package prompt

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var globalExternalFiles = [][2]string{
	{".codex", "AGENTS.md"},
	{".claude", "CLAUDE.md"},
	{".gemini", "GEMINI.md"},
}

var rtkFileDirs = []string{".codex", ".claude", ".gemini"}

// GlobalExternalMaxChars 限制整组用户级外部规则的总长度（进入缓存前缀）。
const GlobalExternalMaxChars = 32 * 1024

// ExternalRuleSource 是一条外部规则来源。
type ExternalRuleSource struct {
	ID   string
	Text string
}

var rtkUsageRe = regexp.MustCompile(`\brtk\s+<`)

func readIfFile(filePath string) (string, bool) {
	stat, err := os.Stat(filePath)
	if err != nil || !stat.Mode().IsRegular() {
		return "", false
	}
	text := LoadInstructionFile(filePath)
	if strings.TrimSpace(text) == "" {
		return "", false
	}
	return text, true
}

// LoadGlobalExternalRules 按稳定顺序读取存在的用户级外部指令文件，
// 按内容哈希去重，受总长度上限约束；已有文件通过 @include 引入 RTK.md 时不再单独加载。
func LoadGlobalExternalRules(home string, maxCharsArgs ...int) []ExternalRuleSource {
	if home == "" {
		if detected, err := os.UserHomeDir(); err == nil {
			home = detected
		}
	}
	maxChars := GlobalExternalMaxChars
	if len(maxCharsArgs) > 0 && maxCharsArgs[0] > 0 {
		maxChars = maxCharsArgs[0]
	}
	sources := make([]ExternalRuleSource, 0)
	seenHashes := make(map[string]struct{})
	used := 0
	rtkGuidanceLoaded := false

	add := func(id, label, body string) {
		sum := sha256.Sum256([]byte(body))
		hash := hex.EncodeToString(sum[:])
		if _, dup := seenHashes[hash]; dup {
			return
		}
		text := "Rules from " + label + " (user-level, from another agent's config):\n" + body
		if used+len([]rune(text)) > maxChars {
			return
		}
		seenHashes[hash] = struct{}{}
		used += len([]rune(text))
		sources = append(sources, ExternalRuleSource{ID: id, Text: text})
		if strings.Contains(body, "RTK.md") || rtkUsageRe.MatchString(body) {
			rtkGuidanceLoaded = true
		}
	}

	for _, pair := range globalExternalFiles {
		dir, file := pair[0], pair[1]
		filePath := filepath.Join(home, dir, file)
		if body, ok := readIfFile(filePath); ok {
			add("userRules:external:"+dir+"/"+file, "~/"+dir+"/"+file, body)
		}
	}

	if !rtkGuidanceLoaded {
		for _, dir := range rtkFileDirs {
			filePath := filepath.Join(home, dir, "RTK.md")
			if body, ok := readIfFile(filePath); ok {
				add("userRules:external:"+dir+"/RTK.md", "~/"+dir+"/RTK.md", body)
				break
			}
		}
	}

	return sources
}

// HasRtkGuidance 报告任一已加载规则文本是否携带 RTK 用法指引。
func HasRtkGuidance(texts []string) bool {
	for _, text := range texts {
		if strings.Contains(text, "RTK.md") || rtkUsageRe.MatchString(text) {
			return true
		}
	}
	return false
}
