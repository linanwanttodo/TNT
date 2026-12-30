// 查看整仓结构地图：相对路径 + 符号签名。
// 来源：core/tools/implementations/viewRepoMap.ts
package implementations

import (
	"context"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// repoMapLLMAdapter 把 core.ILLM 适配为 util.RepoMapLLM（TS 中 ILLM 自带
// title/contextLength；Go 的 ILLM 接口不暴露这些元数据字段）。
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
	if a.llm == nil {
		return 0
	}
	return llmContextLength(a.llm)
}

func (a repoMapLLMAdapter) Model() string {
	if a.llm == nil {
		return ""
	}
	name := llmMetadataString(a.llm, "Model")
	if name == "" {
		name = llmMetadataString(a.llm, "Title")
	}
	return name
}

// ViewRepoMapImpl 是 view_repo_map 工具的实现。
func ViewRepoMapImpl(ctx context.Context, _ map[string]any, extras core.ToolExtras) ([]core.ContextItem, error) {
	repoMap, err := util.GenerateRepoMap(ctx, repoMapLLMAdapter{llm: extras.LLM}, extras.IDE, util.RepoMapOptions{
		OutputRelativeURIPaths: true,
		IncludeSignatures:      true,
	})
	if err != nil {
		return nil, err
	}
	return []core.ContextItem{{
		Name:        "Repo map",
		Description: "Overview of the repository structure",
		Content:     repoMap,
	}}, nil
}
