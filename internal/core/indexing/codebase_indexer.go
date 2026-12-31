// 代码库索引协调器：按配置构建索引器、遍历目录、分批规划与执行索引更新，并做磁盘预算/维护治理。
//
// 来源：core/indexing/CodebaseIndexer.ts
package indexing

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/llm"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// ---------------------------------------------------------------------------
// chunk 包调用本包内部辅助的最小导出包装（避免复制事务上下文处理）
// ---------------------------------------------------------------------------

// ExecInCtx 在事务上下文中执行写语句。
func ExecInCtx(ctx context.Context, db *sql.DB, query string, args ...any) (sql.Result, error) {
	return execInCtx(ctx, db, query, args...)
}

// QueryInCtx 在事务上下文中执行查询。
func QueryInCtx(ctx context.Context, db *sql.DB, query string, args ...any) (*sql.Rows, error) {
	return queryInCtx(ctx, db, query, args...)
}

// QueryRowInCtx 在事务上下文中查询单行。
func QueryRowInCtx(ctx context.Context, db *sql.DB, query string, args ...any) *sql.Row {
	return queryRowInCtx(ctx, db, query, args...)
}

// RunUpdate 把索引器的同步更新逻辑包成进度通道；错误以 status=error 的更新回报。
func RunUpdate(ctx context.Context, fn func(ctx context.Context, emit func(core.IndexingProgressUpdate)) error) <-chan core.IndexingProgressUpdate {
	ch := make(chan core.IndexingProgressUpdate, 16)
	go func() {
		defer close(ch)
		err := fn(ctx, func(update core.IndexingProgressUpdate) {
			select {
			case ch <- update:
			case <-ctx.Done():
			}
		})
		if err != nil {
			ch <- core.IndexingProgressUpdate{Progress: 0, Desc: err.Error(), Status: "error"}
		}
	}()
	return ch
}

// PlaceholdersFor 生成 n 个 `?` 用逗号连接的占位符。
func PlaceholdersFor(n int) string {
	if n <= 0 {
		return ""
	}
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}

func makeRepeatWithSeparator(n int, item, sep string) []string {
	out := make([]string, n)
	for i := range out {
		if i > 0 {
			out[i] = sep + item
		} else {
			out[i] = item
		}
	}
	return out
}

