// 检索服务：把 core 的代码库索引器托管给 CLI，负责建索引、全文/向量检索与
// 索引过期的后台对账（stat 对比 + 定时兜底），并对外提供一份按工作区缓存的实例。
//
// 来源：core/retrieval/service.ts
package retrieval

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/config"
	_ "github.com/linanwanttodo/TNT/internal/core/config/profile"
	"github.com/linanwanttodo/TNT/internal/core/llm"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// 统计扫描很便宜，但紧凑循环没理由反复砸它。
const reconcileMinIntervalMS = 1_000

// 没人碰过的索引，多久之后由兜底刷新接管。
const defaultReconcileIntervalMS = 5 * 60_000

// 同一份过期图景连续触发多少次重建之后开始退避。
const reconcileMaxRepeats = 3

// 全文索引的 artifactId（TS FullTextSearchCodebaseIndex.artifactId）。
const fullTextSearchArtifactID = "sqliteFts"

// RetrievalHit 是一条检索命中。
type RetrievalHit struct {
	Filepath  string
	StartLine int
	EndLine   int
	Content   string
}

// Reranker 是重排器唯一需要的方法；配置选中的模型本身就实现了它。
type Reranker interface {
	Rerank(ctx context.Context, query string, chunks []core.Chunk) ([]float64, error)
}

func toRerankChunks(hits []RetrievalHit) []core.Chunk {
	chunks := make([]core.Chunk, len(hits))
	for index, hit := range hits {
		chunks[index] = core.Chunk{
			ChunkWithoutID: core.ChunkWithoutID{
				Content:   hit.Content,
				StartLine: hit.StartLine,
				EndLine:   hit.EndLine,
			},
			Filepath: hit.Filepath,
			Digest:   fmt.Sprintf("%s:%d:%d", hit.Filepath, hit.StartLine, hit.EndLine),
			Index:    index,
		}
	}
	return chunks
}

// RerankHits 按配置的重排器打分重排合并后的命中。
//
// 检索必须扛住重排器挂掉、变慢或返回条数不对：调用方保留全文检索的顺序，
// 而不是把全部命中丢给一个二级阶段。
func RerankHits(ctx context.Context, reranker Reranker, query string, hits []RetrievalHit) []RetrievalHit {
	if reranker == nil || len(hits) <= 1 {
		return hits
	}
	scores, err := reranker.Rerank(ctx, query, toRerankChunks(hits))
	if err != nil {
		util.SessionLog.Debug("Rerank failed; keeping the retrieval order", map[string]any{"error": err.Error()})
		return hits
	}
	if len(scores) != len(hits) {
		util.SessionLog.Debug("Reranker returned a different number of scores", map[string]any{
			"hits":   len(hits),
			"scores": len(scores),
		})
		return hits
	}
	order := make([]int, len(hits))
	for i := range order {
		order[i] = i
	}
	// 稳定排序：同分时保持原顺序（TS 里显式用 index 作第二关键字）。
	sort.SliceStable(order, func(a, b int) bool {
		return scores[order[a]] > scores[order[b]]
	})
	ranked := make([]RetrievalHit, len(hits))
	for i, index := range order {
		ranked[i] = hits[index]
	}
	return ranked
}

// MergeHits 保留主列表顺序、去掉重复项，并给合并结果封顶。
func MergeHits(primary, secondary []RetrievalHit, n int) []RetrievalHit {
	key := func(hit RetrievalHit) string {
		return fmt.Sprintf("%s:%d:%d", hit.Filepath, hit.StartLine, hit.EndLine)
	}
	seen := make(map[string]struct{}, len(primary)+len(secondary))
	for _, hit := range primary {
		seen[key(hit)] = struct{}{}
	}
	merged := append([]RetrievalHit{}, primary...)
	for _, hit := range secondary {
		hitKey := key(hit)
		if _, exists := seen[hitKey]; exists {
			continue
		}
		seen[hitKey] = struct{}{}
		merged = append(merged, hit)
		if len(merged) >= n {
			break
		}
	}
	if len(merged) > n {
		if n < 0 {
			n = 0
		}
		return merged[:n]
	}
	return merged
}

