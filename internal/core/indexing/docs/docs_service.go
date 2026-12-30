// 文档索引服务：抓取、分块、向量化、SQLite 元数据与配置同步。
// 来源：core/indexing/docs/DocsService.ts
package docs

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/context/providers"
	"github.com/linanwanttodo/TNT/internal/core/indexing"
	"github.com/linanwanttodo/TNT/internal/core/indexing/docs/crawlers"
	"github.com/linanwanttodo/TNT/internal/core/llm"
	"github.com/linanwanttodo/TNT/internal/core/llm/llms"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// LanceDbDocsRow 是 LanceDB docs 表的一行（列名小写以配合 lancedb）。
type LanceDbDocsRow struct {
	Title     string    `json:"title"`
	StartURL  string    `json:"starturl"`
	Content   string    `json:"content"`
	Path      string    `json:"path"`
	StartLine int       `json:"startline"`
	EndLine   int       `json:"endline"`
	Vector    []float64 `json:"vector"`
}

// SqliteDocsRow 是 docs sqlite 表的元数据行。
type SqliteDocsRow struct {
	Title    string `json:"title"`
	StartURL string `json:"startUrl"`
	Favicon  string `json:"favicon"`
}

// AddParams 是新增文档分块与向量所需的参数。
type AddParams struct {
	SiteIndexingConfig core.SiteIndexingConfig
	Chunks             []core.Chunk
	Embeddings         [][]float64
	Favicon            string
}

// DocsMessenger 是 DocsService 需要的协议通道最小接口。
type DocsMessenger interface {
	Send(method string, params any)
	Request(ctx context.Context, method string, params any) (any, error)
}

// DocsService 静态名称。
const (
	DocsServiceLanceTableName  = "docs"
	DocsServiceSqliteTableName = "docs"
)

func failedDocsFromGlobalContext(gc *util.GlobalContext) []core.SiteIndexingConfig {
	value, ok := gc.Get("failedDocs")
	if !ok || value == nil {
		return []core.SiteIndexingConfig{}
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return []core.SiteIndexingConfig{}
	}
	var docs []core.SiteIndexingConfig
	if err := json.Unmarshal(encoded, &docs); err != nil {
		return []core.SiteIndexingConfig{}
	}
	return docs
}

func markFailedInGlobalContext(cfg core.SiteIndexingConfig) {
	gc := &util.GlobalContext{}
	failedDocs := failedDocsFromGlobalContext(gc)
	newFailed := []core.SiteIndexingConfig{}
	for _, d := range failedDocs {
		if !docConfigsAreEqual(cfg, d) {
			newFailed = append(newFailed, d)
		}
	}
	newFailed = append(newFailed, cfg)
	_ = gc.Update("failedDocs", newFailed)
}

func removeFromFailedGlobalContext(cfg core.SiteIndexingConfig) {
	gc := &util.GlobalContext{}
	failedDocs := failedDocsFromGlobalContext(gc)
	newFailed := []core.SiteIndexingConfig{}
	for _, d := range failedDocs {
		if !docConfigsAreEqual(cfg, d) {
			newFailed = append(newFailed, d)
		}
	}
	_ = gc.Update("failedDocs", newFailed)
}

func hasIndexingFailed(cfg core.SiteIndexingConfig) bool {
	gc := &util.GlobalContext{}
	for _, d := range failedDocsFromGlobalContext(gc) {
		if docConfigsAreEqual(cfg, d) {
			return true
		}
	}
	return false
}

func docConfigsAreEqual(a, b core.SiteIndexingConfig) bool {
	return a.FaviconURL == b.FaviconURL && a.Title == b.Title && docConfigsAreEqualExceptTitleAndFavicon(a, b)
}

func docConfigsAreEqualExceptTitleAndFavicon(a, b core.SiteIndexingConfig) bool {
	return a.StartURL == b.StartURL && a.MaxDepth == b.MaxDepth
}

func embedFromConfig(cfg *core.TntConfig) core.ILLM {
	if cfg == nil {
		return nil
	}
	return cfg.SelectedModelByRole[core.ModelRole("embed")]
}

func siteIndexingConfigsAreEqual(a, b core.SiteIndexingConfig, cfg1, cfg2 *core.TntConfig) bool {
	return docConfigsAreEqual(a, b) && indexing.EmbedModelsAreEqual(embedFromConfig(cfg1), embedFromConfig(cfg2))
}

func siteIndexingConfigsAreEqualExceptTitleAndFavicon(a, b core.SiteIndexingConfig, cfg1, cfg2 *core.TntConfig) bool {
	return docConfigsAreEqualExceptTitleAndFavicon(a, b) && indexing.EmbedModelsAreEqual(embedFromConfig(cfg1), embedFromConfig(cfg2))
}

func assertEmbeddingCount(chunks int, embeddings int) error {
	if chunks != embeddings {
		return fmt.Errorf("Embedding count mismatch: %d embeddings for %d chunks", embeddings, chunks)
	}
	return nil
}

