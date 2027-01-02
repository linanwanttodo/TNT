// 加载 markdown 技能（SKILL.md）：搜索目录、frontmatter 校验、重复与越界链接诊断。
//
// 来源：core/utils/loadMarkdownSkills.ts
package utils

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

// Skill 是一个已加载的 markdown 技能。
type Skill struct {
	Name                   string   `json:"name"`
	Description            string   `json:"description"`
	Path                   string   `json:"path"`
	AbsolutePath           string   `json:"absolutePath,omitempty"`
	Content                string   `json:"content"`
	Files                  []string `json:"files"`
	Enabled                *bool    `json:"enabled,omitempty"`
	DisableModelInvocation bool     `json:"disableModelInvocation,omitempty"`
	Group                  string   `json:"group,omitempty"`
	GroupDescription       string   `json:"groupDescription,omitempty"`
}

// SkillDiagnostic 是技能扫描中可读可修的问题，不阻断加载。
type SkillDiagnostic struct {
	Kind       string `json:"kind"` // duplicate | symlinkOutside
	Name       string `json:"name"`
	WinnerPath string `json:"winnerPath,omitempty"`
	LoserPath  string `json:"loserPath,omitempty"`
	Path       string `json:"path,omitempty"`
	Target     string `json:"target,omitempty"`
}

// SkillLoadError 是加载过程中的错误项。
type SkillLoadError struct {
	Fatal   bool   `json:"fatal"`
	Message string `json:"message"`
}

// LoadSkillsResult 是一次技能扫描的结果。
type LoadSkillsResult struct {
	Skills      []Skill
	Errors      []SkillLoadError
	Diagnostics []SkillDiagnostic
}

const skillsDirName = "skills"

// SkillSearchDirs 返回技能搜索目录（优先级从高到低）：
// 工作区 .tnt 覆盖 .claude 与 .agents，三者覆盖全局技能（~/.tnt、~/.claude、~/.agents）；
// 插件技能排在其后。
func SkillSearchDirs(cwd string) []string {
	dirs := []string{
		filepath.Join(cwd, ".tnt", skillsDirName),
		filepath.Join(cwd, ".claude", skillsDirName),
		filepath.Join(cwd, ".agents", skillsDirName),
		filepath.Join(util.Env.ContinueHome(), skillsDirName),
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		dirs = append(dirs,
			filepath.Join(home, ".claude", skillsDirName),
			filepath.Join(home, ".agents", skillsDirName),
		)
	}
	return dirs
}

// getRelativePath 返回文件相对 cwd 的路径；不在 cwd 下时返回绝对路径。
func getRelativePath(cwd, filePath string) string {
	if strings.HasPrefix(filePath, cwd) {
		if rel, err := filepath.Rel(cwd, filePath); err == nil {
			return filepath.Join(".", rel)
		}
	}
	return filePath
}

func getFilePathsInSkillDirectory(cwd, skillFilePath string) []string {
	skillDir := filepath.Dir(skillFilePath)
	if _, err := os.Stat(skillDir); err != nil {
		return []string{}
	}
	files := make([]string, 0)
	// 不跟随符号链接目录，等价 TS WalkerSync{includeEmpty:false, follow:false}。
	// shortcut: ignore-walk 会读 .gitignore 规则，这里用 WalkDir 未应用忽略文件，需要时再接。
	_ = filepath.WalkDir(skillDir, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if entry.IsDir() {
			return nil
		}
		if strings.HasSuffix(path, "SKILL.md") {
			return nil
		}
		if rel, relErr := filepath.Rel(skillDir, path); relErr == nil {
			files = append(files, getRelativePath(cwd, filepath.Join(skillDir, rel)))
		}
		return nil
	})
	return files
}

func realPathOrSelf(target string) string {
	if resolved, err := filepath.EvalSymlinks(target); err == nil {
		return resolved
	}
	if absolute, err := filepath.Abs(target); err == nil {
		return absolute
	}
	return target
}

