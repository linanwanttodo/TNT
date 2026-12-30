// 旧版内置斜杠命令：熟悉代码库（onboard）。
//
// 来源：core/commands/slash/built-in-legacy/onboard.ts
package built_in_legacy

import (
	"context"
	"os"
	"regexp"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

var languageDepMgmtFilenames = []string{
	"package.json",
	"requirements.txt",
	"Gemfile",
	"pom.xml",
	"build.gradle",
	"composer.json",
	"Cargo.toml",
	"go.mod",
	"packages.config",
	"*.csproj",
	"pubspec.yaml",
	"Project.toml",
	"mix.exs",
	"rebar.config",
	"shard.yml",
	"Package.swift",
	"dependencies.gradle",
	"Podfile",
	"*.cabal",
	"dub.json",
}

const maxExploreDepth = 2

// OnboardSlashCommand 引导模型熟悉工作区代码结构。
var OnboardSlashCommand = core.SlashCommand{
	SlashCommandDescription: core.SlashCommandDescription{
		Name:        "onboard",
		Description: "Familiarize yourself with the codebase",
	},
	Run: func(ctx context.Context, sdk core.TntSDK) (<-chan *string, error) {
		out := make(chan *string, 32)
		go func() {
			defer close(out)
			yield := func(text string) bool {
				value := text
				select {
				case out <- &value:
					return true
				case <-ctx.Done():
					return false
				}
			}
			workspaceDirs, err := sdk.IDE.GetWorkspaceDirs(ctx)
			if err != nil || len(workspaceDirs) == 0 {
				return
			}
			workspaceDir := workspaceDirs[0]
			contextText := gatherProjectContext(ctx, workspaceDir, sdk.IDE)
			prompt := createOnboardingPrompt(contextText)
			if sdk.LLM == nil {
				return
			}
			_, _ = sdk.LLM.StreamChat(ctx, []core.ChatMessage{{Role: "user", Content: prompt}}, nil, nil, func(chunk core.ChatMessage) error {
				yield(util.RenderChatMessage(chunk))
				return nil
			})
		}()
		return out, nil
	},
}

// ---------------------------------------------------------------------------
// 最小 gitignore 匹配器。
// shortcut: 使用 ignore npm 的 indexing/ignore.ts 尚未落盘（batch 12.3），
// 这里先实现 onboard 所需的 gitignore 子集（*、?、**、目录、否定）；
// 等 internal/core/indexing 落盘后替换为共享实现。
// ---------------------------------------------------------------------------

var defaultIgnoreFiletypes = []string{
	"*.env", "*.env.*", ".env*", "config.json", "config.yaml", "config.yml",
	"settings.json", "appsettings.json", "appsettings.*.json",
	"*.key", "*.pem", "*.p12", "*.pfx", "*.crt", "*.cer", "*.jks", "*.keystore", "*.truststore",
	"*.db", "*.sqlite", "*.sqlite3", "*.mdb", "*.accdb",
	"*.secret", "*.secrets", "auth.json", "*.token",
	"*.bak", "*.backup", "*.old", "*.orig",
	"docker-compose.override.yml", "docker-compose.override.yaml",
	"id_rsa", "id_dsa", "id_ecdsa", "id_ed25519", "*.ppk", "*.gpg",
	"*.DS_Store", "*-lock.json", "*.lock", "*.log", "*.ttf", "*.png", "*.jpg", "*.jpeg",
	"*.gif", "*.mp4", "*.svg", "*.ico", "*.pdf", "*.zip", "*.gz", "*.tar", "*.dmg",
	"*.tgz", "*.rar", "*.7z", "*.exe", "*.dll", "*.obj", "*.o", "*.o.d", "*.a",
	"*.lib", "*.so", "*.dylib", "*.ncb", "*.sdf", "*.woff", "*.woff2", "*.eot",
	"*.cur", "*.avi", "*.mpg", "*.mpeg", "*.mov", "*.mp3", "*.mkv", "*.webm",
	"*.jar", "*.onnx", "*.parquet", "*.pqt", "*.wav", "*.webp", "*.wasm", "*.plist",
	"*.profraw", "*.gcda", "*.gcno", "go.sum", "*.gitignore", "*.gitkeep", "*.tntignore",
	"*.csv", "*.uasset", "*.pdb", "*.bin", "*.pag", "*.swp", "*.jsonl", ".tnt/",
}

var defaultIgnoreDirs = []string{
	".env/", "env/", ".aws/", ".gcp/", ".azure/", ".kube/", ".docker/", "secrets/",
	".secrets/", "private/", ".private/", "certs/", "certificates/", "keys/", ".ssh/",
	".gnupg/", ".gpg/", "tmp/secrets/", "temp/secrets/", ".tmp/",
	".git/", ".svn/", "node_modules/", "dist/", "build/", "Build/", "target/", "out/",
	"bin/", ".pytest_cache/", ".vscode-test/", "__pycache__/", "site-packages/",
	".gradle/", ".mvn/", ".cache/", "gems/", "vendor/", ".venv/", "venv/",
	".vscode/", ".idea/", ".vs/",
}

// defaultIgnore 对应 TS 的 DEFAULT_IGNORE（文件类型 + 目录，逐行）。
var defaultIgnore = strings.Join(append(append([]string{}, defaultIgnoreFiletypes...), defaultIgnoreDirs...), "\n")

type ignoreRule struct {
	negated  bool
	dirOnly  bool
	anchored bool
	regex    *regexp.Regexp
}

type ignoreMatcher struct {
	rules []ignoreRule
}

var globEscapePattern = regexp.MustCompile(`[.+^${}()|\[\]\\]`)

func compileGlob(pattern string) *regexp.Regexp {
	var b strings.Builder
	b.WriteString("^")
	for i := 0; i < len(pattern); i++ {
		char := pattern[i]
		switch char {
		case '*':
			if i+1 < len(pattern) && pattern[i+1] == '*' {
				b.WriteString(".*")
				i++
			} else {
				b.WriteString("[^/]*")
			}
		case '?':
			b.WriteString("[^/]")
		default:
			b.WriteString(globEscapePattern.ReplaceAllString(string(char), `\$0`))
		}
	}
	b.WriteString("$")
	compiled, err := regexp.Compile(b.String())
	if err != nil {
		return nil
	}
	return compiled
}

func newIgnoreMatcher(patterns []string) *ignoreMatcher {
	matcher := &ignoreMatcher{}
	matcher.add(patterns)
	return matcher
}

func (m *ignoreMatcher) add(patterns []string) {
	for _, rawPattern := range patterns {
		pattern := strings.TrimSpace(rawPattern)
		if pattern == "" || strings.HasPrefix(pattern, "#") {
			continue
		}
		rule := ignoreRule{}
		if strings.HasPrefix(pattern, "!") {
			rule.negated = true
			pattern = pattern[1:]
		}
		if strings.HasSuffix(pattern, "/") {
			rule.dirOnly = true
			pattern = strings.TrimSuffix(pattern, "/")
		}
		if strings.HasPrefix(pattern, "/") {
			rule.anchored = true
			pattern = strings.TrimPrefix(pattern, "/")
		} else if strings.Contains(pattern, "/") {
			rule.anchored = true
		}
		rule.regex = compileGlob(pattern)
		if rule.regex != nil {
			m.rules = append(m.rules, rule)
		}
	}
}

func (m *ignoreMatcher) ignores(path string) bool {
	normalized := strings.TrimSuffix(path, "/")
	isDir := strings.HasSuffix(path, "/")
	segments := strings.Split(normalized, "/")
	ignored := false
	for _, rule := range m.rules {
		if rule.dirOnly && !isDir && !hasIgnoredAncestor(rule, segments) {
			continue
		}
		matched := false
		if rule.anchored {
			matched = rule.regex.MatchString(normalized)
		} else {
			for i := range segments {
				if rule.regex.MatchString(strings.Join(segments[i:], "/")) {
					matched = true
					break
				}
			}
		}
		if matched {
			ignored = !rule.negated
		}
	}
	return ignored
}

func hasIgnoredAncestor(rule ignoreRule, segments []string) bool {
	for i := 0; i < len(segments)-1; i++ {
		candidate := strings.Join(segments[i:], "/")
		if rule.anchored {
			candidate = strings.Join(segments[:i+1], "/")
		}
		if rule.regex.MatchString(candidate) {
			return true
		}
	}
	return false
}

func gitIgArrayFromFile(content string) []string {
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	result := make([]string, 0, len(lines))
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		result = append(result, trimmed)
	}
	return result
}