// UpdateOptions 对应 TS 的 { maxFiles?: number }。
type UpdateOptions struct {
	MaxFiles *int
}

// IndexingState 对应索引器的 currentIndexingState。
type IndexingState struct {
	Status   string
	Desc     string
	Progress float64
}

// CodebaseIndexer 是 RetrievalService 用到的索引器调用面。
type CodebaseIndexer interface {
	// WaitInit 等待索引器构造时自启的那次构建落定（TS initPromise）。
	WaitInit(ctx context.Context)
	RefreshCodebaseIndex(ctx context.Context, dirs []string, options UpdateOptions) error
	RefreshFile(ctx context.Context, uri string, dirs []string) error
	CurrentIndexingState() IndexingState
	IsRefreshing() bool
}

// VectorIndex 是向量索引实例（TS LanceDbIndex）的检索调用面。
type VectorIndex interface {
	Retrieve(ctx context.Context, query string, n int, tags []core.BranchAndDir) ([]core.Chunk, error)
}

// errIndexingUnavailable 是索引后端未接入时的错误。
var errIndexingUnavailable = errors.New("codebase indexing backend is not available")

// unavailableIndexer 是索引后端未接入时的占位索引器：不做任何事，也永远没有进度。
type unavailableIndexer struct{}

func (unavailableIndexer) WaitInit(context.Context) {}

func (unavailableIndexer) RefreshCodebaseIndex(context.Context, []string, UpdateOptions) error {
	return errIndexingUnavailable
}

func (unavailableIndexer) RefreshFile(context.Context, string, []string) error {
	return errIndexingUnavailable
}

func (unavailableIndexer) CurrentIndexingState() IndexingState {
	return IndexingState{Status: "idle", Desc: "", Progress: 0}
}

func (unavailableIndexer) IsRefreshing() bool { return false }

// shortcut: core/indexing（batch 12：CodebaseIndexer / FullTextSearchCodebaseIndex /
// LanceDbIndex / SqliteDb）尚未落盘。RetrievalService 只用它们一小段调用面，这里用接口 +
// 包级钩子注入；默认实现报告“索引不可用”，batch 12 落盘后在启动处替换这些钩子即可。
var (
	// NewCodebaseIndexerHook 对应 TS 的 new CodebaseIndexer(configHandler, ide)。
	NewCodebaseIndexerHook = func(ide core.IDE, configHandler *config.ConfigHandler) CodebaseIndexer {
		return unavailableIndexer{}
	}
	// SqliteQueryHook 对应 TS 里 SqliteDb.get().all(sql, params)，返回列名到值的行。
	SqliteQueryHook = func(ctx context.Context, query string, params []any) ([]map[string]any, error) {
		return nil, errIndexingUnavailable
	}
	// FullTextRetrieveHook 对应 TS 的 new FullTextSearchCodebaseIndex().retrieve({...})。
	FullTextRetrieveHook = func(ctx context.Context, dir, branch, query string, n int) ([]core.Chunk, error) {
		return nil, errIndexingUnavailable
	}
	// CreateVectorIndexHook 对应 TS 的 LanceDbIndex.create(embedModel, readFile)。
	CreateVectorIndexHook = func(ctx context.Context, embedModel core.ILLM, readFile func(string) (string, error)) (VectorIndex, error) {
		return nil, errIndexingUnavailable
	}
)

// IndexingBackendAvailable 报告真实的索引后端（batch 12）是否已经接上钩子。
// 目前只给测试用来决定是否跳过依赖真实索引的用例。
func IndexingBackendAvailable() bool {
	_, unavailable := NewCodebaseIndexerHook(nil, nil).(unavailableIndexer)
	return !unavailable
}

