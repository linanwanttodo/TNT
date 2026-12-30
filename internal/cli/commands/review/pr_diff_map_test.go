// PR diff 行号索引的 parity 测试。
// 来源：extensions/cli/src/commands/review/prDiffMap.test.ts
package review

import "testing"

const diffFixture = `diff --git a/src/pay.ts b/src/pay.ts
index 1111111..2222222 100644
--- a/src/pay.ts
+++ b/src/pay.ts
@@ -10,4 +10,5 @@ export function pay() {
 const a = 1;
-const b = 2;
+const b = 3;
+const c = 4;
 return a + b;
 }
`

func TestLocatingFindingsOnPullRequestDiff(t *testing.T) {
	index := IndexDiffLines(diffFixture)

	t.Run("maps added and context lines to the new side", func(t *testing.T) {
		loc := LocateFinding(index, Finding{Severity: SeverityHigh, File: "src/pay.ts", Line: intPtr(11), Message: "x"})
		if loc == nil || *loc != (InlineLocation{Path: "src/pay.ts", Line: 11, Side: "RIGHT"}) {
			t.Fatalf("loc = %#v", loc)
		}
		loc = LocateFinding(index, Finding{Severity: SeverityHigh, File: "./src/pay.ts", Line: intPtr(12), Message: "x"})
		if loc == nil || *loc != (InlineLocation{Path: "src/pay.ts", Line: 12, Side: "RIGHT"}) {
			t.Fatalf("loc = %#v", loc)
		}
	})

	t.Run("refuses a finding outside the hunks or in another file", func(t *testing.T) {
		if loc := LocateFinding(index, Finding{Severity: SeverityLow, File: "src/pay.ts", Line: intPtr(1), Message: "x"}); loc != nil {
			t.Fatalf("loc = %#v", loc)
		}
		if loc := LocateFinding(index, Finding{Severity: SeverityLow, File: "README.md", Line: intPtr(11), Message: "x"}); loc != nil {
			t.Fatalf("loc = %#v", loc)
		}
		if loc := LocateFinding(index, Finding{Severity: SeverityLow, File: "src/pay.ts", Message: "x"}); loc != nil {
			t.Fatalf("loc = %#v", loc)
		}
	})
}

func TestOldSideOfHunk(t *testing.T) {
	t.Run("attaches a deleted-only line to the left side", func(t *testing.T) {
		index := IndexDiffLines(`diff --git a/old.ts b/old.ts
--- a/old.ts
+++ b/old.ts
@@ -1,3 +1,1 @@
-const x = 1;
-const z = 3;
 const y = 2;
`)
		loc := LocateFinding(index, Finding{Severity: SeverityLow, File: "old.ts", Line: intPtr(2), Message: "x"})
		if loc == nil || *loc != (InlineLocation{Path: "old.ts", Line: 2, Side: "LEFT"}) {
			t.Fatalf("loc = %#v", loc)
		}
	})

	t.Run("does not attach to a file removed by the diff", func(t *testing.T) {
		index := IndexDiffLines(`diff --git a/old.ts b/old.ts
--- a/old.ts
+++ /dev/null
@@ -1,2 +0,0 @@
-const x = 1;
-const y = 2;
`)
		if loc := LocateFinding(index, Finding{Severity: SeverityLow, File: "old.ts", Line: intPtr(1), Message: "x"}); loc != nil {
			t.Fatalf("loc = %#v", loc)
		}
	})

	t.Run("keeps added lines that start with ++ inside the right file", func(t *testing.T) {
		index := IndexDiffLines(`diff --git a/counter.c b/counter.c
--- a/counter.c
+++ b/counter.c
@@ -1,2 +1,3 @@
 int main(void) {
+++ fake/path.c
 }
`)
		loc := LocateFinding(index, Finding{Severity: SeverityLow, File: "counter.c", Line: intPtr(2), Message: "x"})
		if loc == nil || *loc != (InlineLocation{Path: "counter.c", Line: 2, Side: "RIGHT"}) {
			t.Fatalf("loc = %#v", loc)
		}
		if _, ok := index.Files["fake/path.c"]; ok {
			t.Fatal("fake/path.c should not be indexed")
		}
	})
}
