// 向量检索入口：组装标签与管线，产出带说明的上下文条目。
//
// 来源：core/context/retrieval/retrieval.ts
package retrieval

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/context/retrieval/pipelines"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

const defaultNFinal = 25

// init 把本包的仓库地图选文件与去重实现注入 pipelines 包（打破包循环）。
func init() {
	pipelines.RequestFilesFromRepoMap = RequestFilesFromRepoMap
	pipelines.DeduplicateChunks = DeduplicateChunks
}

// instructionsBaseItem 与 providers 包的 INSTRUCTIONS_BASE_ITEM 相同；
// 这里重复定义是为了避免 retrieval → providers 的包循环（providers 已引用 retrieval）。
var instructionsBaseItem = core.ContextItem{
	Name:        "Instructions",
	Description: "Instructions",
	Content:     "",
	Hidden:      true,
}

func optionFloat(options map[string]any, key string) (float64, bool) {
	if options == nil {
		return 0, false
	}
	switch value := options[key].(type) {
	case int:
		return float64(value), true
	case int64:
		return float64(value), true
	case float64:
		return value, true
	}
	return 0, false
}

func optionBool(options map[string]any, key string) (bool, bool) {
	if options == nil {
		return false, false
	}
	value, ok := options[key].(bool)
	return value, ok
}

// llmContextLength 读取语言模型的上下文窗口（core.ILLM 未声明该字段/method）。
func llmContextLength(llm core.ILLM) int {
	if llm == nil {
		return 0
	}
	if provider, ok := llm.(interface{ ContextLength() int }); ok {
		return provider.ContextLength()
	}
	return 0
}

// RetrieveContextItemsFromEmbeddings 用检索管线回答查询，返回指令条项加命中代码。
func RetrieveContextItemsFromEmbeddings(
	ctx context.Context,
	extras core.ContextProviderExtras,
	options map[string]any,
	filterDirectory *string,
) ([]core.ContextItem, error) {
	includeEmbeddings := extras.Config.SelectedModelByRole["embed"] != nil

	workspaceDirs, err := extras.IDE.GetWorkspaceDirs(ctx)
	if err != nil {
		return nil, err
	}
	if len(workspaceDirs) == 0 {
		return nil, errors.New("No workspace directories found")
	}

	// 最多占满一半上下文窗口，最多 100 个片段（默认 25）。
	contextLength := llmContextLength(extras.LLM)
	const tokensPerSnippet = 512
	nFinal := int(math.Min(defaultNFinal, float64(contextLength)/tokensPerSnippet/2))
	if value, ok := optionFloat(options, "nFinal"); ok {
		nFinal = int(value)
	}
	useReranking := extras.Reranker != nil
	if value, ok := optionBool(options, "useReranking"); ok {
		useReranking = value
	}
	nRetrieve := nFinal
	if useReranking {
		nRetrieve = 2 * nFinal
		if value, ok := optionFloat(options, "nRetrieve"); ok && value != 0 {
			nRetrieve = int(value)
		}
	}

	// 分支查询最多等 500ms；超时时第一条标签用 "NONE"，其余留空（与 TS 的 Promise.race 一致）。
	branches := make([]string, len(workspaceDirs))
	branchDone := make(chan error, 1)
	go func() {
		for i, dir := range workspaceDirs {
			branch, err := extras.IDE.GetBranch(ctx, dir)
			if err != nil {
				branchDone <- err
				return
			}
			branches[i] = branch
		}
		branchDone <- nil
	}()
	select {
	case err := <-branchDone:
		if err != nil {
			return nil, err
		}
	case <-time.After(500 * time.Millisecond):
		branches = []string{"NONE"}
	}

	tags := make([]core.BranchAndDir, len(workspaceDirs))
	for i, directory := range workspaceDirs {
		branch := ""
		if i < len(branches) {
			branch = branches[i]
		}
		tags[i] = core.BranchAndDir{Directory: directory, Branch: branch}
	}

	filterDir := ""
	if filterDirectory != nil {
		filterDir = *filterDirectory
	}
	pipelineOptions := pipelines.RetrievalPipelineOptions{
		NFinal:          nFinal,
		NRetrieve:       nRetrieve,
		Tags:            tags,
		FilterDirectory: filterDir,
		IDE:             extras.IDE,
		Input:           extras.FullInput,
		LLM:             extras.LLM,
		Config:          extras.Config,
	}
	var pipeline pipelines.RetrievalPipeline
	if useReranking {
		pipeline = pipelines.NewRerankerRetrievalPipeline(pipelineOptions)
	} else {
		pipeline = pipelines.NewNoRerankerRetrievalPipeline(pipelineOptions)
	}
	results, err := pipeline.Run(ctx, pipelines.RetrievalPipelineRunArguments{
		Tags:              tags,
		FilterDirectory:   filterDir,
		Query:             extras.FullInput,
		IncludeEmbeddings: includeEmbeddings,
	})
	if err != nil {
		return nil, err
	}

	if len(results) == 0 {
		if extras.Config.DisableIndexing != nil && *extras.Config.DisableIndexing {
			if _, err := extras.IDE.ShowToast(ctx, "warning", "No results found (Indexing disabled)."); err != nil {
				return nil, err
			}
			return []core.ContextItem{}, nil
		}
		if extras.IsInAgentMode {
			item := instructionsBaseItem
			item.Content = "No results were found. Try using other tools."
			return []core.ContextItem{item}, nil
		}
		return []core.ContextItem{}, nil
	}

	// 按文件路径排序，保证返回顺序稳定（JS localeCompare）。
	sorted := append([]core.Chunk{}, results...)
	sort.SliceStable(sorted, func(i, j int) bool {
		left := strings.ToLower(sorted[i].Filepath)
		right := strings.ToLower(sorted[j].Filepath)
		if left == right {
			return sorted[i].Filepath < sorted[j].Filepath
		}
		return left < right
	})

	items := make([]core.ContextItem, 0, len(sorted)+1)
	instruction := instructionsBaseItem
	instruction.Content = "Use the above code to answer the following question. You should not reference any files outside of what is shown, unless they are commonly known files, like a .gitignore or package.json. Reference the filenames whenever possible. If there isn't enough information to answer the question, suggest where the user might look to learn more."
	items = append(items, instruction)
	for _, chunk := range sorted {
		description := util.GetURIDescription(chunk.Filepath, workspaceDirs)
		if description.BaseName == "package.json" {
			util.Logger.Warn("Retrieval pipeline: package.json detected")
		}
		name := fmt.Sprintf("%s (%d-%d)", description.BaseName, chunk.StartLine+1, chunk.EndLine+1)
		if chunk.StartLine == -1 {
			name = description.BaseName
		}
		items = append(items, core.ContextItem{
			Name:        name,
			Description: description.Last2Parts,
			Content:     fmt.Sprintf("```%s\n%s\n```", description.RelativePathOrBasename, chunk.Content),
			URI:         &core.ContextItemUri{Type: "file", Value: chunk.Filepath},
		})
	}
	return items, nil
}
