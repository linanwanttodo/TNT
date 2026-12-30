// 文件用途：生成/复用进程级安全标识 UUID，嵌入 LLM 提示词用于隔离注入。
// 来源：core/llm/utils/getSecureID.ts
package utils

import (
	"sync"

	"github.com/google/uuid"
)

var (
	secureIDUUID string
	secureIDMu   sync.Mutex
)

// GetSecureID 返回 "<!-- SID: <uuid> -->"；首次调用生成 UUID v4，之后复用同一个。
func GetSecureID() string {
	secureIDMu.Lock()
	if secureIDUUID == "" {
		secureIDUUID = uuid.NewString()
	}
	id := secureIDUUID
	secureIDMu.Unlock()
	return "<!-- SID: " + id + " -->"
}
