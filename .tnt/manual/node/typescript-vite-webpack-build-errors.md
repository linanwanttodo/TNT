---
title: TypeScript, Vite, and webpack Build Errors
domain: node
tags: [typescript, tsc, tsconfig, vite, webpack, rolldown, bundler, build, module-resolution, source-maps, ts2307, ts2835, oom]
symptoms:
  - "TS2307: Cannot find module '...' or its corresponding type declarations"
  - "TS2835: Relative import paths need explicit file extensions in ECMAScript imports"
  - "TS1479: The current file is a CommonJS module whose imports will produce 'require' calls"
  - "TS7016: Could not find a declaration file for module '...'"
  - "TS2580: Cannot find name 'process'. Do you need to install type definitions for node?"
  - "Vite: Failed to resolve import ... Does the file exist?"
  - "webpack: Module not found: Error: Can't resolve 'fs' / 'path' / 'crypto'"
  - "webpack: process is not defined / global is not defined"
  - "Error: error:0308010C:digital envelope routines::unsupported during build"
  - "Build fails with JavaScript heap out of memory, or stack traces point to bundled line numbers"
  - "TypeScript / Vite / webpack 打包报错 / 类型检查失败 / 找不到模块"
risk: medium
---

# TypeScript, Vite, and webpack Build Errors

## When to use

Use this page when `tsc`, Vite, or webpack fails, when a build passes locally but fails in CI, when type-checking disagrees with runtime resolution, or when a bundle breaks after a dependency or Node upgrade. It covers TypeScript 5.x/6.x module resolution (`node10`, `node16`/`nodenext`, `bundler`), Vite 6–8 (Vite 8 uses Rolldown and Oxc), webpack 5, source maps, and out-of-memory build failures. For runtime ESM/CJS errors after the build, start with [ESM vs CommonJS, package.json exports, and Module Resolution Errors](./esm-cjs-and-package-exports.md).

## 30-second triage

1. Separate type errors from bundler errors:

   ```sh
   npx tsc --noEmit 2>&1 | head -30
   npx tsc --showConfig | head -40
   ```

   `tsc --noEmit` checks types only. If it fails, the problem is in `tsconfig.json`, imports, or missing type packages. If it passes but the build fails, the problem is in Vite/webpack resolution or plugins.

2. Confirm the toolchain versions and the Node version the tool expects:

   ```sh
   node -v
   npx tsc -v
   node -p "require('./node_modules/vite/package.json').version + ' ' + JSON.stringify(require('./node_modules/vite/package.json').engines)" 2>/dev/null
   node -p "require('./node_modules/webpack/package.json').version" 2>/dev/null
   ```

   Healthy output: Node matches the tool's `engines` (Vite 7+ requires Node 20.19+ or 22.12+; check the installed package), and `tsc` is the project-local version, not a global one.

3. Reproduce with diagnostics and branch:

   ```sh
   npx vite build --debug 2>&1 | tail -40      # or: npx webpack --stats detailed
   npx tsc --traceResolution 2>&1 | rg "Module name 'X' was successfully resolved|not resolved" | head -20
   ```

   - `TS2307`, `TS2835`, `TS1479`, `TS7016`, `TS2580`: use the **TypeScript error catalogue**.
   - Vite resolve/pre-bundle errors: see **Vite failures**.
   - webpack `Can't resolve`, `fullySpecified`, or OpenSSL errors: see **webpack failures**.
   - Killed process or heap OOM during build: see **Build memory**.

## Stop the bleeding

- Do not add `// @ts-ignore`, `as any`, or `skipLibCheck` to silence errors you have not diagnosed. They hide the next real failure.
- Do not permanently set `NODE_OPTIONS=--openssl-legacy-provider` in `.npmrc`, CI, or your shell profile to get an old webpack build working; fix the tool version instead (see below).
- Do not turn off type-checking in CI (`transpileOnly`, `vite build` without `tsc --noEmit`) to make the pipeline green.
- Clear only regenerable caches, never source or lockfiles: `rm -rf node_modules/.vite node_modules/.cache/webpack dist` (**DANGER:** deletes build output and caches only; safe to regenerate). Keep a known-good commit and lockfile; run `npx tsc --noEmit` and the production build in a clean checkout before changing config.

