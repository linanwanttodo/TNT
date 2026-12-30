// 上下文提供者加载测试。
//
// 来源：core/config/loadContextProviders.vitest.ts
package config

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

// testContextProvider 记录构造选项，便于断言工厂入参。
type testContextProvider struct {
	title   string
	options map[string]any
}

func (p *testContextProvider) Description() core.ContextProviderDescription {
	return core.ContextProviderDescription{Title: p.title, DisplayTitle: p.title}
}
func (p *testContextProvider) GetContextItems(ctx context.Context, query string, extras core.ContextProviderExtras) ([]core.ContextItem, error) {
	return nil, nil
}
func (p *testContextProvider) LoadSubmenuItems(ctx context.Context, args core.LoadSubmenuItemsArgs) ([]core.ContextSubmenuItem, error) {
	return nil, nil
}
func (p *testContextProvider) DeprecationMessage() *string { return nil }

func providerTitles(providers []core.IContextProvider) []string {
	titles := make([]string, 0, len(providers))
	for _, provider := range providers {
		titles = append(titles, provider.Description().Title)
	}
	return titles
}

func containsAll(haystack []string, needles ...string) bool {
	set := map[string]bool{}
	for _, item := range haystack {
		set[item] = true
	}
	for _, needle := range needles {
		if !set[needle] {
			return false
		}
	}
	return true
}

func resetContextProviderHooks(t *testing.T) {
	previous := contextProviderClassFromName
	previousFactories := defaultProviderFactories
	previousDocs := docsContextProviderFactory
	t.Cleanup(func() {
		contextProviderClassFromName = previous
		defaultProviderFactories = previousFactories
		docsContextProviderFactory = previousDocs
	})
}

func TestReturnsOnlyDefaultProvidersWhenConfigUndefinedOrEmpty(t *testing.T) {
	resetContextProviderHooks(t)
	for name, config := range map[string][]ConfigContextProvider{"undefined": nil, "empty": {}} {
		t.Run(name, func(t *testing.T) {
			providers, errs, err := LoadConfigContextProviders(config, false, "vscode")
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(errs) != 0 {
				t.Fatalf("unexpected errors: %+v", errs)
			}
			if len(providers) != 6 {
				t.Fatalf("providers = %d, want 6", len(providers))
			}
			if !containsAll(providerTitles(providers), "file", "current-file", "diff", "terminal", "problems", "rules") {
				t.Fatalf("missing default provider: %v", providerTitles(providers))
			}
		})
	}
}

func TestExcludesProblemsAndTerminalInJetbrains(t *testing.T) {
	resetContextProviderHooks(t)
	providers, errs, err := LoadConfigContextProviders([]ConfigContextProvider{}, false, "jetbrains")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(errs) != 0 {
		t.Fatalf("unexpected errors: %+v", errs)
	}
	if len(providers) != 4 {
		t.Fatalf("providers = %d, want 4", len(providers))
	}
	if !containsAll(providerTitles(providers), "file", "current-file", "diff", "rules") {
		t.Fatalf("titles = %v", providerTitles(providers))
	}
}

func TestReturnsDefaultPlusDocsWhenHasDocs(t *testing.T) {
	resetContextProviderHooks(t)
	providers, errs, err := LoadConfigContextProviders([]ConfigContextProvider{}, true, "vscode")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(errs) != 0 {
		t.Fatalf("unexpected errors: %+v", errs)
	}
	if len(providers) != 7 {
		t.Fatalf("providers = %d, want 7", len(providers))
	}
	if !containsAll(providerTitles(providers), "file", "current-file", "diff", "terminal", "problems", "rules", "docs") {
		t.Fatalf("titles = %v", providerTitles(providers))
	}
}

func TestLoadsProvidersFromConfigWithCorrectParams(t *testing.T) {
	resetContextProviderHooks(t)
	var captured map[string]any
	contextProviderClassFromName = func(name string) ContextProviderFactory {
		if name != "custom-provider" {
			return nil
		}
		return func(options map[string]any) core.IContextProvider {
			captured = options
			return &testContextProvider{title: "custom-provider", options: options}
		}
	}
	config := []ConfigContextProvider{{
		Provider: "custom-provider",
		Name:     "my-custom-provider",
		Params: map[string]any{
			"apiKey":  "test-key",
			"baseUrl": "https://api.example.com",
		},
	}}
	providers, errs, err := LoadConfigContextProviders(config, false, "vscode")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(errs) != 0 {
		t.Fatalf("unexpected errors: %+v", errs)
	}
	if len(providers) != 7 {
		t.Fatalf("providers = %d, want 7", len(providers))
	}
	want := map[string]any{"name": "my-custom-provider", "apiKey": "test-key", "baseUrl": "https://api.example.com"}
	if !reflect.DeepEqual(captured, want) {
		t.Fatalf("options = %#v, want %#v", captured, want)
	}
}

