// 顶层配置 schema：config.yaml / unrolled assistant / block / rules.json / config 设置文件。
//
// 另：dev-data 的版本化 schema 注册表 devDataVersionedSchemas（TS 在 data/index.ts）也放在这里：
// Go 的包依赖不允许 data 包 import 它的子包，而本包本来就 import 全部事件子包，所以由本文件聚合导出。
//
// 来源：packages/config-yaml/src/schemas/index.ts
package schemas

import (
	"errors"
	"fmt"

	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas/data"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas/data/autocomplete"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas/data/chatfeedback"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas/data/chatinteraction"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas/data/editinteraction"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas/data/editoutcome"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas/data/nexteditoutcome"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas/data/nexteditwithhistory"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas/data/quickedit"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas/data/tokensgenerated"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas/data/toolusage"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas/mcp"
)

// MCPServer 重导出 mcp.MCPServer，对应 TS 里的 `export { MCPServer } from "./mcp/index.js"`。
type MCPServer = mcp.MCPServer

// ContextSchema 对应 TS 的 contextSchema。
var ContextSchema = data.Schema{
	"name":     data.Str().Opt(),
	"provider": data.Str(),
	"params":   data.Any().Opt(),
}

// Context 是 context 块解析后的结构。
type Context struct {
	Name     *string `json:"name,omitempty"`
	Provider string  `json:"provider"`
	Params   any     `json:"params,omitempty"`
}

var promptSchema = data.Schema{
	"name":        data.Str(),
	"description": data.Str().Opt(),
	"prompt":      data.Str(),
	"sourceFile":  data.Str().Opt(),
}

// Prompt 对应 TS 的 Prompt。
type Prompt struct {
	Name        string  `json:"name"`
	Description *string `json:"description,omitempty"`
	Prompt      string  `json:"prompt"`
	SourceFile  *string `json:"sourceFile,omitempty"`
}

var docSchema = data.Schema{
	"name":       data.Str(),
	"startUrl":   data.Str(),
	"rootUrl":    data.Str().Opt(),
	"faviconUrl": data.Str().Opt(),
	"sourceFile": data.Str().Opt(),
}

// DocsConfig 对应 TS 的 DocsConfig。
type DocsConfig struct {
	Name       string  `json:"name"`
	StartURL   string  `json:"startUrl"`
	RootURL    *string `json:"rootUrl,omitempty"`
	FaviconURL *string `json:"faviconUrl,omitempty"`
	SourceFile *string `json:"sourceFile,omitempty"`
}

var ruleObjectSchema = data.Schema{
	"name":        data.Str(),
	"rule":        data.Str(),
	"description": data.Str().Opt(),
	// TS 是 union([string, array(string)])；Go 侧用 any 承载两种形态。
	"globs":       data.StrOrStrArr().Opt(),
	"regex":       data.StrOrStrArr().Opt(),
	"alwaysApply": data.Bool().Opt(),
	"invokable":   data.Bool().Opt(),
	"sourceFile":  data.Str().Opt(),
}

// RuleObject 对应 TS 的 RuleObject。
type RuleObject struct {
	Name        string  `json:"name"`
	Rule        string  `json:"rule"`
	Description *string `json:"description,omitempty"`
	Globs       any     `json:"globs,omitempty"`
	Regex       any     `json:"regex,omitempty"`
	AlwaysApply *bool   `json:"alwaysApply,omitempty"`
	Invokable   *bool   `json:"invokable,omitempty"`
	SourceFile  *string `json:"sourceFile,omitempty"`
}

// Rule 对应 TS 的 Rule = string | RuleObject。
type Rule = any

// RuleSchema 对应 TS 的 ruleSchema。
var RuleSchema = data.Union(data.Str(), data.Obj(ruleObjectSchema))

// rulesJsonSchema 校验 rules.json 文件（TS 注释：A schema for rules.json files）。
var rulesJsonSchema = data.Schema{
	"name":    data.Str(),
	"version": data.Str(),
	"author":  data.Str().Opt(),
	"license": data.Str().Opt(),
	"rules":   data.Record(data.Str()).Opt(),
}

// RulesJson 对应 TS 的 RulesJson。
type RulesJson struct {
	Name    string            `json:"name"`
	Version string            `json:"version"`
	Author  *string           `json:"author,omitempty"`
	License *string           `json:"license,omitempty"`
	Rules   map[string]string `json:"rules,omitempty"`
}

