// 工具输入修复：纠正模型在参数“结构上写错、语义上正确”的形状问题（数字写成字符串、
// 该给数组的给成单值、来自其它工具 schema 的已知别名）。未知的近义键仍留给校验器点名，
// 避免静默猜测写错字段。
//
// 来源：core/tools/inputRepair.ts
package tools

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// RepairNote 记录一条修复说明。
type RepairNote struct {
	Key  string
	Rule string
	Fix  string
}

// RepairedInput 是修复后的输入与修复说明。
type RepairedInput struct {
	Input   map[string]any
	Repairs []RepairNote
}

type fieldRepairKind int

const (
	repairKeep fieldRepairKind = iota
	repairDrop
	repairSet
)

type fieldRepair struct {
	kind  fieldRepairKind
	value any
	rule  string
	fix   string
}

var (
	pathLikeKeyPattern  = regexp.MustCompile(`(?i)path|file|dir`)
	markdownLinkPattern = regexp.MustCompile(`^\[[^\]]*\]\(([^)]+)\)$`)
	scalarTypes         = map[string]bool{
		"string":  true,
		"number":  true,
		"integer": true,
		"boolean": true,
		"object":  true,
	}
)

// knownKeyAliases 保持 TS 对象字面量的顺序，保证规范化顺序一致。
type knownKeyAlias struct {
	canonical string
	aliases   []string
}

var knownKeyAliases = []knownKeyAlias{
	{"filepath", []string{"file_path", "filePath", "path", "file", "filename", "file_name"}},
	{"file_path", []string{"filepath", "filePath", "path", "file", "filename", "file_name"}},
	{"dirpath", []string{"dir_path", "dirPath", "directory", "directory_path", "dir"}},
	{"start_line", []string{"startLine", "lineStart", "start_line_number", "from_line"}},
	{"end_line", []string{"endLine", "lineEnd", "end_line_number", "to_line"}},
	{"old_string", []string{"oldString", "oldText", "old_str"}},
	{"new_string", []string{"newString", "newText", "new_str"}},
	{"replace_all", []string{"replaceAll"}},
	{"file_pattern", []string{"filePattern", "glob", "include"}},
	{"head_limit", []string{"headLimit", "max_results", "maxResults"}},
	{"content", []string{"contents", "file_content", "fileContent"}},
	{"contents", []string{"content"}},
	{"path", []string{"file_path", "filePath", "filepath"}},
	{"line", []string{"line_number", "lineNumber"}},
	{"character", []string{"column", "col", "column_number"}},
}

func setRepair(value any, rule, fix string) fieldRepair {
	return fieldRepair{kind: repairSet, value: value, rule: rule, fix: fix}
}

func dropRepair(rule, fix string) fieldRepair {
	return fieldRepair{kind: repairDrop, rule: rule, fix: fix}
}

func coerceNumber(value any, expected string) fieldRepair {
	text, ok := value.(string)
	if !ok || strings.TrimSpace(text) == "" {
		return fieldRepair{kind: repairKeep}
	}
	parsed, err := strconv.ParseFloat(strings.TrimSpace(text), 64)
	if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) {
		return fieldRepair{kind: repairKeep}
	}
	if expected == "integer" && math.Trunc(parsed) != parsed {
		return fieldRepair{kind: repairKeep}
	}
	return setRepair(parsed, "coerceStringToNumber", "Converted a string to a number.")
}

func coerceBoolean(value any) fieldRepair {
	if number, ok := numericValue(value); ok && (number == 0 || number == 1) {
		return setRepair(number == 1, "coerceNumberToBoolean", "Converted 0 or 1 to a boolean.")
	}
	text, ok := value.(string)
	if !ok {
		return fieldRepair{kind: repairKeep}
	}
	normalized := strings.ToLower(strings.TrimSpace(text))
	switch normalized {
	case "true", "false", "1", "0":
		return setRepair(normalized == "true" || normalized == "1", "coerceStringToBoolean", "Converted a string to a boolean.")
	}
	return fieldRepair{kind: repairKeep}
}

// numericValue 判断值是否为 JS 意义上的 number。
func numericValue(value any) (float64, bool) {
	switch v := value.(type) {
	case float64:
		return v, true
	case float32:
		return float64(v), true
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	case json.Number:
		if parsed, err := v.Float64(); err == nil {
			return parsed, true
		}
	}
	return 0, false
}

