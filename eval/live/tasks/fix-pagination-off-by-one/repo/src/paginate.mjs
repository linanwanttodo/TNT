export function pageWindow(items, page, pageSize) {
  const start = page * pageSize;
  return items.slice(start, start + pageSize);
}

export function totalPages(itemCount, pageSize) {
  return Math.floor(itemCount / pageSize);
}
