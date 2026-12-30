// 代码块应用入口：优先确定性应用，其次 unified diff，最后回退到 lazy apply。
//
// 来源：core/edit/lazy/applyCodeBlock.ts
package lazy

import (
	"context"
	"fmt"
	"iter"
	"os"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/diff"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// ApplyCodeBlockResult 是应用结果：是否即时应用 + 差异行流。
type ApplyCodeBlockResult struct {
	IsInstantApply     bool
	DiffLinesGenerator iter.Seq[core.DiffLine]
}

func canUseInstantApply(filename string) bool {
	ext := util.GetURIFileExtension(filename)
	_, ok := util.SupportedLanguages[ext]
	return ok
}

// ApplyCodeBlock 把模型输出的代码块应用到旧文件。
func ApplyCodeBlock(
	ctx context.Context,
	oldFile, newLazyFile, filename string,
	llm LazyLLM,
) (ApplyCodeBlockResult, error) {
	if canUseInstantApply(filename) {
		diffLines, err := DeterministicApplyLazyEdit(ctx, DeterministicApplyLazyEditOptions{
			OldFile:             oldFile,
			NewLazyFile:         newLazyFile,
			Filename:            filename,
			OnlyFullFileRewrite: true,
		})
		if err != nil {
			return ApplyCodeBlockResult{}, err
		}
		if diffLines != nil {
			return ApplyCodeBlockResult{
				IsInstantApply:     true,
				DiffLinesGenerator: diff.GenerateLines(diffLines),
			}, nil
		}
	}

	if IsUnifiedDiffFormat(newLazyFile) {
		diffLines, err := ApplyUnifiedDiff(oldFile, newLazyFile)
		if err == nil {
			return ApplyCodeBlockResult{
				IsInstantApply:     true,
				DiffLinesGenerator: diff.GenerateLines(diffLines),
			}, nil
		}
		fmt.Fprintf(os.Stderr, "Failed to apply unified diff %v\n", err)
	}

	lines, err := StreamLazyApply(ctx, oldFile, filename, newLazyFile, llm)
	if err != nil {
		return ApplyCodeBlockResult{}, err
	}
	return ApplyCodeBlockResult{
		IsInstantApply:     false,
		DiffLinesGenerator: lines,
	}, nil
}
