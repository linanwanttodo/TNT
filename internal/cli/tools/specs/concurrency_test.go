// 工具并发槽解析：只读共享、写按路径分片、shell 命令变异判定、子代理 files 作用域。
// 来源：extensions/cli/src/tools/specs/concurrency.test.ts
package specs_test

import (
	"reflect"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/tools/specs"
)

func assertClaim(t *testing.T, name string, args map[string]any, exclusive bool, keys []string) {
	t.Helper()
	claim := specs.ClaimForToolCall(name, args)
	if claim.Exclusive != exclusive {
		t.Fatalf("%s exclusive = %v, want %v", name, claim.Exclusive, exclusive)
	}
	if len(keys) == 0 && len(claim.Keys) == 0 {
		return
	}
	if !reflect.DeepEqual(claim.Keys, keys) {
		t.Fatalf("%s keys = %v, want %v", name, claim.Keys, keys)
	}
}

func TestClaimForToolCall(t *testing.T) {
	t.Run("treats read-only tools as unserialized", func(t *testing.T) {
		for _, name := range []string{"Read", "Search", "Grep", "List", "Fetch", "Diff"} {
			assertClaim(t, name, map[string]any{}, false, nil)
		}
	})

	t.Run("resolves a write to its own path shard", func(t *testing.T) {
		assertClaim(t, "Edit", map[string]any{"path": "src/a.ts"}, false, []string{"src/a.ts"})
	})

	t.Run("resolves the argument name each writing tool actually uses", func(t *testing.T) {
		calls := []struct {
			name string
			args map[string]any
		}{
			{"Write", map[string]any{"filepath": "src/a.ts", "content": "x"}},
			{"Edit", map[string]any{"file_path": "src/a.ts"}},
			{"MultiEdit", map[string]any{"file_path": "src/a.ts", "edits": []any{}}},
		}
		for _, call := range calls {
			assertClaim(t, call.name, call.args, false, []string{"src/a.ts"})
		}
	})

	t.Run("puts every spelling of the same path on one shard", func(t *testing.T) {
		shards := [][]string{
			specs.ClaimForToolCall("Write", map[string]any{"path": "src/a.ts"}).Keys,
			specs.ClaimForToolCall("Write", map[string]any{"filepath": "src/a.ts"}).Keys,
			specs.ClaimForToolCall("Edit", map[string]any{"file_path": "src/a.ts"}).Keys,
			specs.ClaimForToolCall("Edit", map[string]any{"filePath": "./src/a.ts"}).Keys,
		}
		for _, shard := range shards {
			if !reflect.DeepEqual(shard, []string{"src/a.ts"}) {
				t.Fatalf("shard = %v, want [src/a.ts]", shard)
			}
		}
	})

	t.Run("gives two spellings of the same path the same shard", func(t *testing.T) {
		a := specs.ClaimForToolCall("Write", map[string]any{"path": "./src/a.ts"}).Keys
		b := specs.ClaimForToolCall("Edit", map[string]any{"path": "src/a.ts"}).Keys
		if !reflect.DeepEqual(a, b) {
			t.Fatalf("got %v and %v", a, b)
		}
	})

	t.Run("keeps absolute paths distinct from relative ones", func(t *testing.T) {
		if specs.NormalizePathKey("/src/a.ts") == specs.NormalizePathKey("src/a.ts") {
			t.Fatal("absolute and relative paths must stay distinct")
		}
	})

	t.Run("falls back to the global slot when a write names no path", func(t *testing.T) {
		assertClaim(t, "Write", map[string]any{}, true, nil)
	})

	t.Run("keeps a read-only shell command unserialized", func(t *testing.T) {
		assertClaim(t, "Bash", map[string]any{"command": "ls -la"}, false, []string{"shell:read"})
	})

	t.Run("serializes a shell command that mutates state", func(t *testing.T) {
		for _, command := range []string{
			"rm -rf build",
			"git commit -m x",
			"npm install",
			"mv a b",
			"cat x | jq . > out.json",
			"mkdir -p a && echo done",
		} {
			assertClaim(t, "Bash", map[string]any{"command": command}, true, nil)
		}
	})

	t.Run("treats unknown tools, including MCP tools, as exclusive", func(t *testing.T) {
		assertClaim(t, "some_mcp_tool", map[string]any{}, true, nil)
	})

	t.Run("treats delegation and flow tools as exclusive", func(t *testing.T) {
		for _, name := range []string{"Checklist", "Exit", "AskQuestion"} {
			if !specs.ClaimForToolCall(name, map[string]any{}).Exclusive {
				t.Fatalf("%s should be exclusive", name)
			}
		}
	})

	t.Run("keys subagent calls by their declared files", func(t *testing.T) {
		claim := specs.ClaimForToolCall("Subagent", map[string]any{"files": []any{"src/a.ts", "src/b.ts"}})
		if claim.Exclusive {
			t.Fatal("Subagent with files should not be exclusive")
		}
		if !reflect.DeepEqual(claim.Keys, []string{"src/a.ts", "src/b.ts"}) {
			t.Fatalf("keys = %v", claim.Keys)
		}
	})

	t.Run("overlapping subagent file scopes normalize to the same key", func(t *testing.T) {
		a := specs.ClaimForToolCall("Subagent", map[string]any{"files": []any{"src/a.ts"}}).Keys
		b := specs.ClaimForToolCall("Subagent", map[string]any{"files": []any{"./src/a.ts"}}).Keys
		if !reflect.DeepEqual(a, b) {
			t.Fatalf("got %v and %v", a, b)
		}
	})

	t.Run("falls back to the exclusive slot when files is absent", func(t *testing.T) {
		assertClaim(t, "Subagent", map[string]any{}, true, nil)
		assertClaim(t, "Subagent", map[string]any{"files": []any{}}, true, nil)
	})
}