// RetrievalService 是 CLI 用来托管 core 代码库索引器的服务。
//
// 索引写在全局目录下共享的索引数据库里，按目录与分支打标签，再经全文检索读回：
// update() 走一遍工作区，search() 查的就是 IDE 扩展查的同一个索引。索引器按配置文件
// 决定要建哪些索引，所以只配了 codebase 上下文提供者而没有 embeddings 模型时，
// 得到的是不需要任何 provider 的文件分块全文检索；选了 embeddings 模型时，
// 检索还会问向量索引并把它的命中并到全文命中之后。
type RetrievalService struct {
	workspaceDir  string
	ide           *util.FileSystemIde
	configHandler *config.ConfigHandler
	indexer       CodebaseIndexer

	mu          sync.Mutex
	buildDone   chan struct{}
	vectorIndex VectorIndex
	// vectorIndexLoaded 为 true 时 vectorIndex 才是定论（nil 表示配置没选 embed 模型）。
	vectorIndexLoaded bool
	// lastSuccessfulUpdateAt 是本进程最后一次看到 update() 落定的时刻（毫秒）。
	lastSuccessfulUpdateAt int64
	// lastReconcileAt 是统计对账最后一次运行的时刻（无论结论如何）。
	lastReconcileAt int64
	// lastChangeKey 是最近几次对账看到的过期图景，用于退避。
	lastChangeKey *string
	staleRun      int
}

// NewRetrievalService 创建工作区对应的检索服务；workspaceDir 为空时取当前工作区根。
func NewRetrievalService(ctx context.Context, workspaceDir string) *RetrievalService {
	if workspaceDir == "" {
		workspaceDir = util.WorkspaceRoot(ctx)
	}
	// core 的 IDE 抽象说的是文件 URI，所以索引器看到的工作区、以及给索引打的目录标签
	// 都是 URI 形式。
	uri := util.LocalPathToUri(util.CanonicalPath(workspaceDir))
	// CLI 不属于 core 认识的两种 IDE 类型，如实说明，避免把编辑器特有的默认值带进配置。
	ide := util.NewFileSystemIde(uri, "cli")
	configHandler := config.NewConfigHandler(ide, &llm.LLMLogger{})
	service := &RetrievalService{
		workspaceDir:  uri,
		ide:           ide,
		configHandler: configHandler,
	}
	service.indexer = NewCodebaseIndexerHook(ide, configHandler)
	return service
}

// Update 走一遍工作区，把索引更新到和工作区一致。
func (s *RetrievalService) Update(ctx context.Context, options UpdateOptions) error {
	// 构造索引器时会按它加载的配置自启一次构建，而 refreshCodebaseIndex 启动前会取消
	// 正在飞的构建。两次构建谁后落定谁留下——如果输掉的那次正好是调用方 await 的，
	// 调用方就会去查一个它自己那次被取消的构建什么都没写的索引。先等索引器自己的启动
	// 落定，本次构建就是后落定的那一个。
	s.indexer.WaitInit(ctx)
	err := s.indexer.RefreshCodebaseIndex(ctx, []string{s.workspaceDir}, options)
	s.mu.Lock()
	s.lastSuccessfulUpdateAt = nowMillis()
	s.mu.Unlock()
	return err
}

func nowMillis() int64 { return time.Now().UnixMilli() }

// HasIndex 报告这个目录是否已经有可用的全文索引。
func (s *RetrievalService) HasIndex(ctx context.Context) bool {
	// 从没建过索引时 sqlite 文件不存在；直接打开会顺手创建空库，把“查一下有没有索引”变成落盘。
	if _, err := os.Stat(util.GetIndexSqlitePath()); err != nil {
		return false
	}
	branch := s.branch(ctx)
	rows, err := SqliteQueryHook(ctx,
		"SELECT 1 FROM tag_catalog WHERE artifactId = ? AND dir = ? AND branch = ? LIMIT 1",
		[]any{fullTextSearchArtifactID, s.workspaceDir, branch},
	)
	if err != nil {
		// 从没写过的数据库还没有 tag 表。
		util.SessionLog.Debug("Codebase index lookup failed", map[string]any{"error": err.Error()})
		return false
	}
	return len(rows) > 0
}

// branch 查询工作区当前分支；查询失败按空分支处理（与 TS 里取值的兜底一致）。
func (s *RetrievalService) branch(ctx context.Context) string {
	branch, err := s.ide.GetBranch(ctx, s.workspaceDir)
	if err != nil {
		return ""
	}
	return branch
}

