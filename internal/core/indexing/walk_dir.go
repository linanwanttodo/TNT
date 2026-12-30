// 目录遍历：带缓存与多层 .gitignore/.tntignore 规则过滤的深度优先遍历。
// 来源：core/indexing/walkDir.ts
package indexing

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// WalkerOptions 是遍历选项；Include 取 "dirs" | "files" | "both"。
type WalkerOptions struct {
	Include                 string
	ReturnRelativeUrisPaths bool
	Source                  string
	OverrideDefaultIgnores  *Ignore
	Recursive               *bool
}

const (
	listDirCacheTime    = 30 * time.Second
	ignoreFileCacheTime = 30 * time.Second
)

type dirListCacheEntry struct {
	time    time.Time
	entries [][2]any
}

type dirIgnoreCacheEntry struct {
	time   time.Time
	ignore *Ignore
}

// WalkDirCache 缓存目录列表与解析后的忽略上下文，Invaldiate 清空。
type WalkDirCache struct {
	mu             sync.Mutex
	dirListCache   map[string]dirListCacheEntry
	dirIgnoreCache map[string]dirIgnoreCacheEntry
}

// NewWalkDirCache 创建空缓存。
func NewWalkDirCache() *WalkDirCache {
	return &WalkDirCache{
		dirListCache:   map[string]dirListCacheEntry{},
		dirIgnoreCache: map[string]dirIgnoreCacheEntry{},
	}
}

// Invalidate 清空全部缓存。
func (c *WalkDirCache) Invalidate() {
	c.mu.Lock()
	c.dirListCache = map[string]dirListCacheEntry{}
	c.dirIgnoreCache = map[string]dirIgnoreCacheEntry{}
	c.mu.Unlock()
}

func (c *WalkDirCache) getListDir(uri string) ([][2]any, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.dirListCache[uri]
	if !ok || !entry.time.After(time.Now().Add(-listDirCacheTime)) {
		return nil, false
	}
	return entry.entries, true
}

func (c *WalkDirCache) setListDir(uri string, entries [][2]any) {
	c.mu.Lock()
	c.dirListCache[uri] = dirListCacheEntry{time: time.Now(), entries: entries}
	c.mu.Unlock()
}

func (c *WalkDirCache) getIgnore(uri string) (*Ignore, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.dirIgnoreCache[uri]
	if !ok || !entry.time.After(time.Now().Add(-ignoreFileCacheTime)) {
		return nil, false
	}
	return entry.ignore, true
}

func (c *WalkDirCache) setIgnore(uri string, ig *Ignore) {
	c.mu.Lock()
	c.dirIgnoreCache[uri] = dirIgnoreCacheEntry{time: time.Now(), ignore: ig}
	c.mu.Unlock()
}

// WalkDirCacheInstance 是全局缓存单例。
var WalkDirCacheInstance = NewWalkDirCache()

type walkableEntry struct {
	name            string
	relativeURIPath string
	uri             string
	fileType        core.FileType
}

type ignoreContext struct {
	ignore  *Ignore
	dirname string
}

type walkContext struct {
	entry          walkableEntry
	ignoreContexts []ignoreContext
}

func resolveWalkerOptions(overrides *WalkerOptions) WalkerOptions {
	options := WalkerOptions{
		Include:   "files",
		Recursive: boolPtr(true),
	}
	if overrides != nil {
		if overrides.Include != "" {
			options.Include = overrides.Include
		}
		options.ReturnRelativeUrisPaths = overrides.ReturnRelativeUrisPaths
		options.Source = overrides.Source
		options.OverrideDefaultIgnores = overrides.OverrideDefaultIgnores
		if overrides.Recursive != nil {
			options.Recursive = overrides.Recursive
		}
	}
	return options
}

func boolPtr(v bool) *bool { return &v }

func entryFileType(entry [2]any) core.FileType {
	if len(entry) < 2 {
		return core.FileTypeUnkown
	}
	switch v := entry[1].(type) {
	case core.FileType:
		return v
	case int:
		return core.FileType(v)
	case int64:
		return core.FileType(v)
	case float64:
		return core.FileType(int(v))
	}
	return core.FileTypeUnkown
}

func entryName(entry [2]any) string {
	name, _ := entry[0].(string)
	return name
}

