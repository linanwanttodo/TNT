// 文件大小限制：读取内容的 token 数超过模型上下文窗口一半时拒绝读取。
// 来源：core/tools/implementations/readFileLimit.ts
package implementations

import (
	"context"
	"fmt"
	"reflect"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/llm"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// ThrowIfFileExceedsHalfOfContext 在内容超过模型一半上下文时抛出 TntError。
// model 为 nil 时不检查。
func ThrowIfFileExceedsHalfOfContext(ctx context.Context, filepath, content string, model core.ILLM) error {
	if model == nil {
		return nil
	}
	modelTitle := llmMetadataString(model, "Title")
	if modelTitle == "" {
		modelTitle = llmMetadataString(model, "Model")
	}
	tokens, err := llm.CountTokensAsync(ctx, content, modelTitle)
	if err != nil {
		// 与 TS 一样，分词失败时用本模型的同步估算兜底。
		tokens = model.CountTokens(content)
	}
	tokenLimit := llmContextLength(model) / 2
	if tokens > tokenLimit {
		return util.NewTntError(
			util.TntErrorReasonFileTooLarge,
			implFormatToolError(
				fmt.Sprintf("File %s is too large (%d tokens vs %d token limit).", filepath, tokens, tokenLimit),
				"reading the whole file would exceed half of the context window",
				"read a range with offset/limit or start_line/end_line, or search the file with Search for the part you need",
			),
		)
	}
	return nil
}

// llmContextLength 取模型的上下文窗口；优先接口方法，其次结构字段。
func llmContextLength(model core.ILLM) int {
	if withLength, ok := model.(interface{ ContextLength() int }); ok {
		return withLength.ContextLength()
	}
	if value, ok := llmMetadataField(model, "ContextLength").(int); ok {
		return value
	}
	return 0
}

// llmMetadataString 通过反射读取模型实现上的字符串字段（Title / Model）。
func llmMetadataString(model any, name string) string {
	value, _ := llmMetadataField(model, name).(string)
	return value
}

func llmMetadataField(model any, name string) any {
	if model == nil {
		return nil
	}
	v := reflect.ValueOf(model)
	if v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return nil
		}
		v = v.Elem()
	}
	if v.Kind() != reflect.Struct {
		return nil
	}
	for i := 0; i < v.NumField(); i++ {
		field := v.Type().Field(i)
		fieldValue := v.Field(i)
		if field.Name == name {
			if fieldValue.CanInterface() {
				return fieldValue.Interface()
			}
			return nil
		}
		if field.Anonymous {
			var embedded any
			if fieldValue.CanInterface() {
				embedded = fieldValue.Interface()
			}
			if found := llmMetadataField(embedded, name); found != nil {
				return found
			}
		}
	}
	return nil
}
