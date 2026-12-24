export function readRetryAfter(value) {
  if (value === undefined || value === null || value === "") return null;
  const trimmed = String(value).trim();
  if (/^\d+$/.test(trimmed)) return Number(trimmed);
  const timestamp = Date.parse(trimmed);
  if (Number.isNaN(timestamp)) return null;
  const seconds = Math.ceil((timestamp - Date.now()) / 1000);
  return seconds > 0 ? seconds : 0;
}
