// 仅本地的预构建工作区地图：构建时遍历目录树而不是让模型探索，
// 主代理一上来就知道仓库的形状。地图会缓存，只在文件清单变化时重建；
// 无网络、无远端代码索引。
//
// 来源：extensions/cli/src/agent/repoMap.ts
package agent

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/storage"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// 从不描述项目自身形状的目录。
var skippedDirs = map[string]struct{}{
	".git":         {},
	"node_modules": {},
	"dist":         {},
	"build":        {},
	"coverage":     {},
	".next":        {},
	".cache":       {},
	".turbo":       {},
	"vendor":       {},
	"__pycache__":  {},
	".venv":        {},
}

// 告诉读者从哪里入手的文件。
var entryFiles = []string{
	"README.md",
	"AGENTS.md",
	"package.json",
	"go.mod",
	"Cargo.toml",
	"pyproject.toml",
	"Makefile",
	"Dockerfile",
}

const (
	repoMapMaxDepth       = 2
	repoMapMaxEntries     = 4000
	repoMapMaxDirsListed  = 12
	repoMapMaxFilesPerDir = 6
)

// RepoMapEntry 是清单里的一个文件。
type RepoMapEntry struct {
	Path    string `json:"path"`
	Size    int64  `json:"size"`
	MtimeMs int64  `json:"mtimeMs"`
}

// stateDirInside 返回落在 root 内的状态目录；目录遍历不能把自己的缓存也清单化，
// 否则每次重建指纹都会变。
func stateDirInside(root string) string {
	state, err := filepath.Abs(util.Env.ContinueHome())
	if err != nil {
		return ""
	}
	if state != root && strings.HasPrefix(state, root+string(filepath.Separator)) {
		return state
	}
	return ""
}

// InventoryWorkspace 返回有界深度的目录清单，排序保证同一棵树总是哈希一致。
func InventoryWorkspace(root string) []RepoMapEntry {
	entries := []RepoMapEntry{}
	excludedDir := stateDirInside(root)
	var walk func(dir string, depth int)
	walk = func(dir string, depth int) {
		if depth > repoMapMaxDepth || len(entries) >= repoMapMaxEntries {
			return
		}
		dirEntries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		names := make([]string, len(dirEntries))
		for i, entry := range dirEntries {
			names[i] = entry.Name()
		}
		sort.Strings(names)
		for _, name := range names {
			if _, skipped := skippedDirs[name]; skipped || strings.HasPrefix(name, ".cache-") {
				continue
			}
			full := filepath.Join(dir, name)
			if full == excludedDir {
				continue
			}
			stat, err := os.Stat(full)
			if err != nil {
				continue
			}
			if stat.IsDir() {
				walk(full, depth+1)
			} else if stat.Mode().IsRegular() {
				relative, err := filepath.Rel(root, full)
				if err != nil {
					continue
				}
				entries = append(entries, RepoMapEntry{
					Path:    filepath.ToSlash(relative),
					Size:    stat.Size(),
					MtimeMs: stat.ModTime().UnixMilli(),
				})
				if len(entries) >= repoMapMaxEntries {
					return
				}
			}
		}
	}
	walk(root, 0)
	return entries
}

// InventoryFingerprint 只在文件新增、删除或被触碰时变化；只看大小会漏掉编辑。
func InventoryFingerprint(entries []RepoMapEntry) string {
	hash := sha256.New()
	for _, entry := range entries {
		hash.Write([]byte(entry.Path))
		hash.Write([]byte("|"))
		hash.Write([]byte(itoa64(entry.Size)))
		hash.Write([]byte("|"))
		hash.Write([]byte(itoa64(entry.MtimeMs)))
		hash.Write([]byte("\n"))
	}
	return hex.EncodeToString(hash.Sum(nil))[:16]
}

func itoa64(value int64) string {
	if value == 0 {
		return "0"
	}
	negative := value < 0
	if negative {
		value = -value
	}
	digits := [20]byte{}
	position := len(digits)
	for value > 0 {
		position--
		digits[position] = byte('0' + value%10)
		value /= 10
	}
	if negative {
		position--
		digits[position] = '-'
	}
	return string(digits[position:])
}

