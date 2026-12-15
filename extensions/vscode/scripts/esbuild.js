const fs = require("fs");
const path = require("path");
const { resolve } = path;

const { writeBuildTimestamp } = require("./utils");

const esbuild = require("esbuild");

const flags = process.argv.slice(2);

const esbuildConfig = {
  entryPoints: ["src/extension.ts"],
  bundle: true,
  outfile: "out/extension.js",
  external: ["vscode", "esbuild", "./xhr-sync-worker.js"],
  format: "cjs",
  platform: "node",
  sourcemap: flags.includes("--sourcemap"),
  // The CLI resolves `core/*.js` specifiers against TypeScript source through
  // this list; the extension bundles core the same way (via the node_modules
  // symlink into ../../core), so it needs the identical resolution.
  resolveExtensions: [".ts", ".tsx", ".js", ".jsx", ".json"],
  loader: {
    // eslint-disable-next-line @typescript-eslint/naming-convention
    ".node": "file",
  },

  // To allow import.meta.path for transformers.js
  // https://github.com/evanw/esbuild/issues/1492#issuecomment-893144483
  inject: ["./scripts/importMetaUrl.js"],
  define: { "import.meta.url": "importMetaUrl" },
  supported: { "dynamic-import": false },
  metafile: true,
  plugins: [
    {
      name: "on-end-plugin",
      setup(build) {
        build.onEnd((result) => {
          if (result.errors.length > 0) {
            console.error("Build failed with errors:", result.errors);
            throw new Error(result.errors);
          } else {
            try {
              fs.writeFileSync(
                "./build/meta.json",
                JSON.stringify(result.metafile, null, 2),
              );
            } catch (e) {
              console.error("Failed to write esbuild meta file", e);
            }
            copyRuntimeAssets();
            console.log("VS Code Extension esbuild complete"); // used verbatim in vscode tasks to detect completion
          }
        });
      },
    },
  ],
};

// Native addons and worker files are loaded by path at runtime, so esbuild
// cannot inline them. Copy them beside the bundle after every build.
function copyRuntimeAssets() {
  const { mkdirSync, copyFileSync, cpSync, existsSync } = fs;
  // jsdom spawns this worker through require.resolve("./xhr-sync-worker.js")
  const xhrWorker = path.join(
    __dirname,
    "../node_modules/jsdom/lib/jsdom/living/xhr/xhr-sync-worker.js",
  );
  if (existsSync(xhrWorker))
    copyFileSync(xhrWorker, path.join(__dirname, "../out/xhr-sync-worker.js"));
  // sqlite3 native binding: bindings() probes <root>/out/Release/ and <root>/build/Release/
  const sqliteNode = path.join(
    __dirname,
    "../node_modules/sqlite3/build/Release/node_sqlite3.node",
  );
  if (existsSync(sqliteNode)) {
    mkdirSync(path.join(__dirname, "../out/Release"), { recursive: true });
    copyFileSync(
      sqliteNode,
      path.join(__dirname, "../out/Release/node_sqlite3.node"),
    );
  }
  // tree-sitter runtime: the wasm and its grammars are opened by path at
  // runtime, so they must sit beside the bundle.
  const tsWasm = path.join(__dirname, "../../../core/vendor/tree-sitter.wasm");
  if (existsSync(tsWasm))
    copyFileSync(tsWasm, path.join(__dirname, "../out/tree-sitter.wasm"));
  const tsGrammars = path.join(
    __dirname,
    "../../../core/node_modules/tree-sitter-wasms/out",
  );
  if (existsSync(tsGrammars)) {
    mkdirSync(path.join(__dirname, "../out/tree-sitter-wasms"), {
      recursive: true,
    });
    for (const f of fs.readdirSync(tsGrammars)) {
      if (f.endsWith(".wasm"))
        copyFileSync(
          path.join(tsGrammars, f),
          path.join(__dirname, "../out/tree-sitter-wasms", f),
        );
    }
  }
  // onnxruntime native runtime (~92MB): the embedding path loads it by path,
  // keep only the current platform's binaries.
  const onnxSrc = path.join(
    __dirname,
    "../../../core/node_modules/onnxruntime-node/bin",
  );
  if (existsSync(onnxSrc)) {
    const osName =
      { linux: "linux", darwin: "darwin", win32: "win32" }[process.platform] ??
      "linux";
    cpSync(onnxSrc, path.join(__dirname, "../bin"), {
      recursive: true,
      dereference: true,
    });
    for (const other of ["darwin", "linux", "win32"]) {
      if (other === osName) continue;
      const p = path.join(__dirname, "../bin/napi-v3", other);
      if (existsSync(p)) fs.rmSync(p, { recursive: true, force: true });
    }
    if (osName === "linux") {
      for (const f of [
        "libonnxruntime_providers_cuda.so",
        "libonnxruntime_providers_shared.so",
        "libonnxruntime_providers_tensorrt.so",
      ]) {
        const fp = path.join(__dirname, "../bin/napi-v3/linux/x64", f);
        if (existsSync(fp)) fs.rmSync(fp);
      }
    }
  }
  // Tokenizer workers and the ollama starter: core spawns them by path.
  for (const f of [
    "llamaTokenizerWorkerPool.mjs",
    "llamaTokenizer.mjs",
    "tiktokenWorkerPool.mjs",
  ]) {
    const src = path.join(__dirname, "../../../core/llm", f);
    if (existsSync(src)) copyFileSync(src, path.join(__dirname, "../out", f));
  }
  const ollamaSh = path.join(__dirname, "../../../core/util/start_ollama.sh");
  if (existsSync(ollamaSh))
    copyFileSync(ollamaSh, path.join(__dirname, "../out/start_ollama.sh"));
  // Prebuilt binaries the indexer/search load by path
  for (const mod of ["@lancedb", "@vscode/ripgrep", "workerpool"]) {
    const from = path.join(__dirname, "../node_modules", mod);
    const to = path.join(__dirname, "../out/node_modules", mod);
    if (existsSync(from) && !existsSync(to)) {
      mkdirSync(path.dirname(to), { recursive: true });
      cpSync(from, to, { recursive: true, dereference: true });
    }
  }
}

void (async () => {
  // Create .buildTimestamp.js before starting the first build
  writeBuildTimestamp();
  // Bundles the extension into one file
  if (flags.includes("--watch")) {
    const ctx = await esbuild.context(esbuildConfig);
    await ctx.watch();
  } else if (flags.includes("--notify")) {
    const inFile = esbuildConfig.entryPoints[0];
    const outFile = esbuildConfig.outfile;

    // The watcher automatically notices changes to source files
    // so the only thing it needs to be notified about is if the
    // output file gets removed.
    if (fs.existsSync(outFile)) {
      console.log("VS Code Extension esbuild up to date");
      return;
    }

    fs.watchFile(outFile, (current, previous) => {
      if (current.size > 0) {
        console.log("VS Code Extension esbuild rebuild complete");
        fs.unwatchFile(outFile);
        process.exit(0);
      }
    });

    console.log("Triggering VS Code Extension esbuild rebuild...");
    writeBuildTimestamp();
  } else {
    await esbuild.build(esbuildConfig);
  }
})();
