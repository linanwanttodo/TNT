// 本文件：jina.go 的单元测试（原 Jina.test.ts 1:1 移植）。
package apis

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestJinaRerankUsesProviderIndexes(t *testing.T) {
	var gotPath string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_, _ = w.Write([]byte(`{
			"model": "jina-reranker-v2-base-multilingual",
			"usage": {"total_tokens": 12},
			"results": [
				{"index": 2, "relevance_score": 0.9},
				{"index": 0, "relevance_score": 0.4}
			]
		}`))
	}))
	defer server.Close()

	api := NewJinaApi(LlmConfig{Provider: "jina", APIKey: "key", APIBase: server.URL + "/"})
	response, err := api.Rerank(context.Background(), RerankCreateParams{
		Model:     "jina-reranker-v2-base-multilingual",
		Query:     "q",
		Documents: []string{"a", "b", "c"},
	})
	if err != nil {
		t.Fatalf("rerank failed: %v", err)
	}
	if gotPath != "/rerank" {
		t.Errorf("path = %q, want /rerank", gotPath)
	}
	wantData := []CreateRerankItem{{Index: 2, RelevanceScore: 0.9}, {Index: 0, RelevanceScore: 0.4}}
	if !reflect.DeepEqual(response.Data, wantData) {
		t.Errorf("data = %#v, want %#v", response.Data, wantData)
	}
	if response.Usage.TotalTokens != 12 {
		t.Errorf("usage = %#v", response.Usage)
	}
}

func TestJinaEmbedKeepsCustomBaseAndSortsByIndex(t *testing.T) {
	var gotPath string
	var gotBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		_, _ = w.Write([]byte(`{
			"model": "jina-embeddings-v3",
			"usage": {"total_tokens": 4},
			"data": [
				{"index": 1, "embedding": [0.3, 0.4]},
				{"index": 0, "embedding": [0.1, 0.2]}
			]
		}`))
	}))
	defer server.Close()

	api := NewJinaApi(LlmConfig{Provider: "jina", APIKey: "key", APIBase: server.URL + "/jina/v1/"})
	dimensions := 512
	response, err := api.Embed(context.Background(), EmbeddingCreateParams{
		Model:      "jina-embeddings-v3",
		Input:      []string{"a", "b"},
		Dimensions: &dimensions,
	})
	if err != nil {
		t.Fatalf("embed failed: %v", err)
	}
	if gotPath != "/jina/v1/embeddings" {
		t.Errorf("path = %q, want /jina/v1/embeddings", gotPath)
	}
	if gotBody["model"] != "jina-embeddings-v3" || gotBody["dimensions"].(float64) != 512 {
		t.Errorf("body = %#v", gotBody)
	}
	if len(response.Data) != 2 || response.Data[0].Embedding[0] != 0.1 || response.Data[1].Embedding[0] != 0.3 {
		t.Errorf("data = %#v", response.Data)
	}
}
