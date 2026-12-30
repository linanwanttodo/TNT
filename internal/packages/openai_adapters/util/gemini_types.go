// 本文件：Gemini 生成接口的请求/响应类型、JSON Schema→Gemini Schema 转换、
// OpenAI 工具→Gemini 函数声明转换，以及连续同角色消息合并。
// 来源：packages/openai-adapters/src/util/gemini-types.ts
package util

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

// GeminiGenerationConfig 是生成配置。
type GeminiGenerationConfig struct {
	StopSequences      []string              `json:"stopSequences,omitempty"`
	ResponseMimeType   string                `json:"responseMimeType,omitempty"`
	CandidateCount     *int                  `json:"candidateCount,omitempty"`
	MaxOutputTokens    *int                  `json:"maxOutputTokens,omitempty"`
	Temperature        *float64              `json:"temperature,omitempty"`
	TopP               *float64              `json:"topP,omitempty"`
	TopK               *float64              `json:"topK,omitempty"`
	PresencePenalty    *float64              `json:"presencePenalty,omitempty"`
	FrequencyPenalty   *float64              `json:"frequencyPenalty,omitempty"`
	ResponseLogprobs   *bool                 `json:"responseLogprobs,omitempty"`
	Logprobs           *int                  `json:"logprobs,omitempty"`
	ResponseJSONSchema any                   `json:"responseJsonSchema,omitempty"`
	Seed               *int64                `json:"seed,omitempty"`
	ThinkingConfig     *GeminiThinkingConfig `json:"thinkingConfig,omitempty"`
}

// GeminiThinkingConfig 是思考配置。
type GeminiThinkingConfig struct {
	ThinkingLevel   string `json:"thinkingLevel,omitempty"`
	ThinkingBudget  *int   `json:"thinkingBudget,omitempty"`
	IncludeThoughts *bool  `json:"includeThoughts,omitempty"`
}

// GeminiObjectSchemaType 是 Gemini schema 的类型枚举。
type GeminiObjectSchemaType string

const (
	GeminiSchemaTypeUnspecified GeminiObjectSchemaType = "TYPE_UNSPECIFIED"
	GeminiSchemaTypeString      GeminiObjectSchemaType = "STRING"
	GeminiSchemaTypeNumber      GeminiObjectSchemaType = "NUMBER"
	GeminiSchemaTypeInteger     GeminiObjectSchemaType = "INTEGER"
	GeminiSchemaTypeBoolean     GeminiObjectSchemaType = "BOOLEAN"
	GeminiSchemaTypeArray       GeminiObjectSchemaType = "ARRAY"
	GeminiSchemaTypeObject      GeminiObjectSchemaType = "OBJECT"
)

// GeminiObjectSchema 是 Gemini 的工具参数 schema。
type GeminiObjectSchema struct {
	Type             GeminiObjectSchemaType         `json:"type,omitempty"`
	Format           string                         `json:"format,omitempty"`
	Title            string                         `json:"title,omitempty"`
	Description      string                         `json:"description,omitempty"`
	Nullable         bool                           `json:"nullable,omitempty"`
	Enum             []string                       `json:"enum,omitempty"`
	MaxItems         string                         `json:"maxItems,omitempty"`
	MinItems         string                         `json:"minItems,omitempty"`
	Properties       map[string]*GeminiObjectSchema `json:"properties,omitempty"`
	Required         []string                       `json:"required,omitempty"`
	AnyOf            []*GeminiObjectSchema          `json:"anyOf,omitempty"`
	PropertyOrdering []string                       `json:"propertyOrdering,omitempty"`
	Items            *GeminiObjectSchema            `json:"items,omitempty"`
	Minimum          *float64                       `json:"minimum,omitempty"`
	Maximum          *float64                       `json:"maximum,omitempty"`
}