func TestHandlesMultipleProvidersInConfig(t *testing.T) {
	resetContextProviderHooks(t)
	captured := []map[string]any{}
	contextProviderClassFromName = func(name string) ContextProviderFactory {
		title := name
		return func(options map[string]any) core.IContextProvider {
			captured = append(captured, copyOptions(options))
			return &testContextProvider{title: title}
		}
	}
	config := []ConfigContextProvider{
		{Provider: "provider-1", Name: "first-provider", Params: map[string]any{"setting1": "value1"}},
		{Provider: "provider-2", Name: "second-provider", Params: map[string]any{"setting2": "value2"}},
	}
	providers, errs, err := LoadConfigContextProviders(config, false, "vscode")
	if err != nil || len(errs) != 0 {
		t.Fatalf("err=%v errs=%+v", err, errs)
	}
	if len(providers) != 8 {
		t.Fatalf("providers = %d, want 8", len(providers))
	}
	if !reflect.DeepEqual(captured[0], map[string]any{"name": "first-provider", "setting1": "value1"}) {
		t.Fatalf("first options = %#v", captured[0])
	}
	if !reflect.DeepEqual(captured[1], map[string]any{"name": "second-provider", "setting2": "value2"}) {
		t.Fatalf("second options = %#v", captured[1])
	}
}

func copyOptions(options map[string]any) map[string]any {
	copied := map[string]any{}
	for key, value := range options {
		copied[key] = value
	}
	return copied
}

func TestHandlesEmptyAndMissingParams(t *testing.T) {
	resetContextProviderHooks(t)
	captured := []map[string]any{}
	contextProviderClassFromName = func(name string) ContextProviderFactory {
		return func(options map[string]any) core.IContextProvider {
			captured = append(captured, copyOptions(options))
			return &testContextProvider{title: name}
		}
	}
	config := []ConfigContextProvider{
		{Provider: "no-params-provider", Name: "simple-provider", Params: map[string]any{}},
		{Provider: "provider-without-params", Name: "minimal-provider"},
	}
	_, errs, err := LoadConfigContextProviders(config, false, "vscode")
	if err != nil || len(errs) != 0 {
		t.Fatalf("err=%v errs=%+v", err, errs)
	}
	if !reflect.DeepEqual(captured[0], map[string]any{"name": "simple-provider"}) {
		t.Fatalf("first options = %#v", captured[0])
	}
	if !reflect.DeepEqual(captured[1], map[string]any{"name": "minimal-provider"}) {
		t.Fatalf("second options = %#v", captured[1])
	}
}

func TestAddsErrorForUnknownProvider(t *testing.T) {
	resetContextProviderHooks(t)
	contextProviderClassFromName = func(name string) ContextProviderFactory { return nil }
	config := []ConfigContextProvider{{Provider: "unknown-provider", Name: "test-provider", Params: map[string]any{}}}
	providers, errs, err := LoadConfigContextProviders(config, false, "vscode")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(errs) != 1 || errs[0].Fatal || errs[0].Message != "Unknown context provider unknown-provider" {
		t.Fatalf("errors = %+v", errs)
	}
	if len(providers) != 6 {
		t.Fatalf("providers = %d, want 6", len(providers))
	}
}

func TestHandlesMultipleAndMixedUnknownProviders(t *testing.T) {
	resetContextProviderHooks(t)
	contextProviderClassFromName = func(name string) ContextProviderFactory {
		if name == "valid-provider" {
			return func(options map[string]any) core.IContextProvider {
				return &testContextProvider{title: "valid-provider", options: options}
			}
		}
		return nil
	}
	config := []ConfigContextProvider{
		{Provider: "unknown-1", Name: "test-1"},
		{Provider: "unknown-2", Name: "test-2"},
		{Provider: "valid-provider", Name: "valid", Params: map[string]any{"key": "value"}},
	}
	providers, errs, err := LoadConfigContextProviders(config, false, "vscode")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(errs) != 2 {
		t.Fatalf("errors = %+v, want 2", errs)
	}
	if errs[0].Message != "Unknown context provider unknown-1" || errs[1].Message != "Unknown context provider unknown-2" {
		t.Fatalf("errors = %+v", errs)
	}
	if len(providers) != 7 {
		t.Fatalf("providers = %d, want 7", len(providers))
	}
}

