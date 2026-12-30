// 工作区配置块（.tnt/<blockType>/）新文件的内容模板与文件名分配。
//
// 依赖 config-yaml 的 markdown/block 辅助（属 batch 04，尚未落盘），
// 这里先内联等价实现；待 04 落盘后替换为 import。
//
// 来源：core/config/workspace/workspaceBlocks.ts
package workspace

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// BlockType 是配置块类型。
type BlockType string

const (
	BlockTypeContext    BlockType = "context"
	BlockTypeModels     BlockType = "models"
	BlockTypeRules      BlockType = "rules"
	BlockTypeDocs       BlockType = "docs"
	BlockTypePrompts    BlockType = "prompts"
	BlockTypeMcpServers BlockType = "mcpServers"
	BlockTypeData       BlockType = "data"

	// RULE_FILE_EXTENSION 是规则文件的扩展名。
	RULE_FILE_EXTENSION = "md"
)

// BLOCK_TYPES 是 config-yaml 定义的块类型顺序。
var BLOCK_TYPES = []BlockType{
	BlockTypeModels, BlockTypeContext, BlockTypeData, BlockTypeMcpServers,
	BlockTypeRules, BlockTypePrompts, BlockTypeDocs,
}

var blockTypeConfig = map[BlockType]struct{ singular, filename string }{
	BlockTypeContext:    {"context", "context"},
	BlockTypeModels:     {"model", "model"},
	BlockTypeRules:      {"rule", "rule"},
	BlockTypeDocs:       {"doc", "doc"},
	BlockTypePrompts:    {"prompt", "prompt"},
	BlockTypeMcpServers: {"MCP server", "mcp-server"},
	BlockTypeData:       {"data", "data"},
}

func getContentsForNewBlock(blockType BlockType) map[string]any {
	singular := blockTypeConfig[blockType].singular
	configYaml := map[string]any{
		"name":    "New " + singular,
		"version": "0.0.1",
		"schema":  "v1",
	}
	switch blockType {
	case BlockTypeContext:
		configYaml["context"] = []any{map[string]any{"provider": "file"}}
	case BlockTypeModels:
		configYaml["models"] = []any{
			map[string]any{
				"provider": "anthropic",
				"model":    "claude-sonnet-4-6",
				"apiKey":   "${{ secrets.ANTHROPIC_API_KEY }}",
				"name":     "Claude Sonnet 4.6",
				"roles":    []string{"chat", "edit"},
			},
		}
	case BlockTypeRules:
		configYaml["rules"] = []string{"Always give concise responses"}
	case BlockTypeDocs:
		configYaml["docs"] = []any{
			map[string]any{
				"name":     "New docs",
				"startUrl": "https://github.com/linanwanttodo/TNT/tree/main/docs",
			},
		}
	case BlockTypePrompts:
		configYaml["prompts"] = []any{
			map[string]any{
				"name":        "New prompt",
				"description": "New prompt",
				"prompt":      "Please write a thorough suite of unit tests for this code, making sure to cover all relevant edge cases",
			},
		}
	}
	return configYaml
}

func getFileExtension(blockType BlockType) string {
	if blockType == BlockTypeRules || blockType == BlockTypePrompts {
		return "md"
	}
	return "yaml"
}

// createMcpServerTemplate 被整段注释掉：带未替换占位符的 server 会在每次加载时启动并连接失败。
func createMcpServerTemplate() string {
	return `name: New MCP server
version: 0.0.1
schema: v1

# Add your MCP server below and delete the leading "#" characters.
# Until then this file is ignored, so nothing is started or reported as broken.
#
# Local (stdio) server:
# mcpServers:
#   - name: my-mcp-server
#     command: npx
#     args:
#       - -y
#       - "@modelcontextprotocol/server-everything"
#     env: {}
#
# Remote server:
# mcpServers:
#   - name: my-remote-server
#     url: https://example.com/mcp
`
}

