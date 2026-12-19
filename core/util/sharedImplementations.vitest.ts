import { describe, expect, it } from "vitest";

import { AutocompleteLanguageInfo } from "../autocomplete/constants/AutocompleteLanguageInfo";
import { BracketMatchingService as FilteringBracketMatchingService } from "../autocomplete/filtering/BracketMatchingService";
import { lineIsRepeated as filteringLineIsRepeated } from "../autocomplete/filtering/streamTransforms/lineStream";
import { getDiffsFromCache as snippetGetDiffsFromCache } from "../autocomplete/snippets/gitDiffCache";
import { openedFilesLruCache as autocompleteOpenedFiles } from "../autocomplete/util/openedFilesLruCache";
import { getDiffsFromCache } from "../diff/gitDiffCache";
import { lineIsRepeated as editLineIsRepeated } from "../edit/streamTransforms/lineStream";
import { BracketMatchingService } from "./BracketMatchingService";
import { languageForFilepath, type LanguageInfo } from "./languageInfo";
import { openedFilesLruCache } from "./openedFilesLruCache";

/**
 * These modules once existed as two copies each, including two separate
 * cache singletons that never saw each other's entries. The legacy paths
 * now re-export the single implementation; identity assertions keep it
 * that way.
 */
describe("shared implementations", () => {
  it("keeps one opened-files cache behind both paths", () => {
    expect(autocompleteOpenedFiles).toBe(openedFilesLruCache);
  });

  it("keeps one git diff cache behind both paths", () => {
    expect(snippetGetDiffsFromCache).toBe(getDiffsFromCache);
  });

  it("keeps one bracket matching service behind both paths", () => {
    expect(FilteringBracketMatchingService).toBe(BracketMatchingService);
  });

  it("keeps one line stream implementation behind both paths", () => {
    expect(filteringLineIsRepeated).toBe(editLineIsRepeated);
  });

  it("resolves language info through the shared table", () => {
    const info: LanguageInfo = languageForFilepath("file:///a.ts");
    const alias: AutocompleteLanguageInfo = info;
    expect(alias.name).toBe(info.name);
  });
});
