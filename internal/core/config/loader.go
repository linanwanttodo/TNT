// 精简的 CLI 配置加载器：按优先级确定配置来源并加载，合并统一 settings 的模型。
// 来源：core/config/loader.ts
package config

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// PackageIdentifier 对应 @tnt/config-yaml 的 PackageIdentifier。
// shortcut: batch 04 落盘后改为引用 packages/config_yaml。
type PackageIdentifier struct {
	URIType string `json:"uriType"`
	FileURI string `json:"fileUri"`
}

// DefaultApiInterface 是平台 SDK 客户端的接口占位。
// shortcut: batch 05 SDK 客户端未落盘，先用空接口。
type DefaultApiInterface any

// CLIPlatformClient 是配置加载所持的平台客户端（对应 core/platform/CLIPlatformClient.ts）。
// shortcut: 平台客户端尚未落盘，先保留构造参数。
type CLIPlatformClient struct {
	OrganizationID *string
	API            DefaultApiInterface
	AccessToken    *string
}

// ConfigSource 描述配置来源。
type ConfigSource struct {
	// Type 为 "cli-flag"、"local-config-yaml" 或 "no-config"。
	Type string `json:"type"`
	Path string `json:"path,omitempty"`
}

// ConfigLoadResult 是配置加载结果。
type ConfigLoadResult struct {
	Config        AssistantUnrolled `json:"config"`
	Source        ConfigSource      `json:"source"`
	SelectedModel *string           `json:"selectedModel,omitempty"`
}

// UnrollResult 是 config-yaml unroll 的结果投影。
type UnrollResult struct {
	Config *AssistantUnrolled
	Errors []ConfigValidationError
}

// 以下钩子对应尚未落盘的 config-yaml unroll 与 settings 合并实现。
// shortcut: 待 batch 04 unroll 与 03.2/03.3 settingsModels 落盘后注入。
var (
	unrollAssistantFromContentHook = func(ctx context.Context, fileURI, content string, injectBlocks []PackageIdentifier, accessToken, organizationID *string, apiClient DefaultApiInterface) (UnrollResult, error) {
		return UnrollResult{}, errors.New("config-yaml unroll is not available yet")
	}
	unrollAssistantHook = func(ctx context.Context, packageIdentifier PackageIdentifier, injectBlocks []PackageIdentifier, accessToken, organizationID *string, apiClient DefaultApiInterface) (UnrollResult, error) {
		return UnrollResult{}, errors.New("config-yaml unroll is not available yet")
	}
	mergeSettingsModelsHook = func(ctx context.Context, config AssistantUnrolled, cwd string) (AssistantUnrolled, error) {
		return config, nil
	}
	readSettingsModelHook     = func() *string { return nil }
	loadSettingsMigrationHook = func(cwd string) {}
)

// LoadConfiguration 按明确优先级加载配置。
func LoadConfiguration(ctx context.Context, cliConfigPath *string, apiClient DefaultApiInterface, injectBlocks []PackageIdentifier, isHeadless *bool) (ConfigLoadResult, error) {
	var organizationID *string = nil
	var accessToken *string = nil

	configSource := determineConfigSource(cliConfigPath, isHeadless)

	loaded, err := loadFromSource(ctx, configSource, accessToken, organizationID, apiClient, injectBlocks)
	if err != nil {
		return ConfigLoadResult{}, err
	}

	config := loaded
	if configSource.Type != "cli-flag" {
		config, err = mergeSettingsModelsIntoConfig(ctx, loaded, currentWorkingDir())
		if err != nil {
			return ConfigLoadResult{}, err
		}
	}

	return ConfigLoadResult{
		Config:        config,
		Source:        configSource,
		SelectedModel: selectedModelOf(configSource),
	}, nil
}

func currentWorkingDir() string {
	if cwd, err := os.Getwd(); err == nil {
		return cwd
	}
	return ""
}

// selectedModelOf 返回被加载文件里的 `model:` 键；注入块拼出的配置没有文件、也没有选择。
func selectedModelOf(source ConfigSource) *string {
	if source.Type == "cli-flag" {
		return ReadSelectedModelName(source.Path)
	}
	return ReadSelectedModelName()
}

// mergeSettingsModelsIntoConfig 把统一 settings 的模型合并进已加载的 assistant 配置。
func mergeSettingsModelsIntoConfig(_ context.Context, config AssistantUnrolled, cwd string) (AssistantUnrolled, error) {
	encoded, err := json.Marshal(config)
	if err != nil {
		return config, err
	}
	asMap := map[string]any{}
	if err := json.Unmarshal(encoded, &asMap); err != nil {
		return config, err
	}
	merged, err := MergeSettingsModels(asMap, cwd)
	if err != nil {
		return config, err
	}
	reencoded, err := json.Marshal(merged)
	if err != nil {
		return config, err
	}
	var result AssistantUnrolled
	if err := json.Unmarshal(reencoded, &result); err != nil {
		return config, err
	}
	return result, nil
}

// determineConfigSource 决定配置来源：--config > 本地 config.yaml > 无配置。
func determineConfigSource(cliConfigPath *string, _ *bool) ConfigSource {
	if cliConfigPath != nil && *cliConfigPath != "" {
		return ConfigSource{Type: "cli-flag", Path: *cliConfigPath}
	}
	defaultConfigPath := filepath.Join(util.Env.ContinueHome(), "config.yaml")
	if _, err := os.Stat(defaultConfigPath); err == nil {
		return ConfigSource{Type: "local-config-yaml"}
	}
	return ConfigSource{Type: "no-config"}
}

