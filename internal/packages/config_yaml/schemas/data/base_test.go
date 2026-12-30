// base schema 引擎的补充测试：校验器 go 移植新增逻辑（必填/可选、pick/omit/partial、union、格式校验）。
//
// 来源：packages/config-yaml/src/schemas/data/base.ts
package data

import (
	"strings"
	"testing"
)

func TestSchemaEngineBasics(t *testing.T) {
	schema := Schema{
		"name":     Str(),
		"optional": Num().Opt(),
		"flag":     Bool().Opt(),
		"when":     DateTime().Opt(),
		"id":       UUID().Opt(),
		"version":  SemVer("Version must follow semver format, e.g. 0.2.0").Opt(),
		"tag":      Enum("a", "b").Opt(),
		"list":     Arr(Str()).Opt(),
		"map":      Record(Num()).Opt(),
		"pick":     Union(Enum("x"), Record(Any())).Opt(),
		"any":      Any().Opt(),
		"nothing":  Str().Nullable().Opt(),
	}

	// 必填缺失报错；未知字段被丢弃。
	if _, err := schema.Parse(map[string]any{"optional": 1}); err == nil {
		t.Fatal("missing required field should fail")
	}
	parsed, err := schema.Parse(map[string]any{
		"name":    "ok",
		"when":    "2026-01-02T03:04:05.000Z",
		"id":      "123e4567-e89b-12d3-a456-426614174000",
		"version": "0.2.0",
		"tag":     "a",
		"list":    []any{"x", "y"},
		"map":     map[string]any{"k": 2},
		"pick":    map[string]any{"z": true},
		"any":     map[string]any{"free": 1},
		"nothing": nil,
		"unknown": "dropped",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, ok := parsed["unknown"]; ok {
		t.Fatal("unknown key should be stripped")
	}
	if _, ok := parsed["optional"]; ok {
		t.Fatal("absent optional key should be omitted")
	}

	// 格式与枚举校验失败。
	badCases := map[string]any{
		"when":    "not-a-date",
		"id":      "not-a-uuid",
		"version": "1.2",
		"tag":     "c",
	}
	for key, value := range badCases {
		input := map[string]any{"name": "ok", key: value}
		if _, err := schema.Parse(input); err == nil {
			t.Fatalf("expected %s=%v to fail", key, value)
		}
	}
	if _, err := schema.Parse(map[string]any{"name": "ok", "version": "1.2"}); err == nil ||
		!strings.Contains(err.Error(), "Version must follow semver format") {
		t.Fatalf("semver message mismatch: %v", err)
	}

	// pick/omit/partial/extend。
	picked := schema.Pick("name", "optional")
	if !picked.Has("name") || picked.Has("tag") {
		t.Fatal("pick mismatch")
	}
	omitted := schema.Omit("name")
	if omitted.Has("name") || !omitted.Has("id") {
		t.Fatal("omit mismatch")
	}
	partial := schema.Partial()
	if _, err := partial.Parse(map[string]any{}); err != nil {
		t.Fatalf("partial should allow empty object: %v", err)
	}
	extended := schema.Extend(Schema{"name": Num()})
	if _, err := extended.Parse(map[string]any{"name": "string"}); err == nil {
		t.Fatal("extend should override name to number")
	}
}

func TestDataSchemaValidation(t *testing.T) {
	if _, err := DataSchema.Parse(map[string]any{
		"name":        "remote",
		"destination": "https://example.com",
		"schema":      "0.2.0",
		"level":       "all",
	}); err != nil {
		t.Fatalf("valid data block rejected: %v", err)
	}
	if _, err := DataSchema.Parse(map[string]any{
		"name":        "remote",
		"destination": "https://example.com",
		"schema":      "1.0",
	}); err == nil {
		t.Fatal("invalid semver should fail")
	}
	dest, err := ParseDataSchema(map[string]any{
		"name":        "remote",
		"destination": "https://example.com",
		"schema":      "0.2.0",
		"events":      []any{"autocomplete"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if dest.Name != "remote" || len(dest.Events) != 1 || dest.Events[0] != "autocomplete" {
		t.Fatalf("dest=%+v", dest)
	}
}
