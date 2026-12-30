// --output-schema 校验器与加载器的测试。
//
// 来源：extensions/cli/src/commands/outputSchema.test.ts
package commands

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func objectSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"name":  map[string]any{"type": "string"},
			"count": map[string]any{"type": "integer"},
		},
		"required":             []any{"name"},
		"additionalProperties": false,
	}
}

func TestValidateAgainstSchema(t *testing.T) {
	schema := objectSchema()

	t.Run("accepts a conforming document", func(t *testing.T) {
		if got := ValidateAgainstSchema(`{"name": "ok", "count": 2}`, schema); len(got) != 0 {
			t.Errorf("errors = %v, want none", got)
		}
	})

	t.Run("reports a missing required property with its path", func(t *testing.T) {
		got := ValidateAgainstSchema(`{"count": 2}`, schema)
		want := []string{`$: missing required property "name"`}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("errors = %v, want %v", got, want)
		}
	})

	t.Run("names the expected and actual type", func(t *testing.T) {
		got := ValidateAgainstSchema(`{"name": 42}`, schema)
		want := []string{"$.name: expected string, got number"}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("errors = %v, want %v", got, want)
		}
	})

	t.Run("refuses an unspecified property when additionalProperties is false", func(t *testing.T) {
		got := ValidateAgainstSchema(`{"name": "ok", "extra": 1}`, schema)
		want := []string{`$: unexpected property "extra"`}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("errors = %v, want %v", got, want)
		}
	})

	t.Run("validates array items with their index in the path", func(t *testing.T) {
		arraySchema := map[string]any{"type": "array", "items": map[string]any{"type": "string"}}
		got := ValidateAgainstSchema(`["a", 3]`, arraySchema)
		want := []string{"$[1]: expected string, got number"}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("errors = %v, want %v", got, want)
		}
	})

	t.Run("distinguishes an integer from a number", func(t *testing.T) {
		intSchema := map[string]any{"type": "integer"}
		if got := ValidateAgainstSchema("1.5", intSchema); !reflect.DeepEqual(got, []string{"$: expected integer, got number"}) {
			t.Errorf("1.5 errors = %v", got)
		}
		if got := ValidateAgainstSchema("1", intSchema); len(got) != 0 {
			t.Errorf("1 errors = %v, want none", got)
		}
	})

	t.Run("accepts null only when the type list allows it", func(t *testing.T) {
		nullable := map[string]any{"type": []any{"string", "null"}}
		if got := ValidateAgainstSchema("null", nullable); len(got) != 0 {
			t.Errorf("null errors = %v, want none", got)
		}
		if got := ValidateAgainstSchema("5", nullable); !reflect.DeepEqual(got, []string{"$: expected string or null, got number"}) {
			t.Errorf("5 errors = %v", got)
		}
	})

	t.Run("enforces enum and const", func(t *testing.T) {
		if got := ValidateAgainstSchema(`"b"`, map[string]any{"enum": []any{"a", "b"}}); len(got) != 0 {
			t.Errorf("enum b errors = %v", got)
		}
		if got := ValidateAgainstSchema(`"c"`, map[string]any{"enum": []any{"a", "b"}}); !reflect.DeepEqual(got, []string{"$: value is not one of the allowed values"}) {
			t.Errorf("enum c errors = %v", got)
		}
		if got := ValidateAgainstSchema("3", map[string]any{"const": float64(3)}); len(got) != 0 {
			t.Errorf("const 3 errors = %v", got)
		}
		if got := ValidateAgainstSchema("4", map[string]any{"const": float64(3)}); !reflect.DeepEqual(got, []string{"$: value is not the required constant"}) {
			t.Errorf("const 4 errors = %v", got)
		}
	})

	t.Run("enforces string length in code points", func(t *testing.T) {
		lengthSchema := map[string]any{"type": "string", "minLength": float64(2)}
		if got := ValidateAgainstSchema(`"éé"`, lengthSchema); len(got) != 0 {
			t.Errorf("éé errors = %v, want none", got)
		}
		if got := ValidateAgainstSchema(`"é"`, lengthSchema); !reflect.DeepEqual(got, []string{"$: expected at least 2 characters"}) {
			t.Errorf("é errors = %v", got)
		}
	})

	t.Run("enforces numeric bounds and patterns", func(t *testing.T) {
		if got := ValidateAgainstSchema("5", map[string]any{"minimum": float64(6)}); !reflect.DeepEqual(got, []string{"$: expected a value >= 6"}) {
			t.Errorf("minimum errors = %v", got)
		}
		if got := ValidateAgainstSchema(`"abc"`, map[string]any{"pattern": "^a"}); len(got) != 0 {
			t.Errorf("pattern match errors = %v", got)
		}
		if got := ValidateAgainstSchema(`"xbc"`, map[string]any{"pattern": "^a"}); !reflect.DeepEqual(got, []string{"$: does not match the required pattern"}) {
			t.Errorf("pattern mismatch errors = %v", got)
		}
	})

	t.Run("reports a response that is not JSON at all", func(t *testing.T) {
		got := ValidateAgainstSchema("not json", schema)
		if len(got) != 1 || !strings.Contains(got[0], "the response is not valid JSON") {
			t.Errorf("errors = %v", got)
		}
	})
}

