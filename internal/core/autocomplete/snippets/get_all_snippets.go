// 收集自动补全所需的全部上下文片段，带超时竞速与不带竞速两个入口。
// 来源：core/autocomplete/snippets/getAllSnippets.ts
package snippets

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	autocompleteutil "github.com/linanwanttodo/TNT/internal/core/autocomplete/util"
	"github.com/linanwanttodo/TNT/internal/core/diff"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
)

const ideSnippetsEnabled = false // ideSnippets 暂不使用，暂时关闭

// GetLspDefinitionsFunction 是 LSP 定义查询回调（对应 autocomplete/types.ts 的同名类型）。
// 这里定义成无名函数类型别名，避免与上层 autocomplete 包形成循环依赖。
type GetLspDefinitionsFunction = func(
	ctx context.Context,
	filepath string,
	contents string,
	cursorIndex int,
	ide core.IDE,
	lang coreutil.LanguageInfo,
) ([]AutocompleteCodeSnippet, error)

// ContextRetrievalService 是 getAllSnippets 所需的上下文检索能力（TS 里的 ContextRetrievalService）。
type ContextRetrievalService interface {
	GetRootPathSnippets(ctx context.Context, helper *autocompleteutil.HelperVars) ([]AutocompleteCodeSnippet, error)
	GetSnippetsFromImportDefinitions(helper *autocompleteutil.HelperVars) []AutocompleteCodeSnippet
	GetStaticContextSnippets(ctx context.Context, helper *autocompleteutil.HelperVars) ([]AutocompleteStaticSnippet, error)
}

// SnippetPayload 是各路上下文片段的集合。
type SnippetPayload struct {
	RootPathSnippets              []AutocompleteCodeSnippet
	ImportDefinitionSnippets      []AutocompleteCodeSnippet
	IdeSnippets                   []AutocompleteCodeSnippet
	RecentlyEditedRangeSnippets   []AutocompleteCodeSnippet
	RecentlyVisitedRangesSnippets []AutocompleteCodeSnippet
	DiffSnippets                  []AutocompleteDiffSnippet
	ClipboardSnippets             []AutocompleteClipboardSnippet
	RecentlyOpenedFileSnippets    []AutocompleteCodeSnippet
	StaticSnippet                 []AutocompleteStaticSnippet
}

// GetAllSnippetsParams 是 GetAllSnippets / GetAllSnippetsWithoutRace 的入参。
type GetAllSnippetsParams struct {
	Helper                  *autocompleteutil.HelperVars
	IDE                     core.IDE
	GetDefinitionsFromLsp   GetLspDefinitionsFunction
	ContextRetrievalService ContextRetrievalService
}

type raceOutcome[T any] struct {
	value []T
	err   error
}

// racePromise 与 TS 的 racePromise 相同：超过 timeout 未返回时得到空切片。
func racePromise[T any](fn func() ([]T, error), timeout time.Duration) ([]T, error) {
	ch := make(chan raceOutcome[T], 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				ch <- raceOutcome[T]{err: fmt.Errorf("%v", r)}
			}
		}()
		value, err := fn()
		ch <- raceOutcome[T]{value: value, err: err}
	}()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case outcome := <-ch:
		return outcome.value, outcome.err
	case <-timer.C:
		return []T{}, nil
	}
}

// getIdeSnippets 通过 IDE 的 LSP 等价接口取定义片段（仅在开启时使用）。
func getIdeSnippets(
	ctx context.Context,
	helper *autocompleteutil.HelperVars,
	ide core.IDE,
	getDefinitionsFromLsp GetLspDefinitionsFunction,
) ([]AutocompleteCodeSnippet, error) {
	ideSnippets, err := getDefinitionsFromLsp(
		ctx,
		helper.Filepath,
		helper.FullPrefix+helper.FullSuffix,
		len(helper.FullPrefix),
		ide,
		helper.Lang,
	)
	if err != nil {
		return nil, err
	}

	if helper.Options.OnlyMyCode {
		workspaceDirs, err := ide.GetWorkspaceDirs(ctx)
		if err != nil {
			return nil, err
		}
		filtered := make([]AutocompleteCodeSnippet, 0, len(ideSnippets))
		for _, snippet := range ideSnippets {
			for _, dir := range workspaceDirs {
				found, err := coreutil.FindURIInDirs(snippet.Filepath, []string{dir})
				if err == nil && found.FoundInDir != nil {
					filtered = append(filtered, snippet)
					break
				}
			}
		}
		return filtered, nil
	}

	return ideSnippets, nil
}

