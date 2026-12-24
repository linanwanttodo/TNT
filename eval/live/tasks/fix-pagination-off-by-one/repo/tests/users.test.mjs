import assert from "node:assert/strict";
import test from "node:test";

import { listUsers } from "../src/users.mjs";

const USERS = ["u1", "u2", "u3", "u4", "u5"];

test("page one returns the first page", () => {
  assert.deepEqual(listUsers(USERS, 1, 2), {
    items: ["u1", "u2"],
    totalPages: 3,
  });
});

test("page two returns the second page", () => {
  assert.deepEqual(listUsers(USERS, 2, 2), {
    items: ["u3", "u4"],
    totalPages: 3,
  });
});

test("the last partial page is returned", () => {
  assert.deepEqual(listUsers(USERS, 3, 2), {
    items: ["u5"],
    totalPages: 3,
  });
});