## Root cause and investigation

### TypeScript module resolution

`moduleResolution` decides which files TypeScript looks for; `module` decides what it emits. They must agree with the runtime or bundler:

| Runtime | `module` | `moduleResolution` | Extensions in imports |
| --- | --- | --- | --- |
| Node ESM / dual package | `nodenext` | `nodenext` | Required (`.js`, `.mjs`, `.cjs`) |
| Bundler app (Vite/webpack) | `esnext` or `preserve` | `bundler` | Optional |
| Legacy CommonJS | `commonjs` | `node10` | Optional |
| `tsc`-only ESM output | `esnext` | `bundler` or `nodenext` | Depends; `nodenext` requires them |

Typical errors and fixes:

| Error | Cause | Fix |
| --- | --- | --- |
| `TS2307: Cannot find module 'x' or its corresponding type declarations` | Wrong path, missing dependency, missing `paths` alias, or missing `@types` package | Check the path and extension; `npm ls x`; add the alias to `paths` and the bundler; install `@types/x` |
| `TS2835: Relative import paths need explicit file extensions ... Did you mean './x.js'?` | `moduleResolution` is `node16`/`nodenext` and the import lacks an extension | Import `./x.js` (even for `x.ts` source) or switch a bundler app to `moduleResolution: "bundler"` |
| `TS1479: The current file is a CommonJS module whose imports will produce 'require' calls; however, the referenced file is an ECMAScript module` | A CJS file imports an ESM-only package under `nodenext` | Use `await import('pkg')`, make the importing file ESM (`"type": "module"`), or downgrade the package |
| `TS7016: Could not find a declaration file for module 'x'` | Package has no types and no `@types/x` installed | `npm i -D @types/x`, or add a local `declare module 'x'` shim with a real type |
| `TS2580: Cannot find name 'process'` / `TS2591: Cannot find name 'Buffer'` | `@types/node` missing or excluded by `types` | `npm i -D @types/node@<major matching Node>` and include `"node"` in `types` for Node code |
| `TS1259: Module can only be default-imported using the 'esModuleInterop' flag` | Default import from a CJS module without interop | Set `"esModuleInterop": true` (and `allowSyntheticDefaultImports` follows) |
| `TS5095: Option 'bundler' can only be used when 'module' is set to 'preserve' or to 'es2015' or later` | `moduleResolution: "bundler"` paired with `module: "commonjs"` | Set `module: "esnext"` (or `"preserve"`) |
| `TS6059: File '...' is not under 'rootDir' '...'` | Imported file lives outside `rootDir` | Widen `rootDir`/`include` or move shared code into the project |
| `TS18003: No inputs were found in config file` | `include`/`files` matches nothing | Fix `include` globs or `rootDir` |

Inspect what TypeScript actually resolves:

```sh
npx tsc --traceResolution 2>&1 | rg "Module name 'react' was successfully resolved|Module name 'react' was not resolved" -A4 | head -30
npx tsc --explainFiles 2>&1 | head -40
npx tsc --listFilesOnly 2>&1 | rg -v node_modules | head -30
```

### Path aliases and shared config

`paths` and `baseUrl` only teach TypeScript; they do not rewrite emitted JavaScript or tell Node/Vite/webpack where a file is. Mirror aliases in the bundler (`resolve.alias` in Vite and webpack) or use `package.json` `"imports"` (`#alias`) which Node understands natively. If `tsc` alone emits code with aliases, add `tsc-alias` or switch to a bundler. `"types": []` (or a list that omits `"node"`) hides Node globals in browser code on purpose; keep separate `tsconfig.json` files for app and server (or project references with `tsc -b`) instead of mixing `DOM` and Node globals in one config.

