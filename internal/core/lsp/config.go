// 文件用途：解析并校验插件声明的语言服务器、按根标记判断项目适用性，以及
// 先查项目内 bin 目录、再查 PATH 的命令解析。
// 来源：core/lsp/config.ts
package lsp

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

// LspServerDeclaration 是插件声明的一个语言服务器。形状沿用 Claude Code 插件格式
// （extensionToLanguage、settings 等），外加 TNT 选题用的 rootMarkers/isLinter。
type LspServerDeclaration struct {
	Command               string            `json:"command"`
	Args                  []string          `json:"args"`
	Env                   map[string]string `json:"env,omitempty"`
	InitializationOptions any               `json:"initializationOptions,omitempty"`
	Settings              any               `json:"settings,omitempty"`
	ExtensionToLanguage   map[string]string `json:"extensionToLanguage,omitempty"`
	RootMarkers           []string          `json:"rootMarkers"`
	IsLinter              bool              `json:"isLinter"`
	InstallHint           string            `json:"installHint,omitempty"`
}

// stringRecord 只保留字符串值的条目；没有有效条目时返回 nil。
func stringRecord(value any) map[string]string {
	switch typed := value.(type) {
	case map[string]string:
		if len(typed) == 0 {
			return nil
		}
		out := make(map[string]string, len(typed))
		for key, entry := range typed {
			out[key] = entry
		}
		return out
	case map[string]any:
		out := map[string]string{}
		for key, entry := range typed {
			if text, ok := entry.(string); ok {
				out[key] = text
			}
		}
		if len(out) == 0 {
			return nil
		}
		return out
	default:
		return nil
	}
}

// stringList 只保留非空字符串条目；没有有效条目时返回 nil。
func stringList(value any) []string {
	var items []string
	switch typed := value.(type) {
	case []string:
		for _, entry := range typed {
			if entry != "" {
				items = append(items, entry)
			}
		}
	case []any:
		for _, raw := range typed {
			if entry, ok := raw.(string); ok && entry != "" {
				items = append(items, entry)
			}
		}
	default:
		return nil
	}
	if len(items) == 0 {
		return nil
	}
	return items
}

// ParseLspServerDeclaration 在启动任何进程前校验声明；格式不对返回 nil，
// 调用方可跳过而不猜测。
func ParseLspServerDeclaration(raw any) *LspServerDeclaration {
	config, ok := raw.(map[string]any)
	if !ok || config == nil {
		return nil
	}
	command, ok := config["command"].(string)
	if !ok || strings.TrimSpace(command) == "" {
		return nil
	}
	args := []string{}
	if rawArgs, ok := config["args"].([]any); ok {
		allStrings := true
		for _, rawArg := range rawArgs {
			if _, isString := rawArg.(string); !isString {
				allStrings = false
				break
			}
		}
		if allStrings {
			for _, rawArg := range rawArgs {
				args = append(args, rawArg.(string))
			}
		}
	} else if stringArgs, ok := config["args"].([]string); ok {
		args = append(args, stringArgs...)
	}
	rootMarkers := stringList(config["rootMarkers"])
	if rootMarkers == nil {
		rootMarkers = []string{}
	}
	declaration := &LspServerDeclaration{
		Command:               command,
		Args:                  args,
		Env:                   stringRecord(config["env"]),
		InitializationOptions: config["initializationOptions"],
		Settings:              config["settings"],
		ExtensionToLanguage:   stringRecord(config["extensionToLanguage"]),
		RootMarkers:           rootMarkers,
		IsLinter:              config["isLinter"] == true,
	}
	if hint, ok := config["installHint"].(string); ok {
		declaration.InstallHint = hint
	}
	return declaration
}

var globEscapeRe = regexp.MustCompile(`[.+^${}()|[\]\\]`)

