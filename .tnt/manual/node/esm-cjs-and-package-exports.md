---
title: ESM vs CommonJS, package.json exports, and Module Resolution Errors
domain: node
tags: [esm, commonjs, cjs, mjs, cjs, package.json, exports, imports, module-resolution, require, import, err-module-not-found, err-package-path-not-exported, typescript]
symptoms:
  - "Error [ERR_MODULE_NOT_FOUND]: Cannot find module ... imported from ..."
  - "Error [ERR_MODULE_NOT_FOUND]: Cannot find package '...' imported from ..."
  - "Error [ERR_PACKAGE_PATH_NOT_EXPORTED]: Package subpath './...' is not defined by \"exports\""
  - "Error [ERR_UNSUPPORTED_DIR_IMPORT]: Directory import ... is not supported resolving ES modules"
  - "Error [ERR_REQUIRE_ESM] / require() of ES Module ... not supported"
  - "Error [ERR_REQUIRE_ASYNC_MODULE]: require() cannot be used on an ESM graph with top-level await"
  - "ReferenceError: __dirname is not defined in ES module scope / require is not defined in ES module scope"
  - "SyntaxError: Cannot use import statement outside a module / Unexpected token 'export'"
  - "MODULE_TYPELESS_PACKAGE_JSON warning"
  - "ESM 和 CommonJS 混用报错 / exports 子路径找不到 / 找不到模块"
risk: medium
---

# ESM vs CommonJS, package.json exports, and Module Resolution Errors

## When to use

Use this page when Node cannot resolve a module or refuses to load one because of module-system rules: `ERR_MODULE_NOT_FOUND`, `ERR_PACKAGE_PATH_NOT_EXPORTED`, `ERR_UNSUPPORTED_DIR_IMPORT`, `ERR_REQUIRE_ESM`, `ERR_REQUIRE_ASYNC_MODULE`, `__dirname` or `require` undefined in ESM, or a package that works in one tool and fails in Node. It covers Node 22–26 (where `require()` of synchronous ESM works by default and TypeScript type stripping is built in), `package.json` `"type"`, `"exports"`, and `"imports"`, and the CJS/ESM interop rules that also affect TypeScript and bundlers.

## 30-second triage

1. Identify the module system of the file and its nearest `package.json`:

   ```sh
   node -p "require('./package.json').type || 'commonjs (default)'"
   ls -1 package.json src/package.json 2>/dev/null
   ```

   File extension wins: `.mjs` is always ESM, `.cjs` is always CommonJS, `.mts` is ESM, `.cts` is CommonJS. `.js` and `.ts` follow the nearest `package.json` `"type"`; with no `type`, `.js` defaults to CommonJS (Node 24 still re-parses typeless `.js` as ESM when it detects ESM syntax, printing a `MODULE_TYPELESS_PACKAGE_JSON` warning).

2. Reproduce the failure with the exact import and read the full error, including the `imported from` path:

   ```sh
   node ./path/to/failing-file.mjs 2>&1 | head -15
   node --trace-require-module=all ./path/to/failing-file.cjs 2>&1 | head -20
   ```

   `--trace-require-module=all` logs every `require()` call that loads an ES module, which is the fastest way to see where CJS and ESM meet.

3. Match the error code to the branch:

   - `ERR_MODULE_NOT_FOUND` / `MODULE_NOT_FOUND`: **Missing file, extension, or package**.
   - `ERR_PACKAGE_PATH_NOT_EXPORTED` / `ERR_UNSUPPORTED_DIR_IMPORT`: **package.json exports and ESM paths**.
   - `ERR_REQUIRE_ESM` / `ERR_REQUIRE_ASYNC_MODULE`: **CJS requiring ESM**.
   - `__dirname` / `require` not defined: **ESM globals**.

## Stop the bleeding