func isInsidePath(target, root string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	return rel == "" || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel))
}

type skillFile struct {
	skillFilePath string
	realPath      string
	realSkillDir  string
	outsideDir    bool
}

// getSkillFilesFromDir 列出技能目录下一层的 SKILL.md；
// 技能目录常是指向共享 checkout 的符号链接，因此用 stat/realpath 而非目录项本身。
func getSkillFilesFromDir(dirPath string) []skillFile {
	entries, err := os.ReadDir(dirPath)
	if err != nil {
		return []skillFile{}
	}
	rootRealPath := realPathOrSelf(dirPath)
	files := make([]skillFile, 0)
	for _, entry := range entries {
		if !entry.IsDir() && entry.Type()&os.ModeSymlink == 0 {
			continue
		}
		skillDir := filepath.Join(dirPath, entry.Name())
		info, err := os.Stat(skillDir)
		if err != nil || !info.IsDir() {
			continue
		}
		skillFilePath := filepath.Join(skillDir, "SKILL.md")
		realPath, err := filepath.EvalSymlinks(skillFilePath)
		if err != nil {
			continue
		}
		realSkillDir, err := filepath.EvalSymlinks(skillDir)
		if err != nil {
			continue
		}
		files = append(files, skillFile{
			skillFilePath: skillFilePath,
			realPath:      realPath,
			realSkillDir:  realSkillDir,
			outsideDir:    !isInsidePath(realSkillDir, rootRealPath),
		})
	}
	sort.SliceStable(files, func(i, j int) bool {
		return files[i].skillFilePath < files[j].skillFilePath
	})
	return files
}

func skillKey(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}

var frontmatterDelimiter = regexp.MustCompile(`(?m)^---\s*$`)

// parseMarkdownRule 复刻 config-yaml 的 parseMarkdownRule：拆 frontmatter 与正文。
func parseMarkdownRule(content string) (map[string]any, string) {
	normalized := strings.ReplaceAll(content, "\r\n", "\n")
	parts := frontmatterDelimiter.Split(normalized, -1)
	if len(parts) >= 3 {
		frontmatterText := parts[1]
		markdownContent := strings.Join(parts[2:], "---")
		var frontmatter map[string]any
		if err := yaml.Unmarshal([]byte(frontmatterText), &frontmatter); err != nil || frontmatter == nil {
			// frontmatter 解析失败时按纯 markdown 处理（不记录原始 YAML，避免泄露内容）。
			return map[string]any{}, normalized
		}
		return frontmatter, strings.TrimSpace(markdownContent)
	}
	return map[string]any{}, normalized
}

func readSkillFile(skillFilePath, cwd string, loadErrors *[]SkillLoadError) *Skill {
	content, err := os.ReadFile(skillFilePath)
	if err != nil {
		*loadErrors = append(*loadErrors, SkillLoadError{Fatal: false,
			Message: fmt.Sprintf("Failed to parse markdown skill file: %v", err)})
		return nil
	}
	frontmatter, markdown := parseMarkdownRule(string(content))
	name, _ := frontmatter["name"].(string)
	description, _ := frontmatter["description"].(string)
	if strings.TrimSpace(name) == "" || strings.TrimSpace(description) == "" {
		*loadErrors = append(*loadErrors, SkillLoadError{Fatal: false,
			Message: "Failed to parse markdown skill file: name and description are required"})
		return nil
	}
	group, _ := frontmatter["group"].(string)
	groupDescription, _ := frontmatter["groupDescription"].(string)
	disableModelInvocation, _ := frontmatter["disable-model-invocation"].(bool)

	inWorkspace := strings.HasPrefix(skillFilePath, cwd+string(filepath.Separator))
	if group == "" {
		if inWorkspace {
			group = "workspace"
		} else {
			group = "global"
		}
	}
	if groupDescription == "" {
		if inWorkspace {
			groupDescription = "Skills defined in this workspace"
		} else {
			groupDescription = "Skills installed for this machine"
		}
	}
	enabled := IsSkillEnabled(skillFilePath)
	return &Skill{
		Name:                   name,
		Description:            description,
		Content:                markdown,
		Group:                  group,
		GroupDescription:       groupDescription,
		DisableModelInvocation: disableModelInvocation,
		Path:                   getRelativePath(cwd, skillFilePath),
		AbsolutePath:           realPathOrSelf(skillFilePath),
		Files:                  getFilePathsInSkillDirectory(cwd, skillFilePath),
		Enabled:                &enabled,
	}
}