func selectIntIDs(ctx context.Context, db *sql.DB, query string, args ...any) ([]int64, error) {
	rows, err := queryInCtx(ctx, db, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func anySlice(ids []int64) []any {
	out := make([]any, len(ids))
	for i, id := range ids {
		out[i] = id
	}
	return out
}

// ---------------------------------------------------------------------------
// 索引器工厂与外部依赖钩子
// ---------------------------------------------------------------------------

// NewChunkIndexFactory 由 chunk 包注册，用于打破 indexing ↔ chunk 的循环导入。
//
// shortcut: core/indexing/CodebaseIndexer 需要构造 chunk.ChunkCodebaseIndex，但 chunk 包依赖本包类型；
// 这里用注册钩子解耦，运行时需有包导入 chunk（如 cmd 或 wiring 里 blank import），否则不构建分块索引。
var newChunkIndexFactory func(readFile func(string) (string, error), maxChunkSize int) CodebaseIndex

// RegisterChunkIndexFactory 注册分块索引器工厂（由 chunk 包 init 调用）。
func RegisterChunkIndexFactory(factory func(readFile func(string) (string, error), maxChunkSize int) CodebaseIndex) {
	newChunkIndexFactory = factory
}

// chunk 包提供的分块函数钩子，同样用于打破 indexing ↔ chunk 的循环导入。
var (
	chunkDocumentHook func(ctx context.Context, filepath, contents string, maxChunkSize int, digest string) []core.Chunk
	shouldChunkHook   func(fileUri, contents string) bool
	basicChunkerHook  func(contents string, maxChunkSize int) []core.ChunkWithoutID
)

// RegisterChunkHelpers 注册分块函数钩子（由 chunk 包 init 调用）。
func RegisterChunkHelpers(
	chunkDocument func(ctx context.Context, filepath, contents string, maxChunkSize int, digest string) []core.Chunk,
	shouldChunk func(fileUri, contents string) bool,
	basicChunker func(contents string, maxChunkSize int) []core.ChunkWithoutID,
) {
	chunkDocumentHook = chunkDocument
	shouldChunkHook = shouldChunk
	basicChunkerHook = basicChunker
}

// IndexerMessenger 是协调器向宿主回报进度/请求的最小接口。
type IndexerMessenger interface {
	Request(method string, data any) (any, error)
	Send(method string, data any)
}

// PauseToken 是可暂停索引流程的令牌。
type PauseToken struct {
	mu     sync.Mutex
	paused bool
}

// NewPauseToken 创建暂停令牌。
func NewPauseToken(paused bool) *PauseToken {
	return &PauseToken{paused: paused}
}

// SetPaused 设置暂停状态。
func (p *PauseToken) SetPaused(value bool) {
	p.mu.Lock()
	p.paused = value
	p.mu.Unlock()
}

// Paused 返回是否暂停。
func (p *PauseToken) Paused() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.paused
}

// DEFAULT_MAX_EMBEDDING_CHUNK_SIZE 是无向量模型时全文检索的分块大小。
const DefaultMaxEmbeddingChunkSize = 500

const indexBudgetCheckIntervalMs = 2000

// IndexBudgetStatus 是索引目录磁盘占用状态。
type IndexBudgetStatus struct {
	Over       bool
	TotalBytes int64
	MaxBytes   int64
	CheckedAt  int64
}

// CodebaseIndexer 是代码库索引协调器。
type CodebaseIndexer struct {
	FilesPerBatch int

	configHandler *config.ConfigHandler
	ide           core.IDE
	messenger     IndexerMessenger

	config      *core.TntConfig
	configMu    sync.Mutex
	initPromise chan struct{}

	indexingCancellationController *editAbortController
	codebaseRefreshInFlight        bool
	stateMu                        sync.Mutex
	codebaseIndexingState          core.IndexingProgressUpdate
	pauseToken                     *PauseToken
	builtIndexes                   []CodebaseIndex

	errorsRegexesToClearIndexesOn []*regexp.Regexp

	budgetStatus *IndexBudgetStatus
	budgetMu     sync.Mutex

	refreshMu  sync.Mutex
	refreshing bool
	// refreshRunMu 串行化完整刷新：新构建等旧构建收尾，不能在中途取消正在被调用方等待的构建。
	refreshRunMu sync.Mutex
}

// editAbortController 是本包使用的最小取消控制器（避免依赖 edit 包）。
type editAbortController struct {
	ctx    context.Context
	cancel context.CancelFunc
}

func newAbortController() *editAbortController {
	ctx, cancel := context.WithCancel(context.Background())
	return &editAbortController{ctx: ctx, cancel: cancel}
}

func (c *editAbortController) Abort()                  { c.cancel() }
func (c *editAbortController) Signal() context.Context { return c.ctx }

// NewCodebaseIndexer 创建协调器并异步初始化配置监听。
func NewCodebaseIndexer(
	configHandler *config.ConfigHandler,
	ide core.IDE,
	messenger IndexerMessenger,
	initialPaused bool,
) *CodebaseIndexer {
	idx := &CodebaseIndexer{
		FilesPerBatch:         200,
		configHandler:         configHandler,
		ide:                   ide,
		messenger:             messenger,
		codebaseIndexingState: core.IndexingProgressUpdate{Status: "loading", Desc: "loading", Progress: 0},
		pauseToken:            NewPauseToken(initialPaused),
		initPromise:           make(chan struct{}),
		errorsRegexesToClearIndexesOn: compileErrorRegexes([]string{
			`Invalid argument error: Values length (d+) is less than the length ((d+)) multiplied by the value size (d+)`,
			`SQLITE_CONSTRAINT`,
			`SQLITE_ERROR`,
			`SQLITE_CORRUPT`,
			`SQLITE_IOERR`,
			`SQLITE_FULL`,
		}),
	}
	idx.indexingCancellationController = newAbortController()
	idx.indexingCancellationController.Abort()

	go func() {
		defer close(idx.initPromise)
		if configHandler == nil {
			return
		}
		idx.init()
	}()
	return idx
}

func compileErrorRegexes(patterns []string) []*regexp.Regexp {
	out := make([]*regexp.Regexp, 0, len(patterns))
	for _, p := range patterns {
		if re, err := regexp.Compile(p); err == nil {
			out = append(out, re)
		}
	}
	return out
}

// WaitInit 等待初始化完成。
func (c *CodebaseIndexer) WaitInit() { <-c.initPromise }

func (c *CodebaseIndexer) init() {
	result := c.configHandler.LoadConfig(context.Background())
	c.HandleConfigUpdate(result)
	c.configHandler.OnConfigUpdate(func(result config.ConfigResult[core.TntConfig]) {
		c.HandleConfigUpdate(result)
	})
}

// SetPaused 设置暂停状态。
func (c *CodebaseIndexer) SetPaused(value bool) { c.pauseToken.SetPaused(value) }

// Paused 返回暂停状态。
func (c *CodebaseIndexer) Paused() bool { return c.pauseToken.Paused() }

func (c *CodebaseIndexer) getUserFriendlyIndexName(artifactId string) string {
	switch {
	case artifactId == "sqliteFts":
		return "Full text search"
	case artifactId == "codeSnippets":
		return "Code snippets"
	case artifactId == "chunks":
		return "Chunking"
	case strings.HasPrefix(artifactId, "vectordb"):
		return "Embedding"
	}
	return artifactId
}

// ClearIndexes 删除 sqlite 与 LanceDB 索引目录。
func (c *CodebaseIndexer) ClearIndexes() {
	sqliteFilepath := util.GetIndexSqlitePath()
	lanceDbFolder := util.GetLanceDbPath()
	if err := os.Remove(sqliteFilepath); err != nil && !os.IsNotExist(err) {
		fmt.Printf("Error deleting %s folder: %v\n", sqliteFilepath, err)
	}
	if err := os.RemoveAll(lanceDbFolder); err != nil {
		fmt.Printf("Error deleting %s: %v\n", lanceDbFolder, err)
	}
}

// GetIndexesToBuild 按配置里上下文提供者依赖的索引类型构建索引器。
func (c *CodebaseIndexer) GetIndexesToBuild(ctx context.Context) ([]CodebaseIndex, error) {
	result := c.configHandler.LoadConfig(ctx)
	cfg := result.Config
	if cfg == nil {
		return []CodebaseIndex{}, nil
	}
	embeddingsModel := cfg.SelectedModelByRole["embed"]

	indexTypesSet := map[core.ContextIndexingType]bool{}
	for _, provider := range cfg.ContextProviders {
		if provider == nil {
			continue
		}
		for _, t := range provider.Description().DependsOnIndexing {
			indexTypesSet[t] = true
		}
	}
	if len(indexTypesSet) == 0 {
		return nil, nil
	}

	chunkSize := DefaultMaxEmbeddingChunkSize
	if embeddingsModel != nil {
		info := LLMEmbedModelInfo(embeddingsModel)
		if info != nil && info.MaxEmbeddingChunkSize > 0 {
			chunkSize = info.MaxEmbeddingChunkSize
		}
	}

	buildOrder := map[core.ContextIndexingType]int{
		"chunk": 0, "codeSnippets": 1, "fullTextSearch": 2, "embeddings": 3,
	}
	ordered := make([]core.ContextIndexingType, 0, len(indexTypesSet))
	for t := range indexTypesSet {
		ordered = append(ordered, t)
	}
	sort.Slice(ordered, func(i, j int) bool { return buildOrder[ordered[i]] < buildOrder[ordered[j]] })

	readFile := func(p string) (string, error) { return c.ide.ReadFile(ctx, p) }
	indexes := []CodebaseIndex{}
	for _, indexType := range ordered {
		switch indexType {
		case "chunk":
			if newChunkIndexFactory != nil {
				indexes = append(indexes, newChunkIndexFactory(readFile, chunkSize))
			}
		case "codeSnippets":
			indexes = append(indexes, NewCodeSnippetsCodebaseIndex(c.ide))
		case "fullTextSearch":
			indexes = append(indexes, NewFullTextSearchCodebaseIndex())
		case "embeddings":
			if embeddingsModel == nil {
				continue
			}
			lanceIndex, err := CreateLanceDbIndex(NewLLMEmbeddingsProvider(embeddingsModel), readFile)
			if err == nil && lanceIndex != nil {
				indexes = append(indexes, lanceIndex)
			}
		}
	}
	c.builtIndexes = indexes
	return indexes, nil
}

func totalIndexOps(results RefreshIndexResults) int {
	return len(results.Compute) + len(results.Del) + len(results.AddTag) + len(results.RemoveTag)
}

func singleFileIndexOps(results RefreshIndexResults, lastUpdated []PathAndCacheKey, filePath string) (RefreshIndexResults, []PathAndCacheKey) {
	filterFn := func(item PathAndCacheKey) bool { return item.Path == filePath }
	filter := func(items []PathAndCacheKey) []PathAndCacheKey {
		out := []PathAndCacheKey{}
		for _, item := range items {
			if filterFn(item) {
				out = append(out, item)
			}
		}
		return out
	}
	return RefreshIndexResults{
		Compute:   filter(results.Compute),
		Del:       filter(results.Del),
		AddTag:    filter(results.AddTag),
		RemoveTag: filter(results.RemoveTag),
	}, filter(lastUpdated)
}

// RefreshFile 增量刷新单个文件。
func (c *CodebaseIndexer) RefreshFile(ctx context.Context, file string, workspaceDirs []string) error {
	if c.pauseToken.Paused() {
		return nil
	}
	budget, err := c.checkIndexBudget(ctx, false)
	if err != nil {
		return err
	}
	if budget.Over {
		return nil
	}
	found, err := util.FindURIInDirs(file, workspaceDirs)
	if err != nil || found.FoundInDir == nil {
		return err
	}
	foundInDir := *found.FoundInDir
	branch, err := c.ide.GetBranch(ctx, foundInDir)
	if err != nil {
		return err
	}
	repoName, err := c.ide.GetRepoName(ctx, foundInDir)
	if err != nil {
		return err
	}
	var repoNamePtr *string
	if repoName != "" {
		repoNamePtr = &repoName
	}
	indexesToBuild, err := c.GetIndexesToBuild(ctx)
	if err != nil {
		return err
	}
	stats, err := c.ide.GetFileStats(ctx, []string{file})
	if err != nil {
		return err
	}
	filePath := ""
	for path := range stats {
		filePath = path
		break
	}
	readFile := func(path string) (string, error) { return c.ide.ReadFile(ctx, path) }
	for _, index := range indexesToBuild {
		tag := core.IndexTag{
			BranchAndDir: core.BranchAndDir{Directory: foundInDir, Branch: branch},
			ArtifactID:   index.ArtifactID(),
		}
		fullResults, fullLastUpdated, markComplete, err := GetComputeDeleteAddRemove(ctx, tag, stats, readFile, repoNamePtr)
		if err != nil {
			return err
		}
		results, lastUpdated := singleFileIndexOps(fullResults, fullLastUpdated, filePath)
		if totalIndexOps(results)+len(lastUpdated) == 0 {
			continue
		}
		for range index.Update(ctx, tag, results, markComplete, repoNamePtr) {
		}
	}
	return nil
}

func (c *CodebaseIndexer) refreshFiles(ctx context.Context, files []string) []core.IndexingProgressUpdate {
	updates := []core.IndexingProgressUpdate{}
	progress := 0.0
	if len(files) == 0 {
		updates = append(updates, core.IndexingProgressUpdate{Progress: 1, Desc: "Indexing Complete", Status: "done"})
	}
	workspaceDirs, err := c.ide.GetWorkspaceDirs(ctx)
	if err != nil {
		return append(updates, c.handleErrorAndGetProgressUpdate(ctx, err))
	}
	progressPer := 1 / float64(len(files))
	for _, file := range files {
		updates = append(updates, core.IndexingProgressUpdate{
			Progress: progress,
			Desc:     fmt.Sprintf("Indexing file %s...", file),
			Status:   "indexing",
		})
		if err := c.RefreshFile(ctx, file, workspaceDirs); err != nil {
			return append(updates, c.handleErrorAndGetProgressUpdate(ctx, err))
		}
		progress += progressPer
		if c.pauseToken.Paused() {
			updates = append(updates, c.yieldUpdateAndPause(ctx)...)
		}
	}
	updates = append(updates, core.IndexingProgressUpdate{Progress: 1, Desc: "Indexing Complete", Status: "done"})
	return updates
}

// RefreshDirs 遍历目录并刷新索引，产出进度更新流。
func (c *CodebaseIndexer) RefreshDirs(ctx context.Context, dirs []string, abortSignal context.Context, maxFiles *int) <-chan core.IndexingProgressUpdate {
	ch := make(chan core.IndexingProgressUpdate, 16)
	go func() {
		defer close(ch)
		emit := func(update core.IndexingProgressUpdate) {
			select {
			case ch <- update:
			case <-ctx.Done():
			}
		}
		c.refreshDirsImpl(ctx, dirs, abortSignal, maxFiles, emit)
	}()
	return ch
}

func (c *CodebaseIndexer) refreshDirsImpl(ctx context.Context, dirs []string, abortSignal context.Context, maxFiles *int, emit func(core.IndexingProgressUpdate)) {
	progress := 0.0
	if len(dirs) == 0 {
		emit(core.IndexingProgressUpdate{Progress: 1, Desc: "Nothing to index", Status: "done"})
		return
	}
	result := c.configHandler.LoadConfig(ctx)
	cfg := result.Config
	if cfg == nil {
		return
	}
	if cfg.DisableIndexing != nil && *cfg.DisableIndexing {
		emit(core.IndexingProgressUpdate{Progress: progress, Desc: "Indexing is disabled", Status: "disabled"})
		return
	}
	emit(core.IndexingProgressUpdate{Progress: progress, Desc: "Starting indexing", Status: "loading"})

	_, _ = c.ide.GetRepoName(ctx, dirs[0])

	emit(core.IndexingProgressUpdate{Progress: progress, Desc: "Starting indexing...", Status: "loading"})
	beginTime := time.Now().UnixMilli()
	collectedWarnings := []string{}

	for _, directory := range dirs {
		dirBasename := util.GetURIPathBasename(directory)
		emit(core.IndexingProgressUpdate{Progress: progress, Desc: fmt.Sprintf("Discovering files in %s...", dirBasename), Status: "indexing"})
		directoryFiles := []string{}
		for p := range WalkDirAsync(ctx, directory, c.ide, &WalkerOptions{Source: "codebase indexing: refresh dirs"}) {
			directoryFiles = append(directoryFiles, p)
			if maxFiles != nil && len(directoryFiles) > *maxFiles {
				emit(core.IndexingProgressUpdate{Progress: 0, Desc: fmt.Sprintf("Too many files to index automatically (more than %d); run /index to build the index manually", *maxFiles), Status: "failed"})
				return
			}
			if abortSignal != nil && abortSignal.Err() != nil {
				emit(core.IndexingProgressUpdate{Progress: 0, Desc: "Indexing cancelled", Status: "cancelled"})
				return
			}
			if c.pauseToken.Paused() {
				for _, update := range c.yieldUpdateAndPause(ctx) {
					emit(update)
				}
			}
		}

		branch, err := c.ide.GetBranch(ctx, directory)
		if err != nil {
			emit(c.handleErrorAndGetProgressUpdate(ctx, err))
			return
		}
		repoName, err := c.ide.GetRepoName(ctx, directory)
		if err != nil {
			emit(c.handleErrorAndGetProgressUpdate(ctx, err))
			return
		}
		var repoNamePtr *string
		if repoName != "" {
			repoNamePtr = &repoName
		}
		nextLogThreshold := 0.0
		lastBudgetCheckAt := int64(0)

		for _, updateDesc := range c.indexFiles(ctx, directory, directoryFiles, branch, repoNamePtr) {
			now := time.Now().UnixMilli()
			if now-lastBudgetCheckAt >= indexBudgetCheckIntervalMs {
				lastBudgetCheckAt = now
				budget, err := c.measureIndexBudget(ctx)
				if err != nil {
					emit(c.handleErrorAndGetProgressUpdate(ctx, err))
					return
				}
				if budget.Over {
					emit(core.IndexingProgressUpdate{
						Progress: updateDesc.Progress,
						Desc:     fmt.Sprintf("Index storage limit reached (%s of %s); indexing stopped", FormatIndexBytes(budget.TotalBytes), FormatIndexBytes(budget.MaxBytes)),
						Status:   "failed",
					})
					return
				}
			}
			if abortSignal != nil && abortSignal.Err() != nil {
				emit(core.IndexingProgressUpdate{Progress: 0, Desc: "Indexing cancelled", Status: "cancelled"})
				return
			}
			if c.pauseToken.Paused() {
				for _, update := range c.yieldUpdateAndPause(ctx) {
					emit(update)
				}
			}
			if len(updateDesc.Warnings) > 0 {
				collectedWarnings = append([]string{}, updateDesc.Warnings...)
			}
			emit(updateDesc)
			if updateDesc.Progress >= nextLogThreshold {
				nextLogThreshold += 0.025
				c.logProgress(beginTime, int(float64(len(directoryFiles))*updateDesc.Progress), updateDesc.Progress)
			}
		}
	}

	final := core.IndexingProgressUpdate{Progress: 1, Status: "done"}
	if len(collectedWarnings) > 0 {
		final.Desc = fmt.Sprintf("Indexing completed with %d warning(s)", len(collectedWarnings))
		final.Warnings = collectedWarnings
	} else {
		final.Desc = "Indexing Complete"
	}
	emit(final)
	c.logProgress(beginTime, 0, 1)
}

func (c *CodebaseIndexer) handleErrorAndGetProgressUpdate(ctx context.Context, err error) core.IndexingProgressUpdate {
	cause := util.GetRootCause(err)
	var llmErr *llm.LLMError
	if errors.As(cause, &llmErr) {
		// LLM 错误是致命错误，向上传递由调用方处理。
		return core.IndexingProgressUpdate{Progress: 0, Desc: cause.Error(), Status: "error"}
	}
	return c.errorToProgressUpdate(err)
}

func (c *CodebaseIndexer) errorToProgressUpdate(err error) core.IndexingProgressUpdate {
	cause := util.GetRootCause(err)
	shouldClear := false
	for _, re := range c.errorsRegexesToClearIndexesOn {
		if re.MatchString(err.Error()) {
			shouldClear = true
			break
		}
	}
	return core.IndexingProgressUpdate{
		Progress:           0,
		Desc:               cause.Error(),
		Status:             "failed",
		ShouldClearIndexes: shouldClear,
	}
}

func (c *CodebaseIndexer) logProgress(beginTime int64, completedFileCount int, progress float64) {
	// TS 版仅保留计算未输出；这里同样不做 io 输出。
	_ = beginTime
	_ = completedFileCount
	_ = progress
}

func (c *CodebaseIndexer) yieldUpdateAndPause(ctx context.Context) []core.IndexingProgressUpdate {
	updates := []core.IndexingProgressUpdate{{Progress: 0, Desc: "Indexing Paused", Status: "paused"}}
	for c.pauseToken.Paused() {
		select {
		case <-ctx.Done():
			return updates
		case <-time.After(100 * time.Millisecond):
		}
	}
	return updates
}

func (c *CodebaseIndexer) batchRefreshIndexResults(results RefreshIndexResults) []RefreshIndexResults {
	out := []RefreshIndexResults{}
	slice := func(items []PathAndCacheKey, curPos int) []PathAndCacheKey {
		end := curPos + c.FilesPerBatch
		if curPos >= len(items) {
			return []PathAndCacheKey{}
		}
		if end > len(items) {
			end = len(items)
		}
		return items[curPos:end]
	}
	for curPos := 0; curPos < len(results.Compute) || curPos < len(results.Del) || curPos < len(results.AddTag) || curPos < len(results.RemoveTag); curPos += c.FilesPerBatch {
		out = append(out, RefreshIndexResults{
			Compute:   slice(results.Compute, curPos),
			Del:       slice(results.Del, curPos),
			AddTag:    slice(results.AddTag, curPos),
			RemoveTag: slice(results.RemoveTag, curPos),
		})
	}
	return out
}

func (c *CodebaseIndexer) indexFiles(ctx context.Context, directory string, files []string, branch string, repoName *string) []core.IndexingProgressUpdate {
	updates := []core.IndexingProgressUpdate{}
	stats, err := c.ide.GetFileStats(ctx, files)
	if err != nil {
		updates = append(updates, c.handleErrorAndGetProgressUpdate(ctx, err))
		return updates
	}
	indexesToBuild, err := c.GetIndexesToBuild(ctx)
	if err != nil {
		updates = append(updates, c.handleErrorAndGetProgressUpdate(ctx, err))
		return updates
	}
	completedIndexCount := 0
	progress := 0.0
	warnings := []string{}
	readFile := func(path string) (string, error) { return c.ide.ReadFile(ctx, path) }

	for _, codebaseIndex := range indexesToBuild {
		tag := core.IndexTag{
			BranchAndDir: core.BranchAndDir{Directory: directory, Branch: branch},
			ArtifactID:   codebaseIndex.ArtifactID(),
		}
		warningsCopy := func() []string {
			if len(warnings) == 0 {
				return nil
			}
			return append([]string{}, warnings...)
		}
		updates = append(updates, core.IndexingProgressUpdate{
			Progress: progress,
			Desc:     fmt.Sprintf("Planning changes for %s index...", codebaseIndex.ArtifactID()),
			Status:   "indexing",
			Warnings: warningsCopy(),
		})

		results, lastUpdated, markComplete, err := GetComputeDeleteAddRemove(ctx, tag, stats, readFile, repoName)
		if err != nil {
			cause := util.GetRootCause(err)
			var llmErr *llm.LLMError
			if errors.As(cause, &llmErr) {
				updates = append(updates, core.IndexingProgressUpdate{Progress: progress, Desc: cause.Error(), Status: "error"})
				return updates
			}
			friendlyName := c.getUserFriendlyIndexName(codebaseIndex.ArtifactID())
			warnings = append(warnings, fmt.Sprintf("%s: %s", friendlyName, err.Error()))
			completedIndexCount++
			progress = float64(completedIndexCount) / float64(len(indexesToBuild))
			continue
		}

		totalOps := totalIndexOps(results)
		completedOps := 0
		if totalOps > 0 {
			for _, subResult := range c.batchRefreshIndexResults(results) {
				opErr := false
				for update := range codebaseIndex.Update(ctx, tag, subResult, markComplete, repoName) {
					if update.Status == "error" {
						warningMsg := update.Desc
						friendlyName := c.getUserFriendlyIndexName(codebaseIndex.ArtifactID())
						warnings = append(warnings, fmt.Sprintf("%s: %s", friendlyName, warningMsg))
						opErr = true
						break
					}
					updates = append(updates, core.IndexingProgressUpdate{
						Progress: progress,
						Desc:     update.Desc,
						Status:   "indexing",
						Warnings: warningsCopy(),
					})
				}
				_ = opErr
				completedOps += len(subResult.Compute) + len(subResult.Del) + len(subResult.AddTag) + len(subResult.RemoveTag)
				progress = (float64(completedIndexCount) + float64(completedOps)/float64(totalOps)) * (1 / float64(len(indexesToBuild)))
			}
		}

		if err := markComplete(ctx, lastUpdated, IndexResultTypeUpdateLastUpdated); err != nil {
			updates = append(updates, c.handleErrorAndGetProgressUpdate(ctx, err))
			return updates
		}
		completedIndexCount++
	}

	if len(warnings) > 0 {
		updates = append(updates, core.IndexingProgressUpdate{
			Progress: 1,
			Desc:     fmt.Sprintf("Indexing completed with %d warning(s)", len(warnings)),
			Status:   "done",
			Warnings: append([]string{}, warnings...),
		})
	}
	return updates
}

func (c *CodebaseIndexer) updateProgress(update core.IndexingProgressUpdate) {
	c.stateMu.Lock()
	c.codebaseIndexingState = update
	c.stateMu.Unlock()
	if c.messenger != nil {
		_, _ = c.messenger.Request("indexProgress", update)
	}
}

func (c *CodebaseIndexer) sendIndexingErrorTelemetry(update core.IndexingProgressUpdate) {
	_ = update
}

func (c *CodebaseIndexer) waitForDBIndex(ctx context.Context) []core.IndexingProgressUpdate {
	updates := []core.IndexingProgressUpdate{}
	locker := IndexLock{}
	for {
		foundLock, err := locker.IsLocked(ctx)
		if err != nil || foundLock == nil || !foundLock.Locked {
			break
		}
		if float64(time.Now().UnixMilli()-foundLock.Timestamp)/1000 > 10 {
			_ = locker.Unlock(ctx)
			break
		}
		updates = append(updates, core.IndexingProgressUpdate{Progress: 0, Desc: "", Status: "waiting"})
		select {
		case <-ctx.Done():
			return updates
		case <-time.After(time.Second):
		}
	}
	return updates
}

// WasAnyOneIndexAdded 判断是否有新增的索引器类型。
func (c *CodebaseIndexer) WasAnyOneIndexAdded(ctx context.Context) bool {
	indexes, err := c.GetIndexesToBuild(ctx)
	if err != nil {
		return false
	}
	for _, idx := range indexes {
		found := false
		for _, built := range c.builtIndexes {
			if built.ArtifactID() == idx.ArtifactID() {
				found = true
				break
			}
		}
		if !found {
			return true
		}
	}
	return false
}

// RunIndexMaintenanceIfDue 每周一次的索引磁盘治理；失败不影响索引主流程。
func (c *CodebaseIndexer) RunIndexMaintenanceIfDue(ctx context.Context, paths []string, indexes []CodebaseIndex, force bool) {
	indexDir := filepath.Dir(util.GetIndexSqlitePath())
	prepare := func(ctx context.Context) (IndexMaintenanceOptions, error) {
		activeTags := []ActiveTag{}
		activeTableNames := []string{}
		for _, directory := range paths {
			branch, _ := c.ide.GetBranch(ctx, directory)
			activeTags = append(activeTags, ActiveTag{Directory: directory, Branch: branch})
			for _, idx := range indexes {
				if strings.HasPrefix(idx.ArtifactID(), "vectordb") {
					activeTableNames = append(activeTableNames, LanceTableNameForTag(core.IndexTag{
						BranchAndDir: core.BranchAndDir{Directory: directory, Branch: branch},
						ArtifactID:   idx.ArtifactID(),
					}))
				}
			}
		}
		result := c.configHandler.LoadConfig(ctx)
		cfg := result.Config
		embeddingID := ""
		if cfg != nil {
			if embed := cfg.SelectedModelByRole["embed"]; embed != nil {
				embeddingID = EmbeddingIDOf(embed)
			}
		}
		if embeddingID != "" {
			tableName := regexp.MustCompile(`[^a-zA-Z0-9_.-]`).ReplaceAllString("docs"+embeddingID, "_")
			activeTableNames = append(activeTableNames, tableName)
			for _, tag := range activeTags {
				activeTableNames = append(activeTableNames, LanceTableNameForTag(core.IndexTag{
					BranchAndDir: core.BranchAndDir{Directory: tag.Directory, Branch: tag.Branch},
					ArtifactID:   "vectordb::" + embeddingID,
				}))
			}
		}
		protectedPrefixes := []string{}
		if embeddingID == "" {
			protectedPrefixes = []string{"docs"}
		}
		var db *sql.DB
		if _, statErr := os.Stat(util.GetIndexSqlitePath()); statErr == nil {
			db, _ = SqliteDb.Get(ctx)
		}
		return IndexMaintenanceOptions{
			ActiveTags:             activeTags,
			ActiveTableNames:       activeTableNames,
			ProtectedTablePrefixes: protectedPrefixes,
			DB:                     db,
		}, nil
	}
	if _, err := MaybeRunIndexMaintenance(ctx, indexDir, prepare, time.Now().UnixMilli(), 0, force); err != nil {
		// 维护失败仅记录调试，不影响索引。
		_ = err
	}
}

func (c *CodebaseIndexer) measureIndexBudget(ctx context.Context) (IndexBudgetStatus, error) {
	indexDir := filepath.Dir(util.GetIndexSqlitePath())
	maxBytes := ResolveIndexMaxBytes(nil)
	totalBytes, err := MeasureIndexDirBytes(indexDir)
	if err != nil {
		return IndexBudgetStatus{}, err
	}
	return IndexBudgetStatus{
		Over:       totalBytes > maxBytes,
		TotalBytes: totalBytes,
		MaxBytes:   maxBytes,
		CheckedAt:  time.Now().UnixMilli(),
	}, nil
}

func (c *CodebaseIndexer) checkIndexBudget(ctx context.Context, force bool) (IndexBudgetStatus, error) {
	c.budgetMu.Lock()
	defer c.budgetMu.Unlock()
	if !force && c.budgetStatus != nil && time.Now().UnixMilli()-c.budgetStatus.CheckedAt < indexBudgetCheckIntervalMs {
		return *c.budgetStatus, nil
	}
	budget, err := c.measureIndexBudget(ctx)
	if err != nil {
		return IndexBudgetStatus{}, err
	}
	c.budgetStatus = &budget
	return budget, nil
}

// IsRefreshing 报告是否有索引刷新在飞（含配置重载触发的重建）。
func (c *CodebaseIndexer) IsRefreshing() bool {
	c.refreshMu.Lock()
	defer c.refreshMu.Unlock()
	return c.refreshing
}

// RefreshCodebaseIndex 执行完整索刷新。
func (c *CodebaseIndexer) RefreshCodebaseIndex(ctx context.Context, paths []string, maxFiles *int) {
	c.refreshRunMu.Lock()
	defer c.refreshRunMu.Unlock()
	c.refreshMu.Lock()
	c.refreshing = true
	c.refreshMu.Unlock()
	defer func() {
		c.refreshMu.Lock()
		c.refreshing = false
		c.refreshMu.Unlock()
	}()
	if c.indexingCancellationController != nil {
		c.indexingCancellationController.Abort()
	}
	localController := newAbortController()
	c.indexingCancellationController = localController
	c.codebaseRefreshInFlight = true
	c.budgetMu.Lock()
	c.budgetStatus = nil
	c.budgetMu.Unlock()

	defer func() {
		if c.indexingCancellationController == localController {
			c.indexingCancellationController.Abort()
			c.codebaseRefreshInFlight = false
		}
	}()

	result := c.configHandler.LoadConfig(ctx)
	cfg := result.Config
	disableIndexing := cfg != nil && cfg.DisableIndexing != nil && *cfg.DisableIndexing
	indexesToBuild := []CodebaseIndex{}
	if !disableIndexing {
		built, err := c.GetIndexesToBuild(ctx)
		if err != nil {
			c.HandleIndexingError(ctx, err)
			return
		}
		indexesToBuild = built
	}
	if len(indexesToBuild) == 0 || disableIndexing {
		status := "done"
		desc := "No indexing provider configured"
		if disableIndexing {
			status = "disabled"
			desc = "Indexing is disabled"
		}
		c.updateProgress(core.IndexingProgressUpdate{Progress: 1, Desc: desc, Status: status})
		go c.RunIndexMaintenanceIfDue(ctx, paths, indexesToBuild, false)
		return
	}

	budget, err := c.measureIndexBudget(ctx)
	if err != nil {
		c.HandleIndexingError(ctx, err)
		return
	}
	if budget.Over {
		c.RunIndexMaintenanceIfDue(ctx, paths, indexesToBuild, true)
		budget, _ = c.measureIndexBudget(ctx)
	}
	c.budgetMu.Lock()
	c.budgetStatus = &budget
	c.budgetMu.Unlock()
	if budget.Over {
		c.updateProgress(core.IndexingProgressUpdate{
			Progress: 0,
			Desc:     fmt.Sprintf("Index storage limit reached (%s of %s); indexing skipped until space is freed", FormatIndexBytes(budget.TotalBytes), FormatIndexBytes(budget.MaxBytes)),
			Status:   "failed",
		})
		return
	}

	for _, update := range c.waitForDBIndex(ctx) {
		c.updateProgress(update)
	}

	locker := IndexLock{}
	if err := locker.Lock(ctx, strings.Join(paths, ", ")); err != nil {
		c.HandleIndexingError(ctx, err)
		return
	}
	stopTimestamp := make(chan struct{})
	go func() {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-stopTimestamp:
				return
			case <-ticker.C:
				_ = locker.UpdateTimestamp(ctx)
			}
		}
	}()

	for update := range c.RefreshDirs(ctx, paths, localController.Signal(), maxFiles) {
		c.updateProgress(update)
		if update.Status == "failed" {
			c.sendIndexingErrorTelemetry(update)
		}
	}

	c.RunIndexMaintenanceIfDue(ctx, paths, indexesToBuild, false)
	close(stopTimestamp)
	_ = locker.Unlock(ctx)

	if c.messenger != nil {
		c.messenger.Send("refreshSubmenuItems", map[string]any{"providers": "all"})
	}
}

