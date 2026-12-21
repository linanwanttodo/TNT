import type { MetadataRoute } from "next";
import { getAllDocSlugs, loadDocsNav } from "@/lib/docs";
import { docPath, type Locale } from "@/lib/i18n";
import { absoluteUrl } from "@/lib/seo";

export const dynamic = "force-static";

export default function sitemap(): MetadataRoute.Sitemap {
  const slugs = new Set<string>(["index"]);
  for (const locale of ["en", "zh"] as Locale[]) {
    for (const slug of getAllDocSlugs(loadDocsNav(locale))) {
      slugs.add(slug);
    }
  }

  const entries: MetadataRoute.Sitemap = [];
  for (const slug of Array.from(slugs)) {
    const enUrl = absoluteUrl(docPath("en", slug));
    const zhUrl = absoluteUrl(docPath("zh", slug));
    const languages = {
      en: enUrl,
      "zh-CN": zhUrl,
      "x-default": enUrl,
    };
    entries.push({
      url: enUrl,
      alternates: { languages },
    });
    entries.push({
      url: zhUrl,
      alternates: { languages },
    });
  }
  return entries;
}