func parseJSONValue(value any) (any, bool) {
	text, ok := value.(string)
	if !ok {
		return nil, false
	}
	trimmed := strings.TrimSpace(text)
	looksStructured := (strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]")) ||
		(strings.HasPrefix(trimmed, "{") && strings.HasSuffix(trimmed, "}"))
	if !looksStructured {
		return nil, false
	}
	var parsed any
	if err := json.Unmarshal([]byte(trimmed), &parsed); err != nil {
		return nil, false
	}
	return parsed, true
}

func repairArray(name string, schema ParameterSchema, value any, notes *[]RepairNote) fieldRepair {
	var items []any
	rule := ""
	if existing, ok := value.([]any); ok {
		items = existing
	} else {
		parsed, ok := parseJSONValue(value)
		if array, isArray := parsed.([]any); ok && isArray {
			items = array
			rule = "parseJsonStringifiedArray"
		} else {
			items = []any{value}
			rule = "wrapBareScalarAsArray"
		}
	}

	if schema.Items != nil && schema.Items.Type == "object" && len(schema.Items.Properties) > 0 {
		itemProperties := schema.Items.Properties
		repaired := make([]any, len(items))
		for index, item := range items {
			if object, ok := item.(map[string]any); ok {
				repaired[index] = repairObject(object, itemProperties, schema.Items.Required, fmt.Sprintf("%s[%d].", name, index), notes)
			} else {
				repaired[index] = item
			}
		}
		items = repaired
	}

	if rule == "" {
		// 数组本身无需修复，但元素可能需要；把修好的元素写回，避免给数组键一个假说明。
		if original, ok := value.([]any); ok {
			for index, item := range items {
				if index < len(original) {
					original[index] = item
				}
			}
		}
		return fieldRepair{kind: repairKeep}
	}
	fix := "Parsed a JSON string into an array."
	if rule == "wrapBareScalarAsArray" {
		fix = "Wrapped a single value in an array."
	}
	return setRepair(items, rule, fix)
}

func repairObjectValue(name string, value any, isRequired bool) fieldRepair {
	if object, ok := value.(map[string]any); ok && len(object) == 0 && !isRequired {
		return dropRepair("dropEmptyObjectPlaceholder", "Dropped an empty object placeholder.")
	}
	parsed, ok := parseJSONValue(value)
	if parsed != nil && ok {
		if _, isObject := parsed.(map[string]any); isObject {
			return setRepair(parsed, "parseJsonStringifiedObject", "Parsed a JSON string into an object.")
		}
	}
	return fieldRepair{kind: repairKeep}
}

func repairString(name string, value any) fieldRepair {
	switch v := value.(type) {
	case float64, float32, int, int64:
		return setRepair(scalarToString(v), "coerceScalarToString", "Converted a number or boolean to text.")
	case bool:
		return setRepair(scalarToString(v), "coerceScalarToString", "Converted a number or boolean to text.")
	case map[string]any:
		if !pathLikeKeyPattern.MatchString(name) {
			if encoded, err := json.Marshal(v); err == nil {
				return setRepair(string(encoded), "stringifyObjectForString", "Serialized an object sent for a text field.")
			}
		}
		return fieldRepair{kind: repairKeep}
	}
	text, ok := value.(string)
	if !ok || !pathLikeKeyPattern.MatchString(name) {
		return fieldRepair{kind: repairKeep}
	}
	match := markdownLinkPattern.FindStringSubmatch(strings.TrimSpace(text))
	if match != nil {
		return setRepair(match[1], "stripMarkdownLinkFromPath", "Unwrapped a markdown link in a path field.")
	}
	return fieldRepair{kind: repairKeep}
}

// scalarToString 近似 JS 的 String(number/boolean)：整数值的浮点不带 ".0"。
func scalarToString(value any) string {
	switch v := value.(type) {
	case bool:
		if v {
			return "true"
		}
		return "false"
	case float64:
		if math.Trunc(v) == v && !math.IsInf(v, 0) {
			return strconv.FormatInt(int64(v), 10)
		}
		return strconv.FormatFloat(v, 'g', -1, 64)
	case float32:
		return scalarToString(float64(v))
	case int:
		return strconv.Itoa(v)
	case int64:
		return strconv.FormatInt(v, 10)
	}
	return fmt.Sprint(value)
}