// RefreshCodebaseIndexFiles 增量刷新指定文件；已有刷新在跑时直接让路。
func (c *CodebaseIndexer) RefreshCodebaseIndexFiles(ctx context.Context, files []string) {
	if c.codebaseRefreshInFlight {
		return
	}
	c.codebaseRefreshInFlight = true
	var localController *editAbortController
	defer func() {
		if localController != nil && c.indexingCancellationController == localController {
			c.indexingCancellationController.Abort()
			c.codebaseRefreshInFlight = false
		} else if localController == nil {
			c.codebaseRefreshInFlight = false
		}
	}()

	indexes, err := c.GetIndexesToBuild(ctx)
	if err != nil || len(indexes) == 0 {
		return
	}
	budget, err := c.checkIndexBudget(ctx, false)
	if err != nil || budget.Over {
		return
	}
	localController = newAbortController()
	c.indexingCancellationController = localController

	for _, update := range c.refreshFiles(ctx, files) {
		c.updateProgress(update)
		if update.Status == "failed" {
			c.sendIndexingErrorTelemetry(update)
		}
	}

	if c.messenger != nil {
		c.messenger.Send("refreshSubmenuItems", map[string]any{"providers": "all"})
	}
}

// HandleIndexingError 广播索引错误。
func (c *CodebaseIndexer) HandleIndexingError(ctx context.Context, e error) {
	var llmErr *llm.LLMError
	if errors.As(e, &llmErr) && c.messenger != nil {
		_, _ = c.messenger.Request("reportError", e)
	}
	updateToSend := core.IndexingProgressUpdate{Progress: 0, Status: "failed", Desc: e.Error()}
	c.updateProgress(updateToSend)
	c.sendIndexingErrorTelemetry(updateToSend)
}