// ParseRulesJson 校验 rules.json 内容。
func ParseRulesJson(input map[string]any) (RulesJson, error) {
	parsed, err := rulesJsonSchema.Parse(input)
	if err != nil {
		return RulesJson{}, err
	}
	var out RulesJson
	if err := data.Decode(parsed, &out); err != nil {
		return RulesJson{}, err
	}
	return out, nil
}

// DefaultUsesSchema 是 block 引用里 `uses` 字段的默认 schema（一个字符串）。
var DefaultUsesSchema = data.Str()

// BlockItemWrapperSchema 对应 TS 的 blockItemWrapperSchema 泛型工厂。
func BlockItemWrapperSchema(schema data.Schema, usesSchema data.Field) data.Schema {
	return data.Schema{
		"uses":     usesSchema,
		"with":     data.Record(data.Str()).Opt(),
		"override": data.Obj(schema.Partial()).Opt(),
	}
}

// BlockOrSchema 对应 TS 的 blockOrSchema：块本体或 { uses, with, override } 引用包装。
func BlockOrSchema(schema data.Schema, usesSchema data.Field) data.Field {
	return data.Union(schema.AsField(), BlockItemWrapperSchema(schema, usesSchema).AsField())
}

var commonMetadataSchema = data.Schema{
	"tags":          data.Str().Opt(),
	"sourceCodeUrl": data.Str().Opt(),
	"description":   data.Str().Opt(),
	"author":        data.Str().Opt(),
	"license":       data.Str().Opt(),
	"iconUrl":       data.Str().Opt(),
}

// envRecord 对应 TS 的 envRecord：string → string|number|boolean。
var envRecord = data.Record(data.StrNumBool())

// BaseConfigYamlSchema 对应 TS 的 baseConfigYamlSchema。
var BaseConfigYamlSchema = data.Schema{
	"name": data.Str(),
	// version / schema 没有任何代码读取：来自 hub 包格式，带这两个字段的文件仍然合法。
	"version": data.Str().Opt(),
	"schema":  data.Str().Opt(),
	// TS 是 record(string) 与 commonMetadataSchema.partial() 的交叉；值必须是字符串，等价于 record(string)。
	"metadata":       data.Record(data.Str()).Opt(),
	"env":            envRecord.Opt(),
	"requestOptions": data.Obj(RequestOptionsSchema).Opt(),
}

// modelsUsesSchema = string | enum(commonModelSlugs)，实际等价于任意字符串。
var modelsUsesSchema = data.Str()

// ConfigYamlSchema 对应 TS 的 configYamlSchema。
var ConfigYamlSchema = BaseConfigYamlSchema.Extend(data.Schema{
	"models": data.Arr(data.Union(
		data.Obj(ModelSchema),
		data.Obj(data.Schema{
			"uses":     modelsUsesSchema,
			"with":     data.Record(data.Str()).Opt(),
			"override": data.Obj(PartialModelSchema).Opt(),
		}),
	)).Opt(),
	"context": data.Arr(BlockOrSchema(ContextSchema, DefaultUsesSchema)).Opt(),
	"data":    data.Arr(BlockOrSchema(data.DataSchema, DefaultUsesSchema)).Opt(),
	"mcpServers": data.Arr(data.Union(
		mcp.McpServerSchema,
		data.Obj(data.Schema{
			"uses":     DefaultUsesSchema,
			"with":     data.Record(data.Str()).Opt(),
			"override": mcp.PartialMcpServerSchema.Opt(),
		}),
	)).Opt(),
	"rules": data.Arr(data.Union(
		RuleSchema,
		data.Obj(data.Schema{
			"uses": DefaultUsesSchema,
			"with": data.Record(data.Str()).Opt(),
		}),
	)).Opt(),
	"prompts": data.Arr(BlockOrSchema(promptSchema, DefaultUsesSchema)).Opt(),
	"docs":    data.Arr(BlockOrSchema(docSchema, DefaultUsesSchema)).Opt(),
})

// ConfigYaml 对应 TS 的 ConfigYaml（校验通过后的 map 形态，字段为 JSON 键名）。
type ConfigYaml = map[string]any

// ParseConfigYaml 校验 config.yaml 并返回只含已知字段的副本。
func ParseConfigYaml(input map[string]any) (ConfigYaml, error) {
	return ConfigYamlSchema.Parse(input)
}

