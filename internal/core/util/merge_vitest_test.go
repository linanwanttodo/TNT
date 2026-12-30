// JSON 合并测试：嵌套对象、数组追加与按 mergeKey 覆盖。
// 来源：core/util/merge.vitest.ts
package util

import (
	"reflect"
	"testing"
)

func TestMergeJSON(t *testing.T) {
	list := func(values ...any) []any { return values }
	obj := func(kv ...any) map[string]any {
		m := map[string]any{}
		for i := 0; i+1 < len(kv); i += 2 {
			m[kv[i].(string)] = kv[i+1]
		}
		return m
	}

	cases := []struct {
		name          string
		first, second map[string]any
		mergeBehavior string
		mergeKeys     map[string]func(a, b any) bool
		want          map[string]any
	}{
		{
			name:   "merges two simple JSON objects",
			first:  obj("a", 1, "b", 2),
			second: obj("b", 3, "c", 4),
			want:   obj("a", 1, "b", 3, "c", 4),
		},
		{
			name:          "overwrites when mergeBehavior is overwrite",
			first:         obj("a", 1, "b", 2),
			second:        obj("b", 3, "c", 4),
			mergeBehavior: "overwrite",
			want:          obj("a", 1, "b", 3, "c", 4),
		},
		{
			name:   "merges nested objects",
			first:  obj("a", obj("b", 1)),
			second: obj("a", obj("c", 2)),
			want:   obj("a", obj("b", 1, "c", 2)),
		},
		{
			name:   "merges arrays without mergeKeys",
			first:  obj("a", list(1, 2)),
			second: obj("a", list(3, 4)),
			want:   obj("a", list(1, 2, 3, 4)),
		},
		{
			name: "merges arrays with mergeKeys",
			first: obj("a", list(
				obj("id", 1, "value", "first"),
				obj("id", 2, "value", "second"),
			)),
			second: obj("a", list(
				obj("id", 2, "value", "updated"),
				obj("id", 3, "value", "third"),
			)),
			mergeKeys: map[string]func(a, b any) bool{
				"a": func(a, b any) bool {
					return a.(map[string]any)["id"] == b.(map[string]any)["id"]
				},
			},
			want: obj("a", list(
				obj("id", 1, "value", "first"),
				obj("id", 2, "value", "updated"),
				obj("id", 3, "value", "third"),
			)),
		},
		{
			name:   "handles non-object values correctly",
			first:  obj("a", 1, "b", "string", "c", true),
			second: obj("a", 2, "b", "new string", "c", false),
			want:   obj("a", 2, "b", "new string", "c", false),
		},
		{
			name:   "handles null values correctly",
			first:  obj("a", 1, "b", nil),
			second: obj("b", 2, "c", nil),
			want:   obj("a", 1, "b", 2, "c", nil),
		},
		{
			name:   "handles empty objects",
			first:  obj(),
			second: obj("a", 1),
			want:   obj("a", 1),
		},
		{
			name:   "handles empty second object",
			first:  obj("a", 1),
			second: obj(),
			want:   obj("a", 1),
		},
		{
			name:   "merges deeply nested objects",
			first:  obj("a", obj("b", obj("c", 1))),
			second: obj("a", obj("b", obj("d", 2))),
			want:   obj("a", obj("b", obj("c", 1, "d", 2))),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := MergeJSON(tc.first, tc.second, tc.mergeBehavior, tc.mergeKeys)
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %#v, want %#v", got, tc.want)
			}
		})
	}

	t.Run("handles function values without failing", func(t *testing.T) {
		fn := func() {}
		got := MergeJSON(map[string]any{"a": 1}, map[string]any{"b": fn}, "", nil)
		if got["a"] != 1 {
			t.Errorf("a = %v", got["a"])
		}
		if _, ok := got["b"].(func()); !ok {
			t.Errorf("b = %T, want func", got["b"])
		}
	})
}