// DocsService 是文档索引服务单例。
type DocsService struct {
	configHandler *config.ConfigHandler
	ide           core.IDE
	messenger     DocsMessenger

	IsInitialized chan struct{}
	initOnce      sync.Once

	IsSyncing bool
	statuses  map[string]core.IndexingStatus
	statusMu  sync.Mutex

	docsIndexingQueue map[string]bool
	queueMu           sync.Mutex

	configMu sync.RWMutex
	config   *core.TntConfig

	sqliteMu sync.Mutex
	sqliteDB *sql.DB

	githubToken string
	ideInfo     *core.IdeInfo
	ideInfoErr  error
}

// 确保实现 DocsContextProvider 依赖的服务接口。
var _ providers.DocsServiceLike = (*DocsService)(nil)

// defaultEmbeddingsProvider 是内置 Transformers 向量化 provider。
var defaultEmbeddingsProvider = llms.NewTransformersJsEmbeddingsProvider(core.LLMOptions{})

var (
	instanceMu sync.Mutex
	instance   *DocsService
)

// NewDocsService 创建服务并启动初始化流程。
func NewDocsService(configHandler *config.ConfigHandler, ide core.IDE, messenger DocsMessenger) *DocsService {
	service := &DocsService{
		configHandler:     configHandler,
		ide:               ide,
		messenger:         messenger,
		IsInitialized:     make(chan struct{}),
		statuses:          map[string]core.IndexingStatus{},
		docsIndexingQueue: map[string]bool{},
		ideInfoErr:        errors.New("ide info not loaded"),
	}
	go func() {
		defer close(service.IsInitialized)
		service.tryInit()
	}()
	return service
}

// CreateSingleton 创建并登记全局单例。
func CreateSingleton(configHandler *config.ConfigHandler, ide core.IDE, messenger DocsMessenger) *DocsService {
	service := NewDocsService(configHandler, ide, messenger)
	instanceMu.Lock()
	instance = service
	instanceMu.Unlock()
	return service
}

// GetSingleton 返回全局单例（未创建时 nil）。
func GetSingleton() *DocsService {
	instanceMu.Lock()
	defer instanceMu.Unlock()
	return instance
}

func (s *DocsService) tryInit() {
	if s.ide != nil {
		info, err := s.ide.GetIdeInfo(context.Background())
		s.ideInfo = &info
		s.ideInfoErr = err
	}
	if s.configHandler == nil {
		return
	}
	result := s.configHandler.LoadConfig(context.Background())
	s.handleConfigUpdate(result)
	s.configHandler.OnConfigUpdate(func(payload config.ConfigResult[core.TntConfig]) {
		s.handleConfigUpdate(payload)
	})
}