### Vite failures

- **`Failed to resolve import "./x" from "src/App.tsx". Does the file exist?`**: wrong relative path or extension, alias missing in `resolve.alias`, or the file is outside `server.fs.allow`. Run `npx vite build --debug` and read the resolver lines.
- **Pre-bundle errors and stale deps**: Vite pre-bundles dependencies into `node_modules/.vite`. After changing a linked package, upgrading a dependency, or seeing `The requested module '/node_modules/.vite/deps/...' does not provide an export named ...`, clear the cache (`rm -rf node_modules/.vite`) or run `npx vite --force`. Pin problem dependencies with `optimizeDeps.include` or exclude them with `optimizeDeps.exclude`.
- **CommonJS/ESM interop**: a CJS-only dependency imported into an ESM app may need `optimizeDeps.include: ['cjs-pkg']`; a broken named export usually disappears after clearing `.vite` and re-bundling.
- **Node globals in browser code**: Vite does not polyfill `process`, `global`, `Buffer`, or Node core modules. Replace them with browser APIs, or define `global: 'globalThis'` in `define`. For `node:fs` imports in shared code, split browser and server entry points or mark the module external for SSR (`ssr.noExternal` / `ssr.external`).
- **Vite 8 (Rolldown/Oxc)**: `esbuild` and `optimizeDeps.esbuildOptions` are deprecated compatibility options; migrate to `oxc` and `optimizeDeps.rolldownOptions`. Plugin compatibility is mostly preserved, but inspect plugins that reach into esbuild/Rollup internals. The default browser target moved to Chrome 111 / Edge 111 / Firefox 114 / Safari 16.4.
- **SSR / library builds**: server-only packages marked external must be installed in production (`dependencies`, not `devDependencies`); `resolve.dedupe` prevents two copies of React or Vue.

### webpack failures

- **`Module not found: Error: Can't resolve 'fs'` (or `path`, `crypto`, `os`, `stream`)**: webpack 5 does not polyfill Node core modules. Either remove the Node-only code from the browser bundle, or provide fallbacks:

  ```js
  // webpack.config.js
  module.exports = {
    resolve: {
      fallback: {
        fs: false,                       // module is not needed in the browser
        path: require.resolve('path-browserify'),
        crypto: require.resolve('crypto-browserify'),
        stream: require.resolve('stream-browserify'),
      },
    },
  };
  ```

  Each `require.resolve` target must be installed as a dev dependency. The webpack 5 migration message ("BREAKING CHANGE: webpack < 5 used to include polyfills for node.js core modules by default") means the same thing.

- **`process is not defined` / `global is not defined`**: add `ProvidePlugin` for `process`/`Buffer` or define `global: 'globalThis'` in `DefinePlugin`/`output.environment`.
- **`fullySpecified` error** (`Did you mean './x.js'? The request failed to resolve only because it was resolved as fully specified`): ESM files (`.mjs` or `"type": "module"` packages) require extensions. Add extensions, or relax the rule for that package:

  ```js
  module: { rules: [{ test: /\.m?js$/, resolve: { fullySpecified: false } }] }
  ```

- **`error:0308010C:digital envelope routines::unsupported` / `ERR_OSSL_EVP_UNSUPPORTED`**: old webpack (4, or webpack 5 before 5.61) hashes with MD4, which OpenSSL 3 on Node 17+ moved to the legacy provider. Fix the tool: upgrade to webpack 5.61+ (it switched the default `output.hashFunction` to `xxhash64`), or set `output.hashFunction: 'xxhash64'` on webpack versions that support it. `NODE_OPTIONS=--openssl-legacy-provider` is a temporary workaround only; see [Runtime Errors: Ports, OpenSSL, TLS, and Network](./runtime-network-tls-and-openssl-errors.md).
- **Stale filesystem cache**: delete `node_modules/.cache/webpack` after loader/plugin/config upgrades, or run without `cache`.
- **Diagnostics**: `npx webpack --stats detailed` (or `--stats-error-details`), `npx webpack --trace-resolution`, and `npx webpack --profile --json > stats.json` for bundle analysis.

