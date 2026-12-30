// ServiceTable 测试：同一 realm 树、提供/读取、遮蔽、单向可见、撤销与列表。
//
// 来源：extensions/cli/src/realm/serviceTable.test.ts
package realm

import (
	"reflect"
	"testing"

	corerealm "github.com/linanwanttodo/TNT/internal/core/realm"
)

func TestServiceTable(t *testing.T) {
	t.Run("uses the same realm tree as the runtime that created the child", func(t *testing.T) {
		tree := corerealm.NewRealmTree()
		child, _ := tree.Fork(corerealm.RootRealm)
		table := corerealm.NewServiceTable(tree)
		value := map[string]any{"read": "shared"}
		if err := table.Provide("fs", corerealm.RootRealm, value, "root"); err != nil {
			t.Fatal(err)
		}
		if table.GetRealmTree() != tree {
			t.Fatal("realm tree identity mismatch")
		}
		if !reflect.DeepEqual(table.Get("fs", child), value) {
			t.Fatalf("get = %v", table.Get("fs", child))
		}
	})

	t.Run("provides and gets a service in the root realm", func(t *testing.T) {
		table := corerealm.NewServiceTable(nil)
		value := map[string]any{"read": "data"}
		if err := table.Provide("fs", corerealm.RootRealm, value, "root-provider"); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(table.Get("fs", corerealm.RootRealm), value) {
			t.Fatal("root service not found")
		}
	})

	t.Run("child realm sees parent's service", func(t *testing.T) {
		table := corerealm.NewServiceTable(nil)
		root := corerealm.RootRealm
		if err := table.Provide("config", root, map[string]any{"theme": "dark"}, "root-provider"); err != nil {
			t.Fatal(err)
		}
		child, _ := table.GetRealmTree().Fork(root)
		if got := table.Get("config", child); !reflect.DeepEqual(got, map[string]any{"theme": "dark"}) {
			t.Fatalf("get = %v", got)
		}
	})

	t.Run("child realm shadows parent's service", func(t *testing.T) {
		table := corerealm.NewServiceTable(nil)
		root := corerealm.RootRealm
		if err := table.Provide("config", root, map[string]any{"theme": "dark"}, "root-provider"); err != nil {
			t.Fatal(err)
		}
		child, _ := table.GetRealmTree().Fork(root)
		if err := table.Provide("config", child, map[string]any{"theme": "light"}, "child-provider"); err != nil {
			t.Fatal(err)
		}
		if got := table.Get("config", child); !reflect.DeepEqual(got, map[string]any{"theme": "light"}) {
			t.Fatalf("child get = %v", got)
		}
		if got := table.Get("config", root); !reflect.DeepEqual(got, map[string]any{"theme": "dark"}) {
			t.Fatalf("root get = %v", got)
		}
	})

	t.Run("parent does NOT see child's service", func(t *testing.T) {
		table := corerealm.NewServiceTable(nil)
		root := corerealm.RootRealm
		child, _ := table.GetRealmTree().Fork(root)
		if err := table.Provide("tool", child, map[string]any{"name": "private-tool"}, "child-provider"); err != nil {
			t.Fatal(err)
		}
		if table.Get("tool", root) != nil {
			t.Fatal("root must not see child tool")
		}
	})

	t.Run("returns undefined when no service exists", func(t *testing.T) {
		table := corerealm.NewServiceTable(nil)
		if table.Get("nonexistent", corerealm.RootRealm) != nil {
			t.Fatal("expected nil")
		}
	})

	t.Run("revoke removes a service from a realm", func(t *testing.T) {
		table := corerealm.NewServiceTable(nil)
		root := corerealm.RootRealm
		child, _ := table.GetRealmTree().Fork(root)
		if err := table.Provide("tool", child, map[string]any{"name": "x"}, "owner"); err != nil {
			t.Fatal(err)
		}
		if got := table.Get("tool", child); !reflect.DeepEqual(got, map[string]any{"name": "x"}) {
			t.Fatalf("get = %v", got)
		}
		if !table.Revoke("tool", child, "owner") {
			t.Fatal("revoke should succeed")
		}
		if table.Get("tool", child) != nil {
			t.Fatal("service should be gone")
		}
	})

	t.Run("revoke rejects wrong owner", func(t *testing.T) {
		table := corerealm.NewServiceTable(nil)
		root := corerealm.RootRealm
		child, _ := table.GetRealmTree().Fork(root)
		if err := table.Provide("tool", child, map[string]any{"name": "x"}, "owner-a"); err != nil {
			t.Fatal(err)
		}
		if table.Revoke("tool", child, "owner-b") {
			t.Fatal("wrong owner revoke should fail")
		}
		if got := table.Get("tool", child); !reflect.DeepEqual(got, map[string]any{"name": "x"}) {
			t.Fatalf("service should remain, got %v", got)
		}
	})

	t.Run("has returns true for visible services", func(t *testing.T) {
		table := corerealm.NewServiceTable(nil)
		root := corerealm.RootRealm
		if err := table.Provide("x", root, 1, "root"); err != nil {
			t.Fatal(err)
		}
		child, _ := table.GetRealmTree().Fork(root)
		if !table.Has("x", child) {
			t.Fatal("has(x) should be true")
		}
		if table.Has("y", child) {
			t.Fatal("has(y) should be false")
		}
	})

	t.Run("listVisible returns nearest ancestor's service", func(t *testing.T) {
		table := corerealm.NewServiceTable(nil)
		root := corerealm.RootRealm
		child, _ := table.GetRealmTree().Fork(root)
		if err := table.Provide("shared", root, map[string]any{"v": 1}, "root"); err != nil {
			t.Fatal(err)
		}
		if err := table.Provide("shared", child, map[string]any{"v": 2}, "child"); err != nil {
			t.Fatal(err)
		}
		var shared *corerealm.ServiceTableVisibleEntry
		for _, entry := range table.ListVisible(child) {
			if entry.Key == "shared" {
				copy := entry
				shared = &copy
			}
		}
		if shared == nil || shared.Realm != child || shared.Owner != "child" {
			t.Fatalf("shared = %+v", shared)
		}
	})

	t.Run("listVisible includes ancestor-only services", func(t *testing.T) {
		table := corerealm.NewServiceTable(nil)
		root := corerealm.RootRealm
		if err := table.Provide("only-root", root, map[string]any{"v": 1}, "root"); err != nil {
			t.Fatal(err)
		}
		child, _ := table.GetRealmTree().Fork(root)
		found := false
		for _, entry := range table.ListVisible(child) {
			if entry.Key == "only-root" {
				found = true
			}
		}
		if !found {
			t.Fatal("ancestor-only service should be visible")
		}
	})
}