- Do not add `"type": "module"` to a whole existing CommonJS package to fix one import; it reinterprets every `.js` file at once and breaks `require`, `__dirname`, and many config files. Convert one package or file at a time.
- Do not edit files inside `node_modules` to add extensions or `exports`; the change disappears on the next install. Use `overrides`/patches or fix the caller.
- Keep the working Node version installed. On older Node (<22.12), `require()` of ESM throws `ERR_REQUIRE_ESM`; upgrading to Node 24/26 can resolve it without code changes, while code changes can break older runtimes.
- If a build or dev server broke after adding `"type": "module"`, revert that one field first and re-run the failing command before changing anything else. To experiment safely, copy `package.json` and the failing file into `/tmp/esm-repro/` and run `node` there.

## Root cause and investigation

### Missing file, extension, or package

ESM does not guess extensions or `index.js` files. The resolver requires a full relative path with extension, or a package name:

```text
Error [ERR_MODULE_NOT_FOUND]: Cannot find module '/app/src/dep' imported from /app/src/noext.mjs
Did you mean to import "./dep.js"?
Error [ERR_MODULE_NOT_FOUND]: Cannot find package 'totally-missing-pkg' imported from /app/miss.mjs
```

Checks:

```sh
ls -l ./dep.js ./dep.ts 2>/dev/null
npm ls totally-missing-pkg
node -e "console.log(require.resolve('totally-missing-pkg'))" 2>&1 | head -3
```

Common causes:

