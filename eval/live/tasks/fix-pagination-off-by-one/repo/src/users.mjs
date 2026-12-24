import { pageWindow, totalPages } from "./paginate.mjs";

export function listUsers(users, page, pageSize = 2) {
  if (!Number.isInteger(page) || page < 1) {
    throw new Error("page must be at least 1");
  }
  return {
    items: pageWindow(users, page, pageSize),
    totalPages: totalPages(users.length, pageSize),
  };
}
