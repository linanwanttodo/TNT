// Agent 文件（frontmatter + prompt）的解析、序列化与 tools 配置解析。
//
// 来源：packages/config-yaml/src/markdown/agentFiles.ts
package markdown

import (
	"fmt"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

// AgentFileFrontmatter 是 agent 文件 frontmatter 字段集合。
type AgentFileFrontmatter struct {
	Name        string  `yaml:"name"                   json:"name"`
	Description *string `yaml:"description,omitempty"  json:"description,omitempty"`
	Model       *string `yaml:"model,omitempty"        json:"model,omitempty"`
	Tools       *string `yaml:"tools,omitempty"        json:"tools,omitempty"`
	Rules       *string `yaml:"rules,omitempty"        json:"rules,omitempty"`
}

// AgentFile 是解析后的 agent 文件：frontmatter 加 prompt 正文。
type AgentFile struct {
	Name        string  `yaml:"name"                   json:"name"`
	Description *string `yaml:"description,omitempty"  json:"description,omitempty"`
	Model       *string `yaml:"model,omitempty"        json:"model,omitempty"`
	Tools       *string `yaml:"tools,omitempty"        json:"tools,omitempty"`
	Rules       *string `yaml:"rules,omitempty"        json:"rules,omitempty"`
	Prompt      string  `yaml:"prompt"                 json:"prompt"`
}

// AgentToolReference 是解析后的工具引用：MCP server 或内置工具。
type AgentToolReference struct {
	MCPServer string `json:"mcpServer,omitempty"`
	ToolName  string `json:"toolName,omitempty"`
}

// ParsedAgentTools 是 parseAgentFileTools 的结果。
type ParsedAgentTools struct {
	Tools      []AgentToolReference `json:"tools"`
	MCPServers []string             `json:"mcpServers"`
	AllBuiltIn bool                 `json:"allBuiltIn"`
}

var (
	urlPortRegex    = regexp.MustCompile(`^\d+(?:$|[/?#])`)
	toolNameRegex   = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)
	whitespaceRegex = regexp.MustCompile(`\s`)
)

// ParseAgentFile 解析并校验 agent 文件的 frontmatter 与正文。
func ParseAgentFile(content string) (AgentFile, error) {
	frontmatter, markdown := ParseMarkdownRule(content)

	nameValue, hasName := frontmatter["name"]
	name, nameIsString := nameValue.(string)
	if !hasName || nameValue == nil || (nameIsString && name == "") {
		return AgentFile{}, fmt.Errorf("Agent file must contain YAML frontmatter with a 'name' field")
	}

	// 与 TS 的 zod 校验一致：必填 name 非空字符串，可选字段若出现必须是字符串。
	if issue := validateAgentFrontmatter(frontmatter); issue != "" {
		return AgentFile{}, fmt.Errorf("Invalid agent file frontmatter: %s", issue)
	}

	file := AgentFile{Name: name, Prompt: markdown}
	if v, ok := frontmatter["description"].(string); ok {
		file.Description = stringPtr(v)
	}
	if v, ok := frontmatter["model"].(string); ok {
		file.Model = stringPtr(v)
	}
	if v, ok := frontmatter["tools"].(string); ok {
		file.Tools = stringPtr(v)
	}
	if v, ok := frontmatter["rules"].(string); ok {
		file.Rules = stringPtr(v)
	}
	return file, nil
}

func validateAgentFrontmatter(frontmatter map[string]any) string {
	for _, field := range []string{"name", "description", "model", "tools", "rules"} {
		raw, exists := frontmatter[field]
		if !exists || raw == nil {
			if field == "name" {
				return "name: Name cannot be empty"
			}
			continue
		}
		s, ok := raw.(string)
		if !ok {
			return fmt.Sprintf("%s: Expected string, received %T", field, raw)
		}
		if field == "name" && len(s) < 1 {
			return "name: Name cannot be empty"
		}
	}
	return ""
}

// SerializeAgentFile 把 agent 文件序列化为带 YAML frontmatter 的 markdown。
func SerializeAgentFile(agentFile AgentFile) string {
	frontmatter := AgentFileFrontmatter{
		Name:        agentFile.Name,
		Description: agentFile.Description,
		Model:       agentFile.Model,
		Tools:       agentFile.Tools,
		Rules:       agentFile.Rules,
	}
	data, err := yaml.Marshal(frontmatter)
	if err != nil {
		data = []byte("{}\n")
	}
	yamlFrontmatter := strings.TrimSpace(string(data))
	return "---\n" + yamlFrontmatter + "\n---\n" + agentFile.Prompt
}

