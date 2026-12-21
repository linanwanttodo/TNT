import { compileMDX } from "next-mdx-remote/rsc";
import NotFoundPage from "@/app/components/NotFoundPage";
import { ClientRedirect } from "@/app/components/ClientRedirect";
import { Metadata } from "next/types";
import remarkGfm from "remark-gfm";
import rehypeSlug from "rehype-slug";
import rehypeAutolinkHeadings from "rehype-autolink-headings";
import rehypePrismPlus from "rehype-prism-plus";
import {
  loadMdxFile,
  getHeadings,
  getAllDocTitles,
  getAllDocSlugs,
  loadDocsNav,
  loadDocsRedirects,
  resolveDocsRedirect,
} from "@/lib/docs";
import { getPageNavigation } from "@/config/docsNav";
import { mdxComponents } from "@/components/docs/mdx";
import { DocsShell } from "@/components/docs/DocsShell";
import { PageNav } from "@/components/docs/PageNav";
import { CopyPageButton } from "@/components/docs/CopyPageButton";
import {
  docPath,
  localeFromSlug,
  pageSlugFromRoute,
  type Locale,
} from "@/lib/i18n";
import { withBasePath } from "@/lib/basePath";
import {
  SITE_DESCRIPTION,
  SITE_KEYWORDS,
  SITE_NAME,
  SITE_URL,
  absoluteUrl,
  ogImageUrl,
} from "@/lib/seo";
import "../docs.css";

interface Props {
  params: Promise<{ slug?: string[] }>;
}

const LOCALES: Locale[] = ["en", "zh"];

export async function generateStaticParams() {
  const params: { slug: string[] }[] = [{ slug: [] }, { slug: ["zh"] }];

  for (const locale of LOCALES) {
    const nav = loadDocsNav(locale);
    const prefix = locale === "zh" ? ["zh"] : [];
    for (const slug of getAllDocSlugs(nav)) {
      params.push({ slug: [...prefix, ...slug.split("/")] });
    }
    for (const source of Array.from(loadDocsRedirects(locale).keys())) {
      params.push({ slug: [...prefix, ...source.split("/")] });
    }
  }

  return params;
}

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const { slug } = await params;
  const locale = localeFromSlug(slug);
  const pageSlug = pageSlugFromRoute(slug);
  const doc = await loadMdxFile(pageSlug, locale);
  if (!doc) return {};

  const current = pageSlug.join("/");
  const title = doc.frontmatter.title
    ? `${doc.frontmatter.title} | ${locale === "zh" ? "TNT 文档" : "TNT Docs"}`
    : locale === "zh"
      ? "TNT 文档"
      : "TNT Docs";
  const description =
    normalizeDescription(doc.frontmatter.description) || SITE_DESCRIPTION;
  const keywords = pageKeywords(doc.frontmatter.keywords);
  const canonical = absoluteUrl(docPath(locale, current));
  const englishUrl = absoluteUrl(docPath("en", current));
  const chineseUrl = absoluteUrl(docPath("zh", current));
  return {
    title,
    description,
    keywords,
    alternates: {
      canonical,
      languages: {
        en: englishUrl,
        "zh-CN": chineseUrl,
        "x-default": englishUrl,
      },
    },
    openGraph: {
      type: current === "index" ? "website" : "article",
      siteName: SITE_NAME,
      title,
      description,
      url: canonical,
      locale: locale === "zh" ? "zh_CN" : "en_US",
      alternateLocale: [locale === "zh" ? "en_US" : "zh_CN"],
      images: [
        {
          url: ogImageUrl(),
          width: 1200,
          height: 630,
          alt: title,
        },
      ],
    },
    twitter: {
      card: "summary_large_image",
      title,
      description,
      images: [ogImageUrl()],
    },
    robots: {
      index: true,
      follow: true,
    },
  };
}

function normalizeDescription(value: unknown): string {
  return typeof value === "string"
    ? value.replace(/\*\*/g, "").replace(/\s+/g, " ").trim()
    : "";
}

function pageKeywords(value: unknown): string[] {
  if (Array.isArray(value)) {
    const keywords = value.filter(
      (item): item is string => typeof item === "string" && item.trim() !== "",
    );
    if (keywords.length > 0) return keywords;
  }
  if (typeof value === "string" && value.trim() !== "") {
    return value
      .split(",")
      .map((keyword) => keyword.trim())
      .filter(Boolean);
  }
  return SITE_KEYWORDS;
}

