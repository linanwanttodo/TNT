// 加载 SKILL.md 技能（.tnt/skills、.claude/skills、插件贡献）并供设置页列出。
// 来源：core/config/markdown/loadMarkdownSkills.ts
package markdown

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

const skillsDirName = "skills"

// SkillView 是设置页看到的技能视图（含 SKILL.md 的绝对 URI）。
type SkillView struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Path        string   `json:"path"`
	Files       []string `json:"files"`
	// URI 是 SKILL.md 的绝对 URI，用于在编辑器打开。
	URI   string `json:"uri"`
	Scope string `json:"scope"` // "global" | "workspace"
}

// SkillsView 是技能列表与错误集合。
type SkillsView struct {
	Skills []SkillView                    `json:"skills"`
	Errors []config.ConfigValidationError `json:"errors"`
}

// getClaudeSkillsDir 返回 .claude/skills 与全局 skills 目录下的 markdown 文件。
func getClaudeSkillsDir(ctx context.Context, ide core.IDE) ([]string, error) {
	workspaceDirs, err := ide.GetWorkspaceDirs(ctx)
	if err != nil {
		return nil, err
	}
	fullDirs := make([]string, 0, len(workspaceDirs)*2+3)
	for _, dir := range workspaceDirs {
		fullDirs = append(fullDirs,
			util.JoinPathsToURI(dir, ".claude", skillsDirName),
			util.JoinPathsToURI(dir, ".agents", skillsDirName),
		)
	}
	fullDirs = append(fullDirs, util.LocalPathToUri(util.GetGlobalFolderWithName(skillsDirName)))
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		fullDirs = append(fullDirs,
			util.LocalPathToUri(filepath.Join(home, ".claude", skillsDirName)),
			util.LocalPathToUri(filepath.Join(home, ".agents", skillsDirName)),
		)
	}

	uris := []string{}
	for _, dir := range fullDirs {
		exists, err := ide.FileExists(ctx, dir)
		if err != nil || !exists {
			continue
		}
		found, err := config.WalkDir(ctx, ide, dir, &config.WalkOptions{Source: "get .claude skills files"})
		if err != nil {
			return nil, err
		}
		for _, uri := range found {
			if strings.HasSuffix(uri, ".md") {
				uris = append(uris, uri)
			}
		}
	}
	return uris, nil
}

// validateSkillFrontmatter 复刻 zod schema：name/description 必填非空，group/groupDescription 可选非空。
func validateSkillFrontmatter(frontmatter map[string]any) (name, description, group, groupDescription string, err error) {
	name, ok := frontmatter["name"].(string)
	if !ok || name == "" {
		return "", "", "", "", fmt.Errorf("name: expected a non-empty string")
	}
	description, ok = frontmatter["description"].(string)
	if !ok || description == "" {
		return "", "", "", "", fmt.Errorf("description: expected a non-empty string")
	}
	if raw, exists := frontmatter["group"]; exists {
		value, ok := raw.(string)
		if !ok || value == "" {
			return "", "", "", "", fmt.Errorf("group: expected a non-empty string")
		}
		group = value
	}
	if raw, exists := frontmatter["groupDescription"]; exists {
		value, ok := raw.(string)
		if !ok || value == "" {
			return "", "", "", "", fmt.Errorf("groupDescription: expected a non-empty string")
		}
		groupDescription = value
	}
	return name, description, group, groupDescription, nil
}