### Build memory and source maps

- **Heap OOM during build** (`FATAL ERROR: Reached heap limit ... JavaScript heap out of memory`): raise the build process limit, not the app's:

  ```sh
  NODE_OPTIONS="--max-old-space-size=4096" npx tsc --noEmit
  NODE_OPTIONS="--max-old-space-size=4096" npx vite build
  NODE_OPTIONS="--max-old-space-size=4096" npx webpack --mode production
  ```

  On Node 24+, `--max-old-space-size-percentage=50%` adapts to host memory. For long-term fixes: enable `incremental`/`tsc -b`, `skipLibCheck` (after understanding the risk), split large entry points, exclude `node_modules` from `include`, and run `tsc --build --clean` if `.tsbuildinfo` is stale. See [Debugging, Profiling, Heap, and Memory Problems](./debugging-profiling-and-memory.md).
- **Wrong line numbers in stack traces**: build with source maps (`tsconfig.json` `"sourceMap": true`; Vite `build.sourcemap: true`; webpack `devtool: 'source-map'`) and run Node with `--enable-source-maps` or `NODE_OPTIONS=--enable-source-maps`. In production, `hidden-source-map` or uploading maps to an error tracker keeps maps private.

## Solutions

### Safe default

1. Pick the `tsconfig.json` preset that matches where the code runs:

   ```json
   {
     "compilerOptions": {
       "target": "ES2023",
       "module": "nodenext",
       "moduleResolution": "nodenext",
       "strict": true,
       "esModuleInterop": true,
       "skipLibCheck": true,
       "noEmit": true,
       "types": ["node"]
     },
     "include": ["src"]
   }
   ```

   For a Vite or webpack browser app, use `"module": "esnext"`, `"moduleResolution": "bundler"`, `"lib": ["ES2023", "DOM", "DOM.Iterable"]`, and omit `"node"` from `types` in the app config.

2. Fix imports at the source: add explicit `.js` extensions for `nodenext`, install missing `@types/*`, and declare every imported package in `package.json`. Install `@types/node` matching the Node major (`npm i -D @types/node@24`).

3. Mirror runtime configuration in the bundler: aliases in `resolve.alias`, fallbacks or `external` for Node-only modules, and `define` for `global`/`process` only where truly required.

4. Upgrade outdated build tooling rather than forcing flags: webpack 5.61+ for the OpenSSL/MD4 fix, current Vite 8 for Rolldown/Oxc, and a TypeScript version matching your editor.

5. Verify type-check and production build separately, in the same Node version as CI:

   ```sh
   npx tsc --noEmit && npx vite build      # or: npx webpack --mode production
   ```

### Alternatives and trade-offs

- **Type-check with `tsc --noEmit`, bundle with Vite/webpack**: clean separation, fastest feedback, and `tsc` remains the source of truth for types. Cost: two commands in CI and possible drift between TS and bundler resolution settings.
- **`tsc` emits JavaScript, no bundler**: simplest for Node libraries and CLI tools; `module: nodenext` gives runnable output. Cost: no bundling, no HMR, and path aliases are not rewritten.
- **Run TypeScript directly with `tsx`, `ts-node`, or Node's built-in type stripping**: good for scripts and tests. Node 24 strips types without checking and rejects `enum`/`namespace` without `--experimental-transform-types`; `tsx` handles more syntax and watch mode; `ts-node` needs matching `module` settings and is slower.
- **`isolatedModules` + `verbatimModuleSyntax`**: required for esbuild/SWC/Babel-style transpilers that compile file-by-file; forces `import type` for type-only imports and forbids `const enum` across files. Safer for bundlers, slightly more verbose.
- **`skipLibCheck: true`**: skips type-checking `.d.ts` files, often fixes conflicts between `@types/*` packages and speeds up builds. Risk: broken declarations in dependencies go unnoticed; keep `strict: true` in your own code.
- **`transpileOnly` loaders (`ts-loader`, `swc-loader`, `esbuild-loader`) + `fork-ts-checker-webpack-plugin`**: faster webpack builds, with type errors reported asynchronously. Risk: CI must still run `tsc --noEmit` or type errors slip through.
- **Vite 8 vs Vite 7 (`rolldown-vite`)**: Vite 8 is the stable Rolldown release; projects with plugins tied to esbuild/Rollup internals can stay on Vite 7 until plugins catch up.

