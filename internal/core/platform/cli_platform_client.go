// Package platform 提供 CLI 的 PlatformClient 实现：按优先级从本地环境文件解析密钥，
// 本地找不到且已登录时才询问远端 API。
// 来源：core/platform/CLIPlatformClient.ts
package platform

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// PackageSlug 是 package 的 owner/name 标识。
// shortcut: FQSN/SecretResult 等类型暂时镜像 @tnt/config-yaml 的结构，待 batch 04 的 config_yaml 落盘后改为 import 其类型。
type PackageSlug struct {
	OwnerSlug   string `json:"ownerSlug"`
	PackageSlug string `json:"packageSlug"`
}

// FQSN 是 Fully Qualified Secret Name。
type FQSN struct {
	PackageSlugs []PackageSlug `json:"packageSlugs"`
	SecretName   string        `json:"secretName"`
}

// SecretType 是密钥所在位置的类型。
type SecretType string

const (
	SecretTypeUser        SecretType = "user"
	SecretTypePackage     SecretType = "package"
	SecretTypeOrg         SecretType = "organization"
	SecretTypeNotFound    SecretType = "not_found"
	SecretTypeModelsAddOn SecretType = "models_add_on"
	SecretTypeLocalEnv    SecretType = "local_env"
	SecretTypeProcessEnv  SecretType = "process_env"
)

// SecretLocation 描述密钥所在位置；字段按 secretType 取用。
type SecretLocation struct {
	SecretType  SecretType   `json:"secretType"`
	SecretName  string       `json:"secretName"`
	OrgSlug     string       `json:"orgSlug,omitempty"`
	PackageSlug *PackageSlug `json:"packageSlug,omitempty"`
	UserSlug    string       `json:"userSlug,omitempty"`
	BlockSlug   *PackageSlug `json:"blockSlug,omitempty"`
}

// SecretResult 是一次密钥解析的结果。
type SecretResult struct {
	Found          bool           `json:"found"`
	FQSN           FQSN           `json:"fqsn"`
	Value          string         `json:"value,omitempty"`
	SecretLocation SecretLocation `json:"secretLocation"`
}

// SyncSecretsRequest 是 syncSecrets API 的请求体。
type SyncSecretsRequest struct {
	FQSNS      []FQSN  `json:"fqsns"`
	OrgScopeID *string `json:"orgScopeId"`
}

// DefaultAPI 是平台 SDK 中本题用到的接口（TS 的 DefaultApiInterface）。
// shortcut: 仅声明 syncSecrets 一个方法，待 sdk 端口落盘后改为 import 完整接口。
type DefaultAPI interface {
	SyncSecrets(ctx context.Context, request SyncSecretsRequest) ([]*SecretResult, error)
}

// CLIPlatformClient 实现 PlatformClient。
type CLIPlatformClient struct {
	OrgScopeID  *string
	apiClient   DefaultAPI
	accessToken *string
}

// NewCLIPlatformClient 创建客户端；accessToken 为空指针等价于 TS 的 null。
func NewCLIPlatformClient(orgScopeID *string, apiClient DefaultAPI, accessToken *string) *CLIPlatformClient {
	return &CLIPlatformClient{OrgScopeID: orgScopeID, apiClient: apiClient, accessToken: accessToken}
}

func parseDotenv(content string) map[string]string {
	parsed := map[string]string{}
	scanner := bufio.NewScanner(strings.NewReader(content))
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		eq := strings.Index(line, "=")
		if eq < 0 {
			continue
		}
		key := strings.TrimSpace(line[:eq])
		value := strings.TrimSpace(line[eq+1:])
		if len(value) >= 2 {
			if (value[0] == '"' && value[len(value)-1] == '"') || (value[0] == '\'' && value[len(value)-1] == '\'') {
				value = value[1 : len(value)-1]
			}
		}
		// 行内注释：只有未加引号的值才截断。
		if !strings.HasPrefix(strings.TrimSpace(line[eq+1:]), `"`) && !strings.HasPrefix(strings.TrimSpace(line[eq+1:]), "'") {
			if idx := strings.Index(value, " #"); idx >= 0 {
				value = strings.TrimSpace(value[:idx])
			}
		}
		parsed[key] = value
	}
	return parsed
}