func walkEntries(ctx context.Context, uri string, ide core.IDE, opts *WalkerOptions) ([]string, error) {
	options := resolveWalkerOptions(opts)
	defaultBase := options.OverrideDefaultIgnores
	if defaultBase == nil {
		defaultBase = DefaultIgnoreFileAndDir
	}
	defaultAndGlobalIgnores := NewIgnore().AddIgnore(defaultBase).Add(GetGlobalTntIgArray())

	root := walkContext{
		entry: walkableEntry{uri: uri, fileType: core.FileTypeDirectory},
	}
	stack := []walkContext{root}
	results := []string{}

	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]

		entries, ok := WalkDirCacheInstance.getListDir(cur.entry.uri)
		if !ok {
			var err error
			entries, err = ide.ListDir(ctx, cur.entry.uri)
			if err != nil {
				util.Logger.Error(err)
				entries = [][2]any{}
			}
			WalkDirCacheInstance.setListDir(cur.entry.uri, entries)
		}

		newIgnore, cached := WalkDirCacheInstance.getIgnore(cur.entry.uri)
		if !cached {
			newIgnore = getIgnoreContext(ctx, cur.entry.uri, entries, ide, defaultAndGlobalIgnores)
			WalkDirCacheInstance.setIgnore(cur.entry.uri, newIgnore)
		}

		ignoreContexts := append(append([]ignoreContext{}, cur.ignoreContexts...), ignoreContext{
			ignore:  newIgnore,
			dirname: cur.entry.relativeURIPath,
		})

		for _, entry := range entries {
			fileType := entryFileType(entry)
			if fileType == core.FileTypeSymbolicLink {
				// 符号链接可能指向仓库外，直接跳过。
				continue
			}
			name := entryName(entry)
			relative := cur.entry.relativeURIPath
			if relative != "" {
				relative += "/"
			}
			relative += name
			walkable := walkableEntry{
				name:            name,
				relativeURIPath: relative,
				uri:             util.JoinPathsToURI(cur.entry.uri, name),
				fileType:        fileType,
			}
			relPath := walkable.relativeURIPath
			if fileType == core.FileTypeDirectory {
				relPath = relPath + "/"
			} else if options.Include == "dirs" {
				continue
			}

			shouldIgnore := false
			for _, ig := range ignoreContexts {
				if shouldIgnore {
					continue
				}
				prefixLength := 0
				if ig.dirname != "" {
					prefixLength = len(ig.dirname) + 1
				}
				matchPath := relPath
				if prefixLength <= len(matchPath) {
					matchPath = matchPath[prefixLength:]
				}
				if ig.ignore.Ignores(matchPath) {
					shouldIgnore = true
				}
			}
			if shouldIgnore {
				continue
			}

			if fileType == core.FileTypeDirectory {
				recursive := options.Recursive == nil || *options.Recursive
				if recursive {
					stack = append(stack, walkContext{entry: walkable, ignoreContexts: ignoreContexts})
				}
				if options.Include != "files" {
					trailingSlash := ""
					if options.Include != "dirs" {
						trailingSlash = "/"
					}
					if options.ReturnRelativeUrisPaths {
						results = append(results, walkable.relativeURIPath+trailingSlash)
					} else {
						results = append(results, walkable.uri+trailingSlash)
					}
				}
			} else if options.Include != "dirs" {
				if options.ReturnRelativeUrisPaths {
					results = append(results, walkable.relativeURIPath)
				} else {
					results = append(results, walkable.uri)
				}
			}
		}
	}
	return results, nil
}

// WalkDirAsync 以迭代函数形式产出遍历结果（顺序与 TS 生成器一致）。
func WalkDirAsync(ctx context.Context, uri string, ide core.IDE, options *WalkerOptions) func(yield func(string) bool) {
	return func(yield func(string) bool) {
		results, err := walkEntries(ctx, uri, ide, options)
		if err != nil {
			return
		}
		for _, item := range results {
			if !yield(item) {
				return
			}
		}
	}
}

// WalkDir 返回遍历到的 URI（或相对路径）列表。
func WalkDir(ctx context.Context, uri string, ide core.IDE, options *WalkerOptions) ([]string, error) {
	return walkEntries(ctx, uri, ide, options)
}

// WalkDirs 遍历所有工作区目录并合并结果；dirs 非空时以其为准。
func WalkDirs(ctx context.Context, ide core.IDE, options *WalkerOptions, dirs ...string) ([]string, error) {
	workspaceDirs := dirs
	if len(workspaceDirs) == 0 {
		var err error
		workspaceDirs, err = ide.GetWorkspaceDirs(ctx)
		if err != nil {
			return nil, err
		}
	}
	results := []string{}
	for _, dir := range workspaceDirs {
		items, err := WalkDir(ctx, dir, ide, options)
		if err != nil {
			return nil, err
		}
		results = append(results, items...)
	}
	return results, nil
}

// GetIgnoreContext 读取当前目录下的 .gitignore 与 .tntignore 并组合忽略规则。
func GetIgnoreContext(ctx context.Context, currentDir string, currentDirEntries [][2]any, ide core.IDE, defaultAndGlobalIgnores *Ignore) *Ignore {
	return getIgnoreContext(ctx, currentDir, currentDirEntries, ide, defaultAndGlobalIgnores)
}

func getIgnoreContext(ctx context.Context, currentDir string, currentDirEntries [][2]any, ide core.IDE, defaultAndGlobalIgnores *Ignore) *Ignore {
	dirFiles := map[string]bool{}
	for _, entry := range currentDirEntries {
		if entryFileType(entry) == core.FileTypeFile {
			dirFiles[entryName(entry)] = true
		}
	}

	gitPatterns := []string{}
	if dirFiles[".gitignore"] {
		if contents, err := ide.ReadFile(ctx, joinSlash(currentDir, ".gitignore")); err == nil {
			gitPatterns = GitIgArrayFromFile(contents)
		}
	}
	tntPatterns := []string{}
	if dirFiles[".tntignore"] {
		if contents, err := ide.ReadFile(ctx, joinSlash(currentDir, ".tntignore")); err == nil {
			tntPatterns = GitIgArrayFromFile(contents)
		}
	}
	if len(gitPatterns) == 0 && len(tntPatterns) == 0 {
		return defaultAndGlobalIgnores
	}

	// 优先级：.gitignore → 默认+全局 → 本地 .tntignore（后者覆盖前者）。
	return NewIgnore().Add(gitPatterns).AddIgnore(defaultAndGlobalIgnores).Add(tntPatterns)
}

func joinSlash(dir, name string) string {
	return strings.TrimSuffix(dir, "/") + "/" + name
}
