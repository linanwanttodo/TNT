// data 配置块的 schema、dev-data 事件名/类型，以及与其它子包共享的 model 请求/补全选项 schema。
//
// requestOptions / completionOptions 的 schema 与类型放在这里而不是 schemas/models.go，
// 是因为事件子包（如 autocomplete）和 mcp 包都要引用它们，而 Go 不允许子包反向 import
// 父包 schemas（父包会 import 子包）；models.go 用类型别名与变量转发保持对外一致。
//
// 来源：packages/config-yaml/src/schemas/data/index.ts
package data

import "encoding/json"

// ClientCertificateOptions 是 TLS 客户端证书配置。
type ClientCertificateOptions struct {
	Cert       string  `json:"cert"`
	Key        string  `json:"key"`
	Passphrase *string `json:"passphrase,omitempty"`
}

// RequestOptions 是模型/MCP 请求的可选 HTTP 参数。
type RequestOptions struct {
	Timeout             *float64                  `json:"timeout,omitempty"`
	VerifySsl           *bool                     `json:"verifySsl,omitempty"`
	CABundlePath        any                       `json:"caBundlePath,omitempty"` // string | []string
	Proxy               *string                   `json:"proxy,omitempty"`
	Headers             map[string]string         `json:"headers,omitempty"`
	ExtraBodyProperties map[string]any            `json:"extraBodyProperties,omitempty"`
	NoProxy             []string                  `json:"noProxy,omitempty"`
	ClientCertificate   *ClientCertificateOptions `json:"clientCertificate,omitempty"`
}

// ClientCertificateOptionsSchema 对应 TS 的 clientCertificateOptionsSchema。
var ClientCertificateOptionsSchema = Schema{
	"cert":       Str(),
	"key":        Str(),
	"passphrase": Str().Opt(),
}

// RequestOptionsSchema 对应 TS 的 requestOptionsSchema（models.ts）。
var RequestOptionsSchema = Schema{
	"timeout":             Num().Opt(),
	"verifySsl":           Bool().Opt(),
	"caBundlePath":        StrOrStrArr().Opt(),
	"proxy":               Str().Opt(),
	"headers":             Record(Str()).Opt(),
	"extraBodyProperties": Record(Any()).Opt(),
	"noProxy":             Arr(Str()).Opt(),
	"clientCertificate":   Obj(ClientCertificateOptionsSchema).Opt(),
}

// CompletionOptionsSchema 对应 TS 的 completionOptionsSchema（models.ts）。
var CompletionOptionsSchema = Schema{
	"contextLength":         Num().Opt(),
	"maxTokens":             Num().Opt(),
	"temperature":           Num().Opt(),
	"topP":                  Num().Opt(),
	"topK":                  Num().Opt(),
	"minP":                  Num().Opt(),
	"presencePenalty":       Num().Opt(),
	"frequencyPenalty":      Num().Opt(),
	"stop":                  Arr(Str()).Opt(),
	"n":                     Num().Opt(),
	"reasoning":             Bool().Opt(),
	"reasoningBudgetTokens": Num().Opt(),
	// 任意非空字符串：供应商的 effort 级别会变，不在这里枚举。
	"reasoningEffort": TrimNonEmpty().Opt(),
	"responseFormat": Union(
		Enum("json"),
		Record(Any()),
	).Opt(),
	"contextManagement": Bool().Opt(),
	"openaiRequestOptions": Obj(Schema{
		"store":          Bool().Opt(),
		"promptCacheKey": Str().Opt(),
		"serviceTier":    Enum("auto", "default", "flex", "scale", "priority").Opt(),
	}).Opt(),
	"promptCaching": Bool().Opt(),
	"stream":        Bool().Opt(),
	"keepAlive":     Num().Opt(),
}

// DataDestination 对应 dataSchema 解析出的 data 块。
type DataDestination struct {
	Name           string          `json:"name"`
	Destination    string          `json:"destination"`
	Schema         string          `json:"schema"`
	Level          *string         `json:"level,omitempty"`
	Events         []string        `json:"events,omitempty"`
	RequestOptions *RequestOptions `json:"requestOptions,omitempty"`
	APIKey         *string         `json:"apiKey,omitempty"`
}

// DataLogLevel 是 data 配置的日志级别："all" | "noCode"。
type DataLogLevel = string

// DevEventName 是 dev-data 事件名。
type DevEventName = string

// devDataSchemaLevel 对应 dataLevel = z.union([z.literal("all"), z.literal("noCode")])。
var devDataSchemaLevel = Enum("all", "noCode")

// DataSchema 对应 TS 的 dataSchema（data 配置块）。
var DataSchema = Schema{
	"name":           Str(),
	"destination":    Str(),
	"schema":         SemVer("Version must follow semver format, e.g. 0.2.0"),
	"level":          devDataSchemaLevel.Opt(),
	"events":         Arr(Str()).Opt(),
	"requestOptions": Obj(RequestOptionsSchema).Opt(),
	"apiKey":         Str().Opt(),
}

// ParseDataSchema 校验 data 块并解码为 DataDestination。
func ParseDataSchema(input map[string]any) (DataDestination, error) {
	parsed, err := DataSchema.Parse(input)
	if err != nil {
		return DataDestination{}, err
	}
	var out DataDestination
	if err := Decode(parsed, &out); err != nil {
		return DataDestination{}, err
	}
	return out, nil
}

// DevDataLogEvent 对应 TS 的判别联合：事件名 + 事件体。
type DevDataLogEvent struct {
	Name string
	Data map[string]any
}

// 事件名常量，与 TS devEventAllVersionDataSchemas 的键一致。
const (
	DevEventAutocomplete        DevEventName = "autocomplete"
	DevEventQuickEdit           DevEventName = "quickEdit"
	DevEventChatFeedback        DevEventName = "chatFeedback"
	DevEventTokensGenerated     DevEventName = "tokensGenerated"
	DevEventChatInteraction     DevEventName = "chatInteraction"
	DevEventEditInteraction     DevEventName = "editInteraction"
	DevEventEditOutcome         DevEventName = "editOutcome"
	DevEventNextEditOutcome     DevEventName = "nextEditOutcome"
	DevEventNextEditWithHistory DevEventName = "nextEditWithHistory"
	DevEventToolUsage           DevEventName = "toolUsage"
)

// AllDevEventNames 对应 TS 的 allDevEventNames（对象键顺序保持定义顺序）。
var AllDevEventNames = []DevEventName{
	DevEventAutocomplete,
	DevEventQuickEdit,
	DevEventChatFeedback,
	DevEventTokensGenerated,
	DevEventChatInteraction,
	DevEventEditInteraction,
	DevEventEditOutcome,
	DevEventNextEditOutcome,
	DevEventNextEditWithHistory,
	DevEventToolUsage,
}

// VersionedEventSchemas 是某个日志版本下 all/noCode 两套按事件名索引的 schema。
type VersionedEventSchemas struct {
	All    map[string]Schema
	NoCode map[string]Schema
}

// Decode 把校验后的 map/切片经 JSON 往返解码进 Go 结构体（字段名对齐 JSON tag）。
func Decode[T any](value any, target *T) error {
	payload, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return json.Unmarshal(payload, target)
}
