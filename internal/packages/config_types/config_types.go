// config-types 定义旧版 config.json 的配置结构（模型、请求选项、补全选项等）。
// 这些类型是 TS zod schema 的 Go 对应物，供 converter 把 config.json 转成 config.yaml。
//
// 来源：packages/config-types/src/index.ts
package config_types

import (
	"encoding/json"
	"fmt"
)

// CompletionOptions 是模型补全参数。
type CompletionOptions struct {
	Temperature      *float64 `json:"temperature,omitempty"          yaml:"temperature,omitempty"`
	TopP             *float64 `json:"topP,omitempty"                 yaml:"topP,omitempty"`
	TopK             *float64 `json:"topK,omitempty"                 yaml:"topK,omitempty"`
	MinP             *float64 `json:"minP,omitempty"                 yaml:"minP,omitempty"`
	PresencePenalty  *float64 `json:"presencePenalty,omitempty"      yaml:"presencePenalty,omitempty"`
	FrequencyPenalty *float64 `json:"frequencyPenalty,omitempty"     yaml:"frequencyPenalty,omitempty"`
	Mirostat         *float64 `json:"mirostat,omitempty"             yaml:"mirostat,omitempty"`
	Stop             []string `json:"stop,omitempty"                 yaml:"stop,omitempty"`
	MaxTokens        *float64 `json:"maxTokens,omitempty"            yaml:"maxTokens,omitempty"`
	NumThreads       *float64 `json:"numThreads,omitempty"           yaml:"numThreads,omitempty"`
	UseMmap          *bool    `json:"useMmap,omitempty"              yaml:"useMmap,omitempty"`
	KeepAlive        *float64 `json:"keepAlive,omitempty"            yaml:"keepAlive,omitempty"`
	NumGpu           *float64 `json:"numGpu,omitempty"               yaml:"numGpu,omitempty"`
	Raw              *bool    `json:"raw,omitempty"                  yaml:"raw,omitempty"`
	Stream           *bool    `json:"stream,omitempty"               yaml:"stream,omitempty"`
}

// ClientCertificateOptions 是 TLS 客户端证书配置。
type ClientCertificateOptions struct {
	Cert       string  `json:"cert"                yaml:"cert"`
	Key        string  `json:"key"                 yaml:"key"`
	Passphrase *string `json:"passphrase,omitempty" yaml:"passphrase,omitempty"`
}

// StringOrStrings 对应 TS 的 string | string[]（caBundlePath）。
// 用 Value 保存单一字符串，List 保存数组，二选一。
type StringOrStrings struct {
	Value string
	List  []string
}

// UnmarshalJSON 支持 string 与 string[] 两种形态。
func (s *StringOrStrings) UnmarshalJSON(data []byte) error {
	var single string
	if err := json.Unmarshal(data, &single); err == nil {
		s.Value, s.List = single, nil
		return nil
	}
	var list []string
	if err := json.Unmarshal(data, &list); err == nil {
		s.Value, s.List = "", list
		return nil
	}
	return fmt.Errorf("caBundlePath must be a string or string array")
}

// MarshalJSON 序列化为 string 或 string[]。
func (s StringOrStrings) MarshalJSON() ([]byte, error) {
	if s.List != nil {
		return json.Marshal(s.List)
	}
	return json.Marshal(s.Value)
}

// RequestOptions 是发送给 LLM API 的请求选项。
type RequestOptions struct {
	Timeout             *float64                  `json:"timeout,omitempty"           yaml:"timeout,omitempty"`
	VerifySsl           *bool                     `json:"verifySsl,omitempty"         yaml:"verifySsl,omitempty"`
	CABundlePath        *StringOrStrings          `json:"caBundlePath,omitempty"      yaml:"caBundlePath,omitempty"`
	Proxy               *string                   `json:"proxy,omitempty"             yaml:"proxy,omitempty"`
	Headers             map[string]string         `json:"headers,omitempty"           yaml:"headers,omitempty"`
	ExtraBodyProperties map[string]any            `json:"extraBodyProperties,omitempty" yaml:"extraBodyProperties,omitempty"`
	NoProxy             []string                  `json:"noProxy,omitempty"           yaml:"noProxy,omitempty"`
	ClientCertificate   *ClientCertificateOptions `json:"clientCertificate,omitempty" yaml:"clientCertificate,omitempty"`
}