// ParseAgentFileTools 解析逗号分隔的 tools 字符串：
// owner/package(:tool)、http(s)://host(:port)(:tool)、内置工具名、built_in。
func ParseAgentFileTools(toolsString *string) (ParsedAgentTools, error) {
	result := ParsedAgentTools{Tools: []AgentToolReference{}, MCPServers: []string{}}
	if toolsString == nil || strings.TrimSpace(*toolsString) == "" {
		return result, nil
	}

	mcpServerSet := map[string]struct{}{}
	seenOrder := []string{}
	addServer := func(server string) {
		if _, ok := mcpServerSet[server]; !ok {
			mcpServerSet[server] = struct{}{}
			seenOrder = append(seenOrder, server)
		}
	}

	rawRefs := strings.Split(*toolsString, ",")
	for _, rawRef := range rawRefs {
		toolRef := strings.TrimSpace(rawRef)
		if toolRef == "" {
			continue
		}
		switch {
		case toolRef == "built_in":
			result.AllBuiltIn = true
		case strings.HasPrefix(toolRef, "http://") || strings.HasPrefix(toolRef, "https://"):
			protocolEndIndex := strings.Index(toolRef, "://") + 3
			lastColonIndex := strings.LastIndex(toolRef, ":")
			if lastColonIndex > protocolEndIndex {
				afterLastColon := toolRef[lastColonIndex+1:]
				if urlPortRegex.MatchString(afterLastColon) {
					result.Tools = append(result.Tools, AgentToolReference{MCPServer: toolRef})
					addServer(toolRef)
				} else if afterLastColon == "" || toolNameRegex.MatchString(afterLastColon) {
					// 拒绝含空白的引用，避免静默错误配置。
					if whitespaceRegex.MatchString(toolRef) {
						return ParsedAgentTools{}, fmt.Errorf(
							"Invalid MCP tool reference %q: colon-separated tool references cannot contain whitespace. Use format \"https://server:tool_name\" without spaces.",
							toolRef,
						)
					}
					mcpServer := toolRef[:lastColonIndex]
					result.Tools = append(result.Tools, AgentToolReference{MCPServer: mcpServer, ToolName: afterLastColon})
					addServer(mcpServer)
				} else {
					return ParsedAgentTools{}, fmt.Errorf(
						"Invalid URL-based MCP tool reference %q: the part after the last colon must be either a port number or a valid tool name (alphanumeric, underscores, hyphens).",
						toolRef,
					)
				}
			} else {
				result.Tools = append(result.Tools, AgentToolReference{MCPServer: toolRef})
				addServer(toolRef)
			}
		case strings.Contains(toolRef, "/"):
			colonIndex := strings.Index(toolRef, ":")
			if colonIndex > 0 {
				if whitespaceRegex.MatchString(toolRef) {
					return ParsedAgentTools{}, fmt.Errorf(
						"Invalid MCP tool reference %q: colon-separated tool references cannot contain whitespace. Use format \"owner/slug:tool_name\" without spaces.",
						toolRef,
					)
				}
				mcpServer := toolRef[:colonIndex]
				toolName := toolRef[colonIndex+1:]
				result.Tools = append(result.Tools, AgentToolReference{MCPServer: mcpServer, ToolName: toolName})
				addServer(mcpServer)
			} else {
				result.Tools = append(result.Tools, AgentToolReference{MCPServer: toolRef})
				addServer(toolRef)
			}
		default:
			result.Tools = append(result.Tools, AgentToolReference{ToolName: toolRef})
		}
	}

	result.MCPServers = seenOrder
	return result, nil
}

// ParseAgentFileRules 解析逗号分隔的 rules 字符串。
func ParseAgentFileRules(rules string) []string {
	parts := strings.Split(rules, ",")
	result := make([]string, 0, len(parts))
	for _, part := range parts {
		trimmed := strings.TrimSpace(part)
		if trimmed != "" {
			result = append(result, trimmed)
		}
	}
	return result
}
