export function formatDuration(ms: number | undefined): string {
  if (ms === undefined || !Number.isFinite(ms) || ms < 0) {
    return "—";
  }
  const totalSeconds = Math.round(ms / 1000);
  if (totalSeconds < 60) {
    return `${totalSeconds}s`;
  }
  const minutes = Math.floor(totalSeconds / 60);
  const seconds = totalSeconds % 60;
  if (minutes < 60) {
    return seconds ? `${minutes}m ${seconds}s` : `${minutes}m`;
  }
  const hours = Math.floor(minutes / 60);
  const restMinutes = minutes % 60;
  return restMinutes ? `${hours}h ${restMinutes}m` : `${hours}h`;
}

export function formatTokens(value: number): string {
  if (value >= 1_000_000) {
    return `${trim(value / 1_000_000)}M`;
  }
  if (value >= 1000) {
    return `${trim(value / 1000)}K`;
  }
  return `${Math.round(value)}`;
}

function trim(value: number): string {
  return Number.isInteger(value) ? `${value}` : value.toFixed(1);
}

export function formatCostUsd(value: number): string {
  return value >= 0.01 || value === 0 ? value.toFixed(2) : value.toFixed(4);
}
