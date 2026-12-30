// 仓库地图选文件：让支持的长上下文模型从仓库地图中挑出与问题相关的文件。
//
// 来源：core/context/retrieval/repoMapRequest.ts
package retrieval

import (
	"context"
	"reflect"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

var supportedModelTitleFamilies = []string{
	"claude-3",
	"llama3.1",
	"llama3.2",
	"gemini-2.5",
	"gpt-4",
}

func isSupportedModel(cfg *core.TntConfig, modelTitle string) bool {
	if cfg != nil && cfg.Experimental != nil && cfg.Experimental.ModelRoles != nil &&
		cfg.Experimental.ModelRoles.RepoMapFileSelection != "" {
		return true
	}
	if modelTitle == "" {
		return false
	}
	lowercase := strings.ToLower(modelTitle)
	for _, family := range supportedModelTitleFamilies {
		if strings.Contains(lowercase, family) {
			return true
		}
	}
	return false
}

// llmTitle 读取模型的 Title 字段或方法；core.ILLM 接口未声明 Title（TS 里是属性）。
func llmTitle(llm core.ILLM) string {
	if llm == nil {
		return ""
	}
	if titled, ok := llm.(interface{ Title() string }); ok {
		return titled.Title()
	}
	value := reflect.ValueOf(llm)
	for value.Kind() == reflect.Pointer || value.Kind() == reflect.Interface {
		if value.IsNil() {
			return ""
		}
		value = value.Elem()
	}
	if value.Kind() == reflect.Struct {
		if field := value.FieldByName("Title"); field.IsValid() && field.Kind() == reflect.String {
			return field.String()
		}
	}
	return ""
}

// repoMapLLMAdapter 让 core.ILLM 满足 util.RepoMapLLM。
// TS 的 ILLM 接口带 contextLength/model 字段，Go 接口只声明行为，这里用可选方法/反射补上。
type repoMapLLMAdapter struct {
	llm core.ILLM
}

func (a repoMapLLMAdapter) CountTokens(text string) int {
	if a.llm == nil {
		return 0
	}
	return a.llm.CountTokens(text)
}

func (a repoMapLLMAdapter) ContextLength() int {
	if provider, ok := a.llm.(interface{ ContextLength() int }); ok {
		return provider.ContextLength()
	}
	return 0
}

func (a repoMapLLMAdapter) Model() string {
	if provider, ok := a.llm.(interface{ Model() string }); ok {
		return provider.Model()
	}
	value := reflect.ValueOf(a.llm)
	for value.Kind() == reflect.Pointer || value.Kind() == reflect.Interface {
		if value.IsNil() {
			return ""
		}
		value = value.Elem()
	}
	if value.Kind() == reflect.Struct {
		if field := value.FieldByName("Model"); field.IsValid() && field.Kind() == reflect.String {
			return field.String()
		}
	}
	return ""
}

// RepoMapLLMFor 把 core.ILLM 适配为 util.GenerateRepoMap 需要的模型视图。
func RepoMapLLMFor(llm core.ILLM) util.RepoMapLLM {
	if llm == nil {
		return nil
	}
	if direct, ok := llm.(util.RepoMapLLM); ok {
		return direct
	}
	return repoMapLLMAdapter{llm: llm}
}

// RequestFilesFromRepoMap 生成仓库地图并让模型挑选相关文件，返回整文件 chunk。
// 失败与解析不到结果时返回空列表（与 TS 的 catch 行为一致）。
func RequestFilesFromRepoMap(
	ctx context.Context,
	defaultLLM core.ILLM,
	cfg core.TntConfig,
	ide core.IDE,
	input string,
	filterDirURI string,
) ([]core.Chunk, error) {
	llm := config.GetModelByRole(&cfg, "repoMapFileSelection")
	if llm == nil {
		llm = defaultLLM
	}

	// 只对支持长上下文的模型启用（与 TS 相同）。
	if llm == nil || !isSupportedModel(&cfg, llmTitle(llm)) {
		return []core.Chunk{}, nil
	}

	options := util.RepoMapOptions{IncludeSignatures: false, OutputRelativeURIPaths: true}
	if filterDirURI != "" {
		options.DirURIs = []string{filterDirURI}
	}
	repoMap, err := util.GenerateRepoMap(ctx, RepoMapLLMFor(llm), ide, options)
	if err != nil {
		util.Logger.Debug("Error requesting files from repo map: " + err.Error())
		return []core.Chunk{}, nil
	}

	prompt := repoMap + `

Given the above repo map, your task is to decide which files are most likely to be relevant in answering a question. Before giving your answer, you should write your reasoning about which files/folders are most important. This thinking should start with a <reasoning> tag, followed by a paragraph explaining your reasoning, and then a closing </reasoning> tag on the last line.

After this, your response should begin with a <results> tag, followed by a list of each file, one per line, and then a closing </results> tag on the last line. You should select between 5 and 10 files. The names that you list should be the exact relative path that you saw in the repo map, not just the basename of the file.

This is the question that you should select relevant files for: "` + input + `"`

	messages := []core.ChatMessage{
		{Role: "user", Content: prompt},
		{Role: "assistant", Content: "<reasoning>"},
	}
	response, err := llm.Chat(ctx, messages, &core.LLMFullCompletionOptions{})
	if err != nil {
		util.Logger.Debug("Error requesting files from repo map: " + err.Error())
		return []core.Chunk{}, nil
	}
	content := util.RenderChatMessage(response)
	if !strings.Contains(content, "\n") {
		return []core.Chunk{}, nil
	}

	resultsIndex := strings.Index(content, "<results>")
	if resultsIndex < 0 {
		return []core.Chunk{}, nil
	}
	resultsSection := content[resultsIndex+len("<results>"):]
	if end := strings.Index(resultsSection, "</results>"); end >= 0 {
		resultsSection = resultsSection[:end]
	}
	var filepaths []string
	for _, line := range strings.Split(resultsSection, "\n") {
		if line == "" {
			continue
		}
		filepaths = append(filepaths, strings.TrimSpace(line))
	}

	chunks := make([]core.Chunk, 0, len(filepaths))
	for _, filepath := range filepaths {
		uri, err := util.ResolveRelativePathInDir(ctx, filepath, ide)
		if err != nil || uri == "" {
			continue
		}
		fileContent, err := ide.ReadFile(ctx, uri)
		if err != nil {
			util.Logger.Debug("Error requesting files from repo map: " + err.Error())
			return []core.Chunk{}, nil
		}
		lineCount := len(strings.Split(fileContent, "\n"))
		chunks = append(chunks, core.Chunk{
			ChunkWithoutID: core.ChunkWithoutID{
				Content:   fileContent,
				StartLine: 0,
				EndLine:   lineCount - 1,
			},
			Digest:   uri,
			Filepath: uri,
			Index:    0,
		})
	}
	return chunks, nil
}
