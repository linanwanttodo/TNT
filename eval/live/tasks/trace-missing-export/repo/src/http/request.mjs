import { readBearerToken } from "./headers/parseAuth.mjs";
import { readCacheControl } from "./headers/parseCache.mjs";

export function describeRequest(headers) {
  const cache = readCacheControl(headers["cache-control"]);
  return {
    authenticated: Boolean(readBearerToken(headers.authorization)),
    noStore: cache.noStore,
    maxAge: cache.maxAge,
  };
}
