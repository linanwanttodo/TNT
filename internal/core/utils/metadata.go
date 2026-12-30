// agent 会话元数据工具：diff 统计、助手摘要提取、--id 读取与控制面上报。
//
// 来源：core/utils/metadata.ts
package utils

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// DiffStats 是 git diff 的新增/删除行数。
type DiffStats struct {
	Additions int `json:"additions"`
	Deletions int `json:"deletions"`
}

// CalculateDiffStats 从 unified diff 统计新增（+）与删除（-）行，跳过元数据行。
func CalculateDiffStats(diffContent string) DiffStats {
	if strings.TrimSpace(diffContent) == "" {
		return DiffStats{}
	}
	additions := 0
	deletions := 0
	for _, line := range strings.Split(diffContent, "\n") {
		// 文件头带空格："--- a/file" 或 "+++ b/file"；
		// 代码里的 "+++counter;" / "---counter;" 不算文件头。
		if (strings.HasPrefix(line, "+++") && (len(line) == 3 || line[3] == ' ')) ||
			(strings.HasPrefix(line, "---") && (len(line) == 3 || line[3] == ' ')) ||
			strings.HasPrefix(line, "@@") ||
			strings.HasPrefix(line, "diff ") ||
			strings.HasPrefix(line, "index ") ||
			strings.HasPrefix(line, "Binary files") {
			continue
		}
		if strings.HasPrefix(line, "+") {
			additions++
		} else if strings.HasPrefix(line, "-") {
			deletions++
		}
	}
	return DiffStats{Additions: additions, Deletions: deletions}
}

// ExtractSummary 从会话历史提取最后一条非空助手消息；过长会截断。
func ExtractSummary(history []core.ChatHistoryItem, maxLength ...int) *string {
	limit := 500
	if len(maxLength) > 0 && maxLength[0] > 0 {
		limit = maxLength[0]
	}
	if len(history) == 0 {
		return nil
	}
	for i := len(history) - 1; i >= 0; i-- {
		item := history[i]
		if item.Message.Role != "assistant" {
			continue
		}
		var content string
		switch value := item.Message.Content.(type) {
		case string:
			content = value
		default:
			encoded, err := json.Marshal(value)
			if err != nil {
				continue
			}
			content = string(encoded)
		}
		if strings.TrimSpace(content) == "" {
			continue
		}
		trimmed := strings.TrimSpace(content)
		if len(trimmed) <= limit {
			return &trimmed
		}
		short := trimmed[:max(0, limit-3)] + "..."
		return &short
	}
	return nil
}

// GetAgentIDFromArgs 读取命令行 --id 后的 agent ID；不存在返回空串。
func GetAgentIDFromArgs() string {
	for i, arg := range os.Args {
		if arg == "--id" && i+1 < len(os.Args) {
			return os.Args[i+1]
		}
	}
	return ""
}

// PostAgentMetadata 把元数据 POST 到控制面；失败只记录不抛错。
func PostAgentMetadata(ctx context.Context, agentID string, metadata map[string]any) {
	log := util.GetLogger()
	endpoint := fmt.Sprintf("agents/%s/metadata", agentID)
	fullURL := util.Env.APIBase + "/" + endpoint

	if agentID == "" {
		log.Debug("No agent ID provided, skipping metadata update")
		return
	}
	if len(metadata) == 0 {
		log.Debug("Empty metadata object, skipping metadata update")
		return
	}

	startTime := time.Now()
	keys := make([]string, 0, len(metadata))
	for key := range metadata {
		keys = append(keys, key)
	}
	log.Info(fmt.Sprintf("[metadata] POST %s", fullURL), map[string]any{"agentId": agentID, "metadataKeys": keys})
	log.Info("[metadata] Request body", map[string]any{"metadata": metadata})

	response, err := Post[map[string]any](ctx, endpoint, map[string]any{"metadata": metadata}, nil)
	duration := time.Since(startTime).Milliseconds()
	if err != nil {
		var apiErr *ApiRequestError
		if errors.As(err, &apiErr) {
			log.Warn(fmt.Sprintf("[metadata] Failed: %d %s (%dms) %s", apiErr.Status, apiErr.StatusText, duration, fullURL),
				map[string]any{"response": apiErr.Response})
			return
		}
		log.Warn(fmt.Sprintf("[metadata] Error: %s (%dms) %s", GetErrorString(err), duration, fullURL))
		return
	}
	if response.OK {
		log.Info(fmt.Sprintf("[metadata] Success: %d (%dms) %s", response.Status, duration, fullURL))
	} else {
		log.Warn(fmt.Sprintf("[metadata] Unexpected response: %d (%dms) %s", response.Status, duration, fullURL))
	}
}
