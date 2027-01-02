// Git 支撑的工作区检查点：每轮把整个非忽略工作树写成一个 git tree 对象，
// 通过状态目录里的临时索引构建（绝不碰用户的 .git/index），提交由私有 ref 保留。
// 来源：core/session/workspaceCheckpoints.ts
package session

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
)

// WorkspaceCheckpoint 是一个工作区检查点。
type WorkspaceCheckpoint struct {
	ID        string `json:"id"`
	TurnIndex int    `json:"turnIndex"`
	Label     string `json:"label,omitempty"`
	CreatedAt string `json:"createdAt"`
	Tree      string `json:"tree"`
	Commit    string `json:"commit"`
	Ref       string `json:"ref"`
	RepoRoot  string `json:"repoRoot"`
	Head      string `json:"head,omitempty"`
}

type workspaceCheckpointManifest struct {
	Version     int                   `json:"version"`
	SessionID   string                `json:"sessionId"`
	Checkpoints []WorkspaceCheckpoint `json:"checkpoints"`
}

// CreateWorkspaceCheckpointOptions 是创建参数。
type CreateWorkspaceCheckpointOptions struct {
	SessionID    string
	WorkspaceDir string
	TurnIndex    int
	Label        string
}

// RestoreWorkspaceCheckpointOptions 是恢复参数。
type RestoreWorkspaceCheckpointOptions struct {
	SessionID    string
	WorkspaceDir string
	CheckpointID string
	// Paths 非空时只恢复这些工作区相对路径。
	Paths []string
	// OnApplied 在目标树写入后、结果校验前调用（测试接缝）。
	OnApplied func() error
}

// RestoreWorkspaceCheckpointResult 是恢复结果。
type RestoreWorkspaceCheckpointResult struct {
	Checkpoint WorkspaceCheckpoint `json:"checkpoint"`
	Deleted    []string            `json:"deleted"`
	Restored   []string            `json:"restored"`
	Tree       string              `json:"tree"`
}

// DiffWorkspaceCheckpointOptions 是 diff 预览参数。
type DiffWorkspaceCheckpointOptions struct {
	SessionID    string
	WorkspaceDir string
	CheckpointID string
}