func getSnippetsFromRecentlyEditedRanges(helper *autocompleteutil.HelperVars) []AutocompleteCodeSnippet {
	if !helper.Options.UseRecentlyEdited {
		return []AutocompleteCodeSnippet{}
	}

	result := make([]AutocompleteCodeSnippet, 0, len(helper.Input.RecentlyEditedRanges))
	for _, rng := range helper.Input.RecentlyEditedRanges {
		result = append(result, AutocompleteCodeSnippet{
			Filepath: rng.Filepath,
			Content:  strings.Join(rng.Lines, "\n"),
			Type:     AutocompleteSnippetTypeCode,
		})
	}
	return result
}

func getClipboardSnippets(ctx context.Context, ide core.IDE) ([]AutocompleteClipboardSnippet, error) {
	content, err := ide.GetClipboardContent(ctx)
	if err != nil {
		return nil, err
	}
	return []AutocompleteClipboardSnippet{
		{
			Content:  content.Text,
			CopiedAt: content.CopiedAt,
			Type:     AutocompleteSnippetTypeClipboard,
		},
	}, nil
}

func getDiffSnippets(ctx context.Context, ide core.IDE) []AutocompleteDiffSnippet {
	diffs := diff.GetDiffsFromCache(ctx, ide)
	result := make([]AutocompleteDiffSnippet, len(diffs))
	for i, item := range diffs {
		result[i] = AutocompleteDiffSnippet{Content: item, Type: AutocompleteSnippetTypeDiff}
	}
	return result
}

func getSnippetsFromRecentlyOpenedFiles(
	ctx context.Context,
	helper *autocompleteutil.HelperVars,
	ide core.IDE,
) []AutocompleteCodeSnippet {
	if !helper.Options.UseRecentlyOpened {
		return []AutocompleteCodeSnippet{}
	}

	currentFileURI := helper.Filepath

	fileURIsToRead := make([]string, 0)
	for _, entry := range autocompleteutil.OpenedFilesLruCacheStore.EntriesDescending() {
		if entry[0] != currentFileURI {
			fileURIsToRead = append(fileURIsToRead, entry[0])
		}
	}

	results := make([]*AutocompleteCodeSnippet, len(fileURIsToRead))
	var wg sync.WaitGroup
	for i, fileURI := range fileURIsToRead {
		wg.Add(1)
		go func(i int, fileURI string) {
			defer wg.Done()
			readCh := make(chan *AutocompleteCodeSnippet, 1)
			go func() {
				fileContent, err := ide.ReadFile(ctx, fileURI)
				if err != nil {
					coreutil.Logger.Error(fmt.Errorf("Failed to read file %s: %w", fileURI, err))
					readCh <- nil
					return
				}
				if strings.TrimSpace(fileContent) == "" {
					readCh <- nil
					return
				}
				readCh <- &AutocompleteCodeSnippet{
					Filepath: fileURI,
					Content:  fileContent,
					Type:     AutocompleteSnippetTypeCode,
				}
			}()
			// 每个文件读取最多等待 80ms，超时视为空
			select {
			case snippet := <-readCh:
				results[i] = snippet
			case <-time.After(80 * time.Millisecond):
				results[i] = nil
			}
		}(i, fileURI)
	}
	wg.Wait()

	output := make([]AutocompleteCodeSnippet, 0, len(results))
	for _, snippet := range results {
		if snippet != nil {
			output = append(output, *snippet)
		}
	}
	return output
}

// GetAllSnippets 并行收集片段，每路最多等待 100ms。
func GetAllSnippets(ctx context.Context, params GetAllSnippetsParams) (*SnippetPayload, error) {
	return getAllSnippets(ctx, params, true)
}

// GetAllSnippetsWithoutRace 并行收集片段，不设超时竞速。
func GetAllSnippetsWithoutRace(ctx context.Context, params GetAllSnippetsParams) (*SnippetPayload, error) {
	return getAllSnippets(ctx, params, false)
}