// EnsureIndexed 首次使用时建索引，之后复用。两个调用方在一个还没建过索引的工作区上
// 抢跑时会共享同一次构建。
//
// 正在飞的构建要先等它落定再信 tag 目录：markComplete 把文件的 tag 行记作它做的第一件事，
// 而分块表和全文表在之后才写，所以只凭目录作答会把一个检索还什么都查不到的工作区
// 报成“已索引”。
func (s *RetrievalService) EnsureIndexed(ctx context.Context) {
	if done := s.currentBuild(); done != nil {
		<-done
	}

	if s.HasIndex(ctx) {
		// 目录回答的是“这个工作区索引过没有”，而不是“索引是否还描述它”：编辑器里保存、
		// git pull、切分支都会在一个看起来完整的索引下面挪动文件。统计级的对账能发现它
		// 并在后台刷新，所以这个调用方仍然立刻用现有内容作答。
		s.reconcileIndexInBackground(ctx)
		return
	}

	<-s.startBuild(ctx, UpdateOptions{})
}

// currentBuild 返回正在飞的构建完成通道；没有构建时返回 nil。
func (s *RetrievalService) currentBuild() chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buildDone
}

// startBuild 单飞地启动一次后台构建：已有构建在飞时返回并等待那一次。
func (s *RetrievalService) startBuild(ctx context.Context, options UpdateOptions) chan struct{} {
	s.mu.Lock()
	if s.buildDone != nil {
		done := s.buildDone
		s.mu.Unlock()
		return done
	}
	done := make(chan struct{})
	s.buildDone = done
	s.mu.Unlock()

	go func() {
		err := s.Update(ctx, options)
		if err != nil {
			util.SessionLog.Debug("Codebase index build failed", map[string]any{"error": err.Error()})
		}
		s.mu.Lock()
		s.buildDone = nil
		s.mu.Unlock()
		close(done)
	}()
	return done
}

// reconcileIndexInBackground 判断可信的索引是否需要刷新，并通过与其它路径相同的单飞构建
// 启动它。两个触发条件：某个文件的 mtime 越过了目录记录的 lastUpdated（或者干脆从磁盘消失），
// 以及兜底刷新——最后一次成功更新早于配置的间隔，兜住统计看不到的一切（时钟漂移、
// 完全不回答 stat 的 IDE）。
func (s *RetrievalService) reconcileIndexInBackground(ctx context.Context) {
	now := nowMillis()
	if s.currentBuild() != nil {
		// 已有构建在把索引更新到最新。
		return
	}

	intervalMs := int64(util.ParseEnvNumber(os.Getenv("TNT_INDEX_RECONCILE_INTERVAL_MS"), defaultReconcileIntervalMS))
	s.mu.Lock()
	lastUpdate := s.lastSuccessfulUpdateAt
	lastReconcile := s.lastReconcileAt
	s.mu.Unlock()
	overdue := lastUpdate > 0 && now-lastUpdate >= intervalMs
	if !overdue && now-lastReconcile < reconcileMinIntervalMS {
		return
	}
	s.mu.Lock()
	s.lastReconcileAt = now
	s.mu.Unlock()

	go func() {
		changedPaths, err := s.detectExternalChanges(ctx)
		if err != nil {
			util.SessionLog.Debug("Codebase index reconciliation failed", map[string]any{"error": err.Error()})
			return
		}
		if len(changedPaths) == 0 && !overdue {
			s.mu.Lock()
			s.staleRun = 0
			s.mu.Unlock()
			return
		}
		// 同一份过期图景反复出现——最常见的是时钟漂移让文件 mtime 永远领先于所有戳记——
		// 不能让每次检索都变成一次重建。允许试几次，之后退避到图景变化为止。
		sortedPaths := append([]string{}, changedPaths...)
		sort.Strings(sortedPaths)
		prefix := "fresh"
		if overdue {
			prefix = "overdue"
		}
		key := prefix + "|" + strings.Join(sortedPaths, ",")

		s.mu.Lock()
		if s.lastChangeKey != nil && *s.lastChangeKey == key {
			s.staleRun++
		} else {
			s.staleRun = 0
			s.lastChangeKey = &key
		}
		run := s.staleRun
		s.mu.Unlock()

		if run > reconcileMaxRepeats {
			util.SessionLog.Warn("Codebase index reconciliation keeps seeing the same staleness; backing off", map[string]any{
				"changedPaths": len(changedPaths),
				"overdue":      overdue,
			})
			return
		}
		util.SessionLog.Info("Codebase index is stale; refreshing in the background", map[string]any{
			"changedPaths": len(changedPaths),
			"overdue":      overdue,
		})
		s.StartIndexing(ctx, UpdateOptions{})
	}()
}