// LoadMarkdownSkills 加载全部技能。
func LoadMarkdownSkills(ctx context.Context, ide core.IDE) ([]core.Skill, []config.ConfigValidationError) {
	errorsList := []config.ConfigValidationError{}
	skills := []core.Skill{}

	definitionFiles, err := getAllDotTntDefinitionFilesHook(ctx, ide, config.LoadAssistantFilesOptions{
		IncludeGlobal:    true,
		IncludeWorkspace: true,
		FileExtType:      "markdown",
	}, skillsDirName)
	if err != nil {
		errorsList = append(errorsList, config.ConfigValidationError{
			Fatal:   false,
			Message: fmt.Sprintf("Error loading markdown skill files: %v", err),
		})
		return skills, errorsList
	}
	claudeSkills, err := getClaudeSkillsDir(ctx, ide)
	if err != nil {
		errorsList = append(errorsList, config.ConfigValidationError{
			Fatal:   false,
			Message: fmt.Sprintf("Error loading markdown skill files: %v", err),
		})
		return skills, errorsList
	}

	pluginSkills := config.GetPluginSkillContributions()
	pluginSkillByPath := map[string]config.PluginSkillContribution{}
	uris := make([]string, 0, len(definitionFiles)+len(claudeSkills)+len(pluginSkills))
	for _, file := range definitionFiles {
		uris = append(uris, file.Path)
	}
	uris = append(uris, claudeSkills...)
	for _, pluginSkill := range pluginSkills {
		pluginSkillByPath[pluginSkill.Path] = pluginSkill
		uris = append(uris, pluginSkill.Path)
	}

	workspaceDirs, _ := ide.GetWorkspaceDirs(ctx)
	for _, fileURI := range uris {
		if !strings.HasSuffix(fileURI, "SKILL.md") {
			continue
		}
		content, readErr := ide.ReadFile(ctx, fileURI)
		if readErr != nil {
			errorsList = append(errorsList, config.ConfigValidationError{
				Fatal:   false,
				Message: fmt.Sprintf("Failed to parse markdown skill file: %v", readErr),
			})
			continue
		}
		frontmatter, markdown := parseMarkdownRule(content)
		name, description, group, groupDescription, validateErr := validateSkillFrontmatter(frontmatter)
		if validateErr != nil {
			errorsList = append(errorsList, config.ConfigValidationError{
				Fatal:   false,
				Message: fmt.Sprintf("Failed to parse markdown skill file: %v", validateErr),
			})
			continue
		}
		skillDir := fileURI
		if idx := strings.LastIndex(fileURI, "/"); idx >= 0 {
			skillDir = fileURI[:idx]
		}
		walked, walkErr := config.WalkDir(ctx, ide, skillDir, &config.WalkOptions{Source: "get skill files"})
		if walkErr != nil {
			errorsList = append(errorsList, config.ConfigValidationError{
				Fatal:   false,
				Message: fmt.Sprintf("Failed to parse markdown skill file: %v", walkErr),
			})
			continue
		}
		filesInSkillsDirectory := make([]string, 0, len(walked))
		for _, file := range walked {
			if !strings.HasSuffix(file, "SKILL.md") {
				filesInSkillsDirectory = append(filesInSkillsDirectory, file)
			}
		}
		found, _ := util.FindURIInDirs(fileURI, workspaceDirs)
		foundInDir := found.FoundInDir != nil
		pluginSkill, hasPluginSkill := pluginSkillByPath[fileURI]

		if group == "" {
			if hasPluginSkill && pluginSkill.Group != "" {
				group = pluginSkill.Group
			} else if foundInDir {
				group = "workspace"
			} else {
				group = "global"
			}
		}
		if groupDescription == "" {
			if hasPluginSkill && pluginSkill.GroupDescription != "" {
				groupDescription = pluginSkill.GroupDescription
			} else if foundInDir {
				groupDescription = "Skills defined in this workspace"
			} else {
				groupDescription = "Skills installed for this machine"
			}
		}
		skillPath := fileURI
		if foundInDir {
			skillPath = found.RelativePathOrBasename
		}
		skills = append(skills, core.Skill{
			Name:             name,
			Description:      description,
			Content:          markdown,
			Path:             skillPath,
			Files:            filesInSkillsDirectory,
			URI:              fileURI,
			Group:            group,
			GroupDescription: groupDescription,
		})
	}
	return skills, errorsList
}

// ListMarkdownSkills 返回设置页使用的技能列表（含作用域）。
func ListMarkdownSkills(ctx context.Context, ide core.IDE) SkillsView {
	skills, errorsList := LoadMarkdownSkills(ctx, ide)
	workspaceDirs, _ := ide.GetWorkspaceDirs(ctx)
	views := make([]SkillView, 0, len(skills))
	for _, skill := range skills {
		uri := skill.URI
		if uri == "" {
			uri = skill.Path
		}
		found, _ := util.FindURIInDirs(uri, workspaceDirs)
		scope := "global"
		if found.FoundInDir != nil {
			scope = "workspace"
		}
		views = append(views, SkillView{
			Name:        skill.Name,
			Description: skill.Description,
			Path:        skill.Path,
			Files:       skill.Files,
			URI:         uri,
			Scope:       scope,
		})
	}
	return SkillsView{Skills: views, Errors: errorsList}
}