// ModelDescription 是旧版 config.json 里的模型条目。
type ModelDescription struct {
	Title             string             `json:"title"                       yaml:"title"`
	Provider          string             `json:"provider"                    yaml:"provider"`
	Model             string             `json:"model"                       yaml:"model"`
	APIKey            *string            `json:"apiKey,omitempty"            yaml:"apiKey,omitempty"`
	APIBase           *string            `json:"apiBase,omitempty"           yaml:"apiBase,omitempty"`
	ContextLength     *float64           `json:"contextLength,omitempty"     yaml:"contextLength,omitempty"`
	Template          *string            `json:"template,omitempty"          yaml:"template,omitempty"`
	CompletionOptions *CompletionOptions `json:"completionOptions,omitempty" yaml:"completionOptions,omitempty"`
	SystemMessage     *string            `json:"systemMessage,omitempty"     yaml:"systemMessage,omitempty"`
	RequestOptions    *RequestOptions    `json:"requestOptions,omitempty"    yaml:"requestOptions,omitempty"`
	PromptTemplates   map[string]string  `json:"promptTemplates,omitempty"   yaml:"promptTemplates,omitempty"`
}

// EmbeddingsProvider 是旧版 config.json 的嵌入提供方配置。
type EmbeddingsProvider struct {
	Provider       string          `json:"provider"                 yaml:"provider"`
	APIBase        *string         `json:"apiBase,omitempty"        yaml:"apiBase,omitempty"`
	APIKey         *string         `json:"apiKey,omitempty"         yaml:"apiKey,omitempty"`
	Model          *string         `json:"model,omitempty"          yaml:"model,omitempty"`
	Deployment     *string         `json:"deployment,omitempty"     yaml:"deployment,omitempty"`
	APIType        *string         `json:"apiType,omitempty"        yaml:"apiType,omitempty"`
	APIVersion     *string         `json:"apiVersion,omitempty"     yaml:"apiVersion,omitempty"`
	RequestOptions *RequestOptions `json:"requestOptions,omitempty" yaml:"requestOptions,omitempty"`
}

// UIOptions 是旧版 config.json 的界面配置。
type UIOptions struct {
	CodeBlockToolbarPosition *string  `json:"codeBlockToolbarPosition,omitempty" yaml:"codeBlockToolbarPosition,omitempty"`
	FontSize                 *float64 `json:"fontSize,omitempty"                 yaml:"fontSize,omitempty"`
	DisplayRawMarkdown       *bool    `json:"displayRawMarkdown,omitempty"       yaml:"displayRawMarkdown,omitempty"`
	ShowChatScrollbar        *bool    `json:"showChatScrollbar,omitempty"        yaml:"showChatScrollbar,omitempty"`
	CodeWrap                 *bool    `json:"codeWrap,omitempty"                 yaml:"codeWrap,omitempty"`
}