// detectExternalChanges 在统计层面判断哪些已索引路径在索引下面动了：
// 对每个已索引路径取 stat，与目录记录的 lastUpdated 比较——和 refreshIndex 逐文件
// 决定重新分块时的比较一样。这里不读任何文件内容。
func (s *RetrievalService) detectExternalChanges(ctx context.Context) ([]string, error) {
	branch := s.branch(ctx)
	rows, err := SqliteQueryHook(ctx,
		`SELECT path, MAX(lastUpdated) AS lastUpdated FROM tag_catalog
       WHERE dir = ? AND branch = ? AND artifactId = ?
       GROUP BY path`,
		[]any{s.workspaceDir, branch, fullTextSearchArtifactID},
	)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		// 没有可对账的对象——把整个索引当作过期。
		return []string{"*"}, nil
	}

	paths := make([]string, 0, len(rows))
	for _, row := range rows {
		paths = append(paths, toString(row["path"]))
	}
	stats, err := s.ide.GetFileStats(ctx, paths)
	if err != nil {
		return nil, err
	}
	changed := []string{}
	for _, row := range rows {
		path := toString(row["path"])
		stat, ok := stats[path]
		// 取不到 stat 的路径是进程外被删了；mtime 更新的则是进程外被改了。
		// 两者都归索引器去对账。
		if !ok || stat.LastModified > toInt64(row["lastUpdated"]) {
			changed = append(changed, path)
		}
	}
	return changed, nil
}

func toString(value any) string {
	if value == nil {
		return ""
	}
	if text, ok := value.(string); ok {
		return text
	}
	return fmt.Sprint(value)
}

func toInt64(value any) int64 {
	switch typed := value.(type) {
	case int64:
		return typed
	case int:
		return int64(typed)
	case float64:
		return int64(typed)
	case int32:
		return int64(typed)
	case nil:
		return 0
	default:
		return 0
	}
}

// StartIndexing 在后台建索引；已有构建在跑时加入它而不是再起一次。调用方轮询
// IndexingProgress()——需要确定时再问 HasIndex()——而不是等一个卡住的命令。
func (s *RetrievalService) StartIndexing(ctx context.Context, options UpdateOptions) {
	s.startBuild(ctx, options)
}

// IsIndexing 报告当前是否有构建在飞。
func (s *RetrievalService) IsIndexing() bool {
	return s.currentBuild() != nil || s.indexer.IsRefreshing()
}

// IndexingProgress 返回索引器自己的进度，构建期间实时可用。
func (s *RetrievalService) IndexingProgress() IndexingState {
	state := s.indexer.CurrentIndexingState()
	return IndexingState{Status: state.Status, Desc: state.Desc, Progress: state.Progress}
}

// RefreshFile 重新索引单个文件，给刚刚写过它的工具用。工作区外的文件会被索引器忽略。
func (s *RetrievalService) RefreshFile(ctx context.Context, filePath string) error {
	return s.indexer.RefreshFile(ctx, util.LocalPathToUri(util.CanonicalPath(filePath)), []string{s.workspaceDir})
}

// Search 对已索引的分块做全文检索，最匹配的在前；n<=0 时按 TS 默认取 10 条。
func (s *RetrievalService) Search(ctx context.Context, text string, n int) []RetrievalHit {
	return s.SearchWithMeta(ctx, text, n).Hits
}

