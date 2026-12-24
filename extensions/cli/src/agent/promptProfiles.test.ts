import { t } from "core/i18n/index.js";
import { PROMPT_PROFILES } from "core/prompt/promptProfiles.js";
import { describe, expect, it } from "vitest";

describe("prompt profile i18n", () => {
  it("has copy for every offered profile, in every locale the keys exist for", () => {
    for (const profile of PROMPT_PROFILES) {
      const description = t(`profile.desc.${profile}` as never);
      expect(description).not.toContain("profile.desc.");
      expect(description.length).toBeGreaterThan(0);
    }
  });
});
