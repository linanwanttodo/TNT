// 向量化模型比较：只有分块长度与提供者一致的模型才能复用已存向量。
// 来源：core/indexing/embedModels.ts
package indexing

import (
	"reflect"

	"github.com/linanwanttodo/TNT/internal/core"
)

// EmbedModelInfo 是参与比较的模型元数据。
type EmbedModelInfo struct {
	UnderlyingProviderName string
	Title                  string
	MaxEmbeddingChunkSize  int
}

// LLMEmbedModelInfo 从 ILLM 实现里读取比较字段。
// shortcut: Go 的 ILLM 接口没有暴露 title/maxEmbeddingChunkSize/embeddingId，
// 这里通过反射读取底层结构体导出字段；等接口补齐访问器后改为直接调用。
func LLMEmbedModelInfo(llm core.ILLM) *EmbedModelInfo {
	if llm == nil {
		return nil
	}
	info := &EmbedModelInfo{UnderlyingProviderName: llm.UnderlyingProviderName()}
	value := reflect.ValueOf(llm)
	if value.Kind() == reflect.Ptr && !value.IsNil() {
		value = value.Elem()
	}
	if value.Kind() == reflect.Struct {
		if title := value.FieldByName("Title"); title.IsValid() && title.Kind() == reflect.String {
			info.Title = title.String()
		}
		if size := value.FieldByName("MaxEmbeddingChunkSize"); size.IsValid() && size.Kind() == reflect.Int {
			info.MaxEmbeddingChunkSize = int(size.Int())
		}
	}
	return info
}

// EmbeddingIDOf 返回 ILLM 的 embeddingId（读取不到时回退到 <provider>::<title>）。
func EmbeddingIDOf(llm core.ILLM) string {
	if llm == nil {
		return ""
	}
	value := reflect.ValueOf(llm)
	if value.Kind() == reflect.Ptr && !value.IsNil() {
		value = value.Elem()
	}
	if value.Kind() == reflect.Struct {
		if id := value.FieldByName("EmbeddingID"); id.IsValid() && id.Kind() == reflect.String {
			if s := id.String(); s != "" {
				return s
			}
		}
	}
	info := LLMEmbedModelInfo(llm)
	return info.UnderlyingProviderName + "::" + info.Title
}

// EmbedModelsAreEqual 判断两个模型是否描述同一套索引（分块长度与提供者相同）。
func EmbedModelsAreEqual(llm1, llm2 core.ILLM) bool {
	info1 := LLMEmbedModelInfo(llm1)
	info2 := LLMEmbedModelInfo(llm2)
	if info1 == nil || info2 == nil {
		return info1 == nil && info2 == nil
	}
	return info1.UnderlyingProviderName == info2.UnderlyingProviderName &&
		info1.Title == info2.Title &&
		info1.MaxEmbeddingChunkSize == info2.MaxEmbeddingChunkSize
}
