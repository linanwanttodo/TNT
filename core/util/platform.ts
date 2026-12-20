/**
 * The platform vocabulary every surface shares. Hosts read the raw value
 * from wherever they live (the extension host from the OS, the webview from
 * the browser) and classify it here, so the mapping and the key labels
 * cannot drift between surfaces.
 */
export type Platform = "mac" | "linux" | "windows" | "unknown";

/**
 * Classify a raw platform string: an OS name such as "darwin", "linux" or
 * "win32", or a browser platform string such as "MacIntel", "Linux x86_64"
 * or "Win32". Exact OS names win first - "darwin" contains "win" but is
 * not Windows.
 */
export function platformFromString(value: string): Platform {
  const normalized = value.toLowerCase();
  if (normalized === "darwin") {
    return "mac";
  }
  if (normalized === "linux") {
    return "linux";
  }
  if (normalized === "win32") {
    return "windows";
  }
  if (normalized.includes("mac")) {
    return "mac";
  }
  if (normalized.includes("linux")) {
    return "linux";
  }
  if (normalized.includes("win")) {
    return "windows";
  }
  return "unknown";
}

export function metaKeyLabel(platform: Platform): string {
  return platform === "mac" ? "⌘" : "Ctrl";
}

export function metaKeyName(platform: Platform): string {
  return platform === "mac" ? "Cmd" : "Ctrl";
}

export function altKeyLabel(platform: Platform): string {
  return platform === "mac" ? "⌥" : "Alt";
}
