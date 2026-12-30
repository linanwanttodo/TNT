// 本地 dev-data 事件 schema 的基础字段定义，以及本子批次共用的小型 schema 校验器。
//
// 这里的 Schema/Field 是 zod 子集的最小 Go 实现（object/extend/pick/omit/partial/
// union/array/record/enum/格式校验），因为 Go 侧没有 zod，其余 schema 文件都用它
// 描述校验规则并复用 Parse/SafeParse。放在 data 包是因为事件子包与 mcp/schemas
// 都要引用它，而 Go 不允许包循环依赖。
//
// 来源：packages/config-yaml/src/schemas/data/base.ts
package data

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"strings"
)

// Kind 枚举对齐 zod 里这里用到的构造器。
type Kind int

const (
	KindString Kind = iota
	KindNumber
	KindBool
	KindAny
	KindObject
	KindArray
	KindRecord
	KindUnion
	KindStringOrStringArray
	KindStringOrNumber
	KindStringNumberBool
	KindTuple
)

// Field 是单个字段（或顶层 union 变体）的校验描述。
type Field struct {
	Kind     Kind
	Optional bool
	// Fields 用于 KindObject；Elem 用于 KindArray/KindRecord；Variants 用于 union。
	Fields   Schema
	Elem     *Field
	Variants []Field
	// Enum 非空时取值必须命中其一（z.enum 或字面量联合）。
	Enum []string
	// Format 是字符串/数字的附加约束：datetime、uuid、semver、trimNonEmpty、positive。
	Format string
	// Message 覆盖 Format 校验失败时的报错文案（对应 zod 的 custom message）。
	Message string
	// AllowNull 对应 zod 的 .nullable()：nil 值直接通过并保留 nil。
	AllowNull bool
	// Tuple 用于 KindTuple（zod 的 z.tuple）。
	Tuple []Field
	// ParseFn 非空时完全接管解析（用于无法用声明式描述的交叉/条件 schema）。
	ParseFn func(value any) (any, error)
}

// Schema 是 object 字段集合；方法语义对齐 zod 的 object schema。
type Schema map[string]Field

// ParseObject 按字段集合校验输入对象，未知键被丢弃，输出只含已校验的键（zod 默认行为）。
func ParseObject(fields Schema, input map[string]any) (map[string]any, error) {
	out := make(map[string]any, len(fields))
	for key, field := range fields {
		raw, present := input[key]
		if !present {
			if !field.Optional {
				return nil, fmt.Errorf("missing required field %q", key)
			}
			continue
		}
		value, err := field.Parse(raw)
		if err != nil {
			return nil, fmt.Errorf("field %q: %w", key, err)
		}
		out[key] = value
	}
	return out, nil
}

// Parse 校验整个对象 schema；输入为 nil 时按空对象处理。
func (s Schema) Parse(input map[string]any) (map[string]any, error) {
	return ParseObject(s, input)
}

// SafeParse 是不抛错的 Parse，返回 (data, true) 或 (nil, false)。
func (s Schema) SafeParse(input map[string]any) (map[string]any, bool) {
	out, err := ParseObject(s, input)
	if err != nil {
		return nil, false
	}
	return out, true
}

// Extend 返回合并后的新 schema，同名字段由 other 覆盖（z.object.extend）。
func (s Schema) Extend(other Schema) Schema {
	out := make(Schema, len(s)+len(other))
	for k, v := range s {
		out[k] = v
	}
	for k, v := range other {
		out[k] = v
	}
	return out
}

// Pick 只保留指定字段（z.object.pick）；不存在的键被忽略。
func (s Schema) Pick(keys ...string) Schema {
	out := make(Schema, len(keys))
	for _, key := range keys {
		if field, ok := s[key]; ok {
			out[key] = field
		}
	}
	return out
}

// Omit 去掉指定字段（z.object.omit）。
func (s Schema) Omit(keys ...string) Schema {
	dropped := make(map[string]struct{}, len(keys))
	for _, key := range keys {
		dropped[key] = struct{}{}
	}
	out := make(Schema, len(s))
	for key, field := range s {
		if _, ok := dropped[key]; !ok {
			out[key] = field
		}
	}
	return out
}

// Partial 把全部字段标记为可选（z.object.partial）。
func (s Schema) Partial() Schema {
	out := make(Schema, len(s))
	for key, field := range s {
		field.Optional = true
		out[key] = field
	}
	return out
}

// Has 报告字段是否存在（对应 TS 里 `"name" in schema.shape`）。
func (s Schema) Has(key string) bool {
	_, ok := s[key]
	return ok
}

// AsField 把对象 schema 包装成 Field。
func (s Schema) AsField() Field {
	return Field{Kind: KindObject, Fields: s}
}

// Opt 返回可选版本。
func (f Field) Opt() Field {
	f.Optional = true
	return f
}

