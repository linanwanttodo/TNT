import { dayKey } from "../util/dates.mjs";

export function buildMetadata(now) {
  return { generatedOn: dayKey(now), generator: "tnt-fixture" };
}
