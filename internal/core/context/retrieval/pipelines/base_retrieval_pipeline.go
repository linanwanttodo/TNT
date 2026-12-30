// 检索管线基类：全文检索、向量检索、最近编辑文件分块与工具检索的共用流程。
//
// 来源：core/context/retrieval/pipelines/BaseRetrievalPipeline.ts
package pipelines

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"sync"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

const defaultChunkSize = 384

// builtInGrepSearchName 是内置 grep 工具名（tools/builtIn.ts 的 BuiltInToolNames.GrepSearch）。
const builtInGrepSearchName = "grep_search"

// RetrievalPipelineOptions 是管线构造选项。
type RetrievalPipelineOptions struct {
	LLM             core.ILLM
	Config          core.TntConfig
	IDE             core.IDE
	Input           string
	NRetrieve       int
	NFinal          int
	Tags            []core.BranchAndDir
	FilterDirectory string
}

// RetrievalPipelineRunArguments 是一次检索的参数。
type RetrievalPipelineRunArguments struct {
	Query             string
	Tags              []core.BranchAndDir
	FilterDirectory   string
	IncludeEmbeddings bool
}

// RetrievalPipeline 是检索管线接口。
type RetrievalPipeline interface {
	Run(ctx context.Context, args RetrievalPipelineRunArguments) ([]core.Chunk, error)
}

// FullTextSearchIndex 是全文索引的最小接口（对应 FullTextSearchCodebaseIndex）。
type FullTextSearchIndex interface {
	Retrieve(ctx context.Context, n int, text string, tags []core.BranchAndDir, directory string) ([]core.Chunk, error)
}

// LanceDBIndex 是向量索引的最小接口（对应 LanceDbIndex）。
type LanceDBIndex interface {
	Retrieve(ctx context.Context, input string, n int, tags []core.BranchAndDir, directory string) ([]core.Chunk, error)
}

type unavailableFTSIndex struct{}

func (unavailableFTSIndex) Retrieve(context.Context, int, string, []core.BranchAndDir, string) ([]core.Chunk, error) {
	return nil, errors.New("full text search index is unavailable until indexing is ported")
}

// 以下注入点承接尚未落盘的模块：
// shortcut: core/indexing（FullTextSearchCodebaseIndex / LanceDbIndex / chunkDocument，
// batch 12）与 tools/definitions、tools/callTool（batch 10/11）未落盘，
// 落盘后改为直接引用对应包。
var (
	NewFullTextSearchIndex = func() FullTextSearchIndex { return unavailableFTSIndex{} }

	CreateLanceDBIndex = func(
		ctx context.Context,
		embedModel core.ILLM,
		readFile func(ctx context.Context, uri string) (string, error),
	) (LanceDBIndex, error) {
		return nil, errors.New("LanceDB index is unavailable until indexing is ported")
	}

	ChunkDocument = func(filepath, contents, digest string, maxChunkSize int) ([]core.Chunk, error) {
		return nil, errors.New("chunkDocument is unavailable until indexing is ported")
	}

	AvailableRetrievalTools = func() []core.Tool { return nil }

	CallBuiltInTool = func(ctx context.Context, name string, args map[string]any, extras core.ToolExtras) ([]core.ContextItem, error) {
		return nil, fmt.Errorf("built-in tool %s is unavailable until tools are ported", name)
	}

	// RequestFilesFromRepoMap / DeduplicateChunks 由 retrieval 包在 init 时注入，
	// 避免 pipelines → retrieval → pipelines 的包循环。
	RequestFilesFromRepoMap = func(
		ctx context.Context,
		defaultLLM core.ILLM,
		cfg core.TntConfig,
		ide core.IDE,
		input string,
		filterDirURI string,
	) ([]core.Chunk, error) {
		return []core.Chunk{}, nil
	}

	DeduplicateChunks = func(chunks []core.Chunk) []core.Chunk {
		type chunkKey struct {
			filepath  string
			startLine int
			endLine   int
		}
		seen := make(map[chunkKey]struct{}, len(chunks))
		result := make([]core.Chunk, 0, len(chunks))
		for _, chunk := range chunks {
			key := chunkKey{chunk.Filepath, chunk.StartLine, chunk.EndLine}
			if _, duplicate := seen[key]; duplicate {
				continue
			}
			seen[key] = struct{}{}
			result = append(result, chunk)
		}
		return result
	}
)

