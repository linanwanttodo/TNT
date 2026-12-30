// 项目信任门：项目配置文件集合的 sha256 哈希按项目 realpath 记录，
// 任一份配置被修改即撤销信任。
//
// 来源：core/settings/trust.ts
package settings

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

var projectFiles = []string{
	filepath.Join(".claude", "settings.json"),
	filepath.Join(".tnt", "settings.json"),
	filepath.Join(".tnt", "mcp.json"),
	".mcp.json",
}

var projectProfileDirs = []string{"assistants", "agents", "configs"}

var profileYAMLPattern = regexp.MustCompile(`(?i)\.ya?ml$`)

// TrustedProjectsPath 返回信任记录文件路径。
func TrustedProjectsPath(globalDir string) string {
	return filepath.Join(globalDir, "trusted-projects.json")
}

// IsRegularFile 仅对真实常规文件返回 true；符号链接、目录、FIFO 都为 false。
func IsRegularFile(file string) bool {
	info, err := os.Lstat(file)
	if err != nil {
		return false
	}
	return info.Mode().IsRegular()
}

// ProjectProfileFiles 收集 <cwd>/.tnt/{assistants,agents,configs} 下的 profile YAML。
func ProjectProfileFiles(cwd string) []string {
	files := []string{}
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
			if !profileYAMLPattern.MatchString(entry.Name()) {
				continue
			}
			file := filepath.Join(profileDir, entry.Name())
			if IsRegularFile(file) {
				files = append(files, file)
			}
		}
	}
	sort.Strings(files)
	return files
}

// ProjectConfigFiles 返回构成信任授予的全部项目配置文件（含 profile 文件）。
func ProjectConfigFiles(cwd string) []string {
	files := []string{}
	for _, relative := range projectFiles {
		file := filepath.Join(cwd, relative)
		if IsRegularFile(file) {
			files = append(files, file)
		}
	}
	files = append(files, ProjectProfileFiles(cwd)...)
	return files
}

// ProjectConfigHash 返回现有项目配置文件的哈希；没有任何文件时返回 ("", false)。
func ProjectConfigHash(cwd string) (string, bool) {
	files := ProjectConfigFiles(cwd)
	sort.Strings(files)
	if len(files) == 0 {
		return "", false
	}
	hash := sha256.New()
	for _, file := range files {
		relative, err := filepath.Rel(cwd, file)
		if err != nil {
			relative = file
		}
		hash.Write([]byte(relative))
		hash.Write([]byte{0})
		content, readErr := os.ReadFile(file)
		if readErr != nil {
			code := "unreadable"
			var pathErr *fs.PathError
			if errors.As(readErr, &pathErr) {
				code = pathErr.Err.Error()
			}
			hash.Write([]byte("\x00unreadable:" + code + "\x00"))
		} else {
			hash.Write(content)
		}
		hash.Write([]byte{0})
	}
	return hex.EncodeToString(hash.Sum(nil)), true
}

func projectKey(cwd string) string {
	if resolved, err := filepath.EvalSymlinks(cwd); err == nil {
		return resolved
	}
	if absolute, err := filepath.Abs(cwd); err == nil {
		return absolute
	}
	return cwd
}

func readTrusted(globalDir string) map[string]string {
	file := TrustedProjectsPath(globalDir)
	data, err := os.ReadFile(file)
	if err != nil {
		return map[string]string{}
	}
	var parsed any
	if err := json.Unmarshal(data, &parsed); err != nil {
		return map[string]string{}
	}
	record, ok := parsed.(map[string]any)
	if !ok {
		return map[string]string{}
	}
	out := map[string]string{}
	for key, value := range record {
		if text, ok := value.(string); ok {
			out[key] = text
		}
	}
	return out
}

// IsProjectTrusted 没有需要信任的内容，或当前内容已被信任时返回 true。
func IsProjectTrusted(cwd, globalDir string) bool {
	hash, ok := ProjectConfigHash(cwd)
	if !ok {
		return true
	}
	stored, exists := readTrusted(globalDir)[projectKey(cwd)]
	return exists && stored == hash
}

// IsProjectExplicitlyTrusted 仅在明确记录了当前内容的信任授予时返回 true。
func IsProjectExplicitlyTrusted(cwd, globalDir string) bool {
	hash, ok := ProjectConfigHash(cwd)
	if !ok {
		return false
	}
	stored, exists := readTrusted(globalDir)[projectKey(cwd)]
	return exists && stored == hash
}

// TrustProject 记录当前项目内容的信任。
func TrustProject(cwd, globalDir string) error {
	hash, ok := ProjectConfigHash(cwd)
	if !ok {
		return nil
	}
	file := TrustedProjectsPath(globalDir)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	trusted := readTrusted(globalDir)
	trusted[projectKey(cwd)] = hash
	payload, err := json.MarshalIndent(trusted, "", "  ")
	if err != nil {
		return err
	}
	return util.WriteFileAtomically(file, strings.TrimSpace(string(payload))+"\n")
}