func globalTntIgArray() []string {
	path := util.GetGlobalTntIgnorePath()
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	return gitIgArrayFromFile(string(raw))
}

type projectEntry struct {
	uri          string
	fileType     core.FileType
	basename     string
	relativePath string
}

func getEntriesFilteredByIgnore(ctx context.Context, dir string, ide core.IDE) ([]projectEntry, error) {
	ig := newIgnoreMatcher(strings.Split(defaultIgnore, "\n"))
	ig.add(globalTntIgArray())
	entries, err := ide.ListDir(ctx, dir)
	if err != nil {
		return nil, err
	}
	ignoreURI := util.JoinPathsToURI(dir, ".gitignore")
	exists, err := ide.FileExists(ctx, ignoreURI)
	if err == nil && exists {
		gitIgnore, err := ide.ReadFile(ctx, ignoreURI)
		if err == nil {
			ig.add(gitIgArrayFromFile(gitIgnore))
		}
	}
	workspaceDirs, _ := ide.GetWorkspaceDirs(ctx)

	withRelativePaths := make([]projectEntry, 0, len(entries))
	for _, entry := range entries {
		entryType, _ := entry[1].(core.FileType)
		if entryType != core.FileTypeFile && entryType != core.FileTypeDirectory {
			continue
		}
		uri, _ := entry[0].(string)
		relativePath := util.GetURIPathBasename(uri)
		if found, err := util.FindURIInDirs(uri, workspaceDirs); err == nil {
			relativePath = found.RelativePathOrBasename
		}
		if entryType == core.FileTypeDirectory {
			relativePath += "/"
		}
		withRelativePaths = append(withRelativePaths, projectEntry{
			uri:          uri,
			fileType:     entryType,
			basename:     util.GetURIPathBasename(uri),
			relativePath: relativePath,
		})
	}
	filtered := make([]projectEntry, 0, len(withRelativePaths))
	for _, entry := range withRelativePaths {
		if !ig.ignores(entry.relativePath) {
			filtered = append(filtered, entry)
		}
	}
	return filtered, nil
}