// AssistantUnrolledSchema 对应 TS 的 assistantUnrolledSchema（块可展开为 null 占位）。
var AssistantUnrolledSchema = BaseConfigYamlSchema.Extend(data.Schema{
	"models":     data.Arr(data.Obj(ModelSchema).Nullable()).Opt(),
	"context":    data.Arr(data.Obj(ContextSchema).Nullable()).Opt(),
	"data":       data.Arr(data.Obj(data.DataSchema).Nullable()).Opt(),
	"mcpServers": data.Arr(mcp.McpServerSchema.Nullable()).Opt(),
	"rules":      data.Arr(RuleSchema.Nullable()).Opt(),
	"prompts":    data.Arr(data.Obj(promptSchema).Nullable()).Opt(),
	"docs":       data.Arr(data.Obj(docSchema).Nullable()).Opt(),
})

// AssistantUnrolled 对应 TS 的 AssistantUnrolled。
type AssistantUnrolled = map[string]any

// AssistantUnrolledSchemaNonNullable 对应 TS 的 assistantUnrolledSchemaNonNullable。
var AssistantUnrolledSchemaNonNullable = BaseConfigYamlSchema.Extend(data.Schema{
	"models":     data.Arr(data.Obj(ModelSchema)).Opt(),
	"context":    data.Arr(data.Obj(ContextSchema)).Opt(),
	"data":       data.Arr(data.Obj(data.DataSchema)).Opt(),
	"mcpServers": data.Arr(mcp.McpServerSchema).Opt(),
	"rules":      data.Arr(RuleSchema).Opt(),
	"prompts":    data.Arr(data.Obj(promptSchema)).Opt(),
	"docs":       data.Arr(data.Obj(docSchema)).Opt(),
})

// AssistantUnrolledNonNullable 对应 TS 的 AssistantUnrolledNonNullable。
type AssistantUnrolledNonNullable = map[string]any

var assistantUnrolledListKeys = []string{"models", "context", "data", "mcpServers", "rules", "prompts", "docs"}

// IsAssistantUnrolledNonNullable 是 TS 的同名类型守卫：所有已存在列表里都没有 null 元素。
func IsAssistantUnrolledNonNullable(a AssistantUnrolled) bool {
	for _, key := range assistantUnrolledListKeys {
		raw, ok := a[key]
		if !ok || raw == nil {
			continue
		}
		list, ok := raw.([]any)
		if !ok {
			continue
		}
		for _, item := range list {
			if item == nil {
				return false
			}
		}
	}
	return true
}

var blockVariants = []struct {
	key  string
	elem data.Field
}{
	{"models", data.Obj(ModelSchema)},
	{"context", data.Obj(ContextSchema)},
	{"data", data.Obj(data.DataSchema)},
	{"mcpServers", mcp.McpServerSchema},
	{"rules", RuleSchema},
	{"prompts", data.Obj(promptSchema)},
	{"docs", data.Obj(docSchema)},
}

// BlockSchema 对应 TS 的 blockSchema：基础配置字段 + 恰好一个长度为 1 的块数组。
var BlockSchema = data.Custom(func(value any) (any, error) {
	input, ok := value.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("expected object for block, got %T", value)
	}
	base, err := BaseConfigYamlSchema.Parse(input)
	if err != nil {
		return nil, err
	}
	for _, variant := range blockVariants {
		raw, present := input[variant.key]
		if !present {
			continue
		}
		parsed, err := data.Arr(variant.elem).Parse(raw)
		if err != nil {
			return nil, fmt.Errorf("field %q: %w", variant.key, err)
		}
		list := parsed.([]any)
		if len(list) != 1 {
			return nil, fmt.Errorf("block field %q must have exactly one element", variant.key)
		}
		base[variant.key] = list
		return base, nil
	}
	return nil, errors.New("block must contain exactly one block field")
})

// Block 对应 TS 的 Block。
type Block = map[string]any

// ContinueCommandSchema 对应 TS 的 continueCommandSchema。
var ContinueCommandSchema = data.Schema{
	"name":                   data.Str(),
	"description":            data.Str().Opt(),
	"prompt":                 data.Str(),
	"placeholders":           data.Arr(data.Str()).Opt(),
	"context":                data.Str().Opt(),
	"contextWindowSize":      data.Num().Opt(),
	"model":                  data.Str().Opt(),
	"systemMessage":          data.Str().Opt(),
	"slashCommand":           data.Str().Opt(),
	"hideFromCommandPalette": data.Bool().Opt(),
	"hideFromSlashCommands":  data.Bool().Opt(),
	"mode":                   data.Enum("insert", "replace", "diff").Opt(),
	"addEnhancedContext":     data.Bool().Opt(),
}