func TestDoesNotDuplicateProvidersWhenConfigMatchesDefaults(t *testing.T) {
	resetContextProviderHooks(t)
	var captured map[string]any
	contextProviderClassFromName = func(name string) ContextProviderFactory {
		if name != "file" {
			return nil
		}
		return func(options map[string]any) core.IContextProvider {
			captured = options
			return &testContextProvider{title: "file", options: options}
		}
	}
	config := []ConfigContextProvider{{Provider: "file", Name: "custom-file-provider", Params: map[string]any{"maxFiles": 100}}}
	providers, errs, err := LoadConfigContextProviders(config, false, "vscode")
	if err != nil || len(errs) != 0 {
		t.Fatalf("err=%v errs=%+v", err, errs)
	}
	if len(providers) != 6 {
		t.Fatalf("providers = %d, want 6", len(providers))
	}
	fileProviders := 0
	for _, provider := range providers {
		if provider.Description().Title == "file" {
			fileProviders++
		}
	}
	if fileProviders != 1 {
		t.Fatalf("file providers = %d, want 1", fileProviders)
	}
	if !reflect.DeepEqual(captured, map[string]any{"name": "custom-file-provider", "maxFiles": 100}) {
		t.Fatalf("options = %#v", captured)
	}
}

func TestPreservesOrderWithConfiguredProvidersFirst(t *testing.T) {
	resetContextProviderHooks(t)
	contextProviderClassFromName = func(name string) ContextProviderFactory {
		return func(options map[string]any) core.IContextProvider {
			return &testContextProvider{title: "custom-provider"}
		}
	}
	config := []ConfigContextProvider{{Provider: "custom-provider", Name: "custom"}}
	providers, errs, err := LoadConfigContextProviders(config, false, "vscode")
	if err != nil || len(errs) != 0 {
		t.Fatalf("err=%v errs=%+v", err, errs)
	}
	if providers[0].Description().Title != "custom-provider" {
		t.Fatalf("first provider = %q", providers[0].Description().Title)
	}
	rest := providerTitles(providers[1:])
	want := []string{"file", "current-file", "diff", "terminal", "problems", "rules"}
	if strings.Join(rest, ",") != strings.Join(want, ",") {
		t.Fatalf("default order = %v, want %v", rest, want)
	}
}

func TestHandlesProviderConstructorThrowingError(t *testing.T) {
	resetContextProviderHooks(t)
	contextProviderClassFromName = func(name string) ContextProviderFactory {
		return func(options map[string]any) core.IContextProvider {
			panic(errors.New("Provider construction failed"))
		}
	}
	config := []ConfigContextProvider{{Provider: "failing-provider", Name: "failing"}}
	_, _, err := LoadConfigContextProviders(config, false, "vscode")
	if err == nil || !strings.Contains(err.Error(), "Provider construction failed") {
		t.Fatalf("err = %v", err)
	}
}

func TestHandlesProviderWithSameTitleAsDefaultButDifferentImplementation(t *testing.T) {
	resetContextProviderHooks(t)
	contextProviderClassFromName = func(name string) ContextProviderFactory {
		return func(options map[string]any) core.IContextProvider {
			return &testContextProvider{title: "file", options: options}
		}
	}
	config := []ConfigContextProvider{{Provider: "custom-file", Name: "my-file-provider", Params: map[string]any{"customParam": "value"}}}
	providers, errs, err := LoadConfigContextProviders(config, false, "vscode")
	if err != nil || len(errs) != 0 {
		t.Fatalf("err=%v errs=%+v", err, errs)
	}
	fileProviders := []*testContextProvider{}
	for _, provider := range providers {
		if provider.Description().Title == "file" {
			typed, ok := provider.(*testContextProvider)
			if !ok {
				t.Fatalf("unexpected provider type %T", provider)
			}
			fileProviders = append(fileProviders, typed)
		}
	}
	if len(fileProviders) != 1 {
		t.Fatalf("file providers = %d, want 1", len(fileProviders))
	}
	if !reflect.DeepEqual(fileProviders[0].options, map[string]any{"name": "my-file-provider", "customParam": "value"}) {
		t.Fatalf("options = %#v", fileProviders[0].options)
	}
}

func TestCallsDefaultProviderConstructorsOnceWithEmptyOptions(t *testing.T) {
	resetContextProviderHooks(t)
	counts := map[string]int{}
	recordedOptions := map[string]map[string]any{}
	for _, title := range []string{"file", "current-file", "diff", "terminal", "problems", "rules"} {
		providerTitle := title
		defaultProviderFactories[providerTitle] = func(options map[string]any) core.IContextProvider {
			counts[providerTitle]++
			recordedOptions[providerTitle] = copyOptions(options)
			return &testContextProvider{title: providerTitle}
		}
	}
	_, errs, err := LoadConfigContextProviders([]ConfigContextProvider{}, false, "vscode")
	if err != nil || len(errs) != 0 {
		t.Fatalf("err=%v errs=%+v", err, errs)
	}
	for _, title := range []string{"file", "current-file", "diff", "terminal", "problems", "rules"} {
		if counts[title] != 1 {
			t.Fatalf("%s constructed %d times, want 1", title, counts[title])
		}
		if len(recordedOptions[title]) != 0 {
			t.Fatalf("%s options = %#v, want empty", title, recordedOptions[title])
		}
	}
}
