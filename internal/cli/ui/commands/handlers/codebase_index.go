// /index 处理器：构建或报告代码库索引。
// 检索服务延迟加载（只在该命令运行时才碰到 sqlite/chunker）；构建在后台跑，
// `/index status` 报告索引进度，`/index embed` 列出并选择 embeddings 模型。
//
// 来源：extensions/cli/src/ui/commands/handlers/codebaseIndex.ts
package handlers

import (
	"context"
	"math"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/retrieval"
	"github.com/linanwanttodo/TNT/internal/core/ssh"
)

// HandleIndex 处理 /index [status|embed [model]]。
func HandleIndex(args []string) SlashCommandResult {
	if ssh.IsSshSession() {
		return SlashCommandResult{Output: i18n.T("ssh.indexUnavailable", nil), LocalOnly: true}
	}
	subcommand := ""
	if len(args) > 0 {
		subcommand = strings.ToLower(args[0])
	}
	if subcommand != "" && subcommand != "status" && subcommand != "embed" {
		return SlashCommandResult{Output: i18n.T("index.usage", nil)}
	}

	ctx := context.Background()
	service := retrieval.GetRetrievalService(ctx, "")

	if subcommand == "embed" {
		requested := ""
		if len(args) > 1 {
			requested = strings.TrimSpace(strings.Join(args[1:], " "))
		}
		return handleEmbed(ctx, service, requested)
	}

	if subcommand != "status" {
		service.StartIndexing(ctx, retrieval.UpdateOptions{})
		return SlashCommandResult{Output: i18n.T("index.started", nil)}
	}

	progress := service.IndexingProgress()
	if service.IsIndexing() {
		return SlashCommandResult{
			Output: i18n.T("index.progress", map[string]any{
				"percent": int(math.Round(progress.Progress * 100)),
				"desc":    progress.Desc,
			}),
		}
	}
	if progress.Status == "failed" {
		return SlashCommandResult{Output: i18n.T("index.failed", map[string]any{"message": progress.Desc})}
	}
	if !service.HasIndex(ctx) {
		// 跑过构建却什么也没留下 = 配置没有 codebase provider；
		// 从没跑过 = 用户应当自己发起构建。
		key := "index.statusMissing"
		if progress.Status == "done" {
			key = "index.disabled"
		}
		return SlashCommandResult{Output: i18n.T(key, nil)}
	}
	// 已有索引：配置是否选择了 embeddings 模型决定它是纯全文还是也支持语义搜索。
	if service.HasEmbeddingsModel(ctx) {
		return SlashCommandResult{Output: i18n.T("index.statusBuilt", nil)}
	}
	return SlashCommandResult{Output: i18n.T("index.statusFullTextOnly", nil)}
}

func handleEmbed(ctx context.Context, service *retrieval.RetrievalService, requested string) SlashCommandResult {
	// 用户刚改了 config.yaml 加模型，这里要重读配置而不是用缓存。
	service.RefreshConfig(ctx)

	if requested == "" {
		models := service.EmbeddingModels(ctx)
		if len(models) == 0 {
			return SlashCommandResult{Output: i18n.T("index.embedNone", nil)}
		}
		current := service.SelectedEmbeddingModel(ctx)
		currentLabel := i18n.T("index.embedUnset", nil)
		if current != nil {
			currentLabel = *current
		}
		lines := []string{i18n.T("index.embedList", map[string]any{"current": currentLabel})}
		for _, model := range models {
			lines = append(lines, "  "+cmdCyan(model))
		}
		lines = append(lines, "", cmdDim(i18n.T("index.embedUsage", nil)))
		return SlashCommandResult{Output: strings.Join(lines, "\n")}
	}

	applied := service.SelectEmbeddingModel(ctx, requested)
	if applied {
		return SlashCommandResult{Output: i18n.T("index.embedSelected", map[string]any{"name": requested})}
	}
	return SlashCommandResult{Output: i18n.T("index.embedUnknown", map[string]any{"name": requested})}
}