// SearchResult 是一次检索的命中与降级信息：向量不可用时仍返回全文命中，
// FTSOnly 为 true 且 DegradedReason 说明原因。
type SearchResult struct {
	Hits           []RetrievalHit
	FTSOnly        bool
	DegradedReason string
}

// SearchWithMeta 与 Search 相同，但同时报告是否降级为纯全文检索。
func (s *RetrievalService) SearchWithMeta(ctx context.Context, text string, n int) SearchResult {
	if n <= 0 {
		n = 10
	}
	query := strings.TrimSpace(text)
	if query == "" {
		return SearchResult{Hits: []RetrievalHit{}}
	}
	ftsHits := s.fullTextSearch(ctx, query, n)
	vectorHits, vectorErr := s.vectorSearch(ctx, query, n)
	result := SearchResult{}
	if vectorErr != nil {
		result.FTSOnly = true
		result.DegradedReason = vectorErr.Error()
	}
	merged := MergeHits(ftsHits, vectorHits, n)
	result.Hits = RerankHits(ctx, s.getReranker(ctx), query, merged)
	return result
}

// getReranker 返回配置里选中 rerank 角色的模型。没点名重排器的配置保持合并顺序，
// 不为这个阶段多花一分钱。
func (s *RetrievalService) getReranker(ctx context.Context) Reranker {
	result := s.configHandler.LoadConfig(ctx)
	if result.Config == nil {
		return nil
	}
	reranker, ok := result.Config.SelectedModelByRole["rerank"]
	if !ok || reranker == nil {
		return nil
	}
	return reranker
}

func (s *RetrievalService) fullTextSearch(ctx context.Context, query string, n int) []RetrievalHit {
	branch := s.branch(ctx)
	chunks, err := FullTextRetrieveHook(ctx, s.workspaceDir, branch, query, n)
	if err != nil {
		// 第一次 update 之前的查询找不到索引表；调用方拿到空结果，原因记在日志里。
		util.SessionLog.Debug("Codebase search failed", map[string]any{"error": err.Error()})
		return []RetrievalHit{}
	}
	return toHits(chunks)
}

// vectorSearch 是向量检索那一半，只在配置选了 embeddings 模型时才有。
func (s *RetrievalService) vectorSearch(ctx context.Context, query string, n int) ([]RetrievalHit, error) {
	index := s.getVectorIndex(ctx)
	if index == nil {
		return nil, errors.New("no embedding model configured")
	}
	branch := s.branch(ctx)
	chunks, err := index.Retrieve(ctx, query, n, []core.BranchAndDir{{Directory: s.workspaceDir, Branch: branch}})
	if err != nil {
		util.SessionLog.Debug("Vector search failed", map[string]any{"error": err.Error()})
		return nil, err
	}
	return toHits(chunks), nil
}

// HasEmbeddingsModel 报告配置是否为向量索引选了 embeddings 模型。
func (s *RetrievalService) HasEmbeddingsModel(ctx context.Context) bool {
	return s.getVectorIndex(ctx) != nil
}

// RefreshConfig 从磁盘重新读配置。选择类命令先调用它：刚改 config.yaml 加了 embeddings
// 模型的用户期待下一条命令就能看到它，而处理器会缓存它加载过的东西。
func (s *RetrievalService) RefreshConfig(ctx context.Context) {
	s.configHandler.ReloadConfig(ctx, "cli index command", nil)
}

// EmbeddingModels 返回配置为 embed 角色提供的模型标题。
func (s *RetrievalService) EmbeddingModels(ctx context.Context) []string {
	result := s.configHandler.LoadConfig(ctx)
	if result.Config == nil {
		return []string{}
	}
	models := result.Config.ModelsByRole["embed"]
	titles := make([]string, 0, len(models))
	for _, model := range models {
		titles = append(titles, modelTitle(model))
	}
	return titles
}

// modelTitle 对应 TS 的 `model.title ?? model.model ?? ""`。
func modelTitle(model core.ILLM) string {
	if titled, ok := model.(interface{ ConfigTitle() string }); ok {
		if title := titled.ConfigTitle(); title != "" {
			return title
		}
	}
	if named, ok := model.(interface{ ConfigModel() string }); ok {
		return named.ConfigModel()
	}
	return ""
}

