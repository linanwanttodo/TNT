// 以 Markdown 文件存放的提示命令：`<cwd>/.tnt/commands`、兼容 Claude 的
// `<cwd>/.claude/commands` 以及 `~/.tnt/commands`。正文即提示词，frontmatter
// 可带 name/description/argument-hint，frontmatter 没写名字时用文件名。
//
// 来源：extensions/cli/src/commands/localCommandFiles.ts
package commands

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/linanwanttodo/TNT/internal/cli/utils"
	"github.com/linanwanttodo/TNT/internal/core/util"
	configmarkdown "github.com/linanwanttodo/TNT/internal/packages/config_yaml/markdown"
)

// LocalCommandFile 是一个本地提示命令。
type LocalCommandFile struct {
	Name         string  `json:"name"`
	Description  string  `json:"description"`
	Prompt       string  `json:"prompt"`
	FilePath     string  `json:"filePath"`
	ArgumentHint *string `json:"argumentHint,omitempty"`
	Scope        string  `json:"scope"` // "workspace" | "user"
	Enabled      bool    `json:"enabled"`
}

// LocalCommandRoot 是一个命令根目录及其作用域。
type LocalCommandRoot struct {
	Directory string
	Scope     string
}

// LocalCommandRoots 返回三个本地命令根目录；cwd 为空时用当前工作目录。
func LocalCommandRoots(cwd string) []LocalCommandRoot {
	if cwd == "" {
		if detected, err := os.Getwd(); err == nil {
			cwd = detected
		}
	}
	return []LocalCommandRoot{
		{Directory: filepath.Join(cwd, ".tnt", "commands"), Scope: "workspace"},
		{Directory: filepath.Join(cwd, ".claude", "commands"), Scope: "workspace"},
		{Directory: filepath.Join(util.GlobalDir(""), "commands"), Scope: "user"},
	}
}

func readLocalCommandFile(filePath, scope string) *LocalCommandFile {
	raw, err := os.ReadFile(filePath)
	if err != nil {
		util.SessionLog.Debug("Could not read a local command file", map[string]any{
			"path":  filePath,
			"error": err.Error(),
		})
		return nil
	}
	frontmatter, markdown := configmarkdown.ParseMarkdownRule(string(raw))
	fallbackName := strings.TrimSuffix(filepath.Base(filePath), filepath.Ext(filePath))
	name := fallbackName
	if value, ok := frontmatter["name"].(string); ok && strings.TrimSpace(value) != "" {
		name = strings.TrimSpace(value)
	}
	prompt := strings.TrimSpace(markdown)
	if name == "" || prompt == "" {
		return nil
	}
	description := ""
	if value, ok := frontmatter["description"].(string); ok {
		description = value
	}
	var argumentHint *string
	if value, ok := frontmatter["argument-hint"].(string); ok {
		argumentHint = &value
	}
	return &LocalCommandFile{
		Name:         name,
		Description:  description,
		Prompt:       prompt,
		FilePath:     filePath,
		ArgumentHint: argumentHint,
		Scope:        scope,
		Enabled:      utils.IsCommandEnabled(filePath),
	}
}

// LoadLocalCommandFiles 返回全部本地命令文件；同名时靠前的根目录优先。
func LoadLocalCommandFiles(cwd string) []LocalCommandFile {
	byName := map[string]LocalCommandFile{}
	order := []string{}
	for _, root := range LocalCommandRoots(cwd) {
		entries, err := os.ReadDir(root.Directory)
		if err != nil {
			continue
		}
		files := []string{}
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") {
				continue
			}
			files = append(files, entry.Name())
		}
		sort.Strings(files)
		for _, file := range files {
			command := readLocalCommandFile(filepath.Join(root.Directory, file), root.Scope)
			if command == nil {
				continue
			}
			key := strings.ToLower(command.Name)
			if key == "" {
				continue
			}
			if _, exists := byName[key]; !exists {
				byName[key] = *command
				order = append(order, key)
			}
		}
	}
	result := make([]LocalCommandFile, 0, len(order))
	for _, key := range order {
		result = append(result, byName[key])
	}
	return result
}

// FindLocalCommand 按名字（忽略大小写与首尾空白）查找本地命令。
func FindLocalCommand(name, cwd string) *LocalCommandFile {
	key := strings.ToLower(strings.TrimSpace(name))
	for _, command := range LoadLocalCommandFiles(cwd) {
		if strings.ToLower(command.Name) == key {
			found := command
			return &found
		}
	}
	return nil
}

// BuildLocalCommandInput 把命令正文与参数拼成最终输入。
func BuildLocalCommandInput(command LocalCommandFile, args []string) string {
	argument := strings.TrimSpace(strings.Join(args, " "))
	if argument != "" {
		return command.Prompt + "\n\n" + argument
	}
	return command.Prompt
}
