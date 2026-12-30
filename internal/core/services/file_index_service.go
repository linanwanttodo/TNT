// 文件索引服务：按 git 仓库/普通目录的深度限制遍历可索引文件，
// 自动索引超过 1 秒即标记 directory-too-large；支持文件名模糊筛选。
//
// 来源：core/services/FileIndexService.ts
package services

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

// FileItem 是索引里的一个文件。
type FileItem struct {
	Path        string `json:"path"`
	DisplayName string `json:"displayName"`
	Positions   []int  `json:"positions,omitempty"`
}

// FileIndexServiceState 是文件索引状态。
type FileIndexServiceState struct {
	Files      []FileItem `json:"files"`
	IsIndexing bool       `json:"isIndexing"`
	Error      *string    `json:"error"`
}

// FileIndexService 管理文件索引。
type FileIndexService struct {
	BaseService[FileIndexServiceState]
}

// NewFileIndexService 创建文件索引服务。
func NewFileIndexService() *FileIndexService {
	service := &FileIndexService{}
	service.InitBase("FileIndexService", FileIndexServiceState{Files: []FileItem{}, IsIndexing: false, Error: nil})
	return service
}

var supportedFileExtensions = map[string]struct{}{
	"ts": {}, "tsx": {}, "js": {}, "jsx": {}, "py": {}, "java": {}, "cpp": {}, "c": {},
	"h": {}, "hpp": {}, "cs": {}, "go": {}, "rs": {}, "rb": {}, "php": {}, "swift": {},
	"kt": {}, "scala": {}, "md": {}, "json": {}, "yaml": {}, "yml": {}, "xml": {},
	"html": {}, "css": {}, "scss": {}, "sass": {}, "less": {}, "sql": {}, "sh": {},
	"dockerfile": {}, "makefile": {}, "cmake": {}, "gradle": {}, "toml": {}, "ini": {},
	"env": {}, "txt": {}, "log": {},
}

func shouldIncludeFile(filePath string) bool {
	name := strings.ToLower(filepath.Base(filePath))
	ext := ""
	if dot := strings.LastIndex(name, "."); dot >= 0 {
		ext = name[dot+1:]
	}
	if ext != "" {
		if _, ok := supportedFileExtensions[ext]; ok {
			return true
		}
	}
	if strings.HasPrefix(name, "readme") || strings.HasPrefix(name, "license") || strings.HasPrefix(name, "changelog") ||
		name == "package.json" || name == "cargo.toml" || name == "pyproject.toml" ||
		name == "composer.json" || name == "gemfile" || name == ".gitignore" || strings.HasPrefix(name, ".env") {
		return true
	}
	return false
}

var ignoredDirectoryNames = func() map[string]struct{} {
	result := map[string]struct{}{}
	for _, pattern := range utils.FileIgnorePatterns {
		if strings.HasPrefix(pattern, "**/") && strings.HasSuffix(pattern, "/**") {
			result[strings.TrimSuffix(strings.TrimPrefix(pattern, "**/"), "/**")] = struct{}{}
		}
	}
	return result
}()

// Initialize 执行一次全量索引。
func (s *FileIndexService) Initialize() FileIndexServiceState {
	s.performFullIndex(false)
	return s.GetState()
}

// Cleanup 无需清理（没有文件监听或订阅）。
func (s *FileIndexService) Cleanup() {}

// GetState 返回当前状态副本。
func (s *FileIndexService) GetState() FileIndexServiceState {
	state := s.CurrentState()
	state.Files = append([]FileItem{}, state.Files...)
	return state
}

func (s *FileIndexService) setIndexState(files []FileItem, isIndexing bool, errorMessage *string) {
	current := s.CurrentState()
	next := FileIndexServiceState{Files: files, IsIndexing: isIndexing, Error: errorMessage}
	if files == nil {
		next.Files = current.Files
	}
	if isIndexing {
		next.Files = current.Files
	}
	next.IsIndexing = isIndexing
	s.SetCurrentState(next)
}

