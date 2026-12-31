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
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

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

func writeTrusted(globalDir string, trusted map[string]string) error {
	file := TrustedProjectsPath(globalDir)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	encoded, err := json.MarshalIndent(trusted, "", "  ")
	if err != nil {
		return err
	}
	return util.WriteFileAtomically(file, strings.TrimSpace(string(encoded))+"\n")
}

// TrustProjectIn 记录当前项目内容的信任哈希到指定全局目录。
func TrustProjectIn(cwd, globalDir string) error {
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	if globalDir == "" {
		globalDir = util.GlobalDir("")
	}
	hash := ProjectConfigHash(cwd)
	if hash == "" {
		return nil
	}
	file := TrustedProjectsPath(globalDir)
	_, err := util.WithFileLockSync(file+".lock", func() (struct{}, error) {
		trusted := readTrusted(globalDir)
		trusted[projectKey(cwd)] = hash
		return struct{}{}, writeTrusted(globalDir, trusted)
	}, nil)
	return err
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
	_ = TrustProjectIn(cwd, util.GlobalDir(""))
}

// TrustedProject 是信任记录中的一条目录授权。
type TrustedProject struct {
	Path        string   `json:"path"`
	Hash        string   `json:"hash"`
	CurrentHash string   `json:"currentHash,omitempty"`
	Status      string   `json:"status"`
	ConfigFiles []string `json:"configFiles,omitempty"`
}

// ListTrustedProjects 列出已信任目录及其当前状态（trusted/changed/no-config）。
func ListTrustedProjects(globalDir string) []TrustedProject {
	if globalDir == "" {
		globalDir = util.GlobalDir("")
	}
	trusted := readTrusted(globalDir)
	paths := make([]string, 0, len(trusted))
	for path := range trusted {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	out := make([]TrustedProject, 0, len(paths))
	for _, path := range paths {
		hash := trusted[path]
		current := ProjectConfigHash(path)
		status := "changed"
		if current == "" {
			status = "no-config"
		} else if current == hash {
			status = "trusted"
		}
		files := ProjectConfigFiles(path)
		relative := make([]string, 0, len(files))
		for _, file := range files {
			if rel, err := filepath.Rel(path, file); err == nil {
				relative = append(relative, rel)
			} else {
				relative = append(relative, file)
			}
		}
		out = append(out, TrustedProject{
			Path:        path,
			Hash:        hash,
			CurrentHash: current,
			Status:      status,
			ConfigFiles: relative,
		})
	}
	return out
}

// UntrustProject 撤销一个目录的信任记录，返回是否确实删除了一条记录。
func UntrustProject(cwd, globalDir string) (bool, error) {
	if globalDir == "" {
		globalDir = util.GlobalDir("")
	}
	key := projectKey(cwd)
	file := TrustedProjectsPath(globalDir)
	return util.WithFileLockSync(file+".lock", func() (bool, error) {
		trusted := readTrusted(globalDir)
		if _, exists := trusted[key]; !exists {
			return false, nil
		}
		delete(trusted, key)
		return true, writeTrusted(globalDir, trusted)
	}, nil)
}

// ProjectProgramKind 标识项目配置声明的程序类型。
type ProjectProgramKind string

const (
	ProjectProgramHooks ProjectProgramKind = "hooks"
	ProjectProgramMCP   ProjectProgramKind = "mcp"
)

// ProjectProgram 是项目配置声明的、需要用户授权的程序。
type ProjectProgram struct {
	Kind        ProjectProgramKind `json:"kind"`
	Name        string             `json:"name"`
	Detail      string             `json:"detail,omitempty"`
	Declaration string             `json:"declaration"`
	Files       []string           `json:"files,omitempty"`
	Digest      string             `json:"digest"`
	ApprovedAt  time.Time          `json:"approvedAt,omitempty"`
}

// ProjectProgramsPath 返回程序授权账本路径。
func ProjectProgramsPath(globalDir string) string {
	if globalDir == "" {
		globalDir = util.GlobalDir("")
	}
	return filepath.Join(globalDir, "project-programs.json")
}

type projectProgramApproval struct {
	Workspace string `json:"workspace"`
	ProjectProgram
}

type projectProgramFile struct {
	Version   int                      `json:"version"`
	Approvals []projectProgramApproval `json:"approvals"`
}

func readProgramLedger(globalDir string) projectProgramFile {
	file := projectProgramFile{Version: 1}
	raw, err := os.ReadFile(ProjectProgramsPath(globalDir))
	if err != nil {
		return file
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		return projectProgramFile{Version: 1}
	}
	if file.Version == 0 {
		file.Version = 1
	}
	return file
}

func writeProgramLedger(globalDir string, file projectProgramFile) error {
	file.Version = 1
	payload, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return err
	}
	path := ProjectProgramsPath(globalDir)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return util.WriteFileAtomically(path, strings.TrimSpace(string(payload))+"\n")
}