// Nullable 返回允许 null 的版本（zod 的 .nullable()）。
func (f Field) Nullable() Field {
	f.AllowNull = true
	return f
}

// Custom 用自定义解析函数构造 Field。
func Custom(fn func(value any) (any, error)) Field {
	return Field{ParseFn: fn}
}

// Tuple 构造定长元组（zod 的 z.tuple）。
func Tuple(elems ...Field) Field {
	return Field{Kind: KindTuple, Tuple: elems}
}

// 构造器：使用 .Opt() 标记可选，对齐 zod 的 .optional()。
func Str() Field              { return Field{Kind: KindString} }
func Num() Field              { return Field{Kind: KindNumber} }
func Bool() Field             { return Field{Kind: KindBool} }
func Any() Field              { return Field{Kind: KindAny} }
func Obj(s Schema) Field      { return Field{Kind: KindObject, Fields: s} }
func Arr(elem Field) Field    { return Field{Kind: KindArray, Elem: &elem} }
func Record(elem Field) Field { return Field{Kind: KindRecord, Elem: &elem} }
func Union(variants ...Field) Field {
	return Field{Kind: KindUnion, Variants: variants}
}
func Enum(values ...string) Field {
	return Field{Kind: KindString, Enum: values}
}
func StrOrStrArr() Field { return Field{Kind: KindStringOrStringArray} }
func StrOrNum() Field    { return Field{Kind: KindStringOrNumber} }
func StrNumBool() Field  { return Field{Kind: KindStringNumberBool} }
func TrimNonEmpty() Field {
	return Field{Kind: KindString, Format: "trimNonEmpty"}
}
func DateTime() Field { return Field{Kind: KindString, Format: "datetime"} }
func UUID() Field     { return Field{Kind: KindString, Format: "uuid"} }
func SemVer(message string) Field {
	return Field{Kind: KindString, Format: "semver", Message: message}
}
func PositiveNum() Field {
	return Field{Kind: KindNumber, Format: "positive"}
}