func (s *FileIndexService) performFullIndex(bypassTimeout bool) {
	s.setIndexState(s.CurrentState().Files, true, nil)
	cwd, err := os.Getwd()
	if err != nil {
		message := err.Error()
		s.setIndexState([]FileItem{}, false, &message)
		return
	}
	maxDepth := 3
	if utils.IsGitRepo() {
		maxDepth = 10
	}
	util.GetLogger().Debug("Starting file index in directory: " + cwd)

	results := make(chan []string, 1)
	go func() {
		results <- s.collectFiles(cwd, maxDepth)
	}()

	var allFiles []string
	if bypassTimeout {
		allFiles = <-results
	} else {
		select {
		case allFiles = <-results:
		case <-time.After(time.Second):
			tooLarge := "directory-too-large"
			s.setIndexState([]FileItem{}, false, &tooLarge)
			return
		}
	}
	fileItems := make([]FileItem, 0, len(allFiles))
	for _, path := range allFiles {
		fileItems = append(fileItems, FileItem{Path: path, DisplayName: path})
	}
	s.setIndexState(fileItems, false, nil)
	util.GetLogger().Debug("Indexed " + itoa(len(fileItems)) + " files")
}

func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	negative := value < 0
	if negative {
		value = -value
	}
	digits := []byte{}
	for value > 0 {
		digits = append([]byte{byte('0' + value%10)}, digits...)
		value /= 10
	}
	if negative {
		return "-" + string(digits)
	}
	return string(digits)
}

// collectFiles 按最大深度遍历并返回相对路径（正斜杠）。
func (s *FileIndexService) collectFiles(root string, maxDepth int) []string {
	files := []string{}
	var walk func(dir string, depth int)
	walk = func(dir string, depth int) {
		if depth > maxDepth {
			return
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, entry := range entries {
			name := entry.Name()
			full := filepath.Join(dir, name)
			if entry.IsDir() {
				if _, skip := ignoredDirectoryNames[name]; skip {
					continue
				}
				walk(full, depth+1)
				continue
			}
			rel, err := filepath.Rel(root, full)
			if err != nil {
				continue
			}
			relative := filepath.ToSlash(rel)
			if shouldIncludeFile(relative) {
				files = append(files, relative)
			}
		}
	}
	walk(root, 0)
	sort.Strings(files)
	return files
}

// RefreshIndex 重新执行全量索引。
func (s *FileIndexService) RefreshIndex(bypassTimeout bool) {
	s.performFullIndex(bypassTimeout)
}

// GetFiles 返回索引文件列表。
func (s *FileIndexService) GetFiles() []FileItem {
	return s.GetState().Files
}

// IsIndexing 返回是否索引中。
func (s *FileIndexService) IsIndexing() bool { return s.CurrentState().IsIndexing }

// GetError 返回索引错误。
func (s *FileIndexService) GetError() *string { return s.CurrentState().Error }

// FilterFiles 按过滤文本筛选文件；空串按文件名排序。
func (s *FileIndexService) FilterFiles(filterText string, limit int) []FileItem {
	files := s.GetFiles()
	if limit <= 0 {
		limit = 10
	}
	if filterText == "" {
		sorted := append([]FileItem{}, files...)
		sort.SliceStable(sorted, func(i, j int) bool {
			aName := filepath.Base(sorted[i].Path)
			bName := filepath.Base(sorted[j].Path)
			return strings.ToLower(aName) < strings.ToLower(bName)
		})
		if len(sorted) > limit {
			sorted = sorted[:limit]
		}
		return sorted
	}
	type scored struct {
		item  FileItem
		score int
	}
	matches := []scored{}
	needle := strings.ToLower(filterText)
	for _, item := range files {
		haystack := strings.ToLower(item.Path)
		positions, score, ok := fuzzyMatch(haystack, needle)
		if !ok {
			continue
		}
		copied := item
		copied.Positions = positions
		matches = append(matches, scored{item: copied, score: score})
	}
	sort.SliceStable(matches, func(i, j int) bool {
		if matches[i].score != matches[j].score {
			return matches[i].score < matches[j].score
		}
		return matches[i].item.Path < matches[j].item.Path
	})
	result := make([]FileItem, 0, limit)
	for index, match := range matches {
		if index >= limit {
			break
		}
		result = append(result, match.item)
	}
	return result
}

// fuzzyMatch 是线性子序列匹配，连续与靠前命中得分更优。
func fuzzyMatch(haystack, needle string) ([]int, int, bool) {
	if needle == "" {
		return nil, 0, true
	}
	positions := make([]int, 0, len(needle))
	score := 0
	hi := 0
	lastMatch := -2
	for ni := 0; ni < len(needle); ni++ {
		ch := needle[ni]
		found := -1
		for hi < len(haystack) {
			if haystack[hi] == ch {
				found = hi
				break
			}
			hi++
		}
		if found == -1 {
			return nil, 0, false
		}
		positions = append(positions, found)
		if found == lastMatch+1 {
			score -= 2
		}
		score += found
		lastMatch = found
		hi = found + 1
	}
	return positions, score, true
}
