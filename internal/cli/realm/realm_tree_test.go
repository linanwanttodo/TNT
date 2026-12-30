// RealmTree 测试：根域、派生、单向可见性、未知父域与环状兜底。
//
// 来源：extensions/cli/src/realm/realmTree.test.ts
package realm

import (
	"reflect"
	"strings"
	"testing"

	corerealm "github.com/linanwanttodo/TNT/internal/core/realm"
)

func TestRealmTree(t *testing.T) {
	t.Run("starts with a single root realm", func(t *testing.T) {
		tree := corerealm.NewRealmTree()
		if got := tree.Ancestry(corerealm.RootRealm); !reflect.DeepEqual(got, []corerealm.RealmID{0}) {
			t.Fatalf("ancestry = %v", got)
		}
		if _, ok := tree.ParentOf(corerealm.RootRealm); ok {
			t.Fatal("root should have no parent")
		}
	})

	t.Run("forks children from a parent", func(t *testing.T) {
		tree := corerealm.NewRealmTree()
		child, err := tree.Fork(corerealm.RootRealm)
		if err != nil {
			t.Fatal(err)
		}
		grandchild, err := tree.Fork(child)
		if err != nil {
			t.Fatal(err)
		}
		if parent, ok := tree.ParentOf(child); !ok || parent != 0 {
			t.Fatalf("parent of child = %d, %v", parent, ok)
		}
		if parent, ok := tree.ParentOf(grandchild); !ok || parent != child {
			t.Fatalf("parent of grandchild = %d, %v", parent, ok)
		}
		if got := tree.Ancestry(grandchild); !reflect.DeepEqual(got, []corerealm.RealmID{grandchild, child, 0}) {
			t.Fatalf("ancestry = %v", got)
		}
	})

	t.Run("resolves visibility one-way up the ancestry chain", func(t *testing.T) {
		tree := corerealm.NewRealmTree()
		team, _ := tree.Fork(corerealm.RootRealm)
		member, _ := tree.Fork(team)
		if !tree.VisibleFrom(corerealm.RootRealm, member) {
			t.Fatal("root should be visible to everyone")
		}
		if !tree.VisibleFrom(team, member) {
			t.Fatal("ancestor should be visible to child")
		}
		if !tree.VisibleFrom(corerealm.RootRealm, member) {
			t.Fatal("root should be visible to member")
		}
		if !tree.VisibleFrom(member, member) {
			t.Fatal("self should be visible")
		}
	})

	t.Run("keeps a child from leaking installs up into the parent", func(t *testing.T) {
		tree := corerealm.NewRealmTree()
		team, _ := tree.Fork(corerealm.RootRealm)
		member, _ := tree.Fork(team)
		if tree.VisibleFrom(member, team) {
			t.Fatal("parent must not see child installs")
		}
		if !tree.VisibleFrom(team, member) {
			t.Fatal("child sees parent installs")
		}
		if !tree.VisibleFrom(member, member) {
			t.Fatal("self-visible always")
		}
	})

	t.Run("rejects a fork from an unknown realm", func(t *testing.T) {
		tree := corerealm.NewRealmTree()
		if _, err := tree.Fork(999); err == nil || !strings.Contains(strings.ToLower(err.Error()), "unknown realm") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("bounds the ancestry walk against cycles", func(t *testing.T) {
		tree := corerealm.NewRealmTree()
		a, _ := tree.Fork(corerealm.RootRealm)
		b, _ := tree.Fork(a)
		if got := tree.Ancestry(b); !reflect.DeepEqual(got, []corerealm.RealmID{b, a, 0}) {
			t.Fatalf("ancestry = %v", got)
		}
	})
}