// SelectedEmbeddingModel 返回当前加载解析出的 embeddings 模型标题；没有则 nil。
func (s *RetrievalService) SelectedEmbeddingModel(ctx context.Context) *string {
	result := s.configHandler.LoadConfig(ctx)
	if result.Config == nil {
		return nil
	}
	model, ok := result.Config.SelectedModelByRole["embed"]
	if !ok || model == nil {
		return nil
	}
	title := modelTitle(model)
	return &title
}

// SelectEmbeddingModel 把本 profile 的 embed 角色指向某个已配置模型，并丢掉缓存的向量索引，
// 让下一次检索按新模型建索引。选择写进全局上下文，配置加载从那里读到它——与编辑器存
// 模型选择是同一个地方。
func (s *RetrievalService) SelectEmbeddingModel(ctx context.Context, title string) bool {
	titles := s.EmbeddingModels(ctx)
	found := false
	for _, candidate := range titles {
		if candidate == title {
			found = true
			break
		}
	}
	if !found {
		return false
	}
	if s.configHandler.CurrentProfile == nil {
		return false
	}
	profileID := s.configHandler.CurrentProfile.ProfileDescription().ID
	if profileID == "" {
		return false
	}
	globalContext := &util.GlobalContext{}
	_, _ = globalContext.UpdateSelectedModel(profileID, "embed", &title)
	s.mu.Lock()
	s.vectorIndex = nil
	s.vectorIndexLoaded = false
	s.mu.Unlock()
	return true
}

func (s *RetrievalService) getVectorIndex(ctx context.Context) VectorIndex {
	s.mu.Lock()
	if s.vectorIndexLoaded {
		index := s.vectorIndex
		s.mu.Unlock()
		return index
	}
	s.mu.Unlock()

	var index VectorIndex
	result := s.configHandler.LoadConfig(ctx)
	var embedModel core.ILLM
	if result.Config != nil {
		embedModel = result.Config.SelectedModelByRole["embed"]
	}
	if embedModel != nil && embedModel.GetConfigurationStatus() != llm.LLMConfigurationStatusValid {
		// 没有可用凭据时不建向量索引，检索继续只靠全文索引工作。
		util.SessionLog.Debug("Embedding model is not configured; using full-text search only", map[string]any{})
		embedModel = nil
	}
	if embedModel != nil {
		created, err := CreateVectorIndexHook(ctx, embedModel, func(filepath string) (string, error) {
			return s.ide.ReadFile(ctx, filepath)
		})
		if err != nil {
			// 没有模型，或者向量引擎不支持本平台：检索继续只靠全文索引工作。
			util.SessionLog.Debug("Vector index unavailable", map[string]any{"error": err.Error()})
			created = nil
		}
		index = created
	}

	s.mu.Lock()
	s.vectorIndex = index
	s.vectorIndexLoaded = true
	s.mu.Unlock()
	return index
}

func toHits(chunks []core.Chunk) []RetrievalHit {
	hits := make([]RetrievalHit, 0, len(chunks))
	for _, chunk := range chunks {
		hits = append(hits, RetrievalHit{
			Filepath:  chunk.Filepath,
			StartLine: chunk.StartLine,
			EndLine:   chunk.EndLine,
			Content:   chunk.Content,
		})
	}
	return hits
}

var (
	servicesMu sync.Mutex
	services   = map[string]*RetrievalService{}
)

// GetRetrievalService 为工作区返回进程内唯一的索引宿主；workspaceDir 为空时取当前工作区根。
func GetRetrievalService(ctx context.Context, workspaceDir string) *RetrievalService {
	if workspaceDir == "" {
		workspaceDir = util.WorkspaceRoot(ctx)
	}
	key := util.CanonicalPath(workspaceDir)
	servicesMu.Lock()
	defer servicesMu.Unlock()
	service, ok := services[key]
	if !ok {
		service = NewRetrievalService(ctx, key)
		services[key] = service
	}
	return service
}
