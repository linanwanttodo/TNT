// 解析 .prompt 文件：`---` 之前是 YAML 元数据，之后是提示体（可内嵌 <system> 段）。
//
// 来源：core/promptFiles/parsePromptFile.ts
package promptfiles

import (
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

// PromptFileContent 是解析后的提示文件内容。
type PromptFileContent struct {
	Name          string `json:"name"`
	Description   string `json:"description"`
	SystemMessage string `json:"systemMessage,omitempty"`
	Prompt        string `json:"prompt"`
	Version       any    `json:"version"`
}

// ParsePromptFile 解析提示文件文本。
func ParsePromptFile(path, content string) (PromptFileContent, error) {
	parts := strings.SplitN(content, "\n---\n", 2)
	preambleRaw := ""
	prompt := parts[0]
	if len(parts) == 2 {
		preambleRaw = parts[0]
		prompt = parts[1]
	}

	preamble := map[string]any{}
	if strings.TrimSpace(preambleRaw) != "" {
		if err := yaml.Unmarshal([]byte(preambleRaw), &preamble); err != nil {
			return PromptFileContent{}, err
		}
	}

	name, _ := preamble["name"].(string)
	if name == "" {
		base := util.GetLastNPathParts(path, 1)
		name = strings.Split(base, ".prompt")[0]
	}
	description, _ := preamble["description"].(string)
	if description == "" {
		description = name
	}
	version := any(2)
	if raw, exists := preamble["version"]; exists && raw != nil {
		version = raw
	}

	systemMessage := ""
	if strings.Contains(prompt, "<system>") {
		afterOpen := strings.SplitN(prompt, "<system>", 2)[1]
		systemMessage = strings.TrimSpace(strings.SplitN(afterOpen, "</system>", 2)[0])
		prompt = strings.TrimSpace(strings.SplitN(prompt, "</system>", 2)[1])
	}

	return PromptFileContent{
		Name:          name,
		Description:   description,
		SystemMessage: systemMessage,
		Prompt:        prompt,
		Version:       version,
	}, nil
}