func TestLoadOutputSchema(t *testing.T) {
	dir := t.TempDir()

	write := func(name, content string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		return path
	}

	t.Run("reads a schema file", func(t *testing.T) {
		path := write("schema.json", `{"type":"object","properties":{"name":{"type":"string"},"count":{"type":"integer"}},"required":["name"],"additionalProperties":false}`)
		loaded, err := LoadOutputSchema(path)
		if err != nil {
			t.Fatalf("err = %v", err)
		}
		encoded, _ := json.Marshal(objectSchema())
		var want any
		if err := json.Unmarshal(encoded, &want); err != nil {
			t.Fatalf("unmarshal want: %v", err)
		}
		if !reflect.DeepEqual(loaded, want) {
			t.Errorf("loaded = %#v", loaded)
		}
	})

	t.Run("refuses a missing file with the path in the message", func(t *testing.T) {
		path := filepath.Join(dir, "absent.json")
		_, err := LoadOutputSchema(path)
		var schemaErr *OutputSchemaError
		if !errors.As(err, &schemaErr) {
			t.Fatalf("err = %v, want OutputSchemaError", err)
		}
		if !strings.Contains(err.Error(), path) {
			t.Errorf("err = %q, want it to contain the path", err.Error())
		}
	})

	t.Run("refuses a file that is not JSON", func(t *testing.T) {
		path := write("broken.json", "{ not json")
		_, err := LoadOutputSchema(path)
		if err == nil || !strings.Contains(err.Error(), "is not valid JSON") {
			t.Errorf("err = %v, want is not valid JSON", err)
		}
	})

	t.Run("refuses keywords it cannot enforce instead of half-checking", func(t *testing.T) {
		path := write("oneof.json", `{"oneOf":[{"type":"string"},{"type":"number"}]}`)
		_, err := LoadOutputSchema(path)
		if err == nil || !strings.Contains(err.Error(), `"oneOf" is not supported`) {
			t.Errorf("err = %v, want oneOf not supported", err)
		}
	})

	t.Run("refuses an invalid pattern at load time", func(t *testing.T) {
		path := write("pattern.json", `{"pattern":"([unclosed"}`)
		_, err := LoadOutputSchema(path)
		if err == nil || !strings.Contains(err.Error(), `"pattern" is not a valid regular expression`) {
			t.Errorf("err = %v, want invalid pattern", err)
		}
	})
}

func TestEnforceOutputSchema(t *testing.T) {
	schema := objectSchema()

	t.Run("returns a conforming response without calling repair", func(t *testing.T) {
		called := 0
		result, err := EnforceOutputSchema(`{"name": "ok"}`, schema, func(string, []string) (string, error) {
			called++
			return "", nil
		})
		if err != nil || result != `{"name": "ok"}` || called != 0 {
			t.Fatalf("result=%q err=%v called=%d", result, err, called)
		}
	})

	t.Run("asks for one repair and returns the corrected text", func(t *testing.T) {
		called := 0
		var gotInvalid string
		var gotErrors []string
		result, err := EnforceOutputSchema(`{"name": 1}`, schema, func(invalidText string, errorsList []string) (string, error) {
			called++
			gotInvalid = invalidText
			gotErrors = errorsList
			return `{"name": "ok"}`, nil
		})
		if err != nil || result != `{"name": "ok"}` {
			t.Fatalf("result=%q err=%v", result, err)
		}
		if called != 1 || gotInvalid != `{"name": 1}` {
			t.Errorf("called=%d invalid=%q", called, gotInvalid)
		}
		if !reflect.DeepEqual(gotErrors, []string{"$.name: expected string, got number"}) {
			t.Errorf("errors = %v", gotErrors)
		}
	})

	t.Run("fails when the repaired text still does not match", func(t *testing.T) {
		called := 0
		_, err := EnforceOutputSchema(`{"name": 1}`, schema, func(string, []string) (string, error) {
			called++
			return `{"name": 2}`, nil
		})
		if err == nil || !strings.Contains(err.Error(), "does not match --output-schema after one repair attempt:\n- $.name: expected string, got number") {
			t.Errorf("err = %v", err)
		}
		if called != 1 {
			t.Errorf("called = %d, want 1", called)
		}
	})
}

func TestDescribeSchemaForPrompt(t *testing.T) {
	note := DescribeSchemaForPrompt(map[string]any{"type": "object"})
	for _, fragment := range []string{"```json", `"type": "object"`, "Reply with only that JSON document"} {
		if !strings.Contains(note, fragment) {
			t.Errorf("note %q missing %q", note, fragment)
		}
	}
}
