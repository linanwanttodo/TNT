// 文件用途：按模型名创建对应的 next-edit provider；Go 侧用注册表打破 nextedit ↔ providers 的包循环。
// 来源：core/nextEdit/NextEditProviderFactory.ts
package nextedit

import (
	"context"
	"fmt"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	autocompleteutil "github.com/linanwanttodo/TNT/internal/core/autocomplete/util"
	"github.com/linanwanttodo/TNT/internal/core/llm"
)

// HandleDiffParams 是 provider 处理补全 diff 的统一入参（对应 TS 各 handle* 方法的参数对象）。
type HandleDiffParams struct {
	Helper                  *autocompleteutil.HelperVars
	EditableRegionStartLine int
	EditableRegionEndLine   int
	StartTime               int64
	LLM                     core.ILLM
	NextCompletion          string
	PromptMetadata          PromptMetadata
	IDE                     core.IDE
}

// EditableRegion 是可编辑区的起止行。
type EditableRegion struct {
	EditableRegionStartLine int `json:"editableRegionStartLine"`
	EditableRegionEndLine   int `json:"editableRegionEndLine"`
}

// NextEditModelProvider 是模型专属 provider 的接口（对应 TS 的抽象基类契约）。
type NextEditModelProvider interface {
	GetSystemPrompt() string
	GeneratePrompts(ctx context.Context, modelContext *ModelSpecificContext) ([]Prompt, error)
	ExtractCompletion(message string) string
	BuildPromptContext(modelContext *ModelSpecificContext) any
	BuildPromptMetadata(modelContext *ModelSpecificContext) PromptMetadata
	GetWindowSize() ModelWindowSize
	CalculateEditableRegion(helper *autocompleteutil.HelperVars, usingFullFileDiff bool) EditableRegion
	ShouldInjectUniqueToken() bool
	GetUniqueToken() *string
	HandlePartialFileDiff(ctx context.Context, params HandleDiffParams) (*NextEditOutcome, error)
	HandleFullFileDiff(ctx context.Context, params HandleDiffParams) (*NextEditOutcome, error)
}

var nextEditProviderFactories = map[string]func() NextEditModelProvider{}

// RegisterNextEditProviderFactory 登记模型名到 provider 构造函数的映射。
// providers 包在 init 里登记，这样 nextedit 根包无需 import providers（避免包循环）。
func RegisterNextEditProviderFactory(modelName string, factory func() NextEditModelProvider) {
	nextEditProviderFactories[modelName] = factory
}

// CreateProvider 按模型名返回 provider；不支持的模型返回错误。
func CreateProvider(modelName string) (NextEditModelProvider, error) {
	for _, candidate := range []string{llm.NextEditModelMercuryCoder, llm.NextEditModelInstinct} {
		if strings.Contains(modelName, candidate) {
			if factory, ok := nextEditProviderFactories[candidate]; ok {
				return factory(), nil
			}
		}
	}
	return nil, fmt.Errorf("Unsupported model: %s", modelName)
}