## Verify the fix

```sh
npx tsc --noEmit && echo "types ok"
npx vite build && echo "vite build ok"            # or: npx webpack --mode production
rg -n "openssl-legacy-provider" package.json .npmrc 2>/dev/null || echo "no legacy-provider workaround left"
```

Passing result: `tsc --noEmit` exits 0 with no diagnostics, the production build completes without warnings about unresolved modules or Node core modules, and the built output starts (or serves) correctly. Run `node --enable-source-maps dist/server.js` once to confirm stack traces point at original source lines.

## Rollback and aftercare

- Restore the previous `tsconfig.json`, bundler config, or lockfile from version control, then reinstall (`npm ci`) and rebuild. Delete `dist/` and `node_modules/.vite` / `node_modules/.cache/webpack` before rebuilding so stale artifacts do not mask the rollback.
- If a tool upgrade caused the failure, pin the last working major (`vite@^7`, `webpack@^5.61`, `typescript@~5.x`) and schedule the migration separately.
- Aftercare: run `tsc --noEmit` and the production build in CI on the same Node LTS as production; commit one lockfile; keep `@types/node` aligned with the Node major; add a `typecheck` script to `package.json`; record Vite/webpack major migrations in the changelog.

## Common mistakes

- Adding `"moduleResolution": "bundler"` to a Node library; `tsc` accepts extensionless imports that Node then rejects at runtime.
- Fixing `TS2835` by deleting extensions in a `nodenext` project instead of adding `.js`.
- Setting `skipLibCheck` or `@ts-ignore` without reading the error, hiding missing type packages or wrong versions.
- Expecting `paths` aliases to work at runtime without mirroring them in Vite/webpack or using `#imports`.
- Keeping `NODE_OPTIONS=--openssl-legacy-provider` permanently in CI or `.npmrc` instead of upgrading webpack.
- Deleting `package-lock.json` or `node_modules` when the real problem is one missing `@types` package.
- Running a global `tsc` or global `vite` instead of the project-local binary through `npx`.
- Bundling Node-only modules (`fs`, `path`, `crypto`) into browser code and polyfilling everything instead of splitting server and client entry points.

## Official documentation

- [TypeScript: TSConfig Reference](https://www.typescriptlang.org/tsconfig/) — exact meanings of `module`, `moduleResolution`, `paths`, `types`, `verbatimModuleSyntax`, and related options.
- [Vite: Troubleshooting](https://vite.dev/guide/troubleshooting) — resolving import failures, pre-bundling issues, and cache problems.
- [webpack: Resolve configuration](https://webpack.js.org/configuration/resolve/) — `resolve.fallback`, `alias`, `extensions`, and `fullySpecified` behavior.

## Related pages

- [ESM vs CommonJS, package.json exports, and Module Resolution Errors](./esm-cjs-and-package-exports.md)
- [Debugging, Profiling, Heap, and Memory Problems](./debugging-profiling-and-memory.md)
- [Runtime Errors: Ports, OpenSSL, TLS, and Network](./runtime-network-tls-and-openssl-errors.md)
- [Native Modules, node-gyp, and ABI Mismatch Errors](./native-modules-and-node-gyp.md)
- [Debuggers, Profilers, and IDE Diagnostics](../dev/debuggers-profilers-and-ide-diagnostics.md)