func (c *CLIPlatformClient) findSecretInEnvFile(filePath, secretName string) (string, bool) {
	if _, err := os.Stat(filePath); err != nil {
		return "", false
	}
	raw, err := os.ReadFile(filePath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error reading .env file at %s: %v\n", filePath, err)
		return "", false
	}
	value, ok := parseDotenv(string(raw))[secretName]
	if !ok || value == "" {
		return "", false
	}
	return value, true
}

func (c *CLIPlatformClient) findSecretInProcessEnv(fqsn FQSN) *SecretResult {
	if value := os.Getenv(fqsn.SecretName); value != "" {
		return &SecretResult{
			Found: true,
			FQSN:  fqsn,
			Value: value,
			SecretLocation: SecretLocation{
				SecretName: fqsn.SecretName,
				SecretType: SecretTypeLocalEnv,
			},
		}
	}
	return nil
}

func (c *CLIPlatformClient) findSecretInLocalEnvFiles(fqsn FQSN) *SecretResult {
	// 先看 process.env（优先级最高）。
	if result := c.findSecretInProcessEnv(fqsn); result != nil {
		return result
	}
	// 再按优先级检查 ~/.tnt/.env、<workspace>/.tnt/.env、<workspace>/.env。
	workspaceDir, err := os.Getwd()
	if err != nil {
		workspaceDir = "."
	}
	envPaths := []string{
		filepath.Join(continueHome(), ".env"),
		filepath.Join(workspaceDir, ".tnt", ".env"),
		filepath.Join(workspaceDir, ".env"),
	}
	for _, envPath := range envPaths {
		if value, ok := c.findSecretInEnvFile(envPath, fqsn.SecretName); ok {
			return &SecretResult{
				Found: true,
				FQSN:  fqsn,
				Value: value,
				SecretLocation: SecretLocation{
					SecretName: fqsn.SecretName,
					SecretType: SecretTypeLocalEnv,
				},
			}
		}
	}
	return nil
}

// ResolveFQSNs 解析一批密钥：本地命中优先，未命中的在已登录时批量询问 API。
func (c *CLIPlatformClient) ResolveFQSNs(ctx context.Context, fqsns []FQSN) []*SecretResult {
	if len(fqsns) == 0 {
		return []*SecretResult{}
	}
	results := make([]*SecretResult, len(fqsns))
	var unresolved []int
	for i, fqsn := range fqsns {
		if secret := c.findSecretInLocalEnvFiles(fqsn); secret != nil && secret.Found {
			results[i] = secret
		} else {
			unresolved = append(unresolved, i)
		}
	}
	// 未登录没有可询问的账号：CLI 是本地模式，不发未认证请求。
	if len(unresolved) > 0 && c.accessToken != nil && *c.accessToken != "" && c.apiClient != nil {
		unresolvedFqsns := make([]FQSN, 0, len(unresolved))
		for _, i := range unresolved {
			unresolvedFqsns = append(unresolvedFqsns, fqsns[i])
		}
		apiResults, err := c.apiClient.SyncSecrets(ctx, SyncSecretsRequest{
			FQSNS:      unresolvedFqsns,
			OrgScopeID: c.OrgScopeID,
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error resolving FQSNs through API: %v\n", err)
		} else {
			for j, result := range apiResults {
				if j < len(unresolved) && result != nil && result.Found {
					results[unresolved[j]] = result
				}
			}
		}
	}
	return results
}

// continueHome 等价于 env.continueHome。
// shortcut: 内联 globalDir 规则，待 internal/core/util/env 落盘后替换。
func continueHome() string {
	if dir := os.Getenv("TNT_GLOBAL_DIR"); dir != "" {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ".tnt"
	}
	return filepath.Join(home, ".tnt")
}