// WaitInitialized 等待初始化完成。
func (s *DocsService) WaitInitialized(ctx context.Context) error {
	select {
	case <-s.IsInitialized:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// SetGithubToken 设置抓取 GitHub 仓库使用的 token。
func (s *DocsService) SetGithubToken(token string) {
	s.configMu.Lock()
	s.githubToken = token
	s.configMu.Unlock()
}

func (s *DocsService) getGithubToken() string {
	s.configMu.RLock()
	defer s.configMu.RUnlock()
	return s.githubToken
}

func (s *DocsService) currentConfig() *core.TntConfig {
	s.configMu.RLock()
	defer s.configMu.RUnlock()
	return s.config
}

func (s *DocsService) setConfig(cfg *core.TntConfig) {
	s.configMu.Lock()
	s.config = cfg
	s.configMu.Unlock()
}

// HandleStatusUpdate 记录并广播索引状态。
func (s *DocsService) HandleStatusUpdate(update core.IndexingStatus) {
	s.statusMu.Lock()
	s.statuses[update.ID] = update
	s.statusMu.Unlock()
	if s.messenger != nil {
		s.messenger.Send("indexing/statusUpdate", update)
	}
}

func (s *DocsService) getStatus(id string) (core.IndexingStatus, bool) {
	s.statusMu.Lock()
	defer s.statusMu.Unlock()
	status, ok := s.statuses[id]
	return status, ok
}

// InitStatuses 根据配置与已索引元数据补齐初始状态。
func (s *DocsService) InitStatuses(ctx context.Context) error {
	cfg := s.currentConfig()
	if cfg == nil || len(cfg.Docs) == 0 {
		return nil
	}
	metadata, err := s.ListMetadata(ctx)
	if err != nil {
		return err
	}
	for _, doc := range cfg.Docs {
		if doc.StartURL == "" {
			util.Logger.Error("Invalid config docs entry, no start url", doc.Title)
			continue
		}
		if current, ok := s.getStatus(doc.StartURL); ok {
			s.HandleStatusUpdate(current)
			continue
		}
		shared := core.IndexingStatus{
			Type:      "docs",
			ID:        doc.StartURL,
			Title:     doc.Title,
			DebugInfo: fmt.Sprintf("max depth: %s", maxDepthLabel(doc.MaxDepth)),
			Icon:      doc.FaviconURL,
			URL:       doc.StartURL,
		}
		if embed := embedFromConfig(cfg); embed != nil {
			shared.EmbeddingsProviderID = indexing.EmbeddingIDOf(embed)
		}
		indexed := false
		for _, meta := range metadata {
			if meta.StartURL == doc.StartURL {
				indexed = true
				break
			}
		}
		status := shared
		if indexed {
			status.Progress = 0
			status.Description = "Pending"
			status.Status = "pending"
		} else {
			status.Progress = 1
			status.Description = "Complete"
			status.Status = "complete"
		}
		s.HandleStatusUpdate(status)
	}
	return nil
}

func maxDepthLabel(maxDepth int) string {
	if maxDepth == 0 {
		return "unlimited"
	}
	return fmt.Sprintf("%d", maxDepth)
}

func (s *DocsService) inIndexingQueue(startURL string) bool {
	s.queueMu.Lock()
	defer s.queueMu.Unlock()
	return s.docsIndexingQueue[startURL]
}

func (s *DocsService) addToIndexingQueue(startURL string) {
	s.queueMu.Lock()
	s.docsIndexingQueue[startURL] = true
	s.queueMu.Unlock()
}

func (s *DocsService) removeFromIndexingQueue(startURL string) {
	s.queueMu.Lock()
	delete(s.docsIndexingQueue, startURL)
	s.queueMu.Unlock()
}

func (s *DocsService) indexingQueueLen() int {
	s.queueMu.Lock()
	defer s.queueMu.Unlock()
	return len(s.docsIndexingQueue)
}

// Abort 中止正在进行的文档索引。
func (s *DocsService) Abort(startURL string) {
	if s.inIndexingQueue(startURL) {
		if status, ok := s.getStatus(startURL); ok {
			status.Status = "aborted"
			status.Progress = 0
			status.Description = "Canceled"
			s.HandleStatusUpdate(status)
		}
		s.removeFromIndexingQueue(startURL)
	}
}

// ShouldCancel 在索引期间检查是否应取消（被中止或向量提供者切换）。
func (s *DocsService) ShouldCancel(startURL string, startedWithEmbedder string) bool {
	if status, ok := s.getStatus(startURL); ok && status.Status == "aborted" {
		return true
	}
	embed := embedFromConfig(s.currentConfig())
	if embed == nil || indexing.EmbeddingIDOf(embed) != startedWithEmbedder {
		if embed == nil {
			s.Abort(startURL)
			return true
		}
		if indexing.EmbeddingIDOf(embed) != startedWithEmbedder {
			s.Abort(startURL)
			return true
		}
	}
	return false
}

// CanUseTransformersEmbeddings 判断当前环境是否可用内置向量化。
func (s *DocsService) CanUseTransformersEmbeddings(ctx context.Context) bool {
	if s.ideInfo == nil || s.ide == nil {
		return true
	}
	return s.ideInfo.IdeType != "jetbrains"
}

// GetEmbeddingsProvider 返回配置的向量提供者，缺失时回退内置 Transformers。
func (s *DocsService) GetEmbeddingsProvider(ctx context.Context) core.ILLM {
	cfg := s.currentConfig()
	if embed := embedFromConfig(cfg); embed != nil {
		return embed
	}
	if s.CanUseTransformersEmbeddings(ctx) {
		return defaultEmbeddingsProvider
	}
	return nil
}

func (s *DocsService) handleConfigUpdate(result config.ConfigResult[core.TntConfig]) {
	newConfig := result.Config
	if newConfig == nil {
		return
	}
	oldConfig := s.currentConfig()
	s.setConfig(newConfig)
	if !s.hasDocsContextProvider() {
		return
	}
	if embedFromConfig(newConfig) == nil {
		return
	}
	_ = s.syncDocs(context.Background(), oldConfig, newConfig, false)
}

func (s *DocsService) hasDocsContextProvider() bool {
	cfg := s.currentConfig()
	if cfg == nil {
		return false
	}
	for _, provider := range cfg.ContextProviders {
		if provider == nil {
			continue
		}
		if provider.Description().Title == "docs" {
			return true
		}
	}
	return false
}

// SyncDocsWithPrompt 手动触发全部文档同步并可提示完成。
func (s *DocsService) SyncDocsWithPrompt(ctx context.Context, reIndex bool) error {
	if err := s.syncDocs(ctx, nil, s.currentConfig(), reIndex); err != nil {
		return err
	}
	if s.ide != nil {
		_, _ = s.ide.ShowToast(ctx, "info", "Docs indexing completed")
	}
	return nil
}

// HasMetadata 判断 startUrl 是否已用当前向量提供者索引。
func (s *DocsService) HasMetadata(ctx context.Context, startURL string) (bool, error) {
	embed := embedFromConfig(s.currentConfig())
	if embed == nil {
		return false, nil
	}
	db, err := s.getOrCreateSqliteDB(ctx)
	if err != nil {
		return false, err
	}
	var title string
	err = db.QueryRowContext(ctx,
		"SELECT title FROM "+DocsServiceSqliteTableName+" WHERE startUrl = ? AND embeddingsProviderId = ?",
		startURL, indexing.EmbeddingIDOf(embed),
	).Scan(&title)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return title != "", nil
}

// ListMetadata 返回当前向量提供者下已索引文档的元数据。
func (s *DocsService) ListMetadata(ctx context.Context) ([]providers.DocsMetadata, error) {
	embed := embedFromConfig(s.currentConfig())
	if embed == nil {
		return []providers.DocsMetadata{}, nil
	}
	db, err := s.getOrCreateSqliteDB(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx,
		"SELECT title, startUrl, favicon FROM "+DocsServiceSqliteTableName+" WHERE embeddingsProviderId = ?",
		indexing.EmbeddingIDOf(embed),
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	docs := []providers.DocsMetadata{}
	for rows.Next() {
		var title, startURL string
		var favicon sql.NullString
		if err := rows.Scan(&title, &startURL, &favicon); err != nil {
			return nil, err
		}
		docs = append(docs, providers.DocsMetadata{Title: title, StartURL: startURL, Favicon: favicon.String})
	}
	return docs, rows.Err()
}

// ReindexDoc 重新索引配置中的某个站点。
func (s *DocsService) ReindexDoc(ctx context.Context, startURL string) error {
	cfg := s.currentConfig()
	if cfg == nil {
		return nil
	}
	for _, doc := range cfg.Docs {
		if doc.StartURL == startURL {
			return s.IndexAndAdd(ctx, doc, true)
		}
	}
	return nil
}

func sleepCtx(ctx context.Context, ms int) {
	if ms <= 0 {
		return
	}
	timer := time.NewTimer(time.Duration(ms) * time.Millisecond)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
	}
}

// IndexAndAdd 抓取并索引单个文档站点。
func (s *DocsService) IndexAndAdd(ctx context.Context, siteIndexingConfig core.SiteIndexingConfig, forceReindex bool) error {
	startURL := siteIndexingConfig.StartURL
	if s.inIndexingQueue(startURL) {
		return nil
	}
	provider := s.GetEmbeddingsProvider(ctx)
	if provider == nil {
		util.Logger.Warn("@docs indexAndAdd: no embeddings provider found")
		return nil
	}
	startedWithEmbedder := indexing.EmbeddingIDOf(provider)
	indexExists, err := s.HasMetadata(ctx, startURL)
	if err != nil {
		return err
	}

	fixedStatus := core.IndexingStatus{
		Type:                 "docs",
		ID:                   siteIndexingConfig.StartURL,
		EmbeddingsProviderID: indexing.EmbeddingIDOf(provider),
		IsReindexing:         forceReindex && indexExists,
		Title:                siteIndexingConfig.Title,
		DebugInfo:            fmt.Sprintf("max depth: %s", maxDepthLabel(siteIndexingConfig.MaxDepth)),
		Icon:                 siteIndexingConfig.FaviconURL,
		URL:                  siteIndexingConfig.StartURL,
	}

	if !forceReindex && hasIndexingFailed(siteIndexingConfig) {
		util.Logger.Log(fmt.Sprintf("Not reattempting to index %s, has already failed with same config", siteIndexingConfig.StartURL))
		failed := fixedStatus
		failed.Description = "Failed"
		failed.Status = "failed"
		failed.Progress = 1
		s.HandleStatusUpdate(failed)
		return nil
	}
	if indexExists && !forceReindex {
		complete := fixedStatus
		complete.Progress = 1
		complete.Description = "Complete"
		complete.Status = "complete"
		complete.DebugInfo = "Already indexed"
		s.HandleStatusUpdate(complete)
		return nil
	}

	if _, embedErr := provider.Embed(ctx, []string{"continue-test-run"}); embedErr != nil {
		var llmErr *llm.LLMError
		if errors.As(embedErr, &llmErr) && s.messenger != nil {
			_, _ = s.messenger.Request(ctx, "reportError", llmErr)
		}
		failed := fixedStatus
		failed.Description = fmt.Sprintf("Failed to test embeddings connection. %v", embedErr)
		failed.Status = "failed"
		failed.Progress = 1
		s.HandleStatusUpdate(failed)
		util.Logger.Error("Failed to test embeddings connection", embedErr)
		return nil
	}

	s.addToIndexingQueue(startURL)
	defer s.removeFromIndexingQueue(startURL)

	if indexExists && forceReindex {
		if err := s.deleteIndexes(ctx, startURL); err != nil {
			return err
		}
	}
	s.addToConfig(siteIndexingConfig)

	indexingStatus := fixedStatus
	indexingStatus.Status = "indexing"
	indexingStatus.Description = "Finding subpages"
	indexingStatus.Progress = 0
	s.HandleStatusUpdate(indexingStatus)

	cfg := s.currentConfig()
	depth := siteIndexingConfig.MaxDepth
	if depth == 0 {
		depth = 4
	}
	docsCrawler := crawlers.NewDocsCrawler(s.ide, cfg, depth, crawlers.MAX_DOCS_PAGES_PER_CRAWL, s.getGithubToken())
	parsedURL, parseErr := url.Parse(startURL)
	if parseErr != nil {
		return parseErr
	}
	pages, usedCrawler, crawlErr := docsCrawler.Crawl(ctx, parsedURL)
	if crawlErr != nil {
		return crawlErr
	}

	processedPages := 0
	estimatedProgress := 0.0
	for _, page := range pages {
		estimatedProgress += 1.0 / float64(int(1)<<(processedPages+1))
		if s.ShouldCancel(startURL, startedWithEmbedder) {
			return nil
		}
		progress := 0.15*estimatedProgress + minFloat(0.35, (0.35*float64(processedPages))/500)
		status := fixedStatus
		status.Description = fmt.Sprintf("Finding subpages (%s)", page.Path)
		status.Status = "indexing"
		status.Progress = progress
		s.HandleStatusUpdate(status)
		processedPages++
		sleepCtx(ctx, 100*s.indexingQueueLen()+50)
	}

	articles := []*ArticleWithChunks{}
	maxChunkSize := 1000
	if info := indexing.LLMEmbedModelInfo(provider); info != nil && info.MaxEmbeddingChunkSize > 0 {
		maxChunkSize = info.MaxEmbeddingChunkSize
	}
	for _, page := range pages {
		var article *ArticleWithChunks
		if usedCrawler == crawlers.DocsCrawlerGitHub {
			article = MarkdownPageToArticleWithChunks(page, maxChunkSize)
		} else {
			article = HtmlPageToArticleWithChunks(page, maxChunkSize)
		}
		if article != nil {
			articles = append(articles, article)
		}
		sleepCtx(ctx, 20*s.indexingQueueLen()+10)
	}

	chunks := []core.Chunk{}
	embeddings := [][]float64{}
	for i, article := range articles {
		if s.ShouldCancel(startURL, startedWithEmbedder) {
			return nil
		}
		status := fixedStatus
		status.Status = "indexing"
		status.Description = fmt.Sprintf("Creating Embeddings: %s", article.Article.Subpath)
		status.Progress = 0.5 + 0.3*(float64(i)/float64(len(articles)))
		s.HandleStatusUpdate(status)
		if len(article.Chunks) > 0 {
			contents := make([]string, 0, len(article.Chunks))
			for _, c := range article.Chunks {
				contents = append(contents, c.Content)
			}
			subpathEmbeddings, embedErr := provider.Embed(ctx, contents)
			if embedErr != nil {
				util.Logger.Warn("Error embedding article chunks: ", embedErr)
				continue
			}
			if err := assertEmbeddingCount(len(article.Chunks), len(subpathEmbeddings)); err != nil {
				util.Logger.Warn("Error embedding article chunks: ", err)
				continue
			}
			chunks = append(chunks, article.Chunks...)
			embeddings = append(embeddings, subpathEmbeddings...)
			sleepCtx(ctx, 100*s.indexingQueueLen()+50)
		}
	}

	if len(embeddings) == 0 {
		util.Logger.Error(fmt.Sprintf("No embeddings were created for site: %s\n Num chunks: %d", startURL, len(chunks)))
		if s.ShouldCancel(startURL, startedWithEmbedder) {
			return nil
		}
		failed := fixedStatus
		failed.Description = fmt.Sprintf("No embeddings were created for site: %s", startURL)
		failed.Status = "failed"
		failed.Progress = 1
		s.HandleStatusUpdate(failed)
		markFailedInGlobalContext(siteIndexingConfig)
		return nil
	}

	if s.ShouldCancel(startURL, startedWithEmbedder) {
		return nil
	}
	deleting := fixedStatus
	deleting.Description = "Deleting old embeddings from the db"
	deleting.Status = "indexing"
	deleting.Progress = 0.8
	s.HandleStatusUpdate(deleting)

	if forceReindex && indexExists {
		util.Logger.Log("Deleting old embeddings")
		if err := s.deleteIndexes(ctx, startURL); err != nil {
			return err
		}
	}

	favicon := siteIndexingConfig.FaviconURL
	if favicon == "" {
		if parsed, err := url.Parse(siteIndexingConfig.StartURL); err == nil {
			if result := util.FetchFavicon(ctx, parsed, nil); result != nil {
				favicon = *result
			}
		}
	}

	if s.ShouldCancel(startURL, startedWithEmbedder) {
		return nil
	}
	adding := fixedStatus
	adding.Description = fmt.Sprintf("Adding %d embeddings to db", len(embeddings))
	adding.Status = "indexing"
	adding.Progress = 0.85
	s.HandleStatusUpdate(adding)

	if err := s.add(ctx, AddParams{
		SiteIndexingConfig: siteIndexingConfig,
		Chunks:             chunks,
		Embeddings:         embeddings,
		Favicon:            favicon,
	}); err != nil {
		util.Logger.Error(fmt.Sprintf("Error indexing docs at: %s", siteIndexingConfig.StartURL), err)
		description := fmt.Sprintf("Error indexing docs at: %s", siteIndexingConfig.StartURL)
		if strings.Contains(err.Error(), "github.com") && strings.Contains(err.Error(), "rate limit") {
			description = "Github rate limit exceeded"
		}
		failed := fixedStatus
		failed.Description = description
		failed.Status = "failed"
		failed.Progress = 1
		s.HandleStatusUpdate(failed)
		markFailedInGlobalContext(siteIndexingConfig)
		return nil
	}

	complete := fixedStatus
	complete.Description = "Complete"
	complete.Status = "complete"
	complete.Progress = 1
	s.HandleStatusUpdate(complete)

	if forceReindex && s.ide != nil {
		_, _ = s.ide.ShowToast(ctx, "info", "Successfully indexed "+startURL)
	}
	removeFromFailedGlobalContext(siteIndexingConfig)
	return nil
}

func minFloat(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}

// RetrieveChunksFromQuery 把查询向量化并检索对应站点分块。
func (s *DocsService) RetrieveChunksFromQuery(ctx context.Context, fullInput, startURL string, nRetrieve int) ([]core.Chunk, error) {
	provider := s.GetEmbeddingsProvider(ctx)
	if provider == nil {
		if s.ide != nil {
			_, _ = s.ide.ShowToast(ctx, "error",
				"Set up an embeddings model to use the @docs context provider. See: "+
					"https://github.com/linanwanttodo/TNT/tree/main/docs/cli/models.mdx",
			)
		}
		return []core.Chunk{}, nil
	}
	vectors, err := provider.Embed(ctx, []string{fullInput})
	if err != nil {
		return nil, err
	}
	if len(vectors) == 0 {
		return []core.Chunk{}, nil
	}
	return s.RetrieveChunks(ctx, startURL, vectors[0], nRetrieve), nil
}

func (s *DocsService) lanceDBRowToChunk(row LanceDbDocsRow) core.Chunk {
	return core.Chunk{
		ChunkWithoutID: core.ChunkWithoutID{
			Content:   row.Content,
			StartLine: row.StartLine,
			EndLine:   row.EndLine,
			OtherMetadata: map[string]any{
				"title": row.Title,
			},
		},
		Digest:   row.Path,
		Filepath: row.Path,
		Index:    0,
	}
}

// GetDetails 返回站点配置、状态与所有分块。
func (s *DocsService) GetDetails(ctx context.Context, startURL string) (core.DocsIndexingDetails, error) {
	db, err := s.getOrCreateSqliteDB(ctx)
	if err != nil {
		return core.DocsIndexingDetails{}, err
	}
	provider := s.GetEmbeddingsProvider(ctx)
	if provider == nil {
		return core.DocsIndexingDetails{}, errors.New("No embeddings model set")
	}
	var title string
	var favicon sql.NullString
	err = db.QueryRowContext(ctx,
		"SELECT title, favicon FROM "+DocsServiceSqliteTableName+" WHERE startUrl = ? AND embeddingsProviderId = ?",
		startURL, indexing.EmbeddingIDOf(provider),
	).Scan(&title, &favicon)
	if errors.Is(err, sql.ErrNoRows) {
		return core.DocsIndexingDetails{}, fmt.Errorf("%s not found in sqlite", startURL)
	}
	if err != nil {
		return core.DocsIndexingDetails{}, err
	}
	// LanceDB 在本移植中未接入；保持 TS 的抛出行为。
	if _, err := s.getOrCreateLanceTable(ctx, startURL); err != nil {
		return core.DocsIndexingDetails{}, err
	}
	siteConfig := core.SiteIndexingConfig{StartURL: startURL, FaviconURL: favicon.String, Title: title}
	status, _ := s.getStatus(startURL)
	return core.DocsIndexingDetails{
		StartURL:       startURL,
		Config:         siteConfig,
		IndexingStatus: &status,
		Chunks:         []core.Chunk{},
	}, nil
}

// RetrieveChunks 用向量检索分块。
func (s *DocsService) RetrieveChunks(ctx context.Context, startURL string, vector []float64, nRetrieve int, isRetry ...bool) []core.Chunk {
	provider := s.GetEmbeddingsProvider(ctx)
	if provider == nil {
		return []core.Chunk{}
	}
	// shortcut: vectordb/LanceDB 未接入，检索返回空集合；接入 Lance 后端后恢复表查询。
	if _, err := s.getOrCreateLanceTable(ctx, startURL); err != nil {
		util.Logger.Warn("Error retrieving chunks from LanceDB", err)
		return []core.Chunk{}
	}
	return []core.Chunk{}
}

// GetIndexedPages 返回站点已索引的页面路径集合。
func (s *DocsService) GetIndexedPages(ctx context.Context, startURL string) map[string]bool {
	if _, err := s.getOrCreateLanceTable(ctx, startURL); err != nil {
		util.Logger.Warn(fmt.Sprintf("Error getting page list for %s: %v", startURL, err))
		return map[string]bool{}
	}
	return map[string]bool{}
}

func (s *DocsService) getOrCreateSqliteDB(ctx context.Context) (*sql.DB, error) {
	s.sqliteMu.Lock()
	defer s.sqliteMu.Unlock()
	if s.sqliteDB != nil {
		return s.sqliteDB, nil
	}
	path := util.GetDocsSqlitePath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	if _, err := db.ExecContext(ctx, "PRAGMA busy_timeout = 3000;"); err != nil {
		_ = db.Close()
		return nil, err
	}
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS `+DocsServiceSqliteTableName+` (
            id INTEGER PRIMARY KEY AUTOINCREMENT,
            title STRING NOT NULL,
            startUrl STRING NOT NULL,
            favicon STRING,
            embeddingsProviderId STRING
        )`); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := RunSqliteMigrations(ctx, db); err != nil {
		_ = db.Close()
		return nil, err
	}
	s.sqliteDB = db
	return db, nil
}

// GetFavicon 返回已索引站点的 favicon。
func (s *DocsService) GetFavicon(ctx context.Context, startURL string) (string, error) {
	embed := embedFromConfig(s.currentConfig())
	if embed == nil {
		util.Logger.Warn("Attempting to get favicon without embeddings provider specified")
		return "", nil
	}
	db, err := s.getOrCreateSqliteDB(ctx)
	if err != nil {
		return "", err
	}
	var favicon sql.NullString
	err = db.QueryRowContext(ctx,
		"SELECT favicon FROM "+DocsServiceSqliteTableName+" WHERE startUrl = ? AND embeddingsProviderId = ?",
		startURL, indexing.EmbeddingIDOf(embed),
	).Scan(&favicon)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return favicon.String, nil
}

func (s *DocsService) syncDocs(ctx context.Context, oldConfig *core.TntConfig, newConfig *core.TntConfig, forceReindex bool) error {
	if newConfig == nil {
		return nil
	}
	s.IsSyncing = true
	defer func() {
		s.IsSyncing = false
		if s.messenger != nil {
			s.messenger.Send("refreshSubmenuItems", map[string]any{"providers": []string{"docs"}})
		}
	}()

	oldConfigDocs := []core.SiteIndexingConfig{}
	if oldConfig != nil {
		oldConfigDocs = oldConfig.Docs
	}
	newConfigDocs := newConfig.Docs

	currentlyIndexed, err := s.ListMetadata(ctx)
	if err != nil {
		return err
	}
	currentStartURLs := map[string]bool{}
	for _, doc := range currentlyIndexed {
		currentStartURLs[doc.StartURL] = true
	}

	addedDocs := []core.SiteIndexingConfig{}
	changedDocs := []core.SiteIndexingConfig{}
	for _, doc := range newConfigDocs {
		if currentStartURLs[doc.StartURL] {
			var oldConfigDoc *core.SiteIndexingConfig
			for i := range oldConfigDocs {
				if oldConfigDocs[i].StartURL == doc.StartURL {
					oldConfigDoc = &oldConfigDocs[i]
					break
				}
			}
			if oldConfigDoc != nil && !siteIndexingConfigsAreEqual(*oldConfigDoc, doc, oldConfig, newConfig) {
				if siteIndexingConfigsAreEqualExceptTitleAndFavicon(*oldConfigDoc, doc, oldConfig, newConfig) {
					if err := s.updateMetadataInSqlite(ctx, doc); err != nil {
						util.Logger.Error("Error syncing docs index on config update", err)
					}
				} else {
					changedDocs = append(changedDocs, doc)
				}
			} else if forceReindex {
				changedDocs = append(changedDocs, doc)
			} else {
				if err := s.updateMetadataInSqlite(ctx, doc); err != nil {
					util.Logger.Error("Error syncing docs index on config update", err)
				}
				embedID := ""
				if embed := embedFromConfig(s.currentConfig()); embed != nil {
					embedID = indexing.EmbeddingIDOf(embed)
				}
				s.HandleStatusUpdate(core.IndexingStatus{
					Type:                 "docs",
					ID:                   doc.StartURL,
					EmbeddingsProviderID: embedID,
					Title:                doc.Title,
					DebugInfo:            "Config sync: not changed",
					Icon:                 doc.FaviconURL,
					URL:                  doc.StartURL,
					Progress:             1,
					Description:          "Complete",
					Status:               "complete",
				})
			}
		} else {
			addedDocs = append(addedDocs, doc)
		}
	}

	var wg sync.WaitGroup
	for _, doc := range changedDocs {
		wg.Add(1)
		go func(doc core.SiteIndexingConfig) {
			defer wg.Done()
			_ = s.IndexAndAdd(ctx, doc, true)
		}(doc)
	}
	for _, doc := range addedDocs {
		wg.Add(1)
		go func(doc core.SiteIndexingConfig) {
			defer wg.Done()
			_ = s.IndexAndAdd(ctx, doc, false)
		}(doc)
	}
	wg.Wait()
	return nil
}

func sanitizeLanceTableName(name string) string {
	var b strings.Builder
	for _, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '.' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	return b.String()
}

func (s *DocsService) getLanceTableName(provider core.ILLM) string {
	return sanitizeLanceTableName(DocsServiceLanceTableName + indexing.EmbeddingIDOf(provider))
}

// getOrCreateLanceTable 打开/创建 LanceDB docs 表。
// shortcut: vectordb/LanceDB 未接入，统一返回不可用错误；索引的向量写入与检索待 Lance 后端补齐。
func (s *DocsService) getOrCreateLanceTable(ctx context.Context, startURL string) (any, error) {
	return nil, errors.New("LanceDB not available on this platform")
}

func (s *DocsService) addToLance(ctx context.Context, params AddParams) error {
	_, err := s.getOrCreateLanceTable(ctx, params.SiteIndexingConfig.StartURL)
	return err
}

func (s *DocsService) addMetadataToSqlite(ctx context.Context, params AddParams) error {
	embed := embedFromConfig(s.currentConfig())
	if embed == nil {
		util.Logger.Warn(fmt.Sprintf("Attempting to add metadata for %s without embeddings provider specified", params.SiteIndexingConfig.StartURL))
		return nil
	}
	db, err := s.getOrCreateSqliteDB(ctx)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx,
		"INSERT INTO "+DocsServiceSqliteTableName+" (title, startUrl, favicon, embeddingsProviderId) VALUES (?, ?, ?, ?)",
		params.SiteIndexingConfig.Title, params.SiteIndexingConfig.StartURL, params.Favicon, indexing.EmbeddingIDOf(embed),
	)
	return err
}

func (s *DocsService) updateMetadataInSqlite(ctx context.Context, siteIndexingConfig core.SiteIndexingConfig) error {
	favicon := siteIndexingConfig.FaviconURL
	if favicon == "" {
		if parsed, err := url.Parse(siteIndexingConfig.StartURL); err == nil {
			if result := util.FetchFavicon(ctx, parsed, nil); result != nil {
				favicon = *result
			}
		}
	}
	embed := embedFromConfig(s.currentConfig())
	if embed == nil {
		util.Logger.Warn(fmt.Sprintf("Attempting to add metadata for %s without embeddings provider specified", siteIndexingConfig.StartURL))
		return nil
	}
	db, err := s.getOrCreateSqliteDB(ctx)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx,
		"UPDATE "+DocsServiceSqliteTableName+" SET title = ?, favicon = ? WHERE startUrl = ? AND embeddingsProviderId = ?",
		siteIndexingConfig.Title, favicon, siteIndexingConfig.StartURL, indexing.EmbeddingIDOf(embed),
	)
	return err
}

func (s *DocsService) addToConfig(siteIndexingConfig core.SiteIndexingConfig) {
	cfg := s.currentConfig()
	if cfg != nil {
		for _, doc := range cfg.Docs {
			if docConfigsAreEqual(doc, siteIndexingConfig) {
				return
			}
		}
	}
	util.EditConfigFile(
		func(config core.SerializedTntConfig) core.SerializedTntConfig {
			filtered := []core.SiteIndexingConfig{}
			for _, doc := range config.Docs {
				if doc.StartURL != siteIndexingConfig.StartURL {
					filtered = append(filtered, doc)
				}
			}
			config.Docs = append(filtered, siteIndexingConfig)
			return config
		},
		func(config map[string]any) map[string]any {
			docs, _ := config["docs"].([]any)
			filtered := []any{}
			for _, entry := range docs {
				if docMap, ok := entry.(map[string]any); ok {
					if startURL, _ := docMap["startUrl"].(string); startURL == siteIndexingConfig.StartURL {
						continue
					}
				}
				filtered = append(filtered, entry)
			}
			filtered = append(filtered, map[string]any{
				"name":       siteIndexingConfig.Title,
				"faviconUrl": siteIndexingConfig.FaviconURL,
				"startUrl":   siteIndexingConfig.StartURL,
			})
			config["docs"] = filtered
			return config
		},
	)
}

func (s *DocsService) add(ctx context.Context, params AddParams) error {
	if err := s.addToLance(ctx, params); err != nil {
		return err
	}
	return s.addMetadataToSqlite(ctx, params)
}

func (s *DocsService) deleteEmbeddingsFromLance(ctx context.Context, startURL string) error {
	return nil
}

func (s *DocsService) deleteMetadataFromSqlite(ctx context.Context, startURL string) error {
	embed := embedFromConfig(s.currentConfig())
	if embed == nil {
		util.Logger.Warn(fmt.Sprintf("Attempting to delete metadata for %s without embeddings provider specified", startURL))
		return nil
	}
	db, err := s.getOrCreateSqliteDB(ctx)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx,
		"DELETE FROM "+DocsServiceSqliteTableName+" WHERE startUrl = ? AND embeddingsProviderId = ?",
		startURL, indexing.EmbeddingIDOf(embed),
	)
	return err
}

func (s *DocsService) deleteFromConfig(startURL string) {
	cfg := s.currentConfig()
	if cfg == nil {
		return
	}
	exists := false
	for _, doc := range cfg.Docs {
		if doc.StartURL == startURL {
			exists = true
			break
		}
	}
	if !exists {
		return
	}
	util.EditConfigFile(
		func(config core.SerializedTntConfig) core.SerializedTntConfig {
			filtered := []core.SiteIndexingConfig{}
			for _, doc := range config.Docs {
				if doc.StartURL != startURL {
					filtered = append(filtered, doc)
				}
			}
			config.Docs = filtered
			return config
		},
		func(config map[string]any) map[string]any {
			docs, _ := config["docs"].([]any)
			filtered := []any{}
			for _, entry := range docs {
				if docMap, ok := entry.(map[string]any); ok {
					if value, _ := docMap["startUrl"].(string); value == startURL {
						continue
					}
				}
				filtered = append(filtered, entry)
			}
			config["docs"] = filtered
			return config
		},
	)
}

func (s *DocsService) deleteIndexes(ctx context.Context, startURL string) error {
	if err := s.deleteEmbeddingsFromLance(ctx, startURL); err != nil {
		return err
	}
	return s.deleteMetadataFromSqlite(ctx, startURL)
}

// Delete 删除站点索引、配置与状态。
func (s *DocsService) Delete(ctx context.Context, startURL string) error {
	s.removeFromIndexingQueue(startURL)
	s.Abort(startURL)
	if err := s.deleteIndexes(ctx, startURL); err != nil {
		return err
	}
	s.deleteFromConfig(startURL)
	if s.messenger != nil {
		s.messenger.Send("refreshSubmenuItems", map[string]any{"providers": []string{"docs"}})
	}
	s.statusMu.Lock()
	delete(s.statuses, startURL)
	s.statusMu.Unlock()
	return nil
}