// ContinueCommand 对应 TS continueCommandSchema 的推断类型。
type ContinueCommand struct {
	Name                   string   `json:"name"`
	Description            *string  `json:"description,omitempty"`
	Prompt                 string   `json:"prompt"`
	Placeholders           []string `json:"placeholders,omitempty"`
	Context                *string  `json:"context,omitempty"`
	ContextWindowSize      *float64 `json:"contextWindowSize,omitempty"`
	Model                  *string  `json:"model,omitempty"`
	SystemMessage          *string  `json:"systemMessage,omitempty"`
	SlashCommand           *string  `json:"slashCommand,omitempty"`
	HideFromCommandPalette *bool    `json:"hideFromCommandPalette,omitempty"`
	HideFromSlashCommands  *bool    `json:"hideFromSlashCommands,omitempty"`
	Mode                   *string  `json:"mode,omitempty"`
	AddEnhancedContext     *bool    `json:"addEnhancedContext,omitempty"`
}

// LanguageMarkerSchema 对应 TS 的 languageMarkerSchema。
var LanguageMarkerSchema = data.Schema{
	"language": data.Str(),
	"markers":  data.Arr(data.Str()),
}

// LanguageMarker 对应 TS languageMarkerSchema 的推断类型。
type LanguageMarker struct {
	Language string   `json:"language"`
	Markers  []string `json:"markers"`
}

// SidebarSchema 对应 TS 的 sidebarSchema。
var SidebarSchema = data.Schema{
	"enabled":              data.Bool().Opt(),
	"defaultOpen":          data.Bool().Opt(),
	"defaultWidth":         data.Num().Opt(),
	"showButtonsThreshold": data.Num().Opt(),
}

// SidebarConfig 对应 TS sidebarSchema 的推断类型。
type SidebarConfig struct {
	Enabled              *bool    `json:"enabled,omitempty"`
	DefaultOpen          *bool    `json:"defaultOpen,omitempty"`
	DefaultWidth         *float64 `json:"defaultWidth,omitempty"`
	ShowButtonsThreshold *float64 `json:"showButtonsThreshold,omitempty"`
}

var toolSchema = data.Schema{
	"name":        data.Str(),
	"description": data.Str(),
	"defaultIcon": data.Str().Opt(),
}

// ToolConfig 对应 TS toolSchema 的推断类型。
type ToolConfig struct {
	Name        string  `json:"name"`
	Description string  `json:"description"`
	DefaultIcon *string `json:"defaultIcon,omitempty"`
}

// AutoindentExtensionsSchema 对应 TS 的 autoindentExtensionsSchema。
var AutoindentExtensionsSchema = data.Arr(data.Str())

// ConfigSchema 对应 TS 的 configSchema（settings 风格的配置文件）。
var ConfigSchema = data.Schema{
	"models":                data.Arr(data.Obj(ModelSchema)).Opt(),
	"defaultModel":          data.Str().Opt(),
	"defaultRecentMessages": data.Num().Opt(),
	"commands":              data.Arr(data.Obj(ContinueCommandSchema)).Opt(),
	"tools":                 data.Arr(data.Obj(toolSchema)).Opt(),
	"contextProviders":      data.Arr(data.Any()).Opt(),
	"langMarkers":           data.Arr(data.Obj(LanguageMarkerSchema)).Opt(),
	"sidebar":               data.Obj(SidebarSchema).Opt(),
	"tabAutocompleteModel":  data.Str().Opt(),
	"rules":                 data.Arr(data.Obj(ruleObjectSchema)).Opt(),
	"doneWithBannerForever": data.Bool().Opt(),
	"autoindentExtensions":  AutoindentExtensionsSchema.Opt(),
	"proxy":                 data.Str().Opt(),
	"api_base":              data.Str().Opt(),
	"api_key":               data.Str().Opt(),
	"env":                   envRecord.Opt(),
	"requestOptions":        data.Obj(RequestOptionsSchema).Opt(),
}

