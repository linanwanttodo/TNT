// MCP 调用辅助：鉴权/瞬时错误识别、超时与重试、远程回退参数与未解析密钥提示。
//
// 来源：core/services/mcpUtils.ts
package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/util"
	configiface "github.com/linanwanttodo/TNT/internal/packages/config_yaml/interfaces"
	configload "github.com/linanwanttodo/TNT/internal/packages/config_yaml/load"
)

// MCPTransportError 表示带 HTTP 状态码的 MCP 传输错误。
type MCPTransportError struct {
	Code    int
	Message string
}

func (e *MCPTransportError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return fmt.Sprintf("MCP transport error %d", e.Code)
}

// IsAuthError 判断错误是否应触发令牌刷新或鉴权回退（含 401/405）。
func IsAuthError(err error) bool {
	if err == nil {
		return false
	}
	var transportErr *MCPTransportError
	if errors.As(err, &transportErr) {
		return transportErr.Code == 401 || transportErr.Code == 405
	}
	message := err.Error()
	return strings.Contains(message, "401") || strings.Contains(message, "405") || strings.Contains(message, "Unauthorized")
}

const (
	// DefaultMCPCallTimeoutMs 是每次 MCP SDK 调用的默认预算（10 分钟）。
	DefaultMCPCallTimeoutMs = 600_000
	// DefaultMCPRetryDelayMs 是瞬时失败单次重试前的等待。
	DefaultMCPRetryDelayMs = 500
)

// McpCallTimeoutMs 返回单次 MCP 调用超时。
func McpCallTimeoutMs() int {
	return util.ParseEnvNumber(os.Getenv("TNT_MCP_CALL_TIMEOUT_MS"), DefaultMCPCallTimeoutMs)
}

// McpRetryDelayMs 返回重试等待。
func McpRetryDelayMs() int {
	return util.ParseEnvNumber(os.Getenv("TNT_MCP_RETRY_DELAY_MS"), DefaultMCPRetryDelayMs)
}

// AbortableDelay 等待 ms 毫秒，调用方取消时立即结束。
func AbortableDelay(ctx context.Context, ms int) error {
	if ctx == nil {
		time.Sleep(time.Duration(ms) * time.Millisecond)
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	timer := time.NewTimer(time.Duration(ms) * time.Millisecond)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// BuildMcpRemoteArgs 返回 mcp-remote 回退参数；Supabase 托管服务器需显式 OAuth scope。
func BuildMcpRemoteArgs(rawURL string) []string {
	args := []string{"-y", "mcp-remote", rawURL}
	if strings.Contains(rawURL, "mcp.supabase.com") {
		scopes := strings.Join([]string{
			"organizations:read", "projects:read", "database:read", "analytics:read",
			"secrets:read", "edge_functions:read", "environment:read", "storage:read",
		}, " ")
		encoded, _ := json.Marshal(map[string]string{"scope": scopes})
		args = append(args, "--static-oauth-client-metadata", string(encoded))
	}
	return args
}

// MCPRequestCallOptions 是每次 SDK 调用的选项。
type MCPRequestCallOptions struct {
	Timeout                int
	ResetTimeoutOnProgress bool
	Context                context.Context
}

// McpRequestOptions 构造每次调用共享的 SDK 选项。
func McpRequestOptions(ctx context.Context) MCPRequestCallOptions {
	return MCPRequestCallOptions{
		Timeout:                McpCallTimeoutMs(),
		ResetTimeoutOnProgress: true,
		Context:                ctx,
	}
}

func isTransientStatusCode(code int) bool {
	return code == 408 || code == 429 || (code >= 500 && code != 501)
}

var transientNetworkPattern = regexp.MustCompile(`(?i)\b(?:ECONNRESET|ECONNREFUSED|EPIPE|ETIMEDOUT|EAI_AGAIN|EHOSTUNREACH|ENETUNREACH)\b|timed?\s*out|temporar(?:y|ily)\s+unavailable`)

// IsTransient 判断一次 MCP 调用是否失败到只需一次重试即可恢复。
func IsTransient(err error) bool {
	if err == nil {
		return false
	}
	var transportErr *MCPTransportError
	if errors.As(err, &transportErr) {
		return isTransientStatusCode(transportErr.Code)
	}
	return transientNetworkPattern.MatchString(err.Error())
}

// UnresolvedSecretNames 返回服务器配置引用了但环境未填充的密钥名。
func UnresolvedSecretNames(serverConfig any) []string {
	encoded, err := json.Marshal(serverConfig)
	if err != nil {
		return []string{}
	}
	variables := configload.GetTemplateVariables(string(encoded))
	names := []string{}
	for _, variable := range variables {
		if !strings.HasPrefix(variable, "secrets.") {
			continue
		}
		decoded, err := configiface.DecodeFQSN(strings.TrimPrefix(variable, "secrets."))
		if err == nil {
			names = append(names, decoded.SecretName)
		} else {
			names = append(names, strings.TrimPrefix(variable, "secrets."))
		}
	}
	return names
}

// UnresolvedSecretsMessage 生成未解析密钥的用户提示文案。
func UnresolvedSecretsMessage(serverName string, secretNames []string) string {
	return fmt.Sprintf(`%s MCP Server has unresolved secrets: %s
For personal use you can set the secret as an environment variable (e.g. in your shell profile or .tnt config) or pass it directly to the CLI environment.
TNT stores secrets locally and does not use an external hub.`, serverName, strings.Join(secretNames, ", "))
}

// UnresolvedSecretsWarning 返回未解析密钥警告；全部解析时为空串。
func UnresolvedSecretsWarning(serverConfig MCPServerConfig) string {
	names := UnresolvedSecretNames(serverConfig)
	if len(names) == 0 {
		return ""
	}
	return UnresolvedSecretsMessage(serverConfig.Name, names)
}
