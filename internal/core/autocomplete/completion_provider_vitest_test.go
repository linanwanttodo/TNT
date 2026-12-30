// CompletionProvider 的防抖/取消/设置优先级测试。
//
// 来源：core/autocomplete/CompletionProvider.vitest.ts
package autocomplete

import (
	"context"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	autocompleteutil "github.com/linanwanttodo/TNT/internal/core/autocomplete/util"
	"github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/llm/llms"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

type stubAutocompleteCache struct{}

func (stubAutocompleteCache) Get(string) (string, bool) { return "", false }
func (stubAutocompleteCache) Put(string, string)        {}
func (stubAutocompleteCache) Close() error              { return nil }

type staticConfigLoader struct {
	cfg *core.TntConfig
}

func (l *staticConfigLoader) LoadConfig(ctx context.Context) config.ConfigResult[core.TntConfig] {
	return config.ConfigResult[core.TntConfig]{Config: l.cfg}
}

type completionProviderTestIde struct {
	*util.FileSystemIde
}

func (t *completionProviderTestIde) OnDidChangeActiveTextEditor(callback func(fileURI string)) {}
func (t *completionProviderTestIde) GetWorkspaceDirs(ctx context.Context) ([]string, error) {
	return []string{}, nil
}
func (t *completionProviderTestIde) ReadFile(ctx context.Context, fileURI string) (string, error) {
	return "const x = ", nil
}
func (t *completionProviderTestIde) GetRepoName(ctx context.Context, dir string) (string, error) {
	return "repo", nil
}
func (t *completionProviderTestIde) GetUniqueID(ctx context.Context) (string, error) {
	return "unique", nil
}
func (t *completionProviderTestIde) GetIdeInfo(ctx context.Context) (core.IdeInfo, error) {
	return core.IdeInfo{IdeType: "vscode"}, nil
}

type fimTestLLM struct {
	*llms.MockLLM
	streamFim func(ctx context.Context, emit func(string) error) error
	fimCalls  int32
}

func (m *fimTestLLM) SupportsFim() bool { return true }

func (m *fimTestLLM) StreamFim(ctx context.Context, prefix, suffix string, options *core.LLMFullCompletionOptions, emit func(string) error) (core.PromptLog, error) {
	atomic.AddInt32(&m.fimCalls, 1)
	if m.streamFim != nil {
		return core.PromptLog{}, m.streamFim(ctx, emit)
	}
	return core.PromptLog{}, emit("1 + 1")
}

func buildTestCompletionProvider(t *testing.T, hostSettings *FimHostSettings, modelAutocompleteOptions *core.TabAutocompleteOptions, streamFim func(ctx context.Context, emit func(string) error) error) (*CompletionProvider, *fimTestLLM) {
	mock := llms.NewMockLLM(core.LLMOptions{Model: "fim-test-model", AutocompleteOptions: modelAutocompleteOptions})
	testLLM := &fimTestLLM{MockLLM: mock, streamFim: streamFim}

	transform := false
	cfg := &core.TntConfig{
		TabAutocompleteOptions: &core.TabAutocompleteOptions{
			UseCache:        false,
			Transform:       &transform,
			DebounceDelay:   30,
			MaxPromptTokens: 1024,
		},
	}
	configLoader := &staticConfigLoader{cfg: cfg}
	ide := &completionProviderTestIde{FileSystemIde: util.NewFileSystemIde(t.TempDir(), "vscode")}

	var hostFn func() (*FimHostSettings, error)
	if hostSettings != nil {
		hostFn = func() (*FimHostSettings, error) { return hostSettings, nil }
	}

	provider := NewCompletionProvider(
		configLoader,
		ide,
		func(ctx context.Context) (core.ILLM, error) { return testLLM, nil },
		func(e error) {},
		func(ctx context.Context, filepath, contents string, cursorIndex int, ide core.IDE, lang util.LanguageInfo) ([]autocompleteutil.AutocompleteCodeSnippet, error) {
			return nil, nil
		},
		hostFn,
	)
	provider.autocompleteCache = stubAutocompleteCache{}
	return provider, testLLM
}

func testCompletionInput(completionID string) autocompleteutil.AutocompleteInput {
	contents := "const x = "
	return autocompleteutil.AutocompleteInput{
		CompletionID:             completionID,
		Filepath:                 "file:///test.ts",
		Pos:                      core.Position{Line: 0, Character: 10},
		ManuallyPassFileContents: &contents,
	}
}

func TestCompletionProviderDebounceAndCancellation(t *testing.T) {
	t.Run("rapid consecutive triggers only send one request", func(t *testing.T) {
		provider, llm := buildTestCompletionProvider(t, nil, nil, nil)
		ctx := context.Background()

		outcomes := make([]*autocompleteutil.AutocompleteOutcome, 5)
		done := make(chan struct{}, 5)
		for i := 0; i < 5; i++ {
			go func(i int) {
				outcomes[i] = provider.ProvideInlineCompletionItems(ctx, testCompletionInput("rapid-"+strconv.Itoa(i)), false)
				done <- struct{}{}
			}(i)
			// 保证触发顺序稳定（TS 测试里是同步按序进入防抖器）。
			time.Sleep(2 * time.Millisecond)
		}
		for i := 0; i < 5; i++ {
			<-done
		}

		if got := atomic.LoadInt32(&llm.fimCalls); got != 1 {
			t.Fatalf("expected streamFim called once, got %d", got)
		}
		nonNil := 0
		for _, outcome := range outcomes {
			if outcome != nil {
				nonNil++
			}
		}
		if nonNil != 1 {
			t.Fatalf("expected exactly 1 non-nil outcome, got %d", nonNil)
		}
		last := outcomes[4]
		if last == nil || !strings.Contains(last.Completion, "1 + 1") {
			t.Fatalf("expected last outcome to contain 1 + 1, got %+v", last)
		}
	})

	t.Run("cancelling during debounce sends nothing and returns nil", func(t *testing.T) {
		provider, llm := buildTestCompletionProvider(t, nil, nil, nil)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		outcome := provider.ProvideInlineCompletionItems(ctx, testCompletionInput("cancel-debounce"), false)
		if outcome != nil {
			t.Fatalf("expected nil outcome, got %+v", outcome)
		}
		if atomic.LoadInt32(&llm.fimCalls) != 0 {
			t.Fatal("streamFim should not be called")
		}
	})

	t.Run("cancelling during streaming returns nil", func(t *testing.T) {
		var cancel context.CancelFunc
		streamFim := func(ctx context.Context, emit func(string) error) error {
			if err := emit("1 + "); err != nil {
				return err
			}
			cancel()
			return emit("1")
		}
		provider, _ := buildTestCompletionProvider(t, nil, nil, streamFim)
		var ctx context.Context
		ctx, cancel = context.WithCancel(context.Background())
		defer cancel()
		outcome := provider.ProvideInlineCompletionItems(ctx, testCompletionInput("cancel-stream"), true)
		if outcome != nil {
			t.Fatalf("expected nil outcome, got %+v", outcome)
		}
	})

	t.Run("host settings override config, model options override host", func(t *testing.T) {
		hostSettings := &FimHostSettings{
			DebounceDelayMs: fptr(0),
			MaxPromptTokens: fptr(2048),
		}
		modelOptions := &core.TabAutocompleteOptions{MaxPromptTokens: 4096}
		provider, _ := buildTestCompletionProvider(t, hostSettings, modelOptions, nil)
		outcome := provider.ProvideInlineCompletionItems(context.Background(), testCompletionInput("priority"), true)
		if outcome == nil {
			t.Fatal("expected outcome")
		}
		if outcome.DebounceDelay != 0 {
			t.Fatalf("expected debounceDelay 0, got %d", outcome.DebounceDelay)
		}
		if outcome.MaxPromptTokens != 4096 {
			t.Fatalf("expected maxPromptTokens 4096, got %d", outcome.MaxPromptTokens)
		}
	})
}
