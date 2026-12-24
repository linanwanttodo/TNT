export function readCacheControl(value) {
  if (!value) return { maxAge: null, noStore: false };
  const parts = String(value)
    .split(",")
    .map((part) => part.trim().toLowerCase());
  const maxAge = parts.find((part) => part.startsWith("max-age="));
  return {
    maxAge: maxAge ? Number(maxAge.slice("max-age=".length)) : null,
    noStore: parts.includes("no-store"),
  };
}