// WorkspaceFileDiff 是单个文件恢复到检查点会带来的改动。
type WorkspaceFileDiff struct {
	Path      string `json:"path"`
	Status    string `json:"status"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
	Patch     string `json:"patch"`
}

// WorkspaceCheckpointDiff 是恢复前的逐文件 diff 预览。
type WorkspaceCheckpointDiff struct {
	Checkpoint WorkspaceCheckpoint `json:"checkpoint"`
	Files      []WorkspaceFileDiff `json:"files"`
}

type treeFileEntry struct {
	Path string
	Mode string
	Hash string
}

func checkpointRoot(entry *WorkspaceCheckpoint, workspaceDir string) string {
	if _, err := os.Stat(entry.RepoRoot); err == nil {
		return entry.RepoRoot
	}
	return resolveWorkspaceRoot(workspaceDir)
}

func listTreeFiles(root, tree string, paths []string) ([]treeFileEntry, error) {
	args := []string{"ls-tree", "-r", "-z", tree}
	if len(paths) > 0 {
		args = append(args, "--")
		args = append(args, paths...)
	}
	stdout, err := runGit(root, args, gitOptions{})
	if err != nil {
		return nil, err
	}
	entries := []treeFileEntry{}
	for _, record := range strings.Split(stdout, "\x00") {
		if record == "" {
			continue
		}
		tab := strings.Index(record, "\t")
		if tab < 0 {
			continue
		}
		fields := strings.Fields(record[:tab])
		if len(fields) < 3 {
			continue
		}
		entries = append(entries, treeFileEntry{
			Path: record[tab+1:],
			Mode: fields[0],
			Hash: fields[2],
		})
	}
	return entries, nil
}

func treeBlob(root, hash string) ([]byte, error) {
	content, err := runGit(root, []string{"cat-file", "blob", hash}, gitOptions{})
	if err != nil {
		return nil, err
	}
	return []byte(content), nil
}

func normalizeCheckpointPaths(root string, paths []string) ([]string, error) {
	result := make([]string, 0, len(paths))
	for _, raw := range paths {
		cleaned := filepath.Clean(strings.TrimSpace(raw))
		if cleaned == "" || cleaned == "." {
			return nil, fmt.Errorf("%s", i18n.T("sessionCore.invalidPath", map[string]any{"path": raw}))
		}
		if filepath.IsAbs(cleaned) {
			return nil, fmt.Errorf("%s", i18n.T("sessionCore.outsideWorkspace", map[string]any{"path": raw}))
		}
		if _, err := resolveInside(root, cleaned); err != nil {
			return nil, err
		}
		result = append(result, filepath.ToSlash(cleaned))
	}
	return result, nil
}

// DiffWorkspaceCheckpoint 返回恢复当前工作树到检查点时的逐文件 diff。
func DiffWorkspaceCheckpoint(options DiffWorkspaceCheckpointOptions) (*WorkspaceCheckpointDiff, error) {
	entry := FindWorkspaceCheckpoint(options.SessionID, options.CheckpointID)
	if entry == nil {
		return nil, fmt.Errorf("%s", i18n.T("sessionCore.unknownCheckpoint", map[string]any{"checkpoint": options.CheckpointID}))
	}
	root := checkpointRoot(entry, options.WorkspaceDir)
	if root == "" {
		return nil, fmt.Errorf("%s", i18n.T("sessionCore.notGitRepo", map[string]any{"path": options.WorkspaceDir}))
	}
	scratchIndex := scratchIndexPath(options.SessionID, root)
	currentTree, err := buildTreeFromWorktree(root, scratchIndex)
	if err != nil {
		return nil, err
	}
	result := &WorkspaceCheckpointDiff{Checkpoint: *entry, Files: []WorkspaceFileDiff{}}
	if currentTree == entry.Tree {
		return result, nil
	}
	stdout, err := runGit(root, []string{"diff-tree", "-r", "--name-status", currentTree, entry.Tree}, gitOptions{})
	if err != nil {
		return nil, err
	}
	for _, line := range strings.Split(strings.TrimSpace(stdout), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		parts := strings.SplitN(line, "\t", 2)
		if len(parts) < 2 {
			continue
		}
		status := "modified"
		switch parts[0][0] {
		case 'A':
			status = "added"
		case 'D':
			status = "deleted"
		}
		filePath := parts[1]
		patch, err := runGit(root, []string{"diff-tree", "-r", "-p", "--no-color", currentTree, entry.Tree, "--", filePath}, gitOptions{})
		if err != nil {
			return nil, err
		}
		additions := 0
		deletions := 0
		for _, patchLine := range strings.Split(patch, "\n") {
			if strings.HasPrefix(patchLine, "+++") || strings.HasPrefix(patchLine, "---") {
				continue
			}
			if strings.HasPrefix(patchLine, "+") {
				additions++
			} else if strings.HasPrefix(patchLine, "-") {
				deletions++
			}
		}
		result.Files = append(result.Files, WorkspaceFileDiff{
			Path:      filePath,
			Status:    status,
			Additions: additions,
			Deletions: deletions,
			Patch:     patch,
		})
	}
	return result, nil
}

func restoreWorkspacePaths(root, safetyTree, targetTree string, rawPaths []string, onApplied func() error) ([]string, []string, error) {
	paths, err := normalizeCheckpointPaths(root, rawPaths)
	if err != nil {
		return nil, nil, err
	}
	currentEntries, err := listTreeFiles(root, safetyTree, paths)
	if err != nil {
		return nil, nil, err
	}
	targetEntries, err := listTreeFiles(root, targetTree, paths)
	if err != nil {
		return nil, nil, err
	}
	targetByPath := map[string]treeFileEntry{}
	for _, entry := range targetEntries {
		targetByPath[entry.Path] = entry
	}
	currentByPath := map[string]treeFileEntry{}
	for _, entry := range currentEntries {
		currentByPath[entry.Path] = entry
	}
	removed := []string{}
	for filePath := range currentByPath {
		if _, exists := targetByPath[filePath]; !exists {
			removed = append(removed, filePath)
		}
	}
	backups := map[string][]byte{}
	for _, entry := range currentEntries {
		absolute, err := resolveInside(root, filepath.FromSlash(entry.Path))
		if err != nil {
			continue
		}
		if data, err := os.ReadFile(absolute); err == nil {
			backups[entry.Path] = data
		}
	}
	rollback := func() {
		for backupPath, data := range backups {
			absolute, err := resolveInside(root, filepath.FromSlash(backupPath))
			if err != nil {
				continue
			}
			_ = os.MkdirAll(filepath.Dir(absolute), 0o755)
			_ = os.WriteFile(absolute, data, 0o644)
		}
		for _, entry := range targetEntries {
			if _, existed := backups[entry.Path]; existed {
				continue
			}
			absolute, err := resolveInside(root, filepath.FromSlash(entry.Path))
			if err != nil {
				continue
			}
			_ = os.Remove(absolute)
			pruneEmptyParents(root, absolute)
		}
	}
	for _, filePath := range removed {
		absolute, err := resolveInside(root, filepath.FromSlash(filePath))
		if err != nil {
			rollback()
			return nil, nil, err
		}
		if err := os.RemoveAll(absolute); err != nil {
			rollback()
			return nil, nil, err
		}
		pruneEmptyParents(root, absolute)
	}
	restored := make([]string, 0, len(targetEntries))
	for _, entry := range targetEntries {
		data, err := treeBlob(root, entry.Hash)
		if err != nil {
			rollback()
			return nil, nil, err
		}
		absolute, err := resolveInside(root, filepath.FromSlash(entry.Path))
		if err != nil {
			rollback()
			return nil, nil, err
		}
		if err := os.MkdirAll(filepath.Dir(absolute), 0o755); err != nil {
			rollback()
			return nil, nil, err
		}
		mode := os.FileMode(0o644)
		if entry.Mode == "100755" {
			mode = 0o755
		}
		if err := os.WriteFile(absolute, data, mode); err != nil {
			rollback()
			return nil, nil, err
		}
		restored = append(restored, entry.Path)
	}
	if onApplied != nil {
		if err := onApplied(); err != nil {
			rollback()
			return nil, nil, err
		}
	}
	for _, entry := range targetEntries {
		expected, err := treeBlob(root, entry.Hash)
		if err != nil {
			rollback()
			return nil, nil, err
		}
		absolute, err := resolveInside(root, filepath.FromSlash(entry.Path))
		if err != nil {
			rollback()
			return nil, nil, err
		}
		actual, err := os.ReadFile(absolute)
		if err != nil || string(actual) != string(expected) {
			rollback()
			return nil, nil, fmt.Errorf("Restored path %s does not match checkpoint content", entry.Path)
		}
	}
	for _, filePath := range removed {
		absolute, err := resolveInside(root, filepath.FromSlash(filePath))
		if err != nil {
			continue
		}
		if _, err := os.Stat(absolute); err == nil {
			rollback()
			return nil, nil, fmt.Errorf("Deleted path %s still exists after restore", filePath)
		}
	}
	return restored, removed, nil
}

const maxWorkspaceCheckpoints = 100

var scratchConfig = []string{"-c", "core.ignorestat=false", "-c", "core.splitIndex=false"}

// GitError 是 git 命令失败。
type GitError struct {
	Args   []string
	Code   int
	Stderr string
}

func (e *GitError) Error() string {
	message := "git " + strings.Join(e.Args, " ") + " failed"
	if e.Code != 0 {
		message += fmt.Sprintf(" (%d)", e.Code)
	}
	if strings.TrimSpace(e.Stderr) != "" {
		message += ": " + strings.TrimSpace(e.Stderr)
	}
	return message
}

type gitOptions struct {
	indexFile string
	env       map[string]string
}

func runGit(cwd string, args []string, options gitOptions) (string, error) {
	fullArgs := []string{"-C", cwd}
	if options.indexFile != "" {
		fullArgs = append(fullArgs, scratchConfig...)
	}
	fullArgs = append(fullArgs, args...)
	command := exec.Command("git", fullArgs...)
	env := os.Environ()
	if options.indexFile != "" {
		env = append(env, "GIT_INDEX_FILE="+options.indexFile)
	}
	for key, value := range options.env {
		env = append(env, key+"="+value)
	}
	command.Env = env
	var stderr strings.Builder
	command.Stderr = &stderr
	output, err := command.Output()
	if err != nil {
		code := 0
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			code = exitErr.ExitCode()
		}
		return "", &GitError{Args: args, Code: code, Stderr: stderr.String()}
	}
	return string(output), nil
}

func checkpointDir(sessionID string) string {
	dir := filepath.Join(EnsureSessionRoot(sessionID), "checkpoints")
	_ = os.MkdirAll(dir, 0o700)
	return dir
}

func checkpointManifestPath(sessionID string) string {
	return filepath.Join(checkpointDir(sessionID), "workspace-checkpoints.json")
}

func sha1Hex(value string) string {
	sum := sha1.Sum([]byte(value))
	return hex.EncodeToString(sum[:])
}

func scratchIndexPath(sessionID, repoRoot string) string {
	digest := sha1Hex(repoRoot)[:12]
	return filepath.Join(checkpointDir(sessionID), "index-"+digest)
}

func namespaceFor(sessionID string) string {
	return sha1Hex(sessionID)[:16]
}

func readManifest(sessionID string) workspaceCheckpointManifest {
	data, err := os.ReadFile(checkpointManifestPath(sessionID))
	if err == nil {
		var parsed workspaceCheckpointManifest
		if json.Unmarshal(data, &parsed) == nil && parsed.Version == 1 && parsed.Checkpoints != nil {
			valid := []WorkspaceCheckpoint{}
			for _, entry := range parsed.Checkpoints {
				if entry.ID != "" && entry.Tree != "" && entry.Commit != "" && entry.Ref != "" && entry.RepoRoot != "" && entry.CreatedAt != "" {
					valid = append(valid, entry)
				}
			}
			return workspaceCheckpointManifest{Version: 1, SessionID: sessionID, Checkpoints: valid}
		}
	}
	return workspaceCheckpointManifest{Version: 1, SessionID: sessionID, Checkpoints: []WorkspaceCheckpoint{}}
}

func writeManifest(manifest workspaceCheckpointManifest) {
	payload, _ := json.Marshal(manifest)
	_ = coreutil.WriteFileAtomically(checkpointManifestPath(manifest.SessionID), string(payload))
}

func resolveWorkspaceRoot(workspaceDir string) string {
	stdout, err := runGit(workspaceDir, []string{"rev-parse", "--show-toplevel"}, gitOptions{})
	if err != nil {
		return ""
	}
	root := strings.TrimSpace(stdout)
	if root == "" {
		return ""
	}
	real, err := filepath.EvalSymlinks(root)
	if err != nil {
		return root
	}
	return real
}

func ensureScratchIndex(root, indexFile string) error {
	if _, err := os.Stat(indexFile); err == nil {
		return nil
	}
	if _, err := runGit(root, []string{"rev-parse", "--verify", "--quiet", "HEAD"}, gitOptions{}); err == nil {
		if _, err := runGit(root, []string{"read-tree", "HEAD"}, gitOptions{indexFile: indexFile}); err != nil {
			return err
		}
	}
	return nil
}

func buildTreeFromWorktree(root, indexFile string) (string, error) {
	if err := ensureScratchIndex(root, indexFile); err != nil {
		return "", err
	}
	if _, err := runGit(root, []string{"add", "-A"}, gitOptions{indexFile: indexFile}); err != nil {
		// 被杀死进程留下的坏索引会让后续快照全部失败：重建一次。
		_ = os.Remove(indexFile)
		_ = os.Remove(indexFile + ".lock")
		if err := ensureScratchIndex(root, indexFile); err != nil {
			return "", err
		}
		if _, err := runGit(root, []string{"add", "-A"}, gitOptions{indexFile: indexFile}); err != nil {
			return "", err
		}
	}
	stdout, err := runGit(root, []string{"write-tree"}, gitOptions{indexFile: indexFile})
	if err != nil {
		return "", err
	}
	tree := strings.TrimSpace(stdout)
	if tree == "" {
		return "", errors.New("git write-tree returned no tree")
	}
	return tree, nil
}

var commitEnv = map[string]string{
	"GIT_AUTHOR_NAME":     "TNT",
	"GIT_AUTHOR_EMAIL":    "tnt@localhost",
	"GIT_COMMITTER_NAME":  "TNT",
	"GIT_COMMITTER_EMAIL": "tnt@localhost",
}

func commitTree(root, tree, message string) (string, error) {
	stdout, err := runGit(root, []string{"commit-tree", tree, "-m", message}, gitOptions{env: commitEnv})
	if err != nil {
		return "", err
	}
	commit := strings.TrimSpace(stdout)
	if commit == "" {
		return "", errors.New("git commit-tree returned no commit")
	}
	return commit, nil
}

func updateRef(root, ref, commit string) error {
	_, err := runGit(root, []string{"update-ref", ref, commit}, gitOptions{})
	return err
}

func deleteRef(root, ref string) {
	_, _ = runGit(root, []string{"update-ref", "-d", ref}, gitOptions{})
}

func currentHead(root string) string {
	stdout, err := runGit(root, []string{"rev-parse", "--verify", "--quiet", "HEAD"}, gitOptions{})
	if err != nil {
		return ""
	}
	return strings.TrimSpace(stdout)
}

// ShouldAutoCheckpoint 报告宿主是否应在每轮前记录检查点。
func ShouldAutoCheckpoint() bool {
	return os.Getenv("VITEST") == "" && os.Getenv("TNT_DISABLE_WORKSPACE_CHECKPOINTS") != "1"
}

// CreateWorkspaceCheckpoint 把当前工作树记录为检查点；非 git 仓库或 git 不可用时返回 nil。
func CreateWorkspaceCheckpoint(options CreateWorkspaceCheckpointOptions) (*WorkspaceCheckpoint, error) {
	sessionID := options.SessionID
	root := resolveWorkspaceRoot(options.WorkspaceDir)
	if root == "" {
		return nil, nil
	}
	func() {
		defer func() {
			if recovered := recover(); recovered != nil {
				root = ""
			}
		}()
	}()
	if root == "" {
		return nil, nil
	}
	indexFile := scratchIndexPath(sessionID, root)
	tree, err := buildTreeFromWorktree(root, indexFile)
	if err != nil {
		coreutil.Logger.Warn("Could not create a workspace checkpoint", map[string]any{"error": err.Error(), "workspaceDir": options.WorkspaceDir})
		return nil, nil
	}
	id := fmt.Sprintf("cp-%d", options.TurnIndex)
	namespace := namespaceFor(sessionID)
	ref := fmt.Sprintf("refs/tnt/checkpoints/%s/%s", namespace, id)
	commit, err := commitTree(root, tree, fmt.Sprintf("TNT checkpoint: turn %d (session %s)", options.TurnIndex, namespace))
	if err != nil {
		coreutil.Logger.Warn("Could not create a workspace checkpoint", map[string]any{"error": err.Error(), "workspaceDir": options.WorkspaceDir})
		return nil, nil
	}
	if err := updateRef(root, ref, commit); err != nil {
		coreutil.Logger.Warn("Could not create a workspace checkpoint", map[string]any{"error": err.Error(), "workspaceDir": options.WorkspaceDir})
		return nil, nil
	}
	head := currentHead(root)
	manifest := readManifest(sessionID)
	// 重跑的回合替换其先前的回合前快照。
	filtered := []WorkspaceCheckpoint{}
	for _, entry := range manifest.Checkpoints {
		if entry.ID != id {
			filtered = append(filtered, entry)
		}
	}
	entry := WorkspaceCheckpoint{
		ID:        id,
		TurnIndex: options.TurnIndex,
		Label:     options.Label,
		CreatedAt: nowISO(),
		Tree:      tree,
		Commit:    commit,
		Ref:       ref,
		RepoRoot:  root,
		Head:      head,
	}
	manifest.Checkpoints = append(filtered, entry)
	pruned := []WorkspaceCheckpoint{}
	if len(manifest.Checkpoints) > maxWorkspaceCheckpoints {
		cut := len(manifest.Checkpoints) - maxWorkspaceCheckpoints
		pruned = manifest.Checkpoints[:cut]
		manifest.Checkpoints = manifest.Checkpoints[cut:]
	}
	writeManifest(manifest)
	for _, old := range pruned {
		if old.Ref != ref {
			deleteRef(root, old.Ref)
		}
	}
	for index := range manifest.Checkpoints {
		if manifest.Checkpoints[index].ID == id {
			found := manifest.Checkpoints[index]
			return &found, nil
		}
	}
	return nil, nil
}

// ListWorkspaceCheckpoints 列出会话检查点。
func ListWorkspaceCheckpoints(sessionID string) []WorkspaceCheckpoint {
	return readManifest(sessionID).Checkpoints
}

var numericPattern = regexp.MustCompile("^\\d+$")

// FindWorkspaceCheckpoint 按 id 或数字回合索引查找检查点。
func FindWorkspaceCheckpoint(sessionID, query string) *WorkspaceCheckpoint {
	wanted := strings.TrimSpace(query)
	if wanted == "" {
		return nil
	}
	checkpoints := readManifest(sessionID).Checkpoints
	for index := range checkpoints {
		if checkpoints[index].ID == wanted {
			found := checkpoints[index]
			return &found
		}
	}
	if numericPattern.MatchString(wanted) {
		if number, err := strconv.Atoi(wanted); err == nil {
			for index := len(checkpoints) - 1; index >= 0; index-- {
				if checkpoints[index].TurnIndex == number {
					found := checkpoints[index]
					return &found
				}
			}
		}
	}
	return nil
}

func resolveInside(root, relative string) (string, error) {
	resolved := filepath.Join(root, relative)
	prefix := root
	if !strings.HasSuffix(root, string(filepath.Separator)) {
		prefix = root + string(filepath.Separator)
	}
	if resolved != root && !strings.HasPrefix(resolved, prefix) {
		return "", fmt.Errorf("Refusing to touch a path outside the workspace: %s", relative)
	}
	relativePath, err := filepath.Rel(root, resolved)
	if err != nil {
		return "", err
	}
	top := strings.Split(relativePath, string(filepath.Separator))[0]
	if top == ".git" {
		return "", fmt.Errorf("Refusing to touch git metadata: %s", relative)
	}
	return resolved, nil
}

func pruneEmptyParents(root, filePath string) {
	dir := filepath.Dir(filePath)
	stop := filepath.Clean(root)
	for dir != stop && strings.HasPrefix(dir, stop+string(filepath.Separator)) {
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) > 0 {
			return
		}
		if err := os.Remove(dir); err != nil {
			return
		}
		dir = filepath.Dir(dir)
	}
}

func deletedPaths(root, fromTree, toTree string) ([]string, error) {
	if fromTree == toTree {
		return []string{}, nil
	}
	stdout, err := runGit(root, []string{"diff-tree", "-r", "-z", "--diff-filter=D", "--name-only", fromTree, toTree}, gitOptions{})
	if err != nil {
		return nil, err
	}
	return splitNonEmpty(stdout, "\x00"), nil
}

func splitNonEmpty(value, separator string) []string {
	result := []string{}
	for _, part := range strings.Split(value, separator) {
		if part != "" {
			result = append(result, part)
		}
	}
	return result
}

func applyTree(root, fromTree, tree, txIndex string) ([]string, error) {
	removed, err := deletedPaths(root, fromTree, tree)
	if err != nil {
		return nil, err
	}
	for _, relative := range removed {
		absolute, err := resolveInside(root, relative)
		if err != nil {
			return nil, err
		}
		_ = os.RemoveAll(absolute)
		pruneEmptyParents(root, absolute)
	}
	if _, err := runGit(root, []string{"read-tree", tree}, gitOptions{indexFile: txIndex}); err != nil {
		return nil, err
	}
	if _, err := runGit(root, []string{"checkout-index", "-a", "-f"}, gitOptions{indexFile: txIndex}); err != nil {
		return nil, err
	}
	return removed, nil
}

func verifyAgainstScratch(root, tree, scratchIndex string) error {
	if _, err := runGit(root, []string{"read-tree", tree}, gitOptions{indexFile: scratchIndex}); err != nil {
		return err
	}
	if _, err := runGit(root, []string{"add", "-A"}, gitOptions{indexFile: scratchIndex}); err != nil {
		return err
	}
	stdout, err := runGit(root, []string{"write-tree"}, gitOptions{indexFile: scratchIndex})
	if err != nil {
		return err
	}
	actual := strings.TrimSpace(stdout)
	if actual != tree {
		return fmt.Errorf("Workspace does not match checkpoint tree %s after restore (got %s)", tree, actual)
	}
	return nil
}

// RestoreWorkspaceCheckpoint 恢复工作树到检查点；失败时回滚到恢复前状态。
func RestoreWorkspaceCheckpoint(options RestoreWorkspaceCheckpointOptions) (*RestoreWorkspaceCheckpointResult, error) {
	entry := FindWorkspaceCheckpoint(options.SessionID, options.CheckpointID)
	if entry == nil {
		return nil, fmt.Errorf("%s", i18n.T("sessionCore.unknownCheckpoint", map[string]any{"checkpoint": options.CheckpointID}))
	}
	root := checkpointRoot(entry, options.WorkspaceDir)
	if root == "" {
		return nil, fmt.Errorf("%s", i18n.T("sessionCore.notGitRepo", map[string]any{"path": options.WorkspaceDir}))
	}
	txDir := checkpointDir(options.SessionID)
	scratchIndex := scratchIndexPath(options.SessionID, root)
	namespace := namespaceFor(options.SessionID)
	txID := shortUUID(36)
	txRef := fmt.Sprintf("refs/tnt/checkpoints/%s/tx-%s", namespace, txID)
	txIndex := filepath.Join(txDir, "tx-"+txID+".index")

	safetyTree, err := buildTreeFromWorktree(root, scratchIndex)
	if err != nil {
		return nil, err
	}
	if len(options.Paths) > 0 {
		restored, removed, err := restoreWorkspacePaths(root, safetyTree, entry.Tree, options.Paths, options.OnApplied)
		if err != nil {
			return nil, err
		}
		return &RestoreWorkspaceCheckpointResult{
			Checkpoint: *entry,
			Deleted:    removed,
			Restored:   restored,
			Tree:       entry.Tree,
		}, nil
	}
	if safetyTree == entry.Tree {
		return &RestoreWorkspaceCheckpointResult{Checkpoint: *entry, Deleted: []string{}, Restored: []string{}, Tree: entry.Tree}, nil
	}
	safetyCommit, err := commitTree(root, safetyTree, fmt.Sprintf("TNT restore transaction (session %s)", namespace))
	if err != nil {
		return nil, err
	}
	if err := updateRef(root, txRef, safetyCommit); err != nil {
		return nil, err
	}
	applyStarted := false
	defer func() {
		deleteRef(root, txRef)
		_ = os.Remove(txIndex)
	}()
	applyStarted = true
	removed, err := applyTree(root, safetyTree, entry.Tree, txIndex)
	if err == nil && options.OnApplied != nil {
		err = options.OnApplied()
	}
	if err == nil {
		err = verifyAgainstScratch(root, entry.Tree, scratchIndex)
	}
	if err != nil {
		if applyStarted {
			rollbackErr := func() error {
				currentTree, buildErr := buildTreeFromWorktree(root, scratchIndex)
				if buildErr != nil {
					return buildErr
				}
				rollbackIndex := filepath.Join(txDir, "rollback-"+shortUUID(36)+".index")
				if _, applyErr := applyTree(root, currentTree, safetyTree, rollbackIndex); applyErr != nil {
					return applyErr
				}
				_ = os.Remove(rollbackIndex)
				return verifyAgainstScratch(root, safetyTree, scratchIndex)
			}()
			if rollbackErr != nil {
				deleteRef(root, txRef)
				return nil, fmt.Errorf("Workspace restore failed and could not be rolled back: %v; %w", err, rollbackErr)
			}
		} else {
			_ = verifyAgainstScratch(root, safetyTree, scratchIndex)
		}
		return nil, err
	}
	stdout, err := runGit(root, []string{"diff-tree", "-r", "-z", "--diff-filter=ACMRT", "--name-only", safetyTree, entry.Tree}, gitOptions{})
	if err != nil {
		return nil, err
	}
	return &RestoreWorkspaceCheckpointResult{
		Checkpoint: *entry,
		Deleted:    removed,
		Restored:   splitNonEmpty(stdout, "\x00"),
		Tree:       entry.Tree,
	}, nil
}

var _ = time.Now