- `import './utils'` without `.js` (or `.ts` when running TypeScript through Node's type stripping). Add the extension; with TypeScript, set `allowImportingTsExtensions` or `rewriteRelativeImportExtensions` in `tsconfig.json`.
- Importing a package that is only installed transitively. Under pnpm's isolated `node_modules` this fails; add it to `dependencies` explicitly.
- Importing a file inside a package by deep path (`pkg/internal/file.js`) that the package's `exports` map does not expose.
- `NODE_PATH` and `require`-style path tricks do not apply to ESM; use package imports (`#alias`) or relative paths.
- Case-sensitive file systems: `./Utils.js` works on macOS and fails on Linux CI.

### package.json exports and ESM paths

`exports` is the public surface of a package. When present, it overrides `main` and blocks every subpath not listed:

```text
Error [ERR_PACKAGE_PATH_NOT_EXPORTED]: Package subpath './internal.js' is not defined by "exports"
in /app/node_modules/pkg/package.json imported from /app/subpath.mjs
```

Inspect what the package actually exposes:

```sh
node -p "JSON.stringify(require('./node_modules/pkg/package.json').exports, null, 2)"
```

An `exports` map can be a single string or a conditions object. Conditions are matched in order, first match wins, so `types` goes first and `default` last:

```json
{
  "name": "my-lib",
  "version": "1.0.0",
  "type": "module",
  "exports": {
    ".": {
      "types": "./dist/index.d.ts",
      "import": "./dist/index.js",
      "require": "./dist/index.cjs"
    },
    "./utils": "./dist/utils.js",
    "./package.json": "./package.json"
  }
}
```

- Node's default conditions are `node`, `import` (for ESM) or `require` (for CJS), and `default`. Bundlers add `browser`, `development`, `production`, and others; custom conditions can be passed with `node --conditions=development` (`-C`).
- Directory imports fail in ESM: `ERR_UNSUPPORTED_DIR_IMPORT: Directory import '/app/src/dir' is not supported resolving ES modules ... Did you mean to import "./dir/index.js"?` Point at the file explicitly.
- Targets must start with `./`; a bare target triggers `ERR_INVALID_PACKAGE_TARGET`. Invalid JSON or a non-object `exports` triggers `ERR_INVALID_PACKAGE_CONFIG`.
- `"main"` still matters for old tools; `"module"` is a bundler convention that Node ignores. If `exports` exists, keep `main` pointing at a valid CJS or ESM entry for legacy consumers.
- Private internal aliases use `"imports"` in `package.json`: `"#config": "./src/config.js"` and `import cfg from '#config'`.

### CJS requiring ESM, and ESM importing CJS

Node 22.12+ (including 24 and 26) allows `require()` of synchronous ES modules by default, so a plain `require('./esm.mjs')` returns the module namespace object. Limits:

- An ESM graph containing top-level `await` throws `ERR_REQUIRE_ASYNC_MODULE: require() cannot be used on an ESM graph with top-level await. Use import() instead.` Use dynamic `await import()` from CJS, or move the `await` inside an exported async function.
- `--no-require-module` disables the feature. On Node older than 22.12, `require()` of ESM throws `ERR_REQUIRE_ESM`.
- Requiring ESM does not give you `require` or `__dirname` inside the ESM file; it only lets the CJS caller load it.

Going the other way, ESM can import a CommonJS module, but named imports only work when Node can statically detect the export names:

```text
SyntaxError: Named export 'a' not found. The requested module './c.cjs' is a CommonJS module,
which may not support all module.exports as named exports.
```

`module.exports = { a: 1 }` is not statically analyzable; use a default import (`import c from './c.cjs'`) or make the CJS file assign `exports.a = 1`. Importing a `.cjs` file from ESM always works through the default export.

### ESM globals: `__dirname`, `__filename`, and `require`

ESM has no `require`, `module`, `exports`, `__dirname`, or `__filename`. Node reports:

```text
ReferenceError: __dirname is not defined in ES module scope
ReferenceError: require is not defined in ES module scope, you can use import instead
```

Use the ESM equivalents in Node 20.11+:

```js
import { fileURLToPath } from 'node:url';
import { createRequire } from 'node:module';
import path from 'node:path';

const here = import.meta.dirname;              // directory of the current file
const file = import.meta.filename;             // full path of the current file
const require = createRequire(import.meta.url); // only when a CJS-only dependency needs it
```

`import.meta.resolve('./x.js')` resolves a specifier using ESM rules. Avoid deriving paths from `process.cwd()`, which depends on where the process was started.

### Dual package hazard and TypeScript type stripping

- **Dual packages**: publishing both `import` and `require` builds means a consumer can load two copies of the same library, each with its own module-level state, caches, and classes, so `instanceof` fails. Prefer one ESM build (modern Node can `require()` it) or a single CJS core with a thin ESM wrapper.
- **Node type stripping (Node 24/26)**: running `.ts` directly removes types without type-checking. Only erasable syntax works; `enum`, `namespace`, and parameter properties throw `ERR_UNSUPPORTED_TYPESCRIPT_SYNTAX: TypeScript enum is not supported in strip-only mode` unless you pass `--experimental-transform-types`. Type-only imports must use `import type`, or Node leaves a runtime import that fails with "does not provide an export named". Relative imports still need extensions (`.ts` or `.js` with `rewriteRelativeImportExtensions`), and `tsconfig.json` path aliases are not applied. Use `tsc`/`tsx`/Vite when you need those features.

## Solutions

### Safe default

1. Fix relative imports first. Add explicit extensions and point directory imports at `index.js`/`index.ts`:

   ```js
   import { helper } from './lib/helper.js';
   import { config } from './config/index.js';
   ```

2. Declare every package you import in `package.json` and install it. If a dependency uses `exports`, import only its documented entry points (`pkg` or `pkg/subpath`), and check `exports` in `node_modules/pkg/package.json` when unsure.

3. Replace CommonJS globals in ESM files with `import.meta.dirname`, `import.meta.filename`, and `createRequire(import.meta.url)` as shown above.

4. When publishing a dual-format package, define an explicit `exports` map with `types`, `import`, `require`, and `default`, keep `main` for legacy tools, and test both entry points:

   ```sh
   node -e "import('my-lib').then(m => console.log(Object.keys(m)))"
   node -e "console.log(Object.keys(require('my-lib')))"
   ```

5. When converting an existing CJS package to ESM, rename the package's own files and configs in one change: `.js` files become ESM once `"type": "module"` is set, so rename CJS-only config files to `.cjs` (for example `postcss.config.cjs`, `jest.config.cjs`) and replace `require`/`module.exports` with `import`/`export`.

### Alternatives and trade-offs

- **Stay CommonJS**: remove `"type": "module"` or set `"type": "commonjs"`, use `require()` and `module.exports`, and load ESM-only dependencies with dynamic `await import('esm-only-pkg')`. Lowest risk for older tooling; loses top-level await and ESM-only packages at require time.
- **Single ESM package with `require(esm)`**: one build, no dual-package hazard, works for `require()` callers on Node 22.12+ and modern bundlers. Breaks callers stuck on Node 20 or older; state the supported Node range in `engines`.
- **Dual build (ESM + CJS)**: generate both with a bundler or `tsc` (`module: nodenext` produces one format per file; bundlers like esbuild/tsup/tsdown emit both). Maximum compatibility, but you must test both entry points and avoid shared mutable state across the two copies.
- **ESM wrapper around CJS core**: keep all logic in CJS and add a small `.mjs` wrapper that re-exports it. Avoids dual state and lets ESM consumers import named exports. Extra file and a build step to maintain.
- **TypeScript with `moduleResolution: "nodenext"`**: mirrors Node's rules exactly (extensions required, `exports` respected). `"bundler"` is easier but allows imports that Node will reject at runtime; see [TypeScript, Vite, and webpack Build Errors](./typescript-vite-webpack-build-errors.md).

## Verify the fix

```sh
# ESM entry point loads
node --input-type=module -e "import('my-lib').then(m => console.log('esm ok', Object.keys(m)))"
# CJS entry point loads (Node 22.12+ can also require synchronous ESM)
node -e "console.log('cjs ok', Object.keys(require('my-lib')))"
# no typeless-package warnings remain
node ./src/index.js 2>&1 | rg "MODULE_TYPELESS_PACKAGE_JSON|ERR_" || echo "clean"
# every file in the package parses under its intended format
node --check ./dist/index.js && node --check ./dist/index.cjs
```

Passing result: both entry points load, no `ERR_*` or `MODULE_TYPELESS_PACKAGE_JSON` lines appear, and `node --check` accepts each emitted file. For a TypeScript project, run `npx tsc --noEmit` with the same `module`/`moduleResolution` settings your runtime uses.

## Rollback and aftercare

- Revert the `"type"` field change or restore the previous files; open a new shell if you had exported `NODE_OPTIONS=--no-require-module` or `--experimental-transform-types`.
- Remove `overrides` or patch entries added for a workaround once the dependency is fixed upstream.
- Aftercare: record the supported Node range in `engines`, add `"type"` explicitly to every `package.json` (even `"commonjs"`), keep `exports` maps tested in CI with both `import()` and `require()`, and add a lint rule or review check so relative ESM imports include extensions.

## Common mistakes

- Adding `"type": "module"` repo-wide to fix one import, then discovering every `.js` config and `require()` call broke.
- Adding `.js` to imports in a CommonJS project; CJS resolution does not require it and extensionless imports still work there.
- Editing `node_modules/<pkg>/package.json` to expose a blocked subpath; the next install overwrites it.
- Using `__dirname` or `require` in ESM and "fixing" it by copying them from a random global shim instead of `import.meta.dirname` / `createRequire`.
- Assuming named imports from any CJS module work; only statically analyzable `exports.x = ...` assignments are detected.
- Publishing a dual package with separate mutable state in the ESM and CJS builds.
- Requiring an ESM module with top-level await; use `await import()` instead.
- Using `tsconfig` path aliases or extensionless imports with Node's built-in type stripping; Node ignores both.

## Official documentation

- [Node.js: Packages](https://nodejs.org/api/packages.html) — `"type"`, `"exports"`, `"imports"`, conditional exports, and package resolution rules.
- [Node.js: Modules: ECMAScript modules](https://nodejs.org/api/esm.html) — ESM resolution, `import.meta`, top-level await, and interop details.
- [TypeScript: Modules Reference](https://www.typescriptlang.org/docs/handbook/modules/reference.html) — how `module` and `moduleResolution` map to Node ESM and CJS behavior.

## Related pages

- [TypeScript, Vite, and webpack Build Errors](./typescript-vite-webpack-build-errors.md)
- [npm, pnpm, Yarn, and Bun: Package Managers, Lockfiles, and Installs](./package-managers-lockfiles-and-installs.md)
- [Install Node.js and Switch Versions](./install-and-switch-node.md)
- [Debugging, Profiling, Heap, and Memory Problems](./debugging-profiling-and-memory.md)