var (
	isoDatetimeRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})$`)
	uuidRe        = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	// 与 TS data/index.ts 的 semverRegex 完全一致。
	semverRe = regexp.MustCompile(`^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(?:-((?:0|[1-9A-Za-z-][0-9A-Za-z-]*)(?:\.(?:0|[1-9A-Za-z-][0-9A-Za-z-]*))*))?(?:\+([0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*))?$`)
)

// Parse 递归校验单个值。返回值保持 zod 的输出形态：object→map[string]any、array→[]any。
func (f Field) Parse(value any) (any, error) {
	if f.ParseFn != nil {
		return f.ParseFn(value)
	}
	if value == nil {
		if f.AllowNull || f.Kind == KindAny {
			return nil, nil
		}
		return nil, errors.New("expected non-null value")
	}
	switch f.Kind {
	case KindString:
		s, ok := value.(string)
		if !ok {
			return nil, fmt.Errorf("expected string, got %T", value)
		}
		switch f.Format {
		case "trimNonEmpty":
			s = strings.TrimSpace(s)
			if s == "" {
				return nil, errors.New("string must contain at least 1 character")
			}
		case "datetime":
			if !isoDatetimeRe.MatchString(s) {
				return nil, errors.New("invalid datetime")
			}
		case "uuid":
			if !uuidRe.MatchString(s) {
				return nil, errors.New("invalid uuid")
			}
		case "semver":
			if !semverRe.MatchString(s) {
				if f.Message != "" {
					return nil, errors.New(f.Message)
				}
				return nil, errors.New("invalid semver")
			}
		}
		if len(f.Enum) > 0 {
			matched := false
			for _, allowed := range f.Enum {
				if s == allowed {
					matched = true
					break
				}
			}
			if !matched {
				return nil, fmt.Errorf("invalid enum value %q", s)
			}
		}
		return s, nil

	case KindNumber:
		n, ok := toFloat(value)
		if !ok {
			return nil, fmt.Errorf("expected number, got %T", value)
		}
		if f.Format == "positive" && n <= 0 {
			return nil, errors.New("number must be greater than 0")
		}
		return n, nil

	case KindBool:
		b, ok := value.(bool)
		if !ok {
			return nil, fmt.Errorf("expected boolean, got %T", value)
		}
		return b, nil

	case KindAny:
		return value, nil

	case KindObject:
		m, ok := toAnyMap(value)
		if !ok {
			return nil, fmt.Errorf("expected object, got %T", value)
		}
		return ParseObject(f.Fields, m)

	case KindArray:
		list, ok := toAnySlice(value)
		if !ok {
			return nil, fmt.Errorf("expected array, got %T", value)
		}
		out := make([]any, len(list))
		for i, item := range list {
			parsed, err := f.Elem.Parse(item)
			if err != nil {
				return nil, fmt.Errorf("item %d: %w", i, err)
			}
			out[i] = parsed
		}
		return out, nil

	case KindRecord:
		m, ok := toAnyMap(value)
		if !ok {
			return nil, fmt.Errorf("expected record, got %T", value)
		}
		out := make(map[string]any, len(m))
		for key, item := range m {
			parsed, err := f.Elem.Parse(item)
			if err != nil {
				return nil, fmt.Errorf("key %q: %w", key, err)
			}
			out[key] = parsed
		}
		return out, nil

	case KindUnion:
		var lastErr error
		for _, variant := range f.Variants {
			parsed, err := variant.Parse(value)
			if err == nil {
				return parsed, nil
			}
			lastErr = err
		}
		if lastErr == nil {
			lastErr = errors.New("no union variant matched")
		}
		return nil, lastErr

	case KindStringOrStringArray:
		if s, ok := value.(string); ok {
			return s, nil
		}
		if list, ok := toAnySlice(value); ok {
			out := make([]any, len(list))
			for i, item := range list {
				s, ok := item.(string)
				if !ok {
					return nil, fmt.Errorf("expected string array item, got %T", item)
				}
				out[i] = s
			}
			return out, nil
		}
		return nil, fmt.Errorf("expected string or string array, got %T", value)

	case KindStringOrNumber:
		if s, ok := value.(string); ok {
			return s, nil
		}
		if n, ok := toFloat(value); ok {
			return n, nil
		}
		return nil, fmt.Errorf("expected string or number, got %T", value)

	case KindTuple:
		list, ok := toAnySlice(value)
		if !ok {
			return nil, fmt.Errorf("expected tuple, got %T", value)
		}
		if len(list) != len(f.Tuple) {
			return nil, fmt.Errorf("expected tuple of length %d, got %d", len(f.Tuple), len(list))
		}
		out := make([]any, len(list))
		for i, item := range list {
			parsed, err := f.Tuple[i].Parse(item)
			if err != nil {
				return nil, fmt.Errorf("tuple item %d: %w", i, err)
			}
			out[i] = parsed
		}
		return out, nil

	case KindStringNumberBool:
		switch v := value.(type) {
		case string:
			return v, nil
		case bool:
			return v, nil
		default:
			if n, ok := toFloat(value); ok {
				return n, nil
			}
			return nil, fmt.Errorf("expected string, number or boolean, got %T", value)
		}
	}
	return nil, fmt.Errorf("unsupported field kind %d", f.Kind)
}

// BaseDevDataAllSchema 是所有 dev-data 事件共有的基础字段。
var BaseDevDataAllSchema = Schema{
	"eventName":         Str(),
	"schema":            Str(),
	"timestamp":         DateTime(),
	"userId":            Str(),
	"userAgent":         Str(),
	"selectedProfileId": Str(),
}

func toFloat(value any) (float64, bool) {
	switch v := value.(type) {
	case float64:
		return v, true
	case float32:
		return float64(v), true
	case int:
		return float64(v), true
	case int8:
		return float64(v), true
	case int16:
		return float64(v), true
	case int32:
		return float64(v), true
	case int64:
		return float64(v), true
	case uint:
		return float64(v), true
	case uint8:
		return float64(v), true
	case uint16:
		return float64(v), true
	case uint32:
		return float64(v), true
	case uint64:
		return float64(v), true
	case json.Number:
		f, err := v.Float64()
		return f, err == nil
	}
	return 0, false
}

func toAnyMap(value any) (map[string]any, bool) {
	switch v := value.(type) {
	case map[string]any:
		return v, true
	case map[string]string:
		out := make(map[string]any, len(v))
		for k, item := range v {
			out[k] = item
		}
		return out, true
	case map[any]any:
		out := make(map[string]any, len(v))
		for k, item := range v {
			key, ok := k.(string)
			if !ok {
				return nil, false
			}
			out[key] = item
		}
		return out, true
	}
	if value == nil {
		return nil, false
	}
	rv := reflect.ValueOf(value)
	if rv.Kind() != reflect.Map || rv.Type().Key().Kind() != reflect.String {
		return nil, false
	}
	out := make(map[string]any, rv.Len())
	iter := rv.MapRange()
	for iter.Next() {
		out[iter.Key().String()] = iter.Value().Interface()
	}
	return out, true
}

func toAnySlice(value any) ([]any, bool) {
	if value == nil {
		return nil, false
	}
	if list, ok := value.([]any); ok {
		return list, true
	}
	rv := reflect.ValueOf(value)
	if rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array {
		return nil, false
	}
	// []byte 不是 zod 的数组值，避免误当字符串数组。
	if rv.Type().Elem().Kind() == reflect.Uint8 {
		return nil, false
	}
	out := make([]any, rv.Len())
	for i := 0; i < rv.Len(); i++ {
		out[i] = rv.Index(i).Interface()
	}
	return out, true
}