var (
	ruleNameInvalidRe    = regexp.MustCompile(`[^a-z0-9\s-]`)
	ruleNameWhitespaceRe = regexp.MustCompile(`\s+`)
	ruleFileExtensionRe  = regexp.MustCompile(`\.[^./\\]+$`)
)

func sanitizeRuleName(name string) string {
	lower := strings.ToLower(name)
	lower = ruleNameInvalidRe.ReplaceAllString(lower, "")
	lower = ruleNameWhitespaceRe.ReplaceAllString(lower, "-")
	lower = strings.Trim(lower, "-")
	return lower
}

func createMarkdownWithFrontmatter(frontmatter map[string]any, markdown string) string {
	encoded, _ := yaml.Marshal(frontmatter)
	return "---\n" + strings.TrimSpace(string(encoded)) + "\n---\n\n" + markdown
}

func createRuleMarkdown(name, ruleContent string, options map[string]any) string {
	frontmatter := map[string]any{}
	if globs, ok := options["globs"]; ok && globs != nil {
		frontmatter["globs"] = globs
	}
	if regexValue, ok := options["regex"]; ok && regexValue != nil {
		frontmatter["regex"] = regexValue
	}
	if description, ok := options["description"].(string); ok && description != "" {
		frontmatter["description"] = strings.TrimSpace(description)
	}
	if alwaysApply, ok := options["alwaysApply"].(bool); ok {
		frontmatter["alwaysApply"] = alwaysApply
	}
	if invokable, ok := options["invokable"].(bool); ok {
		frontmatter["invokable"] = invokable
	}
	if name != "" {
		frontmatter["name"] = name
	}
	return createMarkdownWithFrontmatter(frontmatter, ruleContent)
}

func createPromptMarkdown(name, promptContent string, options map[string]any) string {
	frontmatter := map[string]any{"name": strings.TrimSpace(name)}
	if description, ok := options["description"].(string); ok && description != "" {
		frontmatter["description"] = strings.TrimSpace(description)
	}
	if invokable, ok := options["invokable"].(bool); ok {
		frontmatter["invokable"] = invokable
	}
	return createMarkdownWithFrontmatter(frontmatter, promptContent)
}

// GetFileContent 返回新建块文件的初始内容。
func GetFileContent(blockType BlockType) string {
	switch blockType {
	case BlockTypeRules:
		return createRuleMarkdown("New Rule", "Your rule content", map[string]any{"description": "A description of your rule"})
	case BlockTypeMcpServers:
		return createMcpServerTemplate()
	case BlockTypePrompts:
		return createPromptMarkdown(
			"New prompt",
			"Please write a thorough suite of unit tests for this code, making sure to cover all relevant edge cases",
			map[string]any{"description": "New prompt", "invokable": true},
		)
	default:
		encoded, _ := yaml.Marshal(getContentsForNewBlock(blockType))
		return string(encoded)
	}
}

func joinPathsToUri(baseURI string, segments ...string) string {
	base := baseURI
	if !strings.HasSuffix(base, "/") {
		base += "/"
	}
	var parts []string
	for _, segment := range segments {
		if segment == "" {
			continue
		}
		parts = append(parts, strings.Trim(segment, "/"))
	}
	return base + strings.Join(parts, "/")
}

// FindAvailableFilename 在 baseDirUri 下找第一个不存在的 `${base}[-N].${ext}` 文件名。
func FindAvailableFilename(
	baseDirURI string,
	blockType BlockType,
	fileExists func(uri string) (bool, error),
	extension string,
	isGlobal bool,
	baseFilenameOverride string,
) (string, error) {
	fileExtension := extension
	if fileExtension == "" {
		fileExtension = getFileExtension(blockType)
	}
	baseFilename := ""
	trimmedOverride := strings.TrimSpace(baseFilenameOverride)
	if trimmedOverride != "" {
		if blockType == BlockTypeRules {
			withoutExtension := ruleFileExtensionRe.ReplaceAllString(trimmedOverride, "")
			baseFilename = sanitizeRuleName(withoutExtension)
		} else {
			baseFilename = trimmedOverride
		}
	}
	if baseFilename == "" {
		if blockType == BlockTypeRules && isGlobal {
			baseFilename = "global-rule"
		} else {
			baseFilename = "new-" + blockTypeConfig[blockType].filename
		}
	}

	counter := 0
	for {
		suffix := ""
		if counter != 0 {
			suffix = fmt.Sprintf("-%d", counter)
		}
		fileURI := joinPathsToUri(baseDirURI, fmt.Sprintf("%s%s.%s", baseFilename, suffix, fileExtension))
		counter++
		exists, err := fileExists(fileURI)
		if err != nil {
			return "", err
		}
		if !exists {
			return fileURI, nil
		}
	}
}