// BaseRetrievalPipeline 持有共用检索能力。
type BaseRetrievalPipeline struct {
	ftsIndex FullTextSearchIndex

	lanceDbOnce  sync.Once
	lanceDbIndex LanceDBIndex
	options      RetrievalPipelineOptions
}

// NewBaseRetrievalPipeline 初始化管线并异步准备向量索引。
func NewBaseRetrievalPipeline(options RetrievalPipelineOptions) *BaseRetrievalPipeline {
	pipeline := &BaseRetrievalPipeline{
		ftsIndex: NewFullTextSearchIndex(),
		options:  options,
	}
	go pipeline.initLanceDb(context.Background())
	return pipeline
}

func (p *BaseRetrievalPipeline) initLanceDb(ctx context.Context) {
	p.lanceDbOnce.Do(func() {
		embedModel := p.options.Config.SelectedModelByRole["embed"]
		if embedModel == nil {
			return
		}
		index, err := CreateLanceDBIndex(ctx, embedModel, func(ctx context.Context, uri string) (string, error) {
			return p.options.IDE.ReadFile(ctx, uri)
		})
		if err != nil {
			return
		}
		p.lanceDbIndex = index
	})
}

// ensureLanceDbInitialized 等待（或触发）向量索引初始化，返回是否可用。
func (p *BaseRetrievalPipeline) ensureLanceDbInitialized(ctx context.Context) bool {
	p.initLanceDb(ctx)
	return p.lanceDbIndex != nil
}

// embeddingChunkSize 读取向量模型的最大分块长度；接口未声明该字段，用反射兜底。
func embeddingChunkSize(llm core.ILLM) int {
	if llm == nil {
		return 0
	}
	if sized, ok := llm.(interface{ MaxEmbeddingChunkSize() int }); ok {
		return sized.MaxEmbeddingChunkSize()
	}
	value := reflect.ValueOf(llm)
	for value.Kind() == reflect.Pointer || value.Kind() == reflect.Interface {
		if value.IsNil() {
			return 0
		}
		value = value.Elem()
	}
	if value.Kind() == reflect.Struct {
		if field := value.FieldByName("MaxEmbeddingChunkSize"); field.IsValid() && field.Kind() == reflect.Int {
			return int(field.Int())
		}
	}
	return 0
}

// cleanedTrigrams 生成全文检索的查询词：去空白、分词、去停用词、去重后取三元组。
// shortcut: wink-nlp-utils（词干/停用词/三元组）无 Go 等价依赖，这里用轻量实现；
// FTS 索引落盘后若查询结果有偏差再换成完整词干与停用词表。
func cleanedTrigrams(query string) []string {
	words := strings.FieldsFunc(strings.ToLower(query), func(r rune) bool {
		return !(r >= 'a' && r <= 'z') && !(r >= '0' && r <= '9')
	})
	seen := map[string]struct{}{}
	cleaned := make([]string, 0, len(words))
	for _, word := range words {
		if _, stop := englishStopWords[word]; stop {
			continue
		}
		if _, dup := seen[word]; dup {
			continue
		}
		seen[word] = struct{}{}
		cleaned = append(cleaned, word)
	}
	if len(cleaned) == 0 {
		return nil
	}
	trigrams := make([]string, 0, len(cleaned))
	if len(cleaned) < 3 {
		trigrams = append(trigrams, escapeFtsQueryString(strings.Join(cleaned, " ")))
		return trigrams
	}
	for i := 0; i+3 <= len(cleaned); i++ {
		trigrams = append(trigrams, escapeFtsQueryString(strings.Join(cleaned[i:i+3], " ")))
	}
	return trigrams
}

var englishStopWords = map[string]struct{}{
	"a": {}, "an": {}, "and": {}, "are": {}, "as": {}, "at": {}, "be": {}, "but": {},
	"by": {}, "for": {}, "if": {}, "in": {}, "into": {}, "is": {}, "it": {}, "no": {},
	"not": {}, "of": {}, "on": {}, "or": {}, "such": {}, "that": {}, "the": {}, "their": {},
	"then": {}, "there": {}, "these": {}, "they": {}, "this": {}, "to": {}, "was": {},
	"will": {}, "with": {},
}

func escapeFtsQueryString(query string) string {
	return `"` + strings.ReplaceAll(query, `"`, `""`) + `"`
}