func programDigest(declaration string, files []string) string {
	hash := sha256.New()
	hash.Write([]byte(declaration))
	for _, file := range files {
		fmt.Fprintf(hash, "\x00%s\x00", file)
		if data, err := os.ReadFile(file); err == nil {
			hash.Write(data)
		} else {
			hash.Write([]byte("\x00unreadable"))
		}
	}
	return hex.EncodeToString(hash.Sum(nil))
}

func newProjectProgram(kind ProjectProgramKind, name, detail, declaration string, files []string) ProjectProgram {
	if strings.TrimSpace(detail) == "" {
		detail = name
	}
	sorted := append([]string{}, files...)
	sort.Strings(sorted)
	return ProjectProgram{
		Kind:        kind,
		Name:        name,
		Detail:      detail,
		Declaration: declaration,
		Files:       sorted,
		Digest:      programDigest(declaration, sorted),
	}
}

func readJSONRecord(file string) (map[string]any, bool) {
	raw, err := os.ReadFile(file)
	if err != nil {
		return nil, false
	}
	var parsed any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, false
	}
	record, ok := parsed.(map[string]any)
	if !ok {
		return nil, false
	}
	return record, true
}

func hookCommandSummary(item map[string]any) string {
	if command, ok := item["command"].(string); ok {
		return command
	}
	commands := []string{}
	if hooks, ok := item["hooks"].([]any); ok {
		for _, entry := range hooks {
			if record, ok := entry.(map[string]any); ok {
				if command, ok := record["command"].(string); ok {
					commands = append(commands, command)
				}
			}
		}
	}
	return strings.Join(commands, "; ")
}

func mcpServerSummary(server map[string]any) string {
	if command, ok := server["command"].(string); ok {
		args := []string{}
		if rawArgs, ok := server["args"].([]any); ok {
			for _, arg := range rawArgs {
				if text, ok := arg.(string); ok {
					args = append(args, text)
				}
			}
		}
		return strings.TrimSpace(strings.Join(append([]string{command}, args...), " "))
	}
	if url, ok := server["url"].(string); ok {
		return url
	}
	return ""
}

func collectHooks(file string, settings map[string]any) []ProjectProgram {
	hooks, ok := settings["hooks"].(map[string]any)
	if !ok {
		return nil
	}
	events := make([]string, 0, len(hooks))
	for event := range hooks {
		events = append(events, event)
	}
	sort.Strings(events)
	programs := []ProjectProgram{}
	for _, event := range events {
		entries, ok := hooks[event].([]any)
		if !ok {
			continue
		}
		for index, entry := range entries {
			record, ok := entry.(map[string]any)
			if !ok {
				continue
			}
			name := event
			if len(entries) > 1 {
				name = fmt.Sprintf("%s[%d]", event, index)
			}
			declaration, err := json.Marshal(map[string]any{"kind": ProjectProgramHooks, "name": name, "entry": record})
			if err != nil {
				continue
			}
			programs = append(programs, newProjectProgram(ProjectProgramHooks, name, hookCommandSummary(record), string(declaration), []string{file}))
		}
	}
	return programs
}

func collectMCPServers(file string, record map[string]any) []ProjectProgram {
	servers, ok := record["mcpServers"].(map[string]any)
	if !ok {
		return nil
	}
	names := make([]string, 0, len(servers))
	for name := range servers {
		names = append(names, name)
	}
	sort.Strings(names)
	programs := []ProjectProgram{}
	for _, name := range names {
		server, ok := servers[name].(map[string]any)
		if !ok {
			continue
		}
		declaration, err := json.Marshal(map[string]any{"kind": ProjectProgramMCP, "name": name, "server": server})
		if err != nil {
			continue
		}
		programs = append(programs, newProjectProgram(ProjectProgramMCP, name, mcpServerSummary(server), string(declaration), []string{file}))
	}
	return programs
}