// CreateNewWorkspaceBlockFile 在第一个工作区的 .tnt/<blockType> 下创建新块文件。
func CreateNewWorkspaceBlockFile(ctx context.Context, ide core.IDE, blockType BlockType, baseFilename string) error {
	workspaceDirs, err := ide.GetWorkspaceDirs(ctx)
	if err != nil {
		return err
	}
	if len(workspaceDirs) == 0 {
		return fmt.Errorf("No workspace directories found. Make sure you've opened a folder in your IDE.")
	}
	baseDirURI := joinPathsToUri(workspaceDirs[0], ".tnt/"+string(blockType))
	fileURI, err := FindAvailableFilename(baseDirURI, blockType, func(uri string) (bool, error) {
		return ide.FileExists(ctx, uri)
	}, "", false, baseFilename)
	if err != nil {
		return err
	}
	if err := ide.WriteFile(ctx, fileURI, GetFileContent(blockType)); err != nil {
		return err
	}
	return ide.OpenFile(ctx, fileURI)
}

// CreateNewGlobalRuleFile 在 ~/.tnt/rules 下创建新的全局规则文件。
func CreateNewGlobalRuleFile(ctx context.Context, ide core.IDE, baseFilename string) error {
	globalDir := getTntGlobalPath()
	rulesDir := joinPathsToUri(localPathToURI(globalDir), "rules")
	fileURI, err := FindAvailableFilename(rulesDir, BlockTypeRules, func(uri string) (bool, error) {
		return ide.FileExists(ctx, uri)
	}, "", true, baseFilename)
	if err != nil {
		return err
	}
	if err := ide.WriteFile(ctx, fileURI, GetFileContent(BlockTypeRules)); err != nil {
		return err
	}
	return ide.OpenFile(ctx, fileURI)
}

func getTntGlobalPath() string {
	dir := util.GlobalDir("")
	_ = os.MkdirAll(dir, 0o755)
	return dir
}

func localPathToURI(path string) string {
	if strings.HasPrefix(path, "file://") {
		return path
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	return "file://" + filepath.ToSlash(abs)
}

// parseConfigYamlBlock 与 getBlockType 是测试用到的 config-yaml 帮助函数的最小实现。
func parseConfigYamlBlock(content string) map[string]any {
	var parsed map[string]any
	if err := yaml.Unmarshal([]byte(content), &parsed); err != nil {
		return map[string]any{}
	}
	if parsed == nil {
		parsed = map[string]any{}
	}
	return parsed
}

func nonEmptyList(object map[string]any, key string) bool {
	list, ok := object[key].([]any)
	return ok && len(list) > 0
}

func getBlockType(block map[string]any) (BlockType, bool) {
	switch {
	case nonEmptyList(block, "context"):
		return BlockTypeContext, true
	case nonEmptyList(block, "models"):
		return BlockTypeModels, true
	case nonEmptyList(block, "docs"):
		return BlockTypeDocs, true
	case nonEmptyList(block, "mcpServers"):
		return BlockTypeMcpServers, true
	case nonEmptyList(block, "data"):
		return BlockTypeData, true
	case nonEmptyList(block, "rules"):
		return BlockTypeRules, true
	case nonEmptyList(block, "prompts"):
		return BlockTypePrompts, true
	}
	return "", false
}