// retrieveFts 用清理后的三元组做全文检索。
func (p *BaseRetrievalPipeline) retrieveFts(ctx context.Context, args RetrievalPipelineRunArguments, n int) ([]core.Chunk, error) {
	if strings.TrimSpace(args.Query) == "" {
		return []core.Chunk{}, nil
	}
	tokens := strings.Join(cleanedTrigrams(args.Query), " OR ")
	return p.ftsIndex.Retrieve(ctx, n, tokens, args.Tags, args.FilterDirectory)
}

// retrieveAndChunkRecentlyEditedFiles 取最近编辑（不足时补打开文件）并分块。
func (p *BaseRetrievalPipeline) retrieveAndChunkRecentlyEditedFiles(ctx context.Context, n int) ([]core.Chunk, error) {
	keys := util.OpenedFilesLruCacheStore.Keys()
	if n < 0 {
		n = 0
	}
	if len(keys) > n {
		keys = keys[:n]
	}
	recentlyEditedFilesSlice := append([]string{}, keys...)

	if len(recentlyEditedFilesSlice) < n {
		openFiles, err := p.options.IDE.GetOpenFiles(ctx)
		if err != nil {
			return nil, err
		}
		remaining := n - len(recentlyEditedFilesSlice)
		if len(openFiles) > remaining {
			openFiles = openFiles[:remaining]
		}
		recentlyEditedFilesSlice = append(recentlyEditedFilesSlice, openFiles...)
	}

	maxChunkSize := embeddingChunkSize(p.options.Config.SelectedModelByRole["embed"])
	if maxChunkSize <= 0 {
		maxChunkSize = defaultChunkSize
	}

	chunks := []core.Chunk{}
	for _, filepath := range recentlyEditedFilesSlice {
		contents, err := p.options.IDE.ReadFile(ctx, filepath)
		if err != nil {
			return nil, err
		}
		fileChunks, err := ChunkDocument(filepath, contents, filepath, maxChunkSize)
		if err != nil {
			return nil, err
		}
		chunks = append(chunks, fileChunks...)
	}
	if len(chunks) > n {
		chunks = chunks[:n]
	}
	return chunks, nil
}

// retrieveEmbeddings 用向量索引检索。
func (p *BaseRetrievalPipeline) retrieveEmbeddings(ctx context.Context, input string, n int) ([]core.Chunk, error) {
	if !p.ensureLanceDbInitialized(ctx) || p.lanceDbIndex == nil {
		util.Logger.Warn("LanceDB index not available, skipping embeddings retrieval")
		return []core.Chunk{}, nil
	}
	return p.lanceDbIndex.Retrieve(ctx, input, n, p.options.Tags, p.options.FilterDirectory)
}

// Run 由子类实现。
func (p *BaseRetrievalPipeline) Run(ctx context.Context, args RetrievalPipelineRunArguments) ([]core.Chunk, error) {
	return nil, errors.New("Not implemented")
}

// defaultRetrievalFetch 是工具检索环境下传给工具实现的默认 fetch。
func defaultRetrievalFetch(target string, init any) (any, error) {
	method := http.MethodGet
	var body io.Reader
	headers := map[string]string{}
	if values, ok := init.(map[string]any); ok {
		if value, ok := values["method"].(string); ok && value != "" {
			method = value
		}
		if value, ok := values["body"].(string); ok {
			body = strings.NewReader(value)
		}
		if rawHeaders, ok := values["headers"].(map[string]any); ok {
			for key, value := range rawHeaders {
				if text, ok := value.(string); ok {
					headers[key] = text
				}
			}
		}
		if rawHeaders, ok := values["headers"].(map[string]string); ok {
			for key, value := range rawHeaders {
				headers[key] = value
			}
		}
	}
	request, err := http.NewRequest(method, target, body)
	if err != nil {
		return nil, err
	}
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	return http.DefaultClient.Do(request)
}

func chatMessageText(content core.MessageContent) string {
	switch typed := content.(type) {
	case string:
		return typed
	case []core.MessagePart:
		var builder strings.Builder
		for _, part := range typed {
			if part.Type == "text" {
				builder.WriteString(part.Text)
			}
		}
		return builder.String()
	case []any:
		var builder strings.Builder
		for _, entry := range typed {
			part, ok := entry.(map[string]any)
			if !ok {
				continue
			}
			if partType, _ := part["type"].(string); partType == "text" {
				if text, ok := part["text"].(string); ok {
					builder.WriteString(text)
				}
			}
		}
		return builder.String()
	default:
		return ""
	}
}