// CurrentIndexingState 返回最近一次索引进度。
func (c *CodebaseIndexer) CurrentIndexingState() core.IndexingProgressUpdate {
	c.stateMu.Lock()
	defer c.stateMu.Unlock()
	return c.codebaseIndexingState
}

func (c *CodebaseIndexer) hasIndexingContextProvider() bool {
	c.configMu.Lock()
	cfg := c.config
	c.configMu.Unlock()
	if cfg == nil {
		return false
	}
	for _, provider := range cfg.ContextProviders {
		if provider == nil {
			continue
		}
		if len(provider.Description().DependsOnIndexing) > 0 {
			return true
		}
	}
	return false
}

func (c *CodebaseIndexer) indexingConfigSignature(cfg *core.TntConfig) string {
	if cfg == nil {
		return ""
	}
	embedProvider := any(nil)
	embedTitle := any(nil)
	chunkSize := DefaultMaxEmbeddingChunkSize
	if embed := cfg.SelectedModelByRole["embed"]; embed != nil {
		info := LLMEmbedModelInfo(embed)
		if info != nil {
			if info.UnderlyingProviderName != "" {
				embedProvider = info.UnderlyingProviderName
			}
			if info.Title != "" {
				embedTitle = info.Title
			}
			if info.MaxEmbeddingChunkSize > 0 {
				chunkSize = info.MaxEmbeddingChunkSize
			}
		}
	}
	indexTypes := map[string]bool{}
	for _, provider := range cfg.ContextProviders {
		if provider == nil {
			continue
		}
		for _, t := range provider.Description().DependsOnIndexing {
			indexTypes[string(t)] = true
		}
	}
	sortedTypes := make([]string, 0, len(indexTypes))
	for t := range indexTypes {
		sortedTypes = append(sortedTypes, t)
	}
	sort.Strings(sortedTypes)
	disable := cfg.DisableIndexing != nil && *cfg.DisableIndexing
	data, _ := json.Marshal(map[string]any{
		"embedProvider":   embedProvider,
		"embedTitle":      embedTitle,
		"chunkSize":       chunkSize,
		"disableIndexing": disable,
		"indexTypes":      sortedTypes,
	})
	return string(data)
}

