import { describe, expect, it } from "vitest";

import { indexDiffLines, locateFinding } from "./prDiffMap.js";

const DIFF = `diff --git a/src/pay.ts b/src/pay.ts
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
`;

describe("locating findings on a pull request diff", () => {
  const index = indexDiffLines(DIFF);

  it("maps added and context lines to the new side", () => {
    expect(
      locateFinding(index, {
        severity: "high",
        file: "src/pay.ts",
        line: 11,
        message: "x",
      }),
    ).toEqual({ path: "src/pay.ts", line: 11, side: "RIGHT" });
    expect(
      locateFinding(index, {
        severity: "high",
        file: "./src/pay.ts",
        line: 12,
        message: "x",
      }),
    ).toEqual({ path: "src/pay.ts", line: 12, side: "RIGHT" });
  });

  it("refuses a finding outside the hunks or in another file", () => {
    expect(
      locateFinding(index, {
        severity: "low",
        file: "src/pay.ts",
        line: 1,
        message: "x",
      }),
    ).toBeUndefined();
    expect(
      locateFinding(index, {
        severity: "low",
        file: "README.md",
        line: 11,
        message: "x",
      }),
    ).toBeUndefined();
    expect(
      locateFinding(index, {
        severity: "low",
        file: "src/pay.ts",
        message: "x",
      }),
    ).toBeUndefined();
  });
});

describe("the old side of a hunk", () => {
  it("attaches a deleted-only line to the left side", () => {
    const index = indexDiffLines(`diff --git a/old.ts b/old.ts
--- a/old.ts
+++ b/old.ts
@@ -1,3 +1,1 @@
-const x = 1;
-const z = 3;
 const y = 2;
`);
    expect(
      locateFinding(index, {
        severity: "low",
        file: "old.ts",
        line: 2,
        message: "x",
      }),
    ).toEqual({ path: "old.ts", line: 2, side: "LEFT" });
  });

  it("does not attach to a file removed by the diff", () => {
    const index = indexDiffLines(`diff --git a/old.ts b/old.ts
--- a/old.ts
+++ /dev/null
@@ -1,2 +0,0 @@
-const x = 1;
-const y = 2;
`);
    expect(
      locateFinding(index, {
        severity: "low",
        file: "old.ts",
        line: 1,
        message: "x",
      }),
    ).toBeUndefined();
  });
  it("keeps added lines that start with ++ inside the right file", () => {
    const index = indexDiffLines(`diff --git a/counter.c b/counter.c
--- a/counter.c
+++ b/counter.c
@@ -1,2 +1,3 @@
 int main(void) {
+++ fake/path.c
 }
`);
    expect(
      locateFinding(index, {
        severity: "low",
        file: "counter.c",
        line: 2,
        message: "x",
      }),
    ).toEqual({ path: "counter.c", line: 2, side: "RIGHT" });
    expect(index.files.has("fake/path.c")).toBe(false);
  });
});