// retrieveWithTools 让模型挑选内置工具并执行，把结果转成 chunk。
func (p *BaseRetrievalPipeline) retrieveWithTools(ctx context.Context, input string) ([]core.Chunk, error) {
	tools := AvailableRetrievalTools()
	var toolLines []string
	for _, tool := range tools {
		requiredParams := []any{}
		if rawRequired, ok := tool.Function.Parameters["required"].([]any); ok {
			requiredParams = rawRequired
		}
		properties := map[string]any{}
		if rawProperties, ok := tool.Function.Parameters["properties"].(map[string]any); ok {
			properties = rawProperties
		}
		descriptions := make([]string, 0, len(requiredParams))
		for _, param := range requiredParams {
			name := fmt.Sprint(param)
			description := "string"
			if property, ok := properties[name].(map[string]any); ok {
				if value, ok := property["description"].(string); ok && value != "" {
					description = value
				}
			}
			descriptions = append(descriptions, name+": "+description)
		}
		paramDescriptions := strings.Join(descriptions, ", ")
		if paramDescriptions == "" {
			paramDescriptions = "none"
		}
		toolLines = append(toolLines, fmt.Sprintf("- %s: %s\n  Required arguments: %s", tool.Function.Name, tool.Function.Description, paramDescriptions))
	}

	toolSelectionPrompt := `Given the following user input: "` + input + `"

Available tools:
` + strings.Join(toolLines, "\n") + `

Determine which tools should be used to answer this query. You should feel free to use multiple tools when they would be helpful for comprehensive results. Respond ONLY a JSON object containing the following and nothing else:
{
  "tools": [
    {
      "name": "<tool_name>",
      "args": { "<required_parameter_name>": "<required_parameter_value>" }
    }
  ]
}`

	response, err := p.options.LLM.Chat(ctx, []core.ChatMessage{{Role: "user", Content: toolSelectionPrompt}}, &core.LLMFullCompletionOptions{})
	if err != nil {
		return nil, err
	}

	type toolCall struct {
		Name string         `json:"name"`
		Args map[string]any `json:"args"`
	}
	var parsed struct {
		Tools []toolCall `json:"tools"`
	}
	if err := json.Unmarshal([]byte(chatMessageText(response.Content)), &parsed); err != nil {
		util.Logger.Warn(fmt.Sprintf("Failed to parse tool selection response: %v\n\n%v", response.Content, err))
		return []core.Chunk{}, nil
	}

	allContextItems := []core.ContextItem{}
	for _, call := range parsed.Tools {
		var tool *core.Tool
		for i := range tools {
			if tools[i].Function.Name == call.Name {
				tool = &tools[i]
				break
			}
		}
		if tool == nil {
			util.Logger.Warn("Skipping unknown retrieval tool: " + call.Name)
			continue
		}
		args := call.Args
		if args == nil {
			args = map[string]any{}
		}
		if call.Name == builtInGrepSearchName {
			args["splitByFile"] = true
		}
		extras := core.ToolExtras{
			IDE:    p.options.IDE,
			LLM:    p.options.LLM,
			Fetch:  defaultRetrievalFetch,
			Tool:   *tool,
			Config: p.options.Config,
		}
		items, err := CallBuiltInTool(ctx, call.Name, args, extras)
		if err != nil {
			return nil, err
		}
		allContextItems = append(allContextItems, items...)
	}

	chunks := make([]core.Chunk, 0, len(allContextItems))
	for i, contextItem := range allContextItems {
		filepath := contextItem.Name
		if contextItem.URI != nil && contextItem.URI.Value != "" {
			filepath = contextItem.URI.Value
		}
		if filepath == "" {
			filepath = "unknown"
		}
		cleanedFilepath := strings.TrimPrefix(filepath, "file:///")
		chunks = append(chunks, core.Chunk{
			ChunkWithoutID: core.ChunkWithoutID{
				Content:   contextItem.Content,
				StartLine: -1,
				EndLine:   -1,
			},
			Digest:   "file:///" + cleanedFilepath,
			Filepath: "file:///" + cleanedFilepath,
			Index:    i,
		})
	}
	util.Logger.Log(fmt.Sprintf("retrieveWithTools chunks %v", chunks))
	return chunks, nil
}
