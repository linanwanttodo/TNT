export function truncate(value, limit) {
  return value.length <= limit ? value : `${value.slice(0, limit)}...`;
}