func repairField(name string, schema ParameterSchema, value any, isRequired bool, notes *[]RepairNote) fieldRepair {
	if array, ok := value.([]any); ok && len(array) == 1 && scalarTypes[schema.Type] {
		inner := repairField(name, schema, array[0], isRequired, &[]RepairNote{})
		if inner.kind == repairDrop {
			return inner
		}
		unwrapped := array[0]
		if inner.kind == repairSet {
			unwrapped = inner.value
		}
		return setRepair(unwrapped, "unwrapSingleElementArray", "Unwrapped a one-item array into a single value.")
	}
	switch schema.Type {
	case "number", "integer":
		return coerceNumber(value, schema.Type)
	case "boolean":
		return coerceBoolean(value)
	case "array":
		return repairArray(name, schema, value, notes)
	case "object":
		return repairObjectValue(name, value, isRequired)
	case "string":
		return repairString(name, value)
	}
	return fieldRepair{kind: repairKeep}
}

// squashedKey 把键名压缩为小写字母数字，用于忽略大小写/分隔符的匹配。
func squashedKey(key string) string {
	var builder strings.Builder
	for _, r := range strings.ToLower(key) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			builder.WriteRune(r)
		}
	}
	return builder.String()
}

// sortedKeys 返回排好序的键，保证 Go map 迭代下的修复顺序稳定（JS 依赖插入顺序）。
func sortedKeys(source map[string]any) []string {
	keys := make([]string, 0, len(source))
	for key := range source {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func sortedPropertyKeys(properties map[string]ParameterSchema) []string {
	keys := make([]string, 0, len(properties))
	for key := range properties {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func normalizeKeyCasing(input map[string]any, properties map[string]ParameterSchema, prefix string, notes *[]RepairNote) map[string]any {
	canonicalBySquashed := make(map[string]string, len(properties))
	for _, property := range sortedPropertyKeys(properties) {
		canonicalBySquashed[squashedKey(property)] = property
	}
	working := copyAnyMap(input)
	for _, key := range sortedKeys(working) {
		if _, ok := properties[key]; ok {
			continue
		}
		canonical, ok := canonicalBySquashed[squashedKey(key)]
		if !ok {
			continue
		}
		if _, exists := working[canonical]; exists {
			continue
		}
		working[canonical] = working[key]
		delete(working, key)
		*notes = append(*notes, RepairNote{
			Key:  prefix + key,
			Rule: "normalizeKeyCasing",
			Fix:  fmt.Sprintf("Renamed `%s` to `%s`.", key, canonical),
		})
	}
	return working
}

func normalizeKeys(input map[string]any, properties map[string]ParameterSchema, prefix string, notes *[]RepairNote) map[string]any {
	working := copyAnyMap(input)
	for _, key := range sortedKeys(working) {
		if !strings.HasSuffix(key, "?") {
			continue
		}
		base := key[:len(key)-1]
		_, baseInProperties := properties[base]
		_, baseExists := working[base]
		if baseInProperties && !baseExists {
			working[base] = working[key]
			delete(working, key)
			*notes = append(*notes, RepairNote{
				Key:  prefix + key,
				Rule: "stripOptionalMarkerFromKey",
				Fix:  fmt.Sprintf("Renamed `%s` to `%s`.", key, base),
			})
		}
	}
	return working
}

func numberOrUndefined(value any) (float64, bool) {
	if number, ok := numericValue(value); ok && !math.IsNaN(number) && !math.IsInf(number, 0) {
		return number, true
	}
	if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
		parsed, err := strconv.ParseFloat(strings.TrimSpace(text), 64)
		if err == nil && !math.IsNaN(parsed) && !math.IsInf(parsed, 0) {
			return parsed, true
		}
	}
	return 0, false
}

func convertReadRangeAliases(input map[string]any, properties map[string]ParameterSchema, prefix string, notes *[]RepairNote) map[string]any {
	_, hasStartLine := properties["start_line"]
	_, hasEndLine := properties["end_line"]
	_, hasOffsetProperty := properties["offset"]
	_, hasLimitProperty := properties["limit"]
	_, hasOffsetInput := input["offset"]
	_, hasLimitInput := input["limit"]
	if !hasStartLine || !hasEndLine || hasOffsetProperty || hasLimitProperty || (!hasOffsetInput && !hasLimitInput) {
		return input
	}

	working := copyAnyMap(input)
	_, explicitStart := working["start_line"]
	_, explicitEnd := working["end_line"]
	explicitRange := explicitStart || explicitEnd
	offset, hasOffset := numberOrUndefined(working["offset"])
	limit, hasLimit := numberOrUndefined(working["limit"])
	delete(working, "offset")
	delete(working, "limit")

	if hasOffset || hasLimit {
		start := 1.0
		if hasOffset {
			start = math.Max(1, math.Floor(offset))
		}
		count := 2000.0
		if hasLimit {
			count = math.Max(1, math.Floor(limit))
		}
		if !explicitRange {
			working["start_line"] = start
		}
		if _, hasEnd := working["end_line"]; !hasEnd {
			from := start
			if parsed, ok := numberOrUndefined(working["start_line"]); ok {
				from = parsed
			}
			working["end_line"] = math.Floor(from) + count - 1
		}
	}
	fix := "Converted offset and limit to start_line and end_line."
	if explicitRange {
		fix = "Dropped duplicate offset and limit aliases."
	}
	*notes = append(*notes, RepairNote{
		Key:  prefix + "offset",
		Rule: "convertOffsetLimitToLineRange",
		Fix:  fix,
	})
	return working
}

func canonicalizeKnownAliases(input map[string]any, properties map[string]ParameterSchema, prefix string, notes *[]RepairNote) map[string]any {
	working := copyAnyMap(input)
	for _, entry := range knownKeyAliases {
		canonical := entry.canonical
		if _, ok := properties[canonical]; !ok {
			continue
		}
		matches := make([]string, 0, len(entry.aliases))
		for _, alias := range entry.aliases {
			if _, inWorking := working[alias]; !inWorking {
				continue
			}
			if _, inProperties := properties[alias]; inProperties {
				continue
			}
			matches = append(matches, alias)
		}
		if len(matches) == 0 {
			continue
		}
		if _, hasCanonical := working[canonical]; hasCanonical {
			for _, alias := range matches {
				delete(working, alias)
			}
			*notes = append(*notes, RepairNote{
				Key:  prefix + matches[0],
				Rule: "dropDuplicateKnownAlias",
				Fix:  fmt.Sprintf("Dropped duplicate alias for `%s`.", canonical),
			})
			continue
		}
		if len(matches) != 1 {
			continue
		}
		alias := matches[0]
		working[canonical] = working[alias]
		delete(working, alias)
		*notes = append(*notes, RepairNote{
			Key:  prefix + alias,
			Rule: "canonicalizeKnownAlias",
			Fix:  fmt.Sprintf("Renamed `%s` to `%s`.", alias, canonical),
		})
	}
	return working
}

func repairObject(input map[string]any, properties map[string]ParameterSchema, required []string, prefix string, notes *[]RepairNote) map[string]any {
	working := normalizeKeys(input, properties, prefix, notes)
	working = canonicalizeKnownAliases(working, properties, prefix, notes)
	working = normalizeKeyCasing(working, properties, prefix, notes)
	working = convertReadRangeAliases(working, properties, prefix, notes)

	requiredSet := make(map[string]bool, len(required))
	for _, name := range required {
		requiredSet[name] = true
	}

	for _, name := range sortedPropertyKeys(properties) {
		schema := properties[name]
		value, exists := working[name]
		if !exists {
			continue
		}
		key := prefix + name

		if value == nil {
			delete(working, name)
			*notes = append(*notes, RepairNote{
				Key:  key,
				Rule: "dropNullOrUndefinedField",
				Fix:  fmt.Sprintf("Dropped `%s`, which was empty.", key),
			})
			continue
		}

		repair := repairField(name, schema, value, requiredSet[name], notes)
		switch repair.kind {
		case repairDrop:
			delete(working, name)
		case repairSet:
			working[name] = repair.value
		}
		if repair.kind != repairKeep {
			*notes = append(*notes, RepairNote{Key: key, Rule: repair.rule, Fix: repair.fix})
		}
	}

	return working
}

func copyAnyMap(input map[string]any) map[string]any {
	working := make(map[string]any, len(input))
	for key, value := range input {
		working[key] = value
	}
	return working
}

// RepairToolInput 修复模型传给工具的输入并返回修复说明。
func RepairToolInput(input map[string]any, schema ToolParametersSchema) RepairedInput {
	notes := []RepairNote{}
	properties := schema.Properties
	if properties == nil {
		properties = map[string]ParameterSchema{}
	}
	repaired := repairObject(input, properties, schema.Required, "", &notes)
	return RepairedInput{Input: repaired, Repairs: notes}
}
