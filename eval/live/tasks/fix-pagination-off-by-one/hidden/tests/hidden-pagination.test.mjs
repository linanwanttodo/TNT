import assert from "node:assert/strict";
import test from "node:test";

import { pageWindow, totalPages } from "../src/paginate.mjs";
import { listUsers } from "../src/users.mjs";

test("totalPages rounds up for a partial page", () => {
  assert.equal(totalPages(5, 2), 3);
  assert.equal(totalPages(4, 2), 2);
});

test("pages beyond the end are empty", () => {
  assert.deepEqual(pageWindow(["a", "b"], 4, 2), []);
  assert.deepEqual(listUsers(["u1", "u2"], 3, 2), {
    items: [],
    totalPages: 1,
  });
});

test("invalid page numbers are rejected", () => {
  assert.throws(() => listUsers(["u1"], 0, 2), /page must be at least 1/);
});