func globToRegExp(pattern string) *regexp.Regexp {
	escaped := globEscapeRe.ReplaceAllString(pattern, `\$0`)
	escaped = strings.ReplaceAll(escaped, "*", ".*")
	escaped = strings.ReplaceAll(escaped, "?", ".")
	compiled, err := regexp.Compile("^" + escaped + "$")
	if err != nil {
		return regexp.MustCompile(`^\Q` + pattern + `\E$`)
	}
	return compiled
}

// HasRootMarkers 报告目录里是否有任一标记文件（支持一级 glob 如 `*.cabal`）。
// 根标记只位于项目根，列一次目录即可。
func HasRootMarkers(directory string, markers []string) bool {
	if len(markers) == 0 {
		return false
	}
	var entries []string
	entriesLoaded := false
	for _, marker := range markers {
		if strings.ContainsAny(marker, "*?") {
			if !entriesLoaded {
				entries = readDirNames(directory)
				entriesLoaded = true
			}
			pattern := globToRegExp(marker)
			for _, entry := range entries {
				if pattern.MatchString(entry) {
					return true
				}
			}
			continue
		}
		if _, err := os.Stat(filepath.Join(directory, marker)); err == nil {
			return true
		}
	}
	return false
}

func readDirNames(directory string) []string {
	dirEntries, err := os.ReadDir(directory)
	if err != nil {
		return []string{}
	}
	names := make([]string, 0, len(dirEntries))
	for _, entry := range dirEntries {
		names = append(names, entry.Name())
	}
	return names
}

var pythonMarkers = []string{
	"pyproject.toml",
	"ty.toml",
	"requirements.txt",
	"setup.py",
	"setup.cfg",
	"Pipfile",
	"pyrightconfig.json",
	"ruff.toml",
	".ruff.toml",
}

type localBinPath struct {
	markers []string
	binDir  string
}

var localBinPaths = []localBinPath{
	{markers: []string{"package.json", "package-lock.json", "yarn.lock", "pnpm-lock.yaml"}, binDir: "node_modules/.bin"},
	{markers: pythonMarkers, binDir: ".venv/bin"},
	{markers: pythonMarkers, binDir: ".venv/Scripts"},
	{markers: pythonMarkers, binDir: "venv/bin"},
	{markers: pythonMarkers, binDir: "venv/Scripts"},
	{markers: pythonMarkers, binDir: ".env/bin"},
	{markers: pythonMarkers, binDir: ".env/Scripts"},
	{markers: []string{"Gemfile", "Gemfile.lock"}, binDir: "vendor/bundle/bin"},
	{markers: []string{"Gemfile", "Gemfile.lock"}, binDir: "bin"},
	{markers: []string{"go.mod", "go.sum", "go.work"}, binDir: "bin"},
}

// LocalBinDirectories 返回可能比 PATH 更早找到服务器二进制的工作区本地 bin 目录。
func LocalBinDirectories(cwd string) []string {
	dirs := []string{}
	for _, entry := range localBinPaths {
		if !HasRootMarkers(cwd, entry.markers) {
			continue
		}
		dir := filepath.Join(cwd, entry.binDir)
		if _, err := os.Stat(dir); err == nil {
			dirs = append(dirs, dir)
		}
	}
	return dirs
}

// ResolveLspCommand 先查项目本地 bin，再查 PATH 解析服务器命令；找不到返回 nil。
// pathEnv 为空表示空 PATH（不是进程环境），platform 为空时取当前系统。
func ResolveLspCommand(command, cwd, pathEnv, platform string) *string {
	if platform == "" {
		platform = runtime.GOOS
	}
	if strings.Contains(command, "/") || strings.Contains(command, "\\") {
		resolved := command
		if !filepath.IsAbs(command) {
			resolved = filepath.Join(cwd, command)
		}
		return util.FindExecutable(resolved, pathEnv, platform)
	}
	local := LocalBinDirectories(cwd)
	parts := append(append([]string{}, local...), pathEnv)
	searchPath := strings.Join(parts, string(os.PathListSeparator))
	if searchPath == "" {
		return nil
	}
	return util.FindExecutable(command, searchPath, platform)
}
