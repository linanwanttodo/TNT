export function readBearerToken(value) {
  if (!value) return null;
  const match = /^Bearer\s+(.+)$/i.exec(String(value).trim());
  return match ? match[1] : null;
}
