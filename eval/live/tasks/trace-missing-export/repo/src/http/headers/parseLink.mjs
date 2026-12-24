export function readNextLink(value) {
  if (!value) return null;
  const match = /<([^>]+)>;\s*rel="next"/.exec(String(value));
  return match ? match[1] : null;
}