func getAllSnippets(ctx context.Context, args GetAllSnippetsParams, withRace bool) (*SnippetPayload, error) {
	helper := args.Helper
	recentlyEditedRangeSnippets := getSnippetsFromRecentlyEditedRanges(helper)

	rootPathSnippets := []AutocompleteCodeSnippet{}
	importDefinitionSnippets := []AutocompleteCodeSnippet{}
	ideSnippets := []AutocompleteCodeSnippet{}
	diffSnippets := []AutocompleteDiffSnippet{}
	clipboardSnippets := []AutocompleteClipboardSnippet{}
	recentlyOpenedFileSnippets := []AutocompleteCodeSnippet{}
	staticSnippet := []AutocompleteStaticSnippet{}

	var wg sync.WaitGroup
	var errMu sync.Mutex
	var firstErr error
	recordErr := func(err error) {
		if err == nil {
			return
		}
		errMu.Lock()
		if firstErr == nil {
			firstErr = err
		}
		errMu.Unlock()
	}
	run := func(task func()) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			task()
		}()
	}

	run(func() {
		fn := func() ([]AutocompleteCodeSnippet, error) {
			return args.ContextRetrievalService.GetRootPathSnippets(ctx, helper)
		}
		v, err := maybeRace(fn, withRace)
		recordErr(err)
		if err == nil {
			rootPathSnippets = v
		}
	})
	run(func() {
		fn := func() ([]AutocompleteCodeSnippet, error) {
			return args.ContextRetrievalService.GetSnippetsFromImportDefinitions(helper), nil
		}
		v, err := maybeRace(fn, withRace)
		recordErr(err)
		if err == nil {
			importDefinitionSnippets = v
		}
	})
	// ideSnippets 暂时关闭；启用后在此走 getIdeSnippets
	_ = ideSnippets
	_ = diffSnippets
	run(func() {
		fn := func() ([]AutocompleteClipboardSnippet, error) {
			return getClipboardSnippets(ctx, args.IDE)
		}
		v, err := maybeRace(fn, withRace)
		recordErr(err)
		if err == nil {
			clipboardSnippets = v
		}
	})
	run(func() {
		fn := func() ([]AutocompleteCodeSnippet, error) {
			return getSnippetsFromRecentlyOpenedFiles(ctx, helper, args.IDE), nil
		}
		v, err := maybeRace(fn, withRace)
		recordErr(err)
		if err == nil {
			recentlyOpenedFileSnippets = v
		}
	})
	if helper.Options.ExperimentalEnableStaticContextualization {
		run(func() {
			fn := func() ([]AutocompleteStaticSnippet, error) {
				return args.ContextRetrievalService.GetStaticContextSnippets(ctx, helper)
			}
			v, err := maybeRace(fn, withRace)
			recordErr(err)
			if err == nil {
				staticSnippet = v
			}
		})
	}
	if ideSnippetsEnabled {
		run(func() {
			fn := func() ([]AutocompleteCodeSnippet, error) {
				return getIdeSnippets(ctx, helper, args.IDE, args.GetDefinitionsFromLsp)
			}
			v, err := maybeRace(fn, withRace)
			recordErr(err)
			if err == nil {
				ideSnippets = v
			}
		})
	}

	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}

	return &SnippetPayload{
		RootPathSnippets:              rootPathSnippets,
		ImportDefinitionSnippets:      importDefinitionSnippets,
		IdeSnippets:                   ideSnippets,
		RecentlyEditedRangeSnippets:   recentlyEditedRangeSnippets,
		RecentlyVisitedRangesSnippets: helper.Input.RecentlyVisitedRanges,
		DiffSnippets:                  diffSnippets,
		ClipboardSnippets:             clipboardSnippets,
		RecentlyOpenedFileSnippets:    recentlyOpenedFileSnippets,
		StaticSnippet:                 staticSnippet,
	}, nil
}

func maybeRace[T any](fn func() ([]T, error), withRace bool) ([]T, error) {
	if withRace {
		return racePromise(fn, 100*time.Millisecond)
	}
	return fn()
}
