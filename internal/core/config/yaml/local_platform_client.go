// 本地平台密钥客户端：按 ~/.tnt/.env、<workspace>/.tnt/.env、<workspace>/.env、
// process.env 的顺序查找 secret（FQSN）。
//
// 来源：core/config/yaml/LocalPlatformClient.ts
package yaml

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	coreconfig "github.com/linanwanttodo/TNT/internal/core/config"
)

// PackageSlug 是 FQSN 里的 owner/package 标识。
type PackageSlug struct {
	OwnerSlug   string `json:"ownerSlug"`
	PackageSlug string `json:"packageSlug"`
}

// FQSN 是 "fully qualified secret name"。
type FQSN struct {
	PackageSlugs []PackageSlug `json:"packageSlugs"`
	SecretName   string        `json:"secretName"`
}

// SecretType 是密钥来源枚举。
type SecretType string

const (
	SecretTypeLocalEnv   SecretType = "localEnv"
	SecretTypeProcessEnv SecretType = "processEnv"
)

// SecretLocation 记录密钥来自哪里。
type SecretLocation struct {
	SecretName string     `json:"secretName"`
	SecretType SecretType `json:"secretType"`
}

// SecretResult 是一次解析结果。
type SecretResult struct {
	Found          bool            `json:"found"`
	FQSN           FQSN            `json:"fqsn"`
	Value          string          `json:"value"`
	SecretLocation *SecretLocation `json:"secretLocation,omitempty"`
}

// LocalPlatformClient 从本地 .env 文件与进程环境解析密钥。
type LocalPlatformClient struct {
	ide core.IDE
}

// NewLocalPlatformClient 构造客户端。
func NewLocalPlatformClient(ide core.IDE) *LocalPlatformClient {
	return &LocalPlatformClient{ide: ide}
}

func (c *LocalPlatformClient) findSecretInEnvFiles(ctx context.Context, fqsn FQSN) *SecretResult {
	secretValue := c.findSecretInLocalEnvFile(fqsn)
	if secretValue == nil {
		secretValue = c.findSecretInWorkspaceEnvFiles(ctx, fqsn, true)
	}
	if secretValue == nil {
		secretValue = c.findSecretInWorkspaceEnvFiles(ctx, fqsn, false)
	}
	if secretValue != nil {
		return &SecretResult{
			Found: true,
			FQSN:  fqsn,
			Value: *secretValue,
			SecretLocation: &SecretLocation{
				SecretName: fqsn.SecretName,
				SecretType: SecretTypeLocalEnv,
			},
		}
	}
	return nil
}

func (c *LocalPlatformClient) findSecretInLocalEnvFile(fqsn FQSN) *string {
	dotEnv := coreconfig.TntDotEnv()
	if value, ok := dotEnv[fqsn.SecretName]; ok {
		return &value
	}
	return nil
}

func parseDotEnvText(content string) map[string]string {
	out := map[string]string{}
	for _, rawLine := range strings.Split(content, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		eq := strings.IndexByte(line, '=')
		if eq <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:eq])
		value := strings.TrimSpace(line[eq+1:])
		if len(value) >= 2 && value[0] == '"' && value[len(value)-1] == '"' {
			value = value[1 : len(value)-1]
		} else if len(value) >= 2 && value[0] == '\'' && value[len(value)-1] == '\'' {
			value = value[1 : len(value)-1]
		} else if idx := strings.Index(value, " #"); idx >= 0 {
			value = strings.TrimSpace(value[:idx])
		}
		out[key] = value
	}
	return out
}

func (c *LocalPlatformClient) findSecretInWorkspaceEnvFiles(ctx context.Context, fqsn FQSN, insideGlobalDir bool) *string {
	workspaceDirs, err := c.ide.GetWorkspaceDirs(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error searching workspace .env files: %s\n", err)
		return nil
	}
	for _, folder := range workspaceDirs {
		segments := []string{".env"}
		if insideGlobalDir {
			segments = []string{".tnt", ".env"}
		}
		envFilePath := joinPathsToURI(folder, segments...)
		exists, err := c.ide.FileExists(ctx, envFilePath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error reading workspace .env file at %s: %s\n", envFilePath, err)
			continue
		}
		if !exists {
			continue
		}
		envContent, err := c.ide.ReadFile(ctx, envFilePath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error reading workspace .env file at %s: %s\n", envFilePath, err)
			continue
		}
		env := parseDotEnvText(envContent)
		if value, ok := env[fqsn.SecretName]; ok {
			return &value
		}
	}
	return nil
}

// ResolveFQSNs 依次解析每个 FQSN；找不到的位置为 nil。
func (c *LocalPlatformClient) ResolveFQSNs(ctx context.Context, fqsns []FQSN) []*SecretResult {
	if len(fqsns) == 0 {
		return []*SecretResult{}
	}
	results := make([]*SecretResult, len(fqsns))
	for i, fqsn := range fqsns {
		secretResult := c.findSecretInEnvFiles(ctx, fqsn)
		// .env 文件中没有时尝试 process.env。
		if secretResult == nil || !secretResult.Found {
			if value, ok := os.LookupEnv(fqsn.SecretName); ok {
				secretResult = &SecretResult{
					Found: true,
					FQSN:  fqsn,
					Value: value,
					SecretLocation: &SecretLocation{
						SecretName: fqsn.SecretName,
						SecretType: SecretTypeProcessEnv,
					},
				}
			}
		}
		results[i] = secretResult
	}
	return results
}

func joinPathsToURI(baseURI string, segments ...string) string {
	base := baseURI
	if !strings.HasSuffix(base, "/") {
		base += "/"
	}
	var parts []string
	for _, segment := range segments {
		if segment == "" {
			continue
		}
		parts = append(parts, strings.Trim(segment, "/"))
	}
	return base + strings.Join(parts, "/")
}
