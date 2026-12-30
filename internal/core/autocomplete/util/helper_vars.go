// 补全流水线共享的只读上下文：输入、选项、模型名、语言信息与裁剪后的前后缀。
// 来源：core/autocomplete/util/HelperVars.ts
package util

import (
	"context"
	"math"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/llm"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
)

// HelperVars 收集自动补全流水线反复访问的变量，避免重复计算或层层传参。
type HelperVars struct {
	Input     AutocompleteInput
	Options   core.TabAutocompleteOptions
	ModelName string
	Lang      coreutil.LanguageInfo

	TreePath      AstPath
	WorkspaceUris []string

	FileContents string
	FileLines    []string
	FullPrefix   string
	FullSuffix   string
	PrunedPrefix string
	PrunedSuffix string
	// PrunedCaretWindow 是裁剪后的前后缀拼接（TS 的 prunedCaretWindow getter）。
	PrunedCaretWindow string
	Filepath          string
	Pos               core.Position

	ide         core.IDE
	initialized bool
}

// ConstructInitialPrefixSuffix 构造当前文件的完整前后缀（处理 selectedCompletionInfo 与 injectDetails 边界情况）。
//
// 说明：TS 定义在 templating/constructPrefixSuffix.ts；但 HelperVars（util 包）需要调用它，
// 而 templating 包又 import util（HelperVars），为避免 Go 包循环把实现放在 util，
// templating/construct_prefix_suffix.go 仅做转出。
func ConstructInitialPrefixSuffix(input AutocompleteInput, fileContents string) (string, string) {
	lang := coreutil.LanguageForFilepath(input.Filepath)

	fileLines := strings.Split(fileContents, "\n")
	endPos := input.Pos
	if input.SelectedCompletionInfo != nil {
		endPos = input.SelectedCompletionInfo.Range.Start
	}
	prefix := coreutil.GetRangeInString(fileContents, core.Range{
		Start: core.Position{Line: 0, Character: 0},
		End:   endPos,
	})
	if input.SelectedCompletionInfo != nil {
		prefix += input.SelectedCompletionInfo.Text
	}

	if input.InjectDetails != nil && *input.InjectDetails != "" {
		lines := strings.Split(prefix, "\n")
		detailsLines := strings.Split(*input.InjectDetails, "\n")
		prefix = strings.Join(lines[:len(lines)-1], "\n") + "\n" +
			lang.SingleLineComment + " " +
			strings.Join(detailsLines, "\n"+lang.SingleLineComment+" ") + "\n" +
			lines[len(lines)-1]
	}

	suffix := coreutil.GetRangeInString(fileContents, core.Range{
		Start: input.Pos,
		End:   core.Position{Line: len(fileLines) - 1, Character: math.MaxInt},
	})

	return prefix, suffix
}

// HelperVarsCreate 初始化并创建 HelperVars。
func HelperVarsCreate(ctx context.Context, input AutocompleteInput, options core.TabAutocompleteOptions, modelName string, ide core.IDE) (*HelperVars, error) {
	instance := &HelperVars{
		Input:     input,
		Options:   options,
		ModelName: modelName,
		ide:       ide,
		Filepath:  input.Filepath,
		Pos:       input.Pos,
		Lang:      coreutil.LanguageForFilepath(input.Filepath),
	}
	if err := instance.init(ctx); err != nil {
		return nil, err
	}
	return instance, nil
}

func (h *HelperVars) init(ctx context.Context) error {
	if h.initialized {
		return nil
	}

	workspaceUris, err := h.ide.GetWorkspaceDirs(ctx)
	if err != nil {
		return err
	}
	h.WorkspaceUris = workspaceUris

	if h.Input.ManuallyPassFileContents != nil {
		h.FileContents = *h.Input.ManuallyPassFileContents
	} else {
		contents, err := h.ide.ReadFile(ctx, h.Filepath)
		if err != nil {
			return err
		}
		h.FileContents = contents
	}

	h.FileLines = strings.Split(h.FileContents, "\n")

	// 构造完整前后缀（部分边界情况在此处理）
	h.FullPrefix, h.FullSuffix = ConstructInitialPrefixSuffix(h.Input, h.FileContents)

	h.PrunePrefixSuffix()

	if ast := GetAst(h.Filepath, h.FullPrefix+h.FullSuffix); ast != nil {
		h.TreePath = GetTreePathAtCursor(ast, len(h.FullPrefix))
	}

	h.initialized = true
	return nil
}

// PrunePrefixSuffix 按 token 预算裁剪前后缀并刷新 PrunedCaretWindow。
func (h *HelperVars) PrunePrefixSuffix() {
	maxPrefixTokens := int(float64(h.Options.MaxPromptTokens) * h.Options.PrefixPercentage)
	h.PrunedPrefix = llm.PruneLinesFromTop(h.FullPrefix, maxPrefixTokens, h.ModelName)

	maxSuffixTokens := math.Min(
		float64(h.Options.MaxPromptTokens-llm.CountTokens(h.PrunedPrefix, h.ModelName)),
		h.Options.MaxSuffixPercentage*float64(h.Options.MaxPromptTokens),
	)
	h.PrunedSuffix = llm.PruneLinesFromBottom(h.FullSuffix, int(maxSuffixTokens), h.ModelName)
	h.PrunedCaretWindow = h.PrunedPrefix + h.PrunedSuffix
}