// RenderRepoMap 返回模型读取的紧凑文本：只有路径，没有文件内容或秘密。
func RenderRepoMap(root string, entries []RepoMapEntry) string {
	lines := []string{
		"Workspace: " + root + " (" + itoa(len(entries)) + " files inventoried, depth <= " + itoa(repoMapMaxDepth) + ")",
	}
	present := []string{}
	for _, name := range entryFiles {
		for _, entry := range entries {
			if entry.Path == name {
				present = append(present, name)
				break
			}
		}
	}
	if len(present) > 0 {
		lines = append(lines, "Entry points: "+strings.Join(present, ", "))
	}
	byDir := map[string][]string{}
	for _, entry := range entries {
		dir := path.Dir(entry.Path)
		byDir[dir] = append(byDir[dir], path.Base(entry.Path))
	}
	dirs := make([]string, 0, len(byDir))
	for dir := range byDir {
		dirs = append(dirs, dir)
	}
	sort.Strings(dirs)
	listedDirs := dirs
	if len(listedDirs) > repoMapMaxDirsListed {
		listedDirs = listedDirs[:repoMapMaxDirsListed]
	}
	for _, dir := range listedDirs {
		files := append([]string{}, byDir[dir]...)
		sort.Strings(files)
		listed := files
		if len(listed) > repoMapMaxFilesPerDir {
			listed = listed[:repoMapMaxFilesPerDir]
		}
		suffix := ""
		if len(files) > len(listed) {
			suffix = ", ..."
		}
		label := dir
		if dir != "." {
			label = dir + "/"
		}
		lines = append(lines, label+" "+itoa(len(files))+" files: "+strings.Join(listed, ", ")+suffix)
	}
	if len(dirs) > repoMapMaxDirsListed {
		lines = append(lines, "(+ "+itoa(len(dirs)-repoMapMaxDirsListed)+" more directories)")
	}
	lines = append(lines, "Paths are relative to the workspace root.")
	return strings.Join(lines, "\n")
}

// cachedMap 是落盘的仓库地图缓存。
type cachedMap struct {
	Version     int    `json:"version"`
	Fingerprint string `json:"fingerprint"`
	Map         string `json:"map"`
}

func cacheFileFor(root string) string {
	sum := sha256.Sum256([]byte(root))
	key := hex.EncodeToString(sum[:])[:16]
	return filepath.Join(storage.StorageRepoMapDir(util.Env.ContinueHome(), false), key+".json")
}

func readCache(file string) *cachedMap {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	var parsed cachedMap
	if err := json.Unmarshal(data, &parsed); err != nil {
		return nil
	}
	if parsed.Version != 1 {
		return nil
	}
	return &parsed
}

// RepoMapResult 是地图构建结果。
type RepoMapResult struct {
	Map         string
	Fingerprint string
	Rebuilt     bool
}

// LocalRepoMap 返回 root 的地图，只有清单变化时才重建；冷缓存只需一次目录遍历。
func LocalRepoMap(root string) RepoMapResult {
	absolute, err := filepath.Abs(root)
	if err != nil {
		absolute = root
	}
	entries := InventoryWorkspace(absolute)
	fingerprint := InventoryFingerprint(entries)
	file := cacheFileFor(absolute)
	legacyFile := filepath.Join(storage.StorageRepoMapDir(util.Env.ContinueHome(), true), filepath.Base(file))
	cached := readCache(file)
	if cached == nil && legacyFile != file {
		cached = readCache(legacyFile)
	}
	if cached != nil && cached.Fingerprint == fingerprint {
		return RepoMapResult{Map: cached.Map, Fingerprint: fingerprint, Rebuilt: false}
	}
	rendered := RenderRepoMap(absolute, entries)
	encoded, err := json.Marshal(cachedMap{Version: 1, Fingerprint: fingerprint, Map: rendered})
	if err == nil {
		if mkdirErr := os.MkdirAll(filepath.Dir(file), 0o755); mkdirErr == nil {
			// 只读 home 仍然拿到本轮地图；只是丢掉持久化。
			_ = os.WriteFile(file, encoded, 0o600)
		}
	}
	return RepoMapResult{Map: rendered, Fingerprint: fingerprint, Rebuilt: true}
}

// ForgetRepoMap 清除 root 的缓存地图，让测试从冷缓存开始。
func ForgetRepoMap(root string) {
	absolute, err := filepath.Abs(root)
	if err != nil {
		absolute = root
	}
	_ = os.Remove(cacheFileFor(absolute))
}

// IsLargeWorkspace 报告工作区是否大到探索本身会花掉真实 token。
func IsLargeWorkspace(root string) bool {
	absolute, err := filepath.Abs(root)
	if err != nil {
		absolute = root
	}
	return len(InventoryWorkspace(absolute)) >= 200
}