// LoadMarkdownSkills 扫描工作区与全局技能目录，并合并插件技能。
// cwdOverride 为空时使用当前工作区根目录。
func LoadMarkdownSkills(cwdOverride ...string) LoadSkillsResult {
	errorsList := []SkillLoadError{}
	diagnostics := []SkillDiagnostic{}
	skills := []Skill{}
	claimed := map[string]Skill{}
	loadedFiles := map[string]bool{}

	cwd := cwdOverrideOrWorkspace(cwdOverride)

	offer := func(skill Skill) bool {
		if winner, exists := claimed[skillKey(skill.Name)]; exists {
			if winner.Description == skill.Description && winner.Content == skill.Content {
				return false
			}
			diagnostics = append(diagnostics, SkillDiagnostic{
				Kind:       "duplicate",
				Name:       skill.Name,
				WinnerPath: winner.Path,
				LoserPath:  skill.Path,
			})
			return false
		}
		claimed[skillKey(skill.Name)] = skill
		skills = append(skills, skill)
		return true
	}

	for _, skillsDir := range SkillSearchDirs(cwd) {
		for _, file := range getSkillFilesFromDir(skillsDir) {
			// 两个搜索路径指向同一文件（链接进共享 checkout）不算冲突：技能只加载一次。
			if loadedFiles[file.realPath] {
				continue
			}
			skill := readSkillFile(file.skillFilePath, cwd, &errorsList)
			if skill == nil {
				continue
			}
			loadedFiles[file.realPath] = true
			if offer(*skill) && file.outsideDir {
				diagnostics = append(diagnostics, SkillDiagnostic{
					Kind:   "symlinkOutside",
					Name:   skill.Name,
					Path:   skill.Path,
					Target: file.realSkillDir,
				})
			}
		}
	}

	for _, skill := range loadPluginSkills(cwd) {
		offer(skill)
	}

	return LoadSkillsResult{Skills: skills, Errors: errorsList, Diagnostics: diagnostics}
}

func cwdOverrideOrWorkspace(cwdOverride []string) string {
	if len(cwdOverride) > 0 && cwdOverride[0] != "" {
		return cwdOverride[0]
	}
	return util.WorkspaceRoot(context.Background())
}

// loadPluginSkills 读取已安装插件贡献的技能。
// shortcut: 依赖 16.1 的 core/plugins/loader.go 落盘；当前返回空切片，
// 插件缓存缺失或损坏也不向用户技能扫描暴露错误。
func loadPluginSkills(cwd string) []Skill {
	_ = cwd
	return []Skill{}
}

var nonAlphanumericRun = regexp.MustCompile(`[^a-z0-9]+`)

func sanitizeCommandSegment(value string) string {
	safe := nonAlphanumericRun.ReplaceAllString(strings.ToLower(strings.TrimSpace(value)), "-")
	return strings.Trim(safe, "-")
}

// GetSkillSlashCommandName 把技能名规范成斜杠命令名（skill-<name>）。
func GetSkillSlashCommandName(skill Skill) string {
	if safe := sanitizeCommandSegment(skill.Name); safe != "" {
		return "skill-" + safe
	}
	dirName := sanitizeCommandSegment(filepath.Base(filepath.Dir(skill.Path)))
	if dirName == "" {
		dirName = "skill"
	}
	return "skill-" + dirName
}