// TabAutocompleteOptions 是旧版 config.json 的 Tab 补全选项。
type TabAutocompleteOptions struct {
	Disable                              *bool    `json:"disable,omitempty"                                yaml:"disable,omitempty"`
	MaxPromptTokens                      *float64 `json:"maxPromptTokens,omitempty"                        yaml:"maxPromptTokens,omitempty"`
	DebounceDelay                        *float64 `json:"debounceDelay,omitempty"                          yaml:"debounceDelay,omitempty"`
	MaxSuffixPercentage                  *float64 `json:"maxSuffixPercentage,omitempty"                    yaml:"maxSuffixPercentage,omitempty"`
	PrefixPercentage                     *float64 `json:"prefixPercentage,omitempty"                       yaml:"prefixPercentage,omitempty"`
	Transform                            *bool    `json:"transform,omitempty"                              yaml:"transform,omitempty"`
	Template                             *string  `json:"template,omitempty"                               yaml:"template,omitempty"`
	MultilineCompletions                 *string  `json:"multilineCompletions,omitempty"                   yaml:"multilineCompletions,omitempty"`
	SlidingWindowPrefixPercentage        *float64 `json:"slidingWindowPrefixPercentage,omitempty"          yaml:"slidingWindowPrefixPercentage,omitempty"`
	SlidingWindowSize                    *float64 `json:"slidingWindowSize,omitempty"                      yaml:"slidingWindowSize,omitempty"`
	UseCache                             *bool    `json:"useCache,omitempty"                               yaml:"useCache,omitempty"`
	OnlyMyCode                           *bool    `json:"onlyMyCode,omitempty"                             yaml:"onlyMyCode,omitempty"`
	UseRecentlyEdited                    *bool    `json:"useRecentlyEdited,omitempty"                      yaml:"useRecentlyEdited,omitempty"`
	DisableInFiles                       []string `json:"disableInFiles,omitempty"                         yaml:"disableInFiles,omitempty"`
	UseImports                           *bool    `json:"useImports,omitempty"                             yaml:"useImports,omitempty"`
	ExperimentalIncludeClipboard         any      `json:"experimental_includeClipboard,omitempty"           yaml:"experimental_includeClipboard,omitempty"`
	ExperimentalIncludeRecentlyVisited   any      `json:"experimental_includeRecentlyVisitedRanges,omitempty" yaml:"experimental_includeRecentlyVisitedRanges,omitempty"`
	ExperimentalIncludeRecentlyEdited    any      `json:"experimental_includeRecentlyEditedRanges,omitempty" yaml:"experimental_includeRecentlyEditedRanges,omitempty"`
	ExperimentalIncludeDiff              any      `json:"experimental_includeDiff,omitempty"                yaml:"experimental_includeDiff,omitempty"`
	ExperimentalEnableStaticContextualiz *bool    `json:"experimental_enableStaticContextualization,omitempty" yaml:"experimental_enableStaticContextualization,omitempty"`
}

// SlashCommand 是旧版 config.json 的斜杠命令。
type SlashCommand struct {
	Name        string         `json:"name"                  yaml:"name"`
	Description string         `json:"description"           yaml:"description"`
	Params      map[string]any `json:"params,omitempty"      yaml:"params,omitempty"`
}

// CustomCommand 是旧版 config.json 的自定义命令。
type CustomCommand struct {
	Name        string         `json:"name"                  yaml:"name"`
	Description string         `json:"description"           yaml:"description"`
	Params      map[string]any `json:"params,omitempty"      yaml:"params,omitempty"`
	// 旧版类型定义漏了 prompt，但转换时直接读取该字段。
	Prompt string `json:"prompt,omitempty" yaml:"prompt,omitempty"`
}

// ContextProvider 是旧版 config.json 的上下文提供方。
type ContextProvider struct {
	Name   string         `json:"name"   yaml:"name"`
	Params map[string]any `json:"params" yaml:"params"`
}

// Reranker 是旧版 config.json 的重排模型配置。
type Reranker struct {
	Name   string         `json:"name"             yaml:"name"`
	Params map[string]any `json:"params,omitempty" yaml:"params,omitempty"`
}

// Analytics 是旧版 config.json 的埋点配置。
type Analytics struct {
	Provider  string  `json:"provider"              yaml:"provider"`
	URL       *string `json:"url,omitempty"         yaml:"url,omitempty"`
	ClientKey *string `json:"clientKey,omitempty"   yaml:"clientKey,omitempty"`
}

// DevData 是旧版 config.json 的 dev data 上报配置。
type DevData struct {
	URL *string `json:"url,omitempty" yaml:"url,omitempty"`
}

