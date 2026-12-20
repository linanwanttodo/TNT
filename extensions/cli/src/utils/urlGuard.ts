import { assertPublicHttpUrl } from "core/util/publicHttpUrl.js";

export {
  assertConfiguredHttpUrl,
  assertPublicHttpUrl,
  fetchConfiguredUrl,
  fetchPublicUrl,
  type PublicUrlOptions,
} from "core/util/publicHttpUrl.js";

const DEFAULT_SEARCH_HOSTS = [
  "lite.duckduckgo.com",
  "api.duckduckgo.com",
  "api.search.brave.com",
  "api.tavily.com",
  "google.serper.dev",
];

/**
 * Whether a JSON search endpoint is configured. The endpoint itself is only
 * obtainable through resolveConfiguredSearchEndpoint, which validates it.
 */
export function hasConfiguredSearchEndpoint(): boolean {
  const raw = process.env.TNT_WEB_SEARCH_URL;
  return typeof raw === "string" && raw.trim() !== "";
}

/**
 * Resolves the env-configured JSON search endpoint. The configured host must
 * appear on the allowlist (TNT_WEB_SEARCH_HOSTS overrides the defaults) and
 * is passed as an explicitly trusted host, so a self-hosted endpoint on
 * loopback works while nothing unconfigured is reachable.
 */
export async function resolveConfiguredSearchEndpoint(): Promise<URL> {
  const raw = process.env.TNT_WEB_SEARCH_URL;
  if (typeof raw !== "string" || raw.trim() === "") {
    throw new Error("TNT_WEB_SEARCH_URL is not configured");
  }
  // The allowlist is the gate: parse just enough to name the host, reject
  // anything unlisted, and only then run the full guard with that one host
  // trusted, which is how a deliberate self-hosted endpoint stays possible.
  let parsed: URL;
  try {
    parsed = new URL(raw);
  } catch {
    throw new Error(`Invalid URL: ${raw}`);
  }
  if (parsed.protocol !== "http:" && parsed.protocol !== "https:") {
    throw new Error(`Blocked non-HTTP(S) URL: ${parsed.protocol}`);
  }
  const host = parsed.hostname.toLowerCase().replace(/^\[|\]$/g, "");
  const allowlist = (
    process.env.TNT_WEB_SEARCH_HOSTS ?? DEFAULT_SEARCH_HOSTS.join(",")
  )
    .split(",")
    .map((entry) => entry.trim().toLowerCase())
    .filter(Boolean);
  if (!allowlist.includes(host)) {
    throw new Error(`Blocked search host not on the allowlist: ${host}`);
  }
  return assertPublicHttpUrl(raw, { allowedHosts: [host] });
}
