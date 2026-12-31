// 会话检索工具的注入点：把本地 FTS 检索接到 tools.SessionSearchFunc。
package session

import "github.com/linanwanttodo/TNT/internal/core/tools"

func init() {
	tools.SessionSearchFunc = func(query string, limit int) (string, error) {
		hits, err := SearchSessions(query, limit)
		if err != nil {
			return "", err
		}
		return FormatSessionSearchHits(query, hits), nil
	}
}