function pageStructuredData(opts: {
  title: string;
  description: string;
  keywords: string[];
  locale: Locale;
  canonical: string;
}) {
  const { title, description, keywords, locale, canonical } = opts;
  const home = absoluteUrl(locale === "zh" ? "/zh" : "/");
  return {
    "@context": "https://schema.org",
    "@graph": [
      {
        "@type": "TechArticle",
        headline: title,
        name: title,
        description,
        inLanguage: locale === "zh" ? "zh-CN" : "en",
        url: canonical,
        mainEntityOfPage: { "@type": "WebPage", "@id": canonical },
        keywords: keywords.join(", "),
        isPartOf: {
          "@type": "WebSite",
          "@id": `${SITE_URL}/#website`,
          name: SITE_NAME,
          url: SITE_URL,
        },
        publisher: { "@id": `${SITE_URL}/#organization` },
      },
      {
        "@type": "BreadcrumbList",
        itemListElement: [
          {
            "@type": "ListItem",
            position: 1,
            name: locale === "zh" ? "TNT 文档" : "TNT Docs",
            item: home,
          },
          {
            "@type": "ListItem",
            position: 2,
            name: title,
            item: canonical,
          },
        ],
      },
    ],
  };
}

export default async function DocsPage({ params }: Props) {
  const { slug } = await params;
  const locale = localeFromSlug(slug);
  const slugPath = pageSlugFromRoute(slug);

  // The root route IS the docs home (the standalone landing page was
  // removed): empty slug falls through as ["index"] and renders the
  // default-locale docs home. /zh serves the Chinese home.

  // Check redirect first
  const redirectTo = resolveDocsRedirect(slugPath, locale);
  if (redirectTo) {
    const target = redirectTo.startsWith("http")
      ? redirectTo
      : withBasePath(docPath(locale, redirectTo.replace(/^\//, "") || "index"));
    return <ClientRedirect to={target} />;
  }

  const doc = await loadMdxFile(slugPath, locale);
  if (!doc) {
    return <NotFoundPage />;
  }

  const headings = getHeadings(doc.content);
  const docsNav = loadDocsNav(locale);
  const titleMap = getAllDocTitles(locale);

  const { content } = await compileMDX({
    source: doc.content,
    options: {
      mdxOptions: {
        remarkPlugins: [remarkGfm],
        rehypePlugins: [
          rehypeSlug,
          [
            rehypeAutolinkHeadings,
            {
              behavior: "wrap",
              properties: { className: ["heading-anchor"] },
            },
          ],
          [rehypePrismPlus, { ignoreMissing: true }],
        ],
      },
    },
    components: mdxComponents,
  });

  const currentSlug = slugPath.join("/");
  const { prev, next } = getPageNavigation(docsNav, currentSlug, titleMap);
  const pageTitle = doc.frontmatter.title
    ? `${doc.frontmatter.title} | ${locale === "zh" ? "TNT 文档" : "TNT Docs"}`
    : locale === "zh"
      ? "TNT 文档"
      : "TNT Docs";
  const structuredData = pageStructuredData({
    title: pageTitle,
    description:
      normalizeDescription(doc.frontmatter.description) || SITE_DESCRIPTION,
    keywords: pageKeywords(doc.frontmatter.keywords),
    locale,
    canonical: absoluteUrl(docPath(locale, currentSlug)),
  });

  return (
    <>
      <script
        type="application/ld+json"
        dangerouslySetInnerHTML={{
          __html: JSON.stringify(structuredData).replace(/</g, "\\u003c"),
        }}
      />
      <DocsShell
        locale={locale}
        currentSlug={currentSlug}
        headings={headings}
        titleMap={titleMap}
        docsNav={docsNav}
      >
        {doc.frontmatter.title && (
          <div className="mb-2 flex items-start justify-between gap-4">
            <h1 className="text-[2rem] font-semibold tracking-tight text-black/90 dark:text-white/90">
              {doc.frontmatter.title}
            </h1>
            <CopyPageButton slug={currentSlug} locale={locale} />
          </div>
        )}
        {doc.frontmatter.description && (
          <p className="mb-8 border-b border-black/[0.06] pb-8 text-lg leading-relaxed text-black/50 dark:border-white/[0.06] dark:text-white/50">
            {doc.frontmatter.description.replace(/\*\*/g, "")}
          </p>
        )}
        <div className="docs-content max-w-3xl">{content}</div>
        <div className="max-w-3xl">
          <PageNav prev={prev} next={next} locale={locale} />
        </div>
      </DocsShell>
    </>
  );
}
