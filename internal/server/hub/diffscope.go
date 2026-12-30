// 文件说明：按回合记录工作区文件快照，生成统一差异并支持按文件回退到回合开始前的版本。
package hub

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Change 描述某个回合中单个文件的变化，供聊天事件与桌面端差异卡片使用。
type Change struct {
	Path      string `json:"path"`
	Status    string `json:"status"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
	Diff      string `json:"diff"`
}

// turnSnapshotMeta 记录回合开始前的文件哈希清单，用于差异计算与回退判断。
type turnSnapshotMeta struct {
	TurnID    string            `json:"turnId"`
	Files     map[string]string `json:"files"`
	CreatedAt int64             `json:"createdAt"`
}

var (
	// errTurnSnapshotNotFound 表示指定回合没有可用的回合前快照。
	errTurnSnapshotNotFound = errors.New("turn snapshot not found")
	// errInvalidSnapshotPath 表示回退请求包含非法路径。
	errInvalidSnapshotPath = errors.New("invalid file path")
	// errInvalidTurnID 表示回合标识不合法。
	errInvalidTurnID = errors.New("invalid turn id")
)

// snapshotSkipDirs 列出快照时跳过的生成目录与依赖目录。
var snapshotSkipDirs = map[string]bool{
	".git":         true,
	"node_modules": true,
	".gradle":      true,
	"build":        true,
	"dist":         true,
	".kotlin":      true,
	".idea":        true,
	"vendor":       true,
}

// turnSnapshotsRoot 返回回合前快照的根目录。
func turnSnapshotsRoot(dataDir string) string {
	return filepath.Join(dataDir, "turn-snapshots")
}

// validTurnID 校验回合标识，禁止路径分隔符与上级目录引用。
func validTurnID(turnID string) bool {
	turnID = strings.TrimSpace(turnID)
	if turnID == "" || turnID == "." || turnID == ".." {
		return false
	}
	if strings.ContainsAny(turnID, `/\`) {
		return false
	}
	return true
}

// cleanSnapshotRelPath 规范化相对工作区路径，并拒绝越界路径。
func cleanSnapshotRelPath(p string) (string, bool) {
	p = strings.TrimSpace(filepath.ToSlash(p))
	if p == "" || strings.HasPrefix(p, "/") {
		return "", false
	}
	// 拒绝带盘符或卷名的路径，避免在非 Unix 平台上写出工作区。
	if filepath.IsAbs(filepath.FromSlash(p)) || filepath.VolumeName(filepath.FromSlash(p)) != "" {
		return "", false
	}
	clean := path.Clean(p)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", false
	}
	return clean, true
}

// snapshotWorkspaceFiles 计算工作区内所有普通文件的 SHA-256 哈希。
func snapshotWorkspaceFiles(root, dataDir string) (map[string]string, error) {
	out := map[string]string{}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return out, err
	}
	absData, _ := filepath.Abs(dataDir)
	err = filepath.WalkDir(absRoot, func(p string, d os.DirEntry, walkErr error) error {
		// 遇到无法读取的路径时延续遍历，避免单个坏文件导致整个快照失败。
		if walkErr != nil {
			return nil
		}
		if p == absRoot {
			return nil
		}
		// 跳过依赖、构建目录以及与工作区重叠的数据目录。
		if d.IsDir() {
			if snapshotSkipDirs[d.Name()] {
				return filepath.SkipDir
			}
			if absData != "" && pathInsideDir(p, absData) {
				return filepath.SkipDir
			}
			return nil
		}
		// 只处理普通文件，符号链接与特殊设备直接忽略。
		if !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(absRoot, p)
		if err != nil {
			return nil
		}
		hash, err := fileSHA256(p)
		if err != nil {
			return nil
		}
		out[filepath.ToSlash(rel)] = hash
		return nil
	})
	return out, err
}

// pathInsideDir 判断 child 是否位于 parent 目录内部（含相等）。
func pathInsideDir(child, parent string) bool {
	rel, err := filepath.Rel(parent, child)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// fileSHA256 计算单个文件的十六进制 SHA-256 值。
func fileSHA256(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// beginTurnSnapshot 在回合开始时抓取工作区哈希并保存回合前文件副本。
func (h *Hub) beginTurnSnapshot(turnID string) {
	if !validTurnID(turnID) {
		return
	}
	ws := h.WorkspaceDir()
	before, err := snapshotWorkspaceFiles(ws, h.dataDir)
	if err != nil {
		Logf("hub: snapshot workspace before turn %s: %v", turnID, err)
		return
	}
	// 将回合前文件复制到 data/turn-snapshots/<turnId>/files 下，供回退使用。
	snapDir := filepath.Join(turnSnapshotsRoot(h.dataDir), turnID)
	filesDir := filepath.Join(snapDir, "files")
	_ = os.RemoveAll(snapDir)
	if err := os.MkdirAll(filesDir, 0o755); err == nil {
		// 只复制清单中记录的文件，确保快照内容与哈希一致。
		for rel := range before {
			src := filepath.Join(ws, filepath.FromSlash(rel))
			dst := filepath.Join(filesDir, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				Logf("hub: create snapshot dir for %s: %v", rel, err)
				continue
			}
			if err := copySnapshotFile(src, dst); err != nil {
				Logf("hub: copy snapshot file %s: %v", rel, err)
			}
		}
		// 写入元数据清单，回退时据此判断文件在回合前是否存在。
		meta := turnSnapshotMeta{TurnID: turnID, Files: before, CreatedAt: time.Now().UnixMilli()}
		if b, err := json.MarshalIndent(meta, "", "  "); err == nil {
			_ = os.WriteFile(filepath.Join(snapDir, "meta.json"), b, 0o600)
		}
	}
	h.mu.Lock()
	if h.turnBaselines == nil {
		h.turnBaselines = map[string]map[string]string{}
	}
	h.turnBaselines[turnID] = before
	h.mu.Unlock()
}

// dropTurnBaseline 清理回合开始前快照的内存记录。
func (h *Hub) dropTurnBaseline(turnID string) {
	h.mu.Lock()
	delete(h.turnBaselines, turnID)
	h.mu.Unlock()
}

// collectTurnChanges 对比回合前后哈希并生成带统一差异的变更列表。
func (h *Hub) collectTurnChanges(turnID string) []Change {
	h.mu.Lock()
	before := h.turnBaselines[turnID]
	delete(h.turnBaselines, turnID)
	h.mu.Unlock()
	if before == nil {
		return nil
	}
	ws := h.WorkspaceDir()
	after, err := snapshotWorkspaceFiles(ws, h.dataDir)
	if err != nil {
		Logf("hub: snapshot workspace after turn %s: %v", turnID, err)
		return nil
	}
	return diffTurnSnapshots(h.dataDir, ws, turnID, before, after)
}

// diffTurnSnapshots 根据前后哈希集合计算改动文件及统一差异。
func diffTurnSnapshots(dataDir, workspaceDir, turnID string, before, after map[string]string) []Change {
	filesDir := filepath.Join(turnSnapshotsRoot(dataDir), turnID, "files")
	seen := map[string]bool{}
	paths := make([]string, 0, len(before)+len(after))
	for p := range before {
		if !seen[p] {
			seen[p] = true
			paths = append(paths, p)
		}
	}
	for p := range after {
		if !seen[p] {
			seen[p] = true
			paths = append(paths, p)
		}
	}
	sort.Strings(paths)
	changes := make([]Change, 0)
	for _, rel := range paths {
		oldHash, hadOld := before[rel]
		newHash, hasNew := after[rel]
		// 哈希一致说明文件没有变化，直接跳过。
		if hadOld == hasNew && oldHash == newHash {
			continue
		}
		status := "modified"
		if !hadOld {
			status = "added"
		} else if !hasNew {
			status = "deleted"
		}
		// 回合前内容从快照目录读取，回合后内容从当前工作区读取。
		var oldData, newData []byte
		if hadOld {
			oldData, _ = os.ReadFile(filepath.Join(filesDir, filepath.FromSlash(rel)))
		}
		if hasNew {
			newData, _ = os.ReadFile(filepath.Join(workspaceDir, filepath.FromSlash(rel)))
		}
		diff, additions, deletions := buildUnifiedDiff(rel, string(oldData), string(newData), status)
		changes = append(changes, Change{
			Path:      rel,
			Status:    status,
			Additions: additions,
			Deletions: deletions,
			Diff:      diff,
		})
	}
	return changes
}

// copySnapshotFile 将源文件复制到目标路径并保留权限位。
func copySnapshotFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode().Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

// diffOp 表示行级差异中的单个操作，kind 为空格、减号或加号。
type diffOp struct {
	kind  byte
	text  string
	oldNo int
	newNo int
}

// splitDiffLines 将文本拆分为行列表，并去掉结尾换行产生的空行。
func splitDiffLines(s string) []string {
	if s == "" {
		return nil
	}
	lines := strings.Split(s, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// lineDiffOps 使用最长公共子序列计算行级差异操作序列。
func lineDiffOps(oldLines, newLines []string) []diffOp {
	n, m := len(oldLines), len(newLines)
	// 优先裁剪公共前缀与后缀，缩小动态规划规模。
	prefix := 0
	for prefix < n && prefix < m && oldLines[prefix] == newLines[prefix] {
		prefix++
	}
	suffix := 0
	for suffix < n-prefix && suffix < m-prefix && oldLines[n-1-suffix] == newLines[m-1-suffix] {
		suffix++
	}
	a := oldLines[prefix : n-suffix]
	b := newLines[prefix : m-suffix]
	ops := make([]diffOp, 0, len(oldLines)+len(newLines))
	// 先输出公共前缀。
	for i := 0; i < prefix; i++ {
		ops = append(ops, diffOp{kind: ' ', text: oldLines[i]})
	}
	// 中段规模过大时退化为整段删除后整段添加，避免内存占用失控。
	if len(a)*len(b) > 2_000_000 {
		for _, line := range a {
			ops = append(ops, diffOp{kind: '-', text: line})
		}
		for _, line := range b {
			ops = append(ops, diffOp{kind: '+', text: line})
		}
	} else {
		la, lb := len(a), len(b)
		width := lb + 1
		dp := make([]int32, (la+1)*width)
		// 自底向上计算 LCS 长度表。
		for i := la - 1; i >= 0; i-- {
			for j := lb - 1; j >= 0; j-- {
				if a[i] == b[j] {
					dp[i*width+j] = dp[(i+1)*width+j+1] + 1
				} else if dp[(i+1)*width+j] >= dp[i*width+j+1] {
					dp[i*width+j] = dp[(i+1)*width+j]
				} else {
					dp[i*width+j] = dp[i*width+j+1]
				}
			}
		}
		// 回溯 LCS 表生成删除、添加与保留操作。
		i, j := 0, 0
		for i < la && j < lb {
			if a[i] == b[j] {
				ops = append(ops, diffOp{kind: ' ', text: a[i]})
				i++
				j++
			} else if dp[(i+1)*width+j] >= dp[i*width+j+1] {
				ops = append(ops, diffOp{kind: '-', text: a[i]})
				i++
			} else {
				ops = append(ops, diffOp{kind: '+', text: b[j]})
				j++
			}
		}
		// 追加剩余未匹配的行。
		for i < la {
			ops = append(ops, diffOp{kind: '-', text: a[i]})
			i++
		}
		for j < lb {
			ops = append(ops, diffOp{kind: '+', text: b[j]})
			j++
		}
	}
	// 再输出公共后缀。
	for i := n - suffix; i < n; i++ {
		ops = append(ops, diffOp{kind: ' ', text: oldLines[i]})
	}
	// 为每个操作标注新旧行号，用于生成 hunk 范围。
	oldNo, newNo := 1, 1
	for idx := range ops {
		switch ops[idx].kind {
		case ' ':
			ops[idx].oldNo = oldNo
			ops[idx].newNo = newNo
			oldNo++
			newNo++
		case '-':
			ops[idx].oldNo = oldNo
			oldNo++
		case '+':
			ops[idx].newNo = newNo
			newNo++
		}
	}
	return ops
}

// buildUnifiedDiff 生成标准统一差异文本，并返回新增与删除行数。
func buildUnifiedDiff(rel, oldText, newText, status string) (string, int, int) {
	// 含 NUL 字节的文件按二进制处理，只给出提示而不输出乱码内容。
	if strings.ContainsRune(oldText, 0) || strings.ContainsRune(newText, 0) {
		return "Binary files differ\n", 0, 0
	}
	oldLines := splitDiffLines(oldText)
	newLines := splitDiffLines(newText)
	ops := lineDiffOps(oldLines, newLines)
	additions, deletions := 0, 0
	changed := make([]int, 0)
	for idx, op := range ops {
		switch op.kind {
		case '+':
			additions++
			changed = append(changed, idx)
		case '-':
			deletions++
			changed = append(changed, idx)
		}
	}
	var b strings.Builder
	// 按文件状态写入差异头。
	switch status {
	case "added":
		b.WriteString("--- /dev/null\n+++ b/" + rel + "\n")
	case "deleted":
		b.WriteString("--- a/" + rel + "\n+++ /dev/null\n")
	default:
		b.WriteString("--- a/" + rel + "\n+++ b/" + rel + "\n")
	}
	if len(changed) == 0 {
		return b.String(), 0, 0
	}
	const context = 3
	// 将相邻变更合并为 hunk，间隔不超过两倍上下文时保持连续。
	groups := make([][2]int, 0)
	groupStart, groupEnd := changed[0], changed[0]
	for _, idx := range changed[1:] {
		if idx-groupEnd <= 2*context+1 {
			groupEnd = idx
		} else {
			groups = append(groups, [2]int{groupStart, groupEnd})
			groupStart, groupEnd = idx, idx
		}
	}
	groups = append(groups, [2]int{groupStart, groupEnd})
	for _, g := range groups {
		start := g[0] - context
		if start < 0 {
			start = 0
		}
		end := g[1] + 1 + context
		if end > len(ops) {
			end = len(ops)
		}
		// 统计 hunk 之前以及 hunk 内部的新旧行数，生成范围头。
		oldBefore, newBefore := 0, 0
		for _, op := range ops[:start] {
			if op.kind != '+' {
				oldBefore++
			}
			if op.kind != '-' {
				newBefore++
			}
		}
		oldCount, newCount := 0, 0
		for _, op := range ops[start:end] {
			if op.kind != '+' {
				oldCount++
			}
			if op.kind != '-' {
				newCount++
			}
		}
		oldStart := oldBefore + 1
		if oldCount == 0 {
			oldStart = oldBefore
		}
		newStart := newBefore + 1
		if newCount == 0 {
			newStart = newBefore
		}
		b.WriteString("@@ -" + itoa(oldStart) + "," + itoa(oldCount) + " +" + itoa(newStart) + "," + itoa(newCount) + " @@\n")
		for _, op := range ops[start:end] {
			b.WriteByte(op.kind)
			b.WriteString(op.text)
			b.WriteByte('\n')
		}
	}
	return b.String(), additions, deletions
}

// itoa 将非负整数转换为十进制字符串，避免为简单拼接引入额外依赖。
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

// RevertTurnChanges 将指定文件恢复到回合开始前的版本；回合前不存在的文件会被删除。
func (h *Hub) RevertTurnChanges(turnID string, files []string) ([]string, error) {
	if !validTurnID(turnID) {
		return nil, errInvalidTurnID
	}
	snapDir := filepath.Join(turnSnapshotsRoot(h.dataDir), turnID)
	metaBytes, err := os.ReadFile(filepath.Join(snapDir, "meta.json"))
	if err != nil {
		return nil, errTurnSnapshotNotFound
	}
	var meta turnSnapshotMeta
	if err := json.Unmarshal(metaBytes, &meta); err != nil {
		return nil, errTurnSnapshotNotFound
	}
	ws := h.WorkspaceDir()
	// 未显式传文件列表时回退该回合全部改动文件。
	targets := files
	if len(targets) == 0 {
		targets = make([]string, 0, len(meta.Files))
		for p := range meta.Files {
			targets = append(targets, p)
		}
		// 同时补充回合中新增的文件，确保整体回退能清理新增内容。
		if after, err := snapshotWorkspaceFiles(ws, h.dataDir); err == nil {
			for p := range after {
				if _, existed := meta.Files[p]; !existed {
					targets = append(targets, p)
				}
			}
		}
		sort.Strings(targets)
	}
	reverted := make([]string, 0, len(targets))
	for _, raw := range targets {
		rel, ok := cleanSnapshotRelPath(raw)
		if !ok {
			return reverted, errInvalidSnapshotPath
		}
		dst := filepath.Join(ws, filepath.FromSlash(rel))
		if _, existed := meta.Files[rel]; existed {
			src := filepath.Join(snapDir, "files", filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				return reverted, err
			}
			if err := copySnapshotFile(src, dst); err != nil {
				return reverted, err
			}
		} else {
			// 回合前不存在说明是新增文件，回退时直接移除。
			if err := os.Remove(dst); err != nil && !os.IsNotExist(err) {
				return reverted, err
			}
		}
		reverted = append(reverted, rel)
	}
	return reverted, nil
}

// HandleChangesRevert 提供 POST /api/changes/revert，按回合与文件列表回退工作区改动。
func (h *Hub) HandleChangesRevert(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeTurnChangeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	var req struct {
		TurnID string   `json:"turnId"`
		Files  []string `json:"files"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeTurnChangeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json"})
		return
	}
	if strings.TrimSpace(req.TurnID) == "" {
		writeTurnChangeJSON(w, http.StatusBadRequest, map[string]any{"error": "missing turnId"})
		return
	}
	reverted, err := h.RevertTurnChanges(req.TurnID, req.Files)
	switch {
	case err == nil:
		writeTurnChangeJSON(w, http.StatusOK, map[string]any{"ok": true, "turnId": req.TurnID, "reverted": reverted})
	case errors.Is(err, errTurnSnapshotNotFound):
		writeTurnChangeJSON(w, http.StatusNotFound, map[string]any{"error": err.Error()})
	case errors.Is(err, errInvalidSnapshotPath), errors.Is(err, errInvalidTurnID):
		writeTurnChangeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
	default:
		writeTurnChangeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
	}
}

// writeTurnChangeJSON 统一输出 JSON 响应并禁用缓存。
func writeTurnChangeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