// SiteIndexingConfig 是旧版 config.json 的文档站点索引配置。
type SiteIndexingConfig struct {
	StartURL   string   `json:"startUrl"                yaml:"startUrl"`
	RootURL    *string  `json:"rootUrl,omitempty"       yaml:"rootUrl,omitempty"`
	Title      string   `json:"title"                   yaml:"title"`
	MaxDepth   *float64 `json:"maxDepth,omitempty"      yaml:"maxDepth,omitempty"`
	FaviconURL *string  `json:"faviconUrl,omitempty"    yaml:"faviconUrl,omitempty"`
	SourceFile *string  `json:"sourceFile,omitempty"    yaml:"sourceFile,omitempty"`
}

// ConfigJson 是旧版 config.json 的完整结构。
type ConfigJson struct {
	Models                  []ModelDescription      `json:"models"                           yaml:"models"`
	TabAutocompleteModel    *ModelDescription       `json:"tabAutocompleteModel,omitempty"   yaml:"tabAutocompleteModel,omitempty"`
	EmbeddingsProvider      *EmbeddingsProvider     `json:"embeddingsProvider,omitempty"     yaml:"embeddingsProvider,omitempty"`
	Reranker                *Reranker               `json:"reranker,omitempty"               yaml:"reranker,omitempty"`
	Analytics               *Analytics              `json:"analytics,omitempty"              yaml:"analytics,omitempty"`
	DevData                 *DevData                `json:"devData,omitempty"                yaml:"devData,omitempty"`
	AllowAnonymousTelemetry *bool                   `json:"allowAnonymousTelemetry,omitempty" yaml:"allowAnonymousTelemetry,omitempty"`
	SystemMessage           *string                 `json:"systemMessage,omitempty"          yaml:"systemMessage,omitempty"`
	CompletionOptions       *CompletionOptions      `json:"completionOptions,omitempty"      yaml:"completionOptions,omitempty"`
	RequestOptions          *RequestOptions         `json:"requestOptions,omitempty"         yaml:"requestOptions,omitempty"`
	SlashCommands           []SlashCommand          `json:"slashCommands,omitempty"          yaml:"slashCommands,omitempty"`
	CustomCommands          []CustomCommand         `json:"customCommands,omitempty"         yaml:"customCommands,omitempty"`
	ContextProviders        []ContextProvider       `json:"contextProviders,omitempty"       yaml:"contextProviders,omitempty"`
	DisableIndexing         *bool                   `json:"disableIndexing,omitempty"        yaml:"disableIndexing,omitempty"`
	TabAutocompleteOptions  *TabAutocompleteOptions `json:"tabAutocompleteOptions,omitempty" yaml:"tabAutocompleteOptions,omitempty"`
	UI                      *UIOptions              `json:"ui,omitempty"                     yaml:"ui,omitempty"`
	Docs                    []SiteIndexingConfig    `json:"docs,omitempty"                   yaml:"docs,omitempty"`
	// 非正式字段：experimental.modelContextProtocolServers。
	Experimental *ConfigJsonExperimental `json:"experimental,omitempty"           yaml:"experimental,omitempty"`
}

// ConfigJsonExperimental 保存旧版 config.json 的 experimental 扩展。
type ConfigJsonExperimental struct {
	ModelContextProtocolServers []MCPServerConfig `json:"modelContextProtocolServers,omitempty" yaml:"modelContextProtocolServers,omitempty"`
}

// MCPServerConfig 是旧版 config.json 里的 MCP server 条目。
type MCPServerConfig struct {
	Transport MCPServerTransport `json:"transport" yaml:"transport"`
}

// MCPServerTransport 是 MCP server 的传输配置。
type MCPServerTransport struct {
	Command    string            `json:"command"               yaml:"command"`
	Args       []string          `json:"args,omitempty"        yaml:"args,omitempty"`
	Env        map[string]string `json:"env,omitempty"         yaml:"env,omitempty"`
	ServerName string            `json:"server_name,omitempty" yaml:"server_name,omitempty"`
}
