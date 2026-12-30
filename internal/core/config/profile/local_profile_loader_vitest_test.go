// LocalProfileLoader 测试：覆盖文件预读内容透传与 configName 更新标题。
//
// 来源：core/config/profile/LocalProfileLoader.vitest.ts
package profile

import (
	"context"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	coreconfig "github.com/linanwanttodo/TNT/internal/core/config"
)

type capturedCall struct {
	options DoLoadConfigOptions
}

func stubLoader(result ConfigResult, captured *[]capturedCall) func(context.Context, DoLoadConfigOptions) (ConfigResult, error) {
	return func(ctx context.Context, options DoLoadConfigOptions) (ConfigResult, error) {
		if captured != nil {
			*captured = append(*captured, capturedCall{options: options})
		}
		return result, nil
	}
}

func TestPassesPreReadContentInPackageIdentifier(t *testing.T) {
	var calls []capturedCall
	original := callDoLoadConfig
	defer func() { callDoLoadConfig = original }()
	callDoLoadConfig = stubLoader(ConfigResult{}, &calls)

	overrideFile := &OverrideAssistantFile{
		Path:    "vscode-remote://wsl+Ubuntu/home/user/.tnt/agents/test.yaml",
		Content: "name: Test\nversion: 1.0.0\nschema: v1\n",
	}
	loader := NewLocalProfileLoader(nil, nil, overrideFile)
	if _, err := loader.DoLoadConfig(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 1 {
		t.Fatalf("expected one load call, got %d", len(calls))
	}
	identifier := calls[0].options.PackageIdentifier
	if identifier.URIType != "file" || identifier.FileURI != overrideFile.Path {
		t.Fatalf("unexpected identifier: %+v", identifier)
	}
	if identifier.Content == nil || *identifier.Content != overrideFile.Content {
		t.Fatalf("pre-read content not passed: %+v", identifier.Content)
	}
}

func TestNoContentWithoutOverrideFile(t *testing.T) {
	var calls []capturedCall
	original := callDoLoadConfig
	defer func() { callDoLoadConfig = original }()
	callDoLoadConfig = stubLoader(ConfigResult{}, &calls)

	loader := NewLocalProfileLoader(nil, nil, nil)
	if _, err := loader.DoLoadConfig(context.Background()); err != nil {
		t.Fatal(err)
	}
	identifier := calls[0].options.PackageIdentifier
	if identifier.URIType != "file" || identifier.Content != nil {
		t.Fatalf("unexpected identifier: %+v", identifier)
	}
}

func TestUpdatesTitleFromConfigNameWhenAvailable(t *testing.T) {
	original := callDoLoadConfig
	defer func() { callDoLoadConfig = original }()
	callDoLoadConfig = stubLoader(ConfigResult{
		Config:     &core.TntConfig{},
		ConfigName: "My Custom Config",
	}, nil)

	loader := NewLocalProfileLoader(nil, nil, nil)
	if loader.GetDescription().Title != "Main Config" {
		t.Fatalf("default title changed: %q", loader.GetDescription().Title)
	}
	if _, err := loader.DoLoadConfig(context.Background()); err != nil {
		t.Fatal(err)
	}
	if loader.GetDescription().Title != "My Custom Config" {
		t.Fatalf("title not updated: %q", loader.GetDescription().Title)
	}
}

func TestKeepsDefaultTitleWithoutConfigName(t *testing.T) {
	original := callDoLoadConfig
	defer func() { callDoLoadConfig = original }()
	callDoLoadConfig = stubLoader(ConfigResult{Config: &core.TntConfig{}}, nil)

	loader := NewLocalProfileLoader(nil, nil, nil)
	if _, err := loader.DoLoadConfig(context.Background()); err != nil {
		t.Fatal(err)
	}
	if loader.GetDescription().Title != "Main Config" {
		t.Fatalf("title changed unexpectedly: %q", loader.GetDescription().Title)
	}
	_ = coreconfig.ConfigValidationError{}
}
