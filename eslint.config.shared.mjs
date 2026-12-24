// The rule set every TypeScript component of the engine shares. It used to be
// `.eslintrc.shared.json`, which only the legacy config format could extend; each
// component now imports this array and appends its own overrides, so the shared
// rules live in one place under the flat config ESLint 9 requires.
//
// Severities and options are the ones the legacy file carried. Only the shape
// changed: `ignorePatterns` became the leading `ignores` object, and the TypeScript
// glob below states the file set the lanes always linted through `--ext ts`.
//
// `@typescript-eslint/semi` is gone: typescript-eslint removed its deprecated
// formatting rules, so the id no longer exists to configure. Every component that
// extended this set already switched the rule off in favour of prettier, so no
// file's verdict changes.

import tsPlugin from "@typescript-eslint/eslint-plugin";
import tsParser from "@typescript-eslint/parser";
import importPlugin from "eslint-plugin-import";

export default [
  {
    ignores: ["out/**", "dist/**", "**/*.d.ts"],
  },
  {
    files: ["**/*.ts", "**/*.tsx"],
    languageOptions: {
      parser: tsParser,
      ecmaVersion: 6,
      sourceType: "module",
    },
    plugins: {
      "@typescript-eslint": tsPlugin,
      import: importPlugin,
    },
    rules: {
      "no-negated-condition": "warn",
      "@typescript-eslint/naming-convention": "off",
      "@typescript-eslint/no-floating-promises": "warn",
      "@typescript-eslint/no-misused-promises": "error",
      curly: "warn",
      eqeqeq: "warn",
      "no-throw-literal": "warn",
      semi: "off",
      "import/order": [
        "warn",
        {
          groups: [
            "builtin",
            "external",
            "internal",
            "parent",
            "sibling",
            "index",
            "object",
            "type",
          ],
          alphabetize: {
            order: "asc",
            caseInsensitive: true,
          },
          "newlines-between": "always",
        },
      ],
    },
  },
];