// ProjectPrograms 从项目配置文件中发现所有需要授权的程序（hooks 与 MCP 服务器）。
func ProjectPrograms(cwd string) []ProjectProgram {
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	programs := []ProjectProgram{}
	for _, relative := range []string{filepath.Join(".tnt", "settings.json"), filepath.Join(".claude", "settings.json")} {
		file := filepath.Join(cwd, relative)
		if !isRegularFile(file) {
			continue
		}
		record, ok := readJSONRecord(file)
		if !ok {
			continue
		}
		programs = append(programs, collectHooks(file, record)...)
		programs = append(programs, collectMCPServers(file, record)...)
	}
	for _, relative := range []string{".mcp.json", filepath.Join(".tnt", "mcp.json")} {
		file := filepath.Join(cwd, relative)
		if !isRegularFile(file) {
			continue
		}
		record, ok := readJSONRecord(file)
		if !ok {
			continue
		}
		programs = append(programs, collectMCPServers(file, record)...)
	}
	sort.SliceStable(programs, func(i, j int) bool {
		if programs[i].Kind != programs[j].Kind {
			return programs[i].Kind < programs[j].Kind
		}
		return programs[i].Name < programs[j].Name
	})
	return programs
}

// ListApprovedProjectPrograms 返回账本中某个目录已批准的程序。
func ListApprovedProjectPrograms(cwd, globalDir string) []ProjectProgram {
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	key := projectKey(cwd)
	ledger := readProgramLedger(globalDir)
	out := []ProjectProgram{}
	for _, approval := range ledger.Approvals {
		if approval.Workspace == key {
			out = append(out, approval.ProjectProgram)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Kind != out[j].Kind {
			return out[i].Kind < out[j].Kind
		}
		return out[i].Name < out[j].Name
	})
	return out
}

func programApproved(ledger projectProgramFile, workspace string, program ProjectProgram) bool {
	for _, approval := range ledger.Approvals {
		if approval.Workspace == workspace && approval.ProjectProgram.Kind == program.Kind && approval.ProjectProgram.Name == program.Name && approval.ProjectProgram.Digest == program.Digest {
			return true
		}
	}
	return false
}

// PendingProjectPrograms 返回当前项目声明中尚未按当前内容批准的程序。
func PendingProjectPrograms(cwd, globalDir string) []ProjectProgram {
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	workspace := projectKey(cwd)
	ledger := readProgramLedger(globalDir)
	pending := []ProjectProgram{}
	for _, program := range ProjectPrograms(cwd) {
		if !programApproved(ledger, workspace, program) {
			pending = append(pending, program)
		}
	}
	return pending
}

// ApproveProjectPrograms 把当前项目声明的全部程序写入授权账本，返回批准清单。
func ApproveProjectPrograms(cwd, globalDir string) ([]ProjectProgram, error) {
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	programs := ProjectPrograms(cwd)
	if len(programs) == 0 {
		return nil, nil
	}
	workspace := projectKey(cwd)
	path := ProjectProgramsPath(globalDir)
	approved := make([]ProjectProgram, 0, len(programs))
	_, err := util.WithFileLockSync(path+".lock", func() (struct{}, error) {
		ledger := readProgramLedger(globalDir)
		now := time.Now().UTC()
		for _, program := range programs {
			next := ledger.Approvals[:0]
			for _, approval := range ledger.Approvals {
				if approval.Workspace == workspace && approval.ProjectProgram.Kind == program.Kind && approval.ProjectProgram.Name == program.Name {
					continue
				}
				next = append(next, approval)
			}
			ledger.Approvals = next
			program.ApprovedAt = now
			ledger.Approvals = append(ledger.Approvals, projectProgramApproval{Workspace: workspace, ProjectProgram: program})
			approved = append(approved, program)
		}
		return struct{}{}, writeProgramLedger(globalDir, ledger)
	}, nil)
	if err != nil {
		return nil, err
	}
	return approved, nil
}

// RevokeProjectPrograms 删除某个目录的全部程序批准记录。
func RevokeProjectPrograms(cwd, globalDir string) error {
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	workspace := projectKey(cwd)
	path := ProjectProgramsPath(globalDir)
	_, err := util.WithFileLockSync(path+".lock", func() (struct{}, error) {
		ledger := readProgramLedger(globalDir)
		next := make([]projectProgramApproval, 0, len(ledger.Approvals))
		for _, approval := range ledger.Approvals {
			if approval.Workspace == workspace {
				continue
			}
			next = append(next, approval)
		}
		if len(next) == len(ledger.Approvals) {
			return struct{}{}, nil
		}
		ledger.Approvals = next
		return struct{}{}, writeProgramLedger(globalDir, ledger)
	}, nil)
	return err
}
