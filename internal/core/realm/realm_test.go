package realm

import "testing"

func TestServiceTableUnsubscribeOnlyRemovesOneListener(t *testing.T) {
	table := NewServiceTable(nil)
	calls := []string{}
	offA := table.On("svc:provided", func(any) { calls = append(calls, "a") })
	table.On("svc:provided", func(any) { calls = append(calls, "b") })
	offA()
	table.Set("svc", RootRealm, "value", "owner")
	if len(calls) != 1 || calls[0] != "b" {
		t.Fatalf("calls = %v", calls)
	}
}

func TestRealmTreeIsolation(t *testing.T) {
	tree := NewRealmTree()
	child, err := tree.Fork(RootRealm)
	if err != nil {
		t.Fatal(err)
	}
	grandchild, err := tree.Fork(child)
	if err != nil {
		t.Fatal(err)
	}
	if !tree.VisibleFrom(child, grandchild) || tree.VisibleFrom(grandchild, child) {
		t.Fatal("visibility must run one way")
	}
	if _, err := tree.Fork(99); err == nil {
		t.Fatal("unknown parent should fail")
	}
	table := NewServiceTable(tree)
	if err := table.Provide("k", child, "child-v", "owner"); err != nil {
		t.Fatal(err)
	}
	if table.Get("k", grandchild) != "child-v" || table.Get("k", RootRealm) != nil {
		t.Fatal("child service must be visible only to its subtree")
	}
}
