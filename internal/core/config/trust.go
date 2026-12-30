// 项目信任门禁：把核心 settings/trust 的实现绑定到 CLI 的全局目录。
//
// 项目级配置能跑 hooks、启动 MCP server、放大权限，所以克隆仓库本身不能自动获得能力：
// 首次加载询问信任并记录授权时的内容哈希，任一相关配置文件改动都会撤销授权。
// 这里完整移植了 core/settings/trust.ts 的哈希与存储逻辑（该文件由 03.3 搬运；
// 为让本包可独立编译，先在此落一份等价实现）。
//
// 来源：core/config/trust.ts（+ core/settings/trust.ts 实现）
package config

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

// 参与信任哈希的项目配置文件（相对 cwd）。本地层有意不包含：GUI 改设置就会写它们，
// 把它们算进来会让每次设置写入都撤销项目信任。
var projectTrustFiles = []string{
	filepath.Join(".claude", "settings.json"),
	filepath.Join(".tnt", "settings.json"),
	filepath.Join(".tnt", "mcp.json"),
	".mcp.json",
}

// 旧的 multi-profile 目录：项目 profile 携带 models/rules/prompts。
var projectProfileDirs = []string{"assistants", "agents", "configs"}

// TrustedProjectsPath 返回信任记录文件路径（<globalDir>/trusted-projects.json）。
func TrustedProjectsPath(globalDirArg ...string) string {
	dir := ""
	if len(globalDirArg) > 0 {
		dir = globalDirArg[0]
	}
	if dir == "" {
		dir = util.GlobalDir("")
	}
	return filepath.Join(dir, "trusted-projects.json")
}

// isRegularFile 仅对真实普通文件返回 true：符号链接、目录和 FIFO 都不算。
func isRegularFile(file string) bool {
	info, err := os.Lstat(file)
	if err != nil {
		return false
	}
	return info.Mode().IsRegular()
}

// projectProfileFiles 列出 .tnt/{assistants,agents,configs}/*.y(a)ml，仅真实普通文件。
func projectProfileFiles(cwd string) []string {
	var files []string
	for _, dir := range projectProfileDirs {
		profileDir := filepath.Join(cwd, ".tnt", dir)
		dirInfo, err := os.Lstat(profileDir)
		if err != nil || !dirInfo.IsDir() {
			continue
		}
		entries, err := os.ReadDir(profileDir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			name := entry.Name()
			lower := strings.ToLower(name)
			if !strings.HasSuffix(lower, ".yaml") && !strings.HasSuffix(lower, ".yml") {
				continue
			}
			file := filepath.Join(profileDir, name)
			if isRegularFile(file) {
				files = append(files, file)
			}
		}
	}
	sort.Strings(files)
	return files
}

// ProjectConfigFiles 返回 cwd 下当前存在的所有项目配置文件（含 profile 文件）。
func ProjectConfigFiles(cwd string) []string {
	var files []string
	for _, relative := range projectTrustFiles {
		file := filepath.Join(cwd, relative)
		if isRegularFile(file) {
			files = append(files, file)
		}
	}
	files = append(files, projectProfileFiles(cwd)...)
	return files
}

// ProjectConfigHash 返回所有存在配置文件的 sha256；没有任何文件时返回空串表示 null。
func ProjectConfigHash(cwd string) string {
	files := ProjectConfigFiles(cwd)
	sort.Strings(files)
	if len(files) == 0 {
		return ""
	}
	hash := sha256.New()
	for _, file := range files {
		relative, err := filepath.Rel(cwd, file)
		if err != nil {
			relative = file
		}
		hash.Write([]byte(relative))
		hash.Write([]byte{0})
		contents, err := os.ReadFile(file)
		if err != nil {
			// 不可读（权限、竞态删除）：写入永远不可能等于授权哈希的标记，信任按失败关闭。
			code := "unreadable"
			if os.IsPermission(err) {
				code = "EACCES"
			}
			hash.Write([]byte("\x00unreadable:" + code + "\x00"))
		} else {
			hash.Write(contents)
		}
		hash.Write([]byte{0})
	}
	return hex.EncodeToString(hash.Sum(nil))
}

func projectKey(cwd string) string {
	if resolved, err := filepath.EvalSymlinks(cwd); err == nil {
		if abs, err := filepath.Abs(resolved); err == nil {
			return abs
		}
		return resolved
	}
	if abs, err := filepath.Abs(cwd); err == nil {
		return abs
	}
	return cwd
}

func readTrusted(globalDir string) map[string]string {
	file := TrustedProjectsPath(globalDir)
	trusted := map[string]string{}
	raw, err := os.ReadFile(file)
	if err != nil {
		return trusted
	}
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return trusted
	}
	for key, value := range parsed {
		if str, ok := value.(string); ok {
			trusted[key] = str
		}
	}
	return trusted
}

// IsProjectTrusted 在没有需要信任的内容、或当前内容已被信任时返回 true。
func IsProjectTrusted(cwdArg ...string) bool {
	cwd := ""
	if len(cwdArg) > 0 {
		cwd = cwdArg[0]
	}
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	hash := ProjectConfigHash(cwd)
	if hash == "" {
		return true
	}
	return readTrusted(util.GlobalDir(""))[projectKey(cwd)] == hash
}

// IsProjectExplicitlyTrusted 仅在当前内容确实记录过授权时返回 true。
func IsProjectExplicitlyTrusted(cwd, globalDir string) bool {
	hash := ProjectConfigHash(cwd)
	if hash == "" {
		return false
	}
	return readTrusted(globalDir)[projectKey(cwd)] == hash
}

// TrustProject 记录当前项目内容的信任哈希。
func TrustProject(cwdArg ...string) {
	cwd := ""
	if len(cwdArg) > 0 {
		cwd = cwdArg[0]
	}
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	hash := ProjectConfigHash(cwd)
	if hash == "" {
		return
	}
	globalDir := util.GlobalDir("")
	file := TrustedProjectsPath(globalDir)
	_ = os.MkdirAll(filepath.Dir(file), 0o755)
	trusted := readTrusted(globalDir)
	trusted[projectKey(cwd)] = hash
	encoded, err := json.MarshalIndent(trusted, "", "  ")
	if err != nil {
		return
	}
	_ = util.WriteFileAtomically(file, string(encoded)+"\n")
}