func gatherProjectContext(ctx context.Context, workspaceDir string, ide core.IDE) string {
	contextText := ""
	var exploreDirectory func(dir string, currentDepth int)
	exploreDirectory = func(dir string, currentDepth int) {
		if currentDepth > maxExploreDepth {
			return
		}
		entries, err := getEntriesFilteredByIgnore(ctx, dir, ide)
		if err != nil {
			return
		}
		for _, entry := range entries {
			if entry.fileType == core.FileTypeDirectory {
				contextText += "\nFolder: " + entry.relativePath + "\n"
				exploreDirectory(entry.uri, currentDepth+1)
				continue
			}
			if strings.EqualFold(entry.basename, "readme.md") {
				content, err := ide.ReadFile(ctx, entry.uri)
				if err == nil {
					contextText += "README for " + entry.relativePath + ":\n" + content + "\n\n"
				}
				continue
			}
			if containsString(languageDepMgmtFilenames, entry.basename) {
				content, err := ide.ReadFile(ctx, entry.uri)
				if err == nil {
					contextText += entry.basename + " for " + entry.relativePath + ":\n" + content + "\n\n"
				}
			}
		}
	}
	exploreDirectory(workspaceDir, 0)
	return contextText
}

func containsString(items []string, target string) bool {
	for _, item := range items {
		if item == target {
			return true
		}
	}
	return false
}

func createOnboardingPrompt(contextText string) string {
	return `
    As a helpful AI assistant, your task is to onboard a new developer to this project.
    Use the following context about the project structure, READMEs, and dependency files to create a comprehensive overview:

    ` + contextText + `

    Please provide an overview of the project with the following guidelines:
    - Determine the most important folders in the project, at most 10
    - Go through each important folder step-by-step:
      - Explain what each folder does in isolation by summarzing the README or package.json file, if available
      - Mention the most popular or common packages used in that folder and their roles.
    - After covering individual folders, zoom out to explain at most 5 high-level insights about the project's architecture:
      - How different parts of the codebase fit together.
      - The overall project architecture or design patterns evident from the folder structure and dependencies.
    - Provide at most 5 additional insights on the project's architecture that weren't covered in the folder-by-folder breakdown.

    Your response should be structured, clear, and focused on giving the new developer both a detailed understanding of individual components and a high-level overview of the project as a whole.

    Here is an example of a valid response:

    ## Important folders

    ### /folder1
    - Description: Contains the main application logic.
    - Key packages: Express.js for routing, Mongoose for database operations.

    #### /folder1/folder2

    ## Project Architecture
    - The frontend is built using React and Redux for state management.
    - The backend is a Node.js application using Express.js for routing and Mongoose for database operations.
    - The application follows a Model-View-Controller (MVC) architecture.

    ## Additional Insights
    - The project is using a monorepo structure.
    - The project uses TypeScript for type checking.
  `
}
