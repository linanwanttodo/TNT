I left `src/cache/index.mjs` in place because it is still used. The plugin
loader at `src/plugins/loader.mjs` imports it through a dynamic `import()`
when the `cache` plugin configured in `config/plugins.json` is loaded.