func jsonSchemaTypeToGeminiType(jsonSchemaType string) GeminiObjectSchemaType {
	switch strings.ToLower(jsonSchemaType) {
	case "string":
		return GeminiSchemaTypeString
	case "object":
		return GeminiSchemaTypeObject
	case "number":
		return GeminiSchemaTypeNumber
	case "integer":
		return GeminiSchemaTypeInteger
	case "array":
		return GeminiSchemaTypeArray
	case "boolean":
		return GeminiSchemaTypeBoolean
	default:
		return GeminiSchemaTypeUnspecified
	}
}

func schemaMap(value any) map[string]any {
	if m, ok := value.(map[string]any); ok && m != nil {
		return m
	}
	return nil
}

func schemaString(m map[string]any, key string) string {
	if v, ok := m[key].(string); ok {
		return v
	}
	return ""
}

func schemaSlice(value any) []any {
	if s, ok := value.([]any); ok {
		return s
	}
	return nil
}

// convertJsonSchemaToGeminiSchema 把 JSON Schema 递归转成 Gemini schema。
// 联合类型（anyOf/oneOf、type 数组、缺 type）都按 Gemini 能接受的最接近形状处理。
func convertJsonSchemaToGeminiSchema(jsonSchema any) *GeminiObjectSchema {
	source := schemaMap(jsonSchema)
	if source == nil {
		return &GeminiObjectSchema{Type: GeminiSchemaTypeString}
	}

	union := schemaSlice(source["anyOf"])
	if union == nil {
		union = schemaSlice(source["oneOf"])
	}
	if len(union) > 0 {
		nonNull := make([]any, 0, len(union))
		for _, entry := range union {
			entryMap := schemaMap(entry)
			if entryMap != nil && schemaString(entryMap, "type") == "null" {
				continue
			}
			nonNull = append(nonNull, entry)
		}
		if len(nonNull) == 1 {
			converted := convertJsonSchemaToGeminiSchema(nonNull[0])
			if len(nonNull) != len(union) {
				converted.Nullable = true
			}
			if description := schemaString(source, "description"); description != "" && converted.Description == "" {
				converted.Description = description
			}
			return converted
		}
		result := &GeminiObjectSchema{Type: GeminiSchemaTypeUnspecified}
		for _, entry := range union {
			result.AnyOf = append(result.AnyOf, convertJsonSchemaToGeminiSchema(entry))
		}
		if description := schemaString(source, "description"); description != "" {
			result.Description = description
		}
		return result
	}

	jsonSchemaType := ""
	nullableFromUnion := false
	switch t := source["type"].(type) {
	case string:
		jsonSchemaType = t
	case []any:
		nonNull := make([]string, 0, len(t))
		for _, entry := range t {
			if s, ok := entry.(string); ok {
				if s == "null" {
					continue
				}
				nonNull = append(nonNull, s)
			}
		}
		nullableFromUnion = len(nonNull) != len(t)
		if len(nonNull) > 0 {
			jsonSchemaType = nonNull[0]
		}
	}
	if jsonSchemaType == "" {
		switch {
		case source["properties"] != nil:
			jsonSchemaType = "object"
		case source["enum"] != nil:
			jsonSchemaType = "string"
		case source["items"] != nil:
			jsonSchemaType = "array"
		default:
			jsonSchemaType = "string"
		}
	}

	geminiSchema := &GeminiObjectSchema{Type: jsonSchemaTypeToGeminiType(jsonSchemaType)}

	if format := schemaString(source, "format"); format != "" {
		geminiSchema.Format = format
	}
	if title := schemaString(source, "title"); title != "" {
		geminiSchema.Title = title
	}
	if description := schemaString(source, "description"); description != "" {
		geminiSchema.Description = description
	}

	nullable, _ := source["nullable"].(bool)
	if jsonSchemaType == "null" || nullable || nullableFromUnion {
		geminiSchema.Nullable = true
	}

	if enumValues, ok := source["enum"].([]any); ok {
		geminiSchema.Enum = make([]string, 0, len(enumValues))
		for _, value := range enumValues {
			geminiSchema.Enum = append(geminiSchema.Enum, jsString(value))
		}
	}

	if jsonSchemaType == "array" {
		if value, ok := source["maxItems"]; ok && value != nil {
			geminiSchema.MaxItems = jsString(value)
		}
		if value, ok := source["minItems"]; ok && value != nil {
			geminiSchema.MinItems = jsString(value)
		}
		if items, ok := source["items"]; ok && items != nil {
			geminiSchema.Items = convertJsonSchemaToGeminiSchema(items)
		}
	}

	if value, ok := source["minimum"]; ok && value != nil {
		if f, ok := toFloat(value); ok {
			geminiSchema.Minimum = &f
		}
	}
	if value, ok := source["maximum"]; ok && value != nil {
		if f, ok := toFloat(value); ok {
			geminiSchema.Maximum = &f
		}
	}

	if properties := schemaMap(source["properties"]); properties != nil {
		geminiSchema.Properties = make(map[string]*GeminiObjectSchema, len(properties))
		keys := make([]string, 0, len(properties))
		for key := range properties {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			geminiSchema.Properties[key] = convertJsonSchemaToGeminiSchema(properties[key])
		}
	}

	if required, ok := source["required"].([]any); ok {
		geminiSchema.Required = make([]string, 0, len(required))
		for _, value := range required {
			if s, ok := value.(string); ok {
				geminiSchema.Required = append(geminiSchema.Required, s)
			}
		}
	}

	if anyOf, ok := source["anyOf"].([]any); ok {
		geminiSchema.AnyOf = make([]*GeminiObjectSchema, 0, len(anyOf))
		for _, entry := range anyOf {
			geminiSchema.AnyOf = append(geminiSchema.AnyOf, convertJsonSchemaToGeminiSchema(entry))
		}
	}

	if ordering, ok := source["propertyOrdering"].([]any); ok {
		geminiSchema.PropertyOrdering = make([]string, 0, len(ordering))
		for _, value := range ordering {
			if s, ok := value.(string); ok {
				geminiSchema.PropertyOrdering = append(geminiSchema.PropertyOrdering, s)
			}
		}
	} else if geminiSchema.Properties != nil {
		keys := make([]string, 0, len(geminiSchema.Properties))
		for key := range geminiSchema.Properties {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		geminiSchema.PropertyOrdering = keys
	}

	return geminiSchema
}

func toFloat(value any) (float64, bool) {
	switch v := value.(type) {
	case float64:
		return v, !math.IsNaN(v)
	case float32:
		return float64(v), true
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	case json.Number:
		f, err := v.Float64()
		return f, err == nil
	default:
		return 0, false
	}
}

// jsString 模仿 JS 里的 String(x)（枚举值里出现数字/布尔时也能转）。
func jsString(value any) string {
	switch v := value.(type) {
	case string:
		return v
	case float64:
		if v == math.Trunc(v) {
			return strconv.FormatInt(int64(v), 10)
		}
		return strconv.FormatFloat(v, 'f', -1, 64)
	case bool:
		if v {
			return "true"
		}
		return "false"
	case nil:
		return "null"
	default:
		return fmt.Sprint(v)
	}
}

// GeminiTextContentPart 是文本内容块。
type GeminiTextContentPart struct {
	Text string `json:"text"`
}

// GeminiInlineDataContentPart 是内联二进制内容块（图片/音频等）。
type GeminiInlineDataContentPart struct {
	InlineData GeminiInlineData `json:"inlineData"`
}

// GeminiInlineData 是 inlineData 字段。
type GeminiInlineData struct {
	MimeType string `json:"mimeType"`
	Data     string `json:"data"`
}

// GeminiFunctionCallContentPart 是模型发起的函数调用内容块。
type GeminiFunctionCallContentPart struct {
	FunctionCall     GeminiFunctionCall `json:"functionCall"`
	ThoughtSignature string             `json:"thoughtSignature,omitempty"`
}

// GeminiFunctionCall 是 functionCall 字段。
type GeminiFunctionCall struct {
	ID   string         `json:"id,omitempty"`
	Name string         `json:"name"`
	Args map[string]any `json:"args"`
}

// GeminiFunctionResponseContentPart 是函数调用结果内容块。
type GeminiFunctionResponseContentPart struct {
	FunctionResponse GeminiFunctionResponse `json:"functionResponse"`
}

// GeminiFunctionResponse 是 functionResponse 字段。
type GeminiFunctionResponse struct {
	ID       string         `json:"id,omitempty"`
	Name     string         `json:"name"`
	Response map[string]any `json:"response"`
}

// GeminiFileDataContentPart 是远端文件内容块。
type GeminiFileDataContentPart struct {
	FileData GeminiFileData `json:"fileData"`
}

// GeminiFileData 是 fileData 字段。
type GeminiFileData struct {
	FileURI  string `json:"fileUri"`
	MimeType string `json:"mimeType"`
}

// GeminiExecutableCodeContentPart 是模型生成的代码内容块。
type GeminiExecutableCodeContentPart struct {
	ExecutableCode GeminiExecutableCode `json:"executableCode"`
}

// GeminiExecutableCode 是 executableCode 字段。
type GeminiExecutableCode struct {
	Language string `json:"language"`
	Code     string `json:"code"`
}

// GeminiCodeExecutionResultContentPart 是代码执行结果内容块。
type GeminiCodeExecutionResultContentPart struct {
	CodeExecutionResult GeminiCodeExecutionResult `json:"codeExecutionResult"`
}

// GeminiCodeExecutionResult 是 codeExecutionResult 字段。
type GeminiCodeExecutionResult struct {
	Outcome string `json:"outcome"`
	Output  string `json:"output"`
}

// GeminiChatContentPart 是 Gemini 消息内容块（上面各块的联合）。
type GeminiChatContentPart struct {
	Text                string                     `json:"text,omitempty"`
	InlineData          *GeminiInlineData          `json:"inlineData,omitempty"`
	FunctionCall        *GeminiFunctionCall        `json:"functionCall,omitempty"`
	ThoughtSignature    string                     `json:"thoughtSignature,omitempty"`
	FunctionResponse    *GeminiFunctionResponse    `json:"functionResponse,omitempty"`
	FileData            *GeminiFileData            `json:"fileData,omitempty"`
	ExecutableCode      *GeminiExecutableCode      `json:"executableCode,omitempty"`
	CodeExecutionResult *GeminiCodeExecutionResult `json:"codeExecutionResult,omitempty"`
}

// GeminiChatContent 是一条 Gemini 消息。
type GeminiChatContent struct {
	Role  string                  `json:"role,omitempty"`
	Parts []GeminiChatContentPart `json:"parts"`
}

// GeminiToolFunctionDeclaration 是工具函数声明。
type GeminiToolFunctionDeclaration struct {
	Name        string              `json:"name"`
	Description string              `json:"description"`
	Parameters  *GeminiObjectSchema `json:"parameters,omitempty"`
	Response    *GeminiObjectSchema `json:"response,omitempty"`
}

// GeminiTool 是请求里的工具定义。
type GeminiTool struct {
	FunctionDeclarations []GeminiToolFunctionDeclaration `json:"functionDeclarations,omitempty"`
	CodeExecution        bool                            `json:"codeExecution,omitempty"`
}

// GeminiToolConfig 是工具调用配置。
type GeminiToolConfig struct {
	FunctionCallingConfig *GeminiFunctionCallingConfig `json:"functionCallingConfig,omitempty"`
}

// GeminiFunctionCallingConfig 是函数调用模式。
type GeminiFunctionCallingConfig struct {
	Mode                 string   `json:"mode,omitempty"`
	AllowedFunctionNames []string `json:"allowedFunctionNames,omitempty"`
}

// GeminiChatRequestBody 是 generateContent 请求体。
type GeminiChatRequestBody struct {
	Contents          []GeminiChatContent     `json:"contents"`
	Tools             []GeminiTool            `json:"tools,omitempty"`
	ToolConfig        *GeminiToolConfig       `json:"toolConfig,omitempty"`
	SystemInstruction *GeminiChatContent      `json:"systemInstruction,omitempty"`
	GenerationConfig  *GeminiGenerationConfig `json:"generationConfig,omitempty"`
	CachedContent     string                  `json:"cachedContent,omitempty"`
}

// GeminiUsageMetadata 是用量元数据。
type GeminiUsageMetadata struct {
	PromptTokenCount        int `json:"promptTokenCount"`
	CachedContentTokenCount int `json:"cachedContentTokenCount"`
	CandidatesTokenCount    int `json:"candidatesTokenCount"`
	TotalTokenCount         int `json:"totalTokenCount"`
}

// GeminiSafetyRating 是安全评级。
type GeminiSafetyRating struct {
	HarmCategory    string `json:"harmCategory"`
	HarmProbability string `json:"harmProbability"`
	Blocked         bool   `json:"blocked"`
}

// GeminiPromptFeedback 是提示词反馈。
type GeminiPromptFeedback struct {
	BlockReason   string               `json:"blockReason,omitempty"`
	SafetyRatings []GeminiSafetyRating `json:"safetyRatings"`
}

// GeminiCandidate 是一个候选回复。
type GeminiCandidate struct {
	Content           GeminiChatContent    `json:"content"`
	FinishReason      string               `json:"finishReason"`
	SafetyRatings     []GeminiSafetyRating `json:"safetyRatings"`
	TokenCount        int                  `json:"tokenCount"`
	GroundingMetadata map[string]any       `json:"groundingMetadata,omitempty"`
	AvgLogprobs       *float64             `json:"avgLogprobs,omitempty"`
	Index             int                  `json:"index"`
}

// GeminiChatResponseSuccess 是成功响应。
type GeminiChatResponseSuccess struct {
	Candidates     []GeminiCandidate    `json:"candidates"`
	PromptFeedback GeminiPromptFeedback `json:"promptFeedback"`
	UsageMetadata  GeminiUsageMetadata  `json:"usageMetadata"`
}

// GeminiChatResponseError 是错误响应。
type GeminiChatResponseError struct {
	Error struct {
		Message string `json:"message"`
	} `json:"error"`
}

// GeminiChatResponse 是成功或错误响应（用 Candidates 是否存在区分）。
type GeminiChatResponse struct {
	GeminiChatResponseSuccess
	GeminiChatResponseError
}

// ConvertOpenAIToolToGeminiFunction 把 OpenAI 工具定义转成 Gemini 函数声明。
// 非 function 工具、缺名字或 object 参数为空对象时按 TS 规则报错/省略参数。
func ConvertOpenAIToolToGeminiFunction(tool apis.ChatCompletionTool) (GeminiToolFunctionDeclaration, error) {
	if tool.Type != "function" {
		return GeminiToolFunctionDeclaration{}, fmt.Errorf("Unsupported tool type: %s", tool.Type)
	}
	if tool.Function.Name == "" {
		return GeminiToolFunctionDeclaration{}, fmt.Errorf("Function name required")
	}
	description := tool.Function.Description
	fn := GeminiToolFunctionDeclaration{
		Description: description,
		Name:        tool.Function.Name,
	}

	parameters := schemaMap(tool.Function.Parameters)
	if parameters != nil {
		if schemaType, ok := parameters["type"].(string); ok {
			// Gemini 不接受空 object 参数，此时省略 parameters。
			if schemaType == "object" {
				if properties := schemaMap(parameters["properties"]); properties != nil && len(properties) == 0 {
					return fn, nil
				}
			}
			fn.Parameters = convertJsonSchemaToGeminiSchema(parameters)
		}
	}
	return fn, nil
}

// MergeConsecutiveGeminiMessages 合并连续同角色的消息（Gemini 要求 user/model 严格交替）。
func MergeConsecutiveGeminiMessages(contents []GeminiChatContent) []GeminiChatContent {
	if len(contents) == 0 {
		return contents
	}
	merged := []GeminiChatContent{contents[0]}
	for i := 1; i < len(contents); i++ {
		current := contents[i]
		previous := &merged[len(merged)-1]
		if current.Role == previous.Role {
			previous.Parts = append(append([]GeminiChatContentPart{}, previous.Parts...), current.Parts...)
		} else {
			merged = append(merged, current)
		}
	}
	return merged
}