// Config 对应 TS 的 Config。
type Config struct {
	Models                []ModelConfig     `json:"models,omitempty"`
	DefaultModel          *string           `json:"defaultModel,omitempty"`
	DefaultRecentMessages *float64          `json:"defaultRecentMessages,omitempty"`
	Commands              []ContinueCommand `json:"commands,omitempty"`
	Tools                 []ToolConfig      `json:"tools,omitempty"`
	ContextProviders      []any             `json:"contextProviders,omitempty"`
	LangMarkers           []LanguageMarker  `json:"langMarkers,omitempty"`
	Sidebar               *SidebarConfig    `json:"sidebar,omitempty"`
	TabAutocompleteModel  *string           `json:"tabAutocompleteModel,omitempty"`
	Rules                 []RuleObject      `json:"rules,omitempty"`
	DoneWithBannerForever *bool             `json:"doneWithBannerForever,omitempty"`
	AutoindentExtensions  []string          `json:"autoindentExtensions,omitempty"`
	Proxy                 *string           `json:"proxy,omitempty"`
	APIBase               *string           `json:"api_base,omitempty"`
	APIKey                *string           `json:"api_key,omitempty"`
	Env                   map[string]any    `json:"env,omitempty"`
	RequestOptions        *RequestOptions   `json:"requestOptions,omitempty"`
}

// ParseConfig 校验 settings 风格配置并解码为 Config。
func ParseConfig(input map[string]any) (Config, error) {
	parsed, err := ConfigSchema.Parse(input)
	if err != nil {
		return Config{}, err
	}
	var out Config
	if err := data.Decode(parsed, &out); err != nil {
		return Config{}, err
	}
	return out, nil
}

// AllDevEventNames 重导出事件名清单，方便 data logger 只 import 本包。
var AllDevEventNames = data.AllDevEventNames

// DevDataVersionedSchemas 是版本/级别 → 事件名 → schema 的注册表（对应 TS data/index.ts 的同名导出）。
var DevDataVersionedSchemas = map[string]data.VersionedEventSchemas{
	"0.1.0": {
		All: map[string]data.Schema{
			"autocomplete":    autocomplete.AutocompleteEventSchema_0_1_0,
			"quickEdit":       quickedit.QuickEditEventSchema_0_1_0,
			"chatFeedback":    chatfeedback.ChatFeedbackEventSchema_0_1_0,
			"tokensGenerated": tokensgenerated.TokensGeneratedEventSchema_0_1_0,
		},
		NoCode: map[string]data.Schema{
			"autocomplete":    autocomplete.AutocompleteEventSchema_0_1_0_NoCode,
			"quickEdit":       quickedit.QuickEditEventSchema_0_1_0_NoCode,
			"chatFeedback":    chatfeedback.ChatFeedbackEventSchema_0_1_0_NoCode,
			"tokensGenerated": tokensgenerated.TokensGeneratedEventSchema_0_1_0_NoCode,
		},
	},
	"0.2.0": {
		All: map[string]data.Schema{
			"autocomplete":        autocomplete.AutocompleteEventSchema_0_2_0,
			"chatFeedback":        chatfeedback.ChatFeedbackEventSchema_0_2_0,
			"tokensGenerated":     tokensgenerated.TokensGeneratedEventSchema_0_2_0,
			"chatInteraction":     chatinteraction.ChatInteractionEventSchema_0_2_0,
			"editInteraction":     editinteraction.EditInteractionEventSchema_0_2_0,
			"editOutcome":         editoutcome.EditOutcomeEventSchema_0_2_0,
			"nextEditOutcome":     nexteditoutcome.NextEditOutcomeEventSchema_0_2_0,
			"nextEditWithHistory": nexteditwithhistory.NextEditEventSchema_0_2_0,
			"toolUsage":           toolusage.ToolUsageEventSchema_0_2_0,
		},
		NoCode: map[string]data.Schema{
			"autocomplete":        autocomplete.AutocompleteEventSchema_0_2_0_NoCode,
			"chatFeedback":        chatfeedback.ChatFeedbackEventSchema_0_2_0_NoCode,
			"tokensGenerated":     tokensgenerated.TokensGeneratedEventSchema_0_2_0_NoCode,
			"chatInteraction":     chatinteraction.ChatInteractionEventSchema_0_2_0_NoCode,
			"editInteraction":     editinteraction.EditInteractionEventSchema_0_2_0_NoCode,
			"editOutcome":         editoutcome.EditOutcomeEventSchema_0_2_0_NoCode,
			"nextEditOutcome":     nexteditoutcome.NextEditOutcomeEventSchema_0_2_0_NoCode,
			"nextEditWithHistory": nexteditwithhistory.NextEditEventSchema_0_2_0_NoCode,
			"toolUsage":           toolusage.ToolUsageEventSchema_0_2_0_NoCode,
		},
	},
}
