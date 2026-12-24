// Migrated from `.eslintrc.json`; the rules, their severities and the parser
// project list are the same. `env` is gone with the legacy format: browser, node
// and es6 only ever contributed globals, and no rule enabled here reads them.

import noBarrelFiles from "eslint-plugin-no-barrel-files";
import reactPlugin from "eslint-plugin-react";
import reactHooks from "eslint-plugin-react-hooks";
import tseslint from "typescript-eslint";

export default [
  {
    ignores: ["dist/**/*"],
  },
  {
    files: ["**/*.ts", "**/*.tsx"],
    languageOptions: {
      parser: tseslint.parser,
      parserOptions: {
        project: ["tsconfig.json", "tsconfig.node.json"],
        tsconfigRootDir: import.meta.dirname,
      },
    },
    plugins: {
      "@typescript-eslint": tseslint.plugin,
      "no-barrel-files": noBarrelFiles,
      react: reactPlugin,
      // Registered, not enabled: the source already carries
      // `eslint-disable-next-line react-hooks/exhaustive-deps` comments, and v9
      // rejects a directive that names a rule no plugin defines.
      "react-hooks": reactHooks,
    },
    linterOptions: {
      reportUnusedDisableDirectives: "off",
    },
    rules: {
      "@typescript-eslint/naming-convention": "off",
      "@typescript-eslint/no-floating-promises": "warn",
      "no-barrel-files/no-barrel-files": "error",
    },
  },
  {
    // Existing barrels. The rule is right about them, and each one is an import
    // surface dozens of components already point at, so collapsing them is a
    // change of its own. This list is frozen: a new barrel is a new error, and a
    // file leaves it only when its re-exports are inlined.
    files: [
      "src/components/ConversationStarters/index.ts",
      "src/components/ModeSelect/index.ts",
      "src/components/OnboardingCard/index.ts",
      "src/components/StepContainer/index.ts",
      "src/components/mainInput/TipTapEditor/extensions/index.ts",
      "src/components/mainInput/TipTapEditor/index.ts",
      "src/components/modelSelection/acpTypes.ts",
      "src/components/ui/Combobox.tsx",
      "src/components/ui/Listbox.tsx",
      "src/components/ui/Popover.tsx",
      "src/components/ui/index.ts",
      "src/components/workflow/types.ts",
      "src/pages/config/features/indexing/index.ts",
      "src/pages/gui/ToolCallDiv/mcp-ext-apps.d.ts",
      "src/util/attachments.ts",
      "src/util/index.ts",
    ],
    rules: {
      "no-barrel-files/no-barrel-files": "off",
    },
  },
];