func loadFromSource(ctx context.Context, source ConfigSource, accessToken, organizationID *string, apiClient DefaultApiInterface, injectBlocks []PackageIdentifier) (AssistantUnrolled, error) {
	switch source.Type {
	case "cli-flag":
		return loadFromCliFlag(ctx, source.Path, accessToken, organizationID, apiClient, injectBlocks)
	case "local-config-yaml":
		return loadLocalConfigYaml(ctx, accessToken, organizationID, apiClient, injectBlocks)
	case "no-config":
		// 无配置时完全不联网：注入块之外为空配置，由更上层决定是否进入引导。
		return UnrollPackageIdentifiersAsConfigYaml(ctx, injectBlocks, accessToken, organizationID, apiClient)
	default:
		return AssistantUnrolled{}, fmt.Errorf("%s", i18n.T("config.unknownConfigSourceType", map[string]any{"type": source.Type}))
	}
}

func loadFromCliFlag(ctx context.Context, configPath string, accessToken, organizationID *string, apiClient DefaultApiInterface, injectBlocks []PackageIdentifier) (AssistantUnrolled, error) {
	if IsFilePath(configPath) {
		return loadConfigYaml(ctx, configPath, accessToken, organizationID, apiClient, injectBlocks)
	}
	return AssistantUnrolled{}, fmt.Errorf("%s", i18n.T("config.slugRemoved", nil))
}

func loadLocalConfigYaml(ctx context.Context, accessToken, organizationID *string, apiClient DefaultApiInterface, injectBlocks []PackageIdentifier) (AssistantUnrolled, error) {
	defaultConfigPath := filepath.Join(util.Env.ContinueHome(), "config.yaml")
	return loadConfigYaml(ctx, defaultConfigPath, accessToken, organizationID, apiClient, injectBlocks)
}

// UnrollPackageIdentifiersAsConfigYaml 用注入块拼出配置（不读本地文件）。
func UnrollPackageIdentifiersAsConfigYaml(ctx context.Context, packageIdentifiers []PackageIdentifier, accessToken, organizationID *string, apiClient DefaultApiInterface) (AssistantUnrolled, error) {
	unrollResult, err := unrollAssistantFromContentHook(
		ctx,
		"",
		"name: Agent\nschema: v1\nversion: 0.0.1",
		packageIdentifiers,
		accessToken,
		organizationID,
		apiClient,
	)
	if err != nil {
		return AssistantUnrolled{}, err
	}
	for _, item := range unrollResult.Errors {
		if item.Fatal {
			return AssistantUnrolled{}, fmt.Errorf("%s", i18n.T("config.failedToLoadConfigWithReason", map[string]any{"reason": item.Message}))
		}
	}
	if unrollResult.Config == nil {
		return AssistantUnrolled{}, fmt.Errorf("%s", i18n.T("config.failedToLoadConfig", nil))
	}
	return *unrollResult.Config, nil
}

func unrollAssistantWithConfig(ctx context.Context, packageIdentifier PackageIdentifier, accessToken, organizationID *string, apiClient DefaultApiInterface, injectBlocks []PackageIdentifier) (AssistantUnrolled, error) {
	unrollResult, err := unrollAssistantHook(ctx, packageIdentifier, injectBlocks, accessToken, organizationID, apiClient)
	if err != nil {
		return AssistantUnrolled{}, err
	}
	if unrollResult.Config == nil {
		return AssistantUnrolled{}, fmt.Errorf("%s", i18n.T("config.failedToLoadConfigDetails", map[string]any{"details": fmt.Sprint(unrollResult.Errors)}))
	}
	if len(unrollResult.Errors) > 0 {
		var warnings string
		if len(unrollResult.Errors) > 1 {
			parts := make([]string, 0, len(unrollResult.Errors))
			for _, detail := range unrollResult.Errors {
				parts = append(parts, "\n- "+detail.Message)
			}
			warnings = strings.Join(parts, "")
		} else {
			warnings = unrollResult.Errors[0].Message
		}
		fmt.Println(i18n.T("common.warningDetail", map[string]any{"detail": warnings}))
	}
	return *unrollResult.Config, nil
}

func loadConfigYaml(ctx context.Context, filePath string, accessToken, organizationID *string, apiClient DefaultApiInterface, injectBlocks []PackageIdentifier) (AssistantUnrolled, error) {
	return unrollAssistantWithConfig(ctx, PackageIdentifier{URIType: "file", FileURI: filePath}, accessToken, organizationID, apiClient, injectBlocks)
}

var windowsAbsPathPattern = regexp.MustCompile(`^[A-Za-z]:[/\\]`)

// IsFilePath 判断配置路径是本地文件还是 assistant slug。
func IsFilePath(configPath string) bool {
	return strings.HasPrefix(configPath, ".") ||
		strings.HasPrefix(configPath, "/") ||
		strings.HasPrefix(configPath, "~") ||
		windowsAbsPathPattern.MatchString(configPath) ||
		strings.HasPrefix(configPath, `\\`) ||
		strings.Contains(configPath, ".yaml") ||
		strings.Contains(configPath, ".yml") ||
		strings.Contains(configPath, ".json")
}