func (c *CodebaseIndexer) isIndexingConfigSame(config1, config2 *core.TntConfig) bool {
	if config1 == nil {
		var embed2 core.ILLM
		if config2 != nil {
			embed2 = config2.SelectedModelByRole["embed"]
		}
		return EmbedModelsAreEqual(nil, embed2)
	}
	var embed1, embed2 core.ILLM
	if config2 != nil {
		embed2 = config2.SelectedModelByRole["embed"]
	}
	embed1 = config1.SelectedModelByRole["embed"]
	return EmbedModelsAreEqual(embed1, embed2) &&
		c.indexingConfigSignature(config1) == c.indexingConfigSignature(config2)
}

// HandleConfigUpdate 处理配置更新：必要时触发重索引。
func (c *CodebaseIndexer) HandleConfigUpdate(result config.ConfigResult[core.TntConfig]) {
	newConfig := result.Config
	if newConfig == nil {
		return
	}
	ctx := context.Background()
	ideSettings, err := c.ide.GetIdeSettings(ctx)
	if err == nil && ideSettings.PauseCodebaseIndexOnStart {
		c.SetPaused(true)
	}
	c.configMu.Lock()
	previousConfig := c.config
	needsReindex := !c.isIndexingConfigSame(previousConfig, newConfig)
	c.config = newConfig
	c.configMu.Unlock()

	if !c.hasIndexingContextProvider() {
		return
	}
	if needsReindex {
		dirs, err := c.ide.GetWorkspaceDirs(ctx)
		if err == nil {
			// 已有刷新在飞时不再叠一次：配置连续重载会拉起多个并发构建，互相抢锁抢写。
			c.refreshMu.Lock()
			claimed := !c.refreshing
			if claimed {
				c.refreshing = true
			}
			c.refreshMu.Unlock()
			if claimed {
				go func() {
					defer func() {
						c.refreshMu.Lock()
						c.refreshing = false
						c.refreshMu.Unlock()
					}()
					c.RefreshCodebaseIndex(ctx, dirs, nil)
				}()
			}
		}
	}
}
