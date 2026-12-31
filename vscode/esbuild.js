const esbuild = require("esbuild")

const production = process.argv.includes("--production")
const watch = process.argv.includes("--watch")
const test = process.argv.includes("--test")

async function main() {
  if (test) {
    await esbuild.build({
      entryPoints: ["test/acp.test.ts"],
      bundle: true,
      platform: "node",
      format: "cjs",
      target: "node20",
      outfile: "dist/test/acp.test.cjs",
      sourcemap: true,
      external: ["vscode"],
    })
    await esbuild.build({
      entryPoints: ["test/mock-agent.mjs"],
      bundle: true,
      platform: "node",
      format: "cjs",
      target: "node20",
      outfile: "dist/test/mock-agent.cjs",
    })
    return
  }

  const ctx = await esbuild.context({
    entryPoints: ["src/extension.ts"],
    bundle: true,
    format: "cjs",
    platform: "node",
    target: "node20",
    outfile: "dist/extension.js",
    external: ["vscode"],
    sourcemap: !production,
    minify: production,
  })
  if (watch) {
    await ctx.watch()
  } else {
    await ctx.rebuild()
    await ctx.dispose()
  }
}

main().catch((error) => {
  console.error(error)
  process.exit(1)
})
