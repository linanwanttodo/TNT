// 转录文本块的行预算与溢出落盘：超出行预算的内容写成会话内文件并返回提示。
//
// 来源：extensions/cli/src/ui/utils/blockBudget.ts
package utils

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/session"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

// MAX_BLOCK_LINES 是单个文本块在转录里最多显示的行数。
const MAX_BLOCK_LINES = 40

// maxKeptBlockOverflowPerSession 每个会话只保留最新这么多个溢出文件。
const maxKeptBlockOverflowPerSession = 50

// BlockLineBudget 返回一个文本块可显示的行数：终端一半，封顶 MAX_BLOCK_LINES，最小 1。
func BlockLineBudget(rows float64) int {
	half := 0
	if !math.IsNaN(rows) && !math.IsInf(rows, 0) {
		half = int(math.Floor(rows * 0.5))
	}
	if half < 1 {
		return 1
	}
	if half > MAX_BLOCK_LINES {
		return MAX_BLOCK_LINES
	}
	return half
}

// BlockPlan 是一个文本块按预算切分后的结果。
type BlockPlan struct {
	Shown    []string
	Overflow []string
}

// PlanBlock 在预算处切开文本块，超出部分为 overflow。
func PlanBlock(lines []string, budget int) BlockPlan {
	if len(lines) <= budget {
		return BlockPlan{Shown: lines, Overflow: []string{}}
	}
	when := len(lines) - budget
	return BlockPlan{Shown: lines[:budget], Overflow: lines[len(lines)-when:]}
}

var overflowSlugRe = regexp.MustCompile(`[^A-Za-z0-9._-]`)

func overflowFileName(toolName, text string) string {
	slugSource := toolName
	if slugSource == "" {
		slugSource = "block"
	}
	slug := overflowSlugRe.ReplaceAllString(slugSource, "_")
	sum := sha256.Sum256([]byte(text))
	digest := hex.EncodeToString(sum[:])[:16]
	return fmt.Sprintf("%s-%s.txt", slug, digest)
}

// BlockOverflowInput 是 BlockOverflowNotice 的入参。
type BlockOverflowInput struct {
	SessionID string
	ToolName  string
	Overflow  []string
}

// BlockOverflowNotice 把块放不下的内容写入会话目录并返回提示行：
// `[+3 lines → /home/you/.tnt/block-overflow/<session>/Bash-1a2b….txt]`。
// 写入失败返回空串（调用方退化为只打印行数）。
func BlockOverflowNotice(input BlockOverflowInput) (string, bool) {
	if len(input.Overflow) == 0 {
		return "", false
	}
	text := strings.Join(input.Overflow, "\n")
	if err := session.AssertSessionID(input.SessionID); err != nil {
		return "", false
	}
	dir := session.GetBlockOverflowDir(input.SessionID)
	candidate, err := utils.ResolveWithin(dir, overflowFileName(input.ToolName, text))
	if err != nil {
		return "", false
	}
	if _, statErr := os.Stat(candidate); statErr != nil {
		if writeErr := os.WriteFile(candidate, []byte(text+"\n"), 0o644); writeErr != nil {
			coreutil.SessionLog.Warn("Could not store block overflow", map[string]any{
				"toolName": input.ToolName,
				"error":    writeErr.Error(),
			})
			return "", false
		}
		utils.PruneOldest(dir, maxKeptBlockOverflowPerSession, nil)
	}
	return fmt.Sprintf("[+%d lines → %s]", len(input.Overflow), candidate), true
}

// overflowDirName 仅用于确认路径拼接语义与 filepath.Clean 一致。
var _ = filepath.Clean
