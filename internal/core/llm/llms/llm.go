// 文件用途：LLM 重排器（用单 token 补全 Yes/No 打分，用于代码检索重排）。
// 来源：core/llm/llms/llm.ts
package llms

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/llm"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

func rerankPrompt(query, documentID, document string) string {
	return `You are an expert software developer responsible for helping detect whether the retrieved snippet of code is relevant to the query. For a given input, you need to output a single word: "Yes" or "No" indicating the retrieved snippet is relevant to the query.

  Query: Where is the FastAPI server?
  Snippet:
  ` + "```" + `/Users/andrew/Desktop/server/main.py
  from fastapi import FastAPI
  app = FastAPI()
  @app.get("/")
  def read_root():
      return {{"Hello": "World"}}
  ` + "```" + `
  Relevant: Yes

  Query: Where in the documentation does it talk about the UI?
  Snippet:
  ` + "```" + `/Users/andrew/Projects/bubble_sort/src/lib.rs
  fn bubble_sort<T: Ord>(arr: &mut [T]) {{
      for i in 0..arr.len() {{
          for j in 1..arr.len() - i {{
              if arr[j - 1] > arr[j] {{
                  arr.swap(j - 1, j);
              }}
          }}
      }}
  }}
  ` + "```" + `
  Relevant: No

  Query: ` + query + `
  Snippet:
  ` + "```" + documentID + `
  ` + document + `
  ` + "```" + `
  Relevant:
  `
}

// LLMReranker 是用补全给代码片段打相关分的重排器。
type LLMReranker struct {
	llm.BaseLLM
}

// NewLLMReranker 构造 llmReranker provider。
func NewLLMReranker(options core.LLMOptions) *LLMReranker {
	r := &LLMReranker{BaseLLM: llm.NewBaseLLM("llmReranker", options)}
	r.RerankHook = r.rerank
	return r
}

// ScoreChunk 对单个片段打分（yes=1，no=0，其他=0）。
func (r *LLMReranker) ScoreChunk(ctx context.Context, chunk core.Chunk, query string) float64 {
	maxTokens := 1
	model := r.Model
	if strings.HasPrefix(r.ProviderName(), "openai") && strings.HasPrefix(r.Model, "gpt-4") {
		model = "gpt-3.5-turbo"
	}
	completion, err := r.Complete(ctx, rerankPrompt(query, util.GetURIPathBasename(chunk.Filepath), chunk.Content), &core.LLMFullCompletionOptions{
		BaseCompletionOptions: core.BaseCompletionOptions{MaxTokens: &maxTokens},
		Model:                 model,
	})
	if err != nil || completion == "" {
		return 0.0
	}

	answer := strings.ToLower(strings.TrimSpace(completion))
	answer = strings.ReplaceAll(answer, `"`, "")
	answer = strings.ReplaceAll(answer, `'`, "")

	if answer == "yes" {
		return 1.0
	}
	if answer == "no" {
		return 0.0
	}
	util.GetLogger().Warn(fmt.Sprintf(`Unexpected response from single token reranker: %q. Expected "yes" or "no".`, answer))
	return 0.0
}

// Rerank 并发给所有片段打分（保持输入顺序）。
func (r *LLMReranker) rerank(ctx context.Context, query string, chunks []core.Chunk) ([]float64, error) {
	scores := make([]float64, len(chunks))
	var wg sync.WaitGroup
	for i, chunk := range chunks {
		wg.Add(1)
		go func(index int, c core.Chunk) {
			defer wg.Done()
			scores[index] = r.ScoreChunk(ctx, c, query)
		}(i, chunk)
	}
	wg.Wait()
	return scores, nil
}
