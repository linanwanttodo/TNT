// 本文件：OpenCode Zen/Go 适配器（OpenAI 兼容 + 每机稳定的会话标识头）。
// 来源：packages/openai-adapters/src/apis/OpenCode.ts
package apis

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/user"

	"github.com/linanwanttodo/TNT/internal/packages/config_types"
)

// OPENCODE_ZEN_BASE_URL、OPENCODE_GO_BASE_URL 是两套端点的默认基地址。
const (
	OPENCODEZENBaseURL = "https://opencode.ai/zen/v1/"
	OPENCODEGOBaseURL  = "https://opencode.ai/zen/go/v1/"
)

// OpenCodeSessionID 返回每台机器稳定的安装标识（可用 TNT_INSTALL_ID 覆盖）。
func OpenCodeSessionID() string {
	if installID := os.Getenv("TNT_INSTALL_ID"); installID != "" {
		return installID
	}
	name := "tnt"
	if current, err := user.Current(); err == nil && current.Username != "" {
		name = current.Username
	}
	hostname, _ := os.Hostname()
	sum := sha256.Sum256([]byte(hostname + ":" + name))
	return hex.EncodeToString(sum[:])[:32]
}

// OpenCodeHeaders 返回 OpenCode 需要的请求头。
func OpenCodeHeaders() map[string]string {
	return map[string]string{"x-opencode-session": OpenCodeSessionID()}
}

// OpenCodeApi 复用 OpenAI 适配器并附加会话头。
type OpenCodeApi struct {
	*OpenAIApi
}

// NewOpenCodeApi 构造 OpenCode 适配器；baseURL 为空时用 Zen 端点。
func NewOpenCodeApi(config LlmConfig, baseURL string) *OpenCodeApi {
	if baseURL == "" {
		baseURL = OPENCODEZENBaseURL
	}
	if config.APIKey == "" {
		config.APIKey = "opencode"
	}
	if config.APIBase == "" {
		config.APIBase = baseURL
	}
	headers := map[string]string{}
	for k, v := range OpenCodeHeaders() {
		headers[k] = v
	}
	if config.RequestOptions == nil {
		config.RequestOptions = &config_types.RequestOptions{}
	}
	for k, v := range config.RequestOptions.Headers {
		headers[k] = v
	}
	copied := *config.RequestOptions
	copied.Headers = headers
	config.RequestOptions = &copied
	return &OpenCodeApi{OpenAIApi: NewOpenAIApi(config)}
}
