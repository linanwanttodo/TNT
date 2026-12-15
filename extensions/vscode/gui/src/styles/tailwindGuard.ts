import type { Plugin } from "vite";

const DEV_STYLESHEETS = ["/src/index.css", "/src/indexConsole.css"];

/**
 * Tailwind output is what gives the webview icons their size. A stylesheet
 * served with raw @tailwind directives still styles custom classes, so the
 * breakage is easy to miss. Fail the CSS request or build instead.
 */
export function verifyTailwindCss(): Plugin {
  let serve = true;
  const check = (css: string) => {
    if (css.includes("@tailwind")) {
      throw new Error(
        "Tailwind CSS was not processed: the stylesheet still contains @tailwind directives",
      );
    }
    if (!css.includes(".875rem") || !css.includes("6s linear infinite")) {
      throw new Error("Tailwind CSS utilities are missing from the stylesheet");
    }
  };
  return {
    name: "verify-tailwind-css",
    enforce: "post",
    configResolved(config) {
      serve = config.command === "serve" && config.mode !== "test";
    },
    transform(code, id) {
      if (serve && DEV_STYLESHEETS.some((sheet) => id.endsWith(sheet))) {
        check(code);
      }
      return null;
    },
    generateBundle(_options, bundle) {
      for (const output of Object.values(bundle)) {
        if (output.type !== "asset" || !output.fileName.endsWith(".css")) {
          continue;
        }
        const css =
          typeof output.source === "string"
            ? output.source
            : Buffer.from(output.source).toString("utf8");
        check(css);
      }
    },
  };
}
