// 补全流式生成器：复用待完成的请求，套用停止词/行过滤器，并在取消时立即停流。
//
// 来源：core/autocomplete/generation/CompletionStreamer.ts
package generation

import (
	"context"
	"iter"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/autocomplete/filtering/streamtransforms"
	autocompleteutil "github.com/linanwanttodo/TNT/internal/core/autocomplete/util"
)

// CompletionStreamer 负责一次补全请求的流式读取与过滤。
type CompletionStreamer struct {
	streamTransformPipeline *streamtransforms.StreamTransformPipeline
	generatorReuseManager   *GeneratorReuseManager
}

// NewCompletionStreamer 创建流式补全器。
func NewCompletionStreamer(onError func(error)) *CompletionStreamer {
	return &CompletionStreamer{
		streamTransformPipeline: &streamtransforms.StreamTransformPipeline{},
		generatorReuseManager:   NewGeneratorReuseManager(onError),
	}
}

// StreamCompletionWithFilters 返回补全字符流。
// ctx 充当 TS 的 AbortSignal：取消后立即停止产出并终止上游请求。
func (s *CompletionStreamer) StreamCompletionWithFilters(
	ctx context.Context,
	llm core.ILLM,
	prefix, suffix, prompt string,
	multiline bool,
	completionOptions *core.LLMFullCompletionOptions,
	helper *autocompleteutil.HelperVars,
) iter.Seq[string] {
	// fullStop 用于真正停止 LLM 生成，而不仅是截断显示。
	fullStop := func() {
		if s.generatorReuseManager.CurrentGenerator != nil {
			s.generatorReuseManager.CurrentGenerator.Cancel()
		}
	}

	transformEnabled := helper.Options.Transform == nil || *helper.Options.Transform

	// 用户输入若与已有补全开头匹配，复用上一轮待完成请求。
	generator := s.generatorReuseManager.GetGenerator(prefix, func(genCtx context.Context) iter.Seq[string] {
		var base iter.Seq[string]
		if llm.SupportsFim() {
			base = llmStringStream(genCtx, func(streamCtx context.Context, emit func(string) error) error {
				_, err := llm.StreamFim(streamCtx, prefix, suffix, completionOptions, emit)
				return err
			})
		} else {
			raw := true
			opts := core.LLMFullCompletionOptions{}
			if completionOptions != nil {
				opts = *completionOptions
			}
			opts.Raw = &raw
			base = llmStringStream(genCtx, func(streamCtx context.Context, emit func(string) error) error {
				_, err := llm.StreamComplete(streamCtx, prompt, &opts, emit)
				return err
			})
		}

		// 该变换即便在复用旧生成器时也生效：需要及时中止请求本身。
		if transformEnabled {
			return StopAfterMaxProcessingTime(base, int(float64(helper.Options.ModelTimeout)*2.5), fullStop)
		}
		return base
	}, multiline)

	generatorWithCancellation := func(yield func(string) bool) {
		for update := range generator {
			if ctx.Err() != nil {
				return
			}
			if !yield(update) {
				return
			}
		}
	}

	initialGenerator := iter.Seq[string](generatorWithCancellation)
	if !transformEnabled {
		return initialGenerator
	}

	var stopTokens []string
	if completionOptions != nil {
		stopTokens = completionOptions.Stop
	}
	return s.streamTransformPipeline.Transform(initialGenerator, prefix, suffix, multiline, stopTokens, fullStop, helper)
}

// llmStringStream 把回调式 LLM 流适配为 iter.Seq[string]。
func llmStringStream(ctx context.Context, run func(ctx context.Context, emit func(string) error) error) iter.Seq[string] {
	return func(yield func(string) bool) {
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()

		ch := make(chan string)
		go func() {
			defer close(ch)
			_ = run(ctx, func(chunk string) error {
				select {
				case ch <- chunk:
					return nil
				case <-ctx.Done():
					return ctx.Err()
				}
			})
		}()

		for chunk := range ch {
			if !yield(chunk) {
				cancel()
				// 取消后排空，避免上游 goroutine 阻塞在发送上。
				for range ch {
				}
				return
			}
		}
	}
}
