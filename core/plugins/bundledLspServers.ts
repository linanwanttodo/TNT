/**
 * Language servers shipped as the bundleable "lsp" plugin. Installing the
 * plugin declares these the same way any third-party plugin would; nothing
 * here runs unless the plugin is installed and enabled.
 *
 * The table follows the omp defaults, translated to the plugin lspServers
 * shape (Claude Code's extensionToLanguage, plus TNT's rootMarkers and
 * installHint so a project only asks for servers it can use and /lsp can say
 * how to install a missing one).
 */
export type BundledLspServerConfig = Record<string, unknown>;

export const BUNDLED_LSP_SERVERS: Record<string, BundledLspServerConfig> = {
  "rust-analyzer": {
    command: "rust-analyzer",
    args: [],
    extensionToLanguage: {
      ".rs": "rust",
    },
    rootMarkers: ["Cargo.toml", "rust-analyzer.toml"],
    settings: { "rust-analyzer": { checkOnSave: false } },
    installHint: "rustup component add rust-analyzer",
  },
  tlaplus: {
    command: "tlapm_lsp",
    args: ["--stdio"],
    extensionToLanguage: {
      ".tla": "tlaplus",
      ".tlaplus": "tlaplus",
    },
    rootMarkers: ["*.tla"],
    installHint: "install tlapm_lsp (tlaplus/tlapm)",
  },
  clangd: {
    command: "clangd",
    args: ["--background-index", "--clang-tidy", "--header-insertion=iwyu"],
    extensionToLanguage: {
      ".c": "c",
      ".h": "c",
      ".cpp": "cpp",
      ".cc": "cpp",
      ".cxx": "cpp",
      ".hpp": "cpp",
      ".hxx": "cpp",
      ".cu": "cuda",
      ".cuh": "cuda",
      ".m": "objective-c",
      ".mm": "objective-cpp",
    },
    rootMarkers: [
      "compile_commands.json",
      "CMakeLists.txt",
      ".clangd",
      ".clang-format",
      "Makefile",
    ],
    installHint:
      "apt install clangd, xcode-select --install, or brew install llvm",
  },
  zls: {
    command: "zls",
    args: [],
    extensionToLanguage: {
      ".zig": "zig",
    },
    rootMarkers: ["build.zig", "build.zig.zon", "zls.json"],
    installHint: "brew install zls or download from zigtools/zls",
  },
  gopls: {
    command: "gopls",
    args: ["serve"],
    extensionToLanguage: {
      ".go": "go",
      ".mod": "go.mod",
      ".sum": "go.sum",
    },
    rootMarkers: ["go.mod", "go.work", "go.sum"],
    settings: {
      gopls: {
        analyses: { unusedparams: true, shadow: true },
        staticcheck: true,
        gofumpt: true,
      },
    },
    installHint: "go install golang.org/x/tools/gopls@latest",
  },
  "typescript-language-server": {
    command: "typescript-language-server",
    args: ["--stdio"],
    extensionToLanguage: {
      ".ts": "typescript",
      ".tsx": "typescriptreact",
      ".js": "javascript",
      ".jsx": "javascriptreact",
      ".mjs": "javascript",
      ".cjs": "javascript",
    },
    rootMarkers: ["package.json", "tsconfig.json", "jsconfig.json"],
    initializationOptions: {
      hostInfo: "omp-coding-agent",
      preferences: {
        includeInlayParameterNameHints: "all",
        includeInlayVariableTypeHints: true,
        includeInlayFunctionParameterTypeHints: true,
      },
    },
    installHint: "npm install -g typescript-language-server typescript",
  },
  "typescript-native": {
    command: "tsc",
    args: ["--lsp", "--stdio"],
    extensionToLanguage: {
      ".ts": "typescript",
      ".tsx": "typescriptreact",
      ".js": "javascript",
      ".jsx": "javascriptreact",
      ".mjs": "javascript",
      ".cjs": "javascript",
    },
    rootMarkers: ["package.json", "tsconfig.json", "jsconfig.json"],
    installHint: "npm install -g typescript@next",
  },
  biome: {
    command: "biome",
    args: ["lsp-proxy"],
    extensionToLanguage: {
      ".ts": "typescript",
      ".tsx": "typescriptreact",
      ".js": "javascript",
      ".jsx": "javascriptreact",
      ".mjs": "javascript",
      ".cjs": "javascript",
      ".json": "json",
      ".jsonc": "jsonc",
      ".css": "css",
    },
    rootMarkers: ["biome.json", "biome.jsonc"],
    isLinter: true,
    installHint: "npm install -g @biomejs/biome",
  },
  eslint: {
    command: "vscode-eslint-language-server",
    args: ["--stdio"],
    extensionToLanguage: {
      ".ts": "typescript",
      ".tsx": "typescriptreact",
      ".js": "javascript",
      ".jsx": "javascriptreact",
      ".mjs": "javascript",
      ".cjs": "javascript",
      ".vue": "vue",
      ".svelte": "svelte",
    },
    rootMarkers: [
      ".eslintrc",
      ".eslintrc.js",
      ".eslintrc.json",
      ".eslintrc.yml",
      "eslint.config.js",
      "eslint.config.mjs",
    ],
    isLinter: true,
    settings: { validate: "on", run: "onType" },
    installHint: "npm install -g vscode-langservers-extracted",
  },
  denols: {
    command: "deno",
    args: ["lsp"],
    extensionToLanguage: {
      ".ts": "typescript",
      ".tsx": "typescriptreact",
      ".js": "javascript",
      ".jsx": "javascriptreact",
    },
    rootMarkers: ["deno.json", "deno.jsonc", "deno.lock"],
    initializationOptions: { enable: true, lint: true, unstable: true },
    installHint: "install Deno from https://deno.com",
  },
  "vscode-html-language-server": {
    command: "vscode-html-language-server",
    args: ["--stdio"],
    extensionToLanguage: {
      ".html": "html",
      ".htm": "html",
    },
    rootMarkers: ["package.json", ".git"],
    initializationOptions: { provideFormatter: true },
    installHint: "npm install -g vscode-langservers-extracted",
  },
  "vscode-css-language-server": {
    command: "vscode-css-language-server",
    args: ["--stdio"],
    extensionToLanguage: {
      ".css": "css",
      ".scss": "scss",
      ".sass": "sass",
      ".less": "less",
    },
    rootMarkers: ["package.json", ".git"],
    initializationOptions: { provideFormatter: true },
    installHint: "npm install -g vscode-langservers-extracted",
  },
  "vscode-json-language-server": {
    command: "vscode-json-language-server",
    args: ["--stdio"],
    extensionToLanguage: {
      ".json": "json",
      ".jsonc": "jsonc",
    },
    rootMarkers: ["package.json", ".git"],
    initializationOptions: { provideFormatter: true },
    installHint: "npm install -g vscode-langservers-extracted",
  },
  tailwindcss: {
    command: "tailwindcss-language-server",
    args: ["--stdio"],
    extensionToLanguage: {
      ".html": "html",
      ".css": "css",
      ".scss": "scss",
      ".js": "javascript",
      ".jsx": "javascriptreact",
      ".ts": "typescript",
      ".tsx": "typescriptreact",
      ".vue": "vue",
      ".svelte": "svelte",
    },
    rootMarkers: [
      "tailwind.config.js",
      "tailwind.config.ts",
      "tailwind.config.mjs",
      "tailwind.config.cjs",
    ],
    installHint: "npm install -g @tailwindcss/language-server",
  },
  svelte: {
    command: "svelteserver",
    args: ["--stdio"],
    extensionToLanguage: {
      ".svelte": "svelte",
    },
    rootMarkers: ["svelte.config.js", "svelte.config.mjs", "package.json"],
    installHint: "npm install -g svelte-language-server",
  },
  "vue-language-server": {
    command: "vue-language-server",
    args: ["--stdio"],
    extensionToLanguage: {
      ".vue": "vue",
    },
    rootMarkers: [
      "vue.config.js",
      "nuxt.config.js",
      "nuxt.config.ts",
      "package.json",
    ],
    installHint: "npm install -g @vue/language-server",
  },
  astro: {
    command: "astro-ls",
    args: ["--stdio"],
    extensionToLanguage: {
      ".astro": "astro",
    },
    rootMarkers: ["astro.config.mjs", "astro.config.js", "astro.config.ts"],
    installHint: "npm install -g @astrojs/language-server",
  },
  pyright: {
    command: "pyright-langserver",
    args: ["--stdio"],
    extensionToLanguage: {
      ".py": "python",
      ".pyi": "python",
    },
    rootMarkers: [
      "pyproject.toml",
      "pyrightconfig.json",
      "setup.py",
      "setup.cfg",
      "requirements.txt",
      "Pipfile",
    ],
    settings: {
      python: {
        analysis: {
          autoSearchPaths: true,
          diagnosticMode: "openFilesOnly",
          useLibraryCodeForTypes: true,
        },
      },
    },
    installHint: "npm install -g pyright",
  },
  basedpyright: {
    command: "basedpyright-langserver",
    args: ["--stdio"],
    extensionToLanguage: {
      ".py": "python",
      ".pyi": "python",
    },
    rootMarkers: [
      "pyproject.toml",
      "pyrightconfig.json",
      "setup.py",
      "requirements.txt",
    ],
    settings: {
      basedpyright: {
        analysis: {
          autoSearchPaths: true,
          diagnosticMode: "openFilesOnly",
          useLibraryCodeForTypes: true,
        },
      },
    },
    installHint: "npm install -g basedpyright",
  },
  pylsp: {
    command: "pylsp",
    args: [],
    extensionToLanguage: {
      ".py": "python",
    },
    rootMarkers: [
      "pyproject.toml",
      "setup.py",
      "setup.cfg",
      "requirements.txt",
      "Pipfile",
    ],
    installHint: "pip install python-lsp-server",
  },
  ty: {
    command: "ty",
    args: ["server"],
    extensionToLanguage: {
      ".py": "python",
      ".pyi": "python",
    },
    rootMarkers: [
      "pyproject.toml",
      "ty.toml",
      "setup.py",
      "setup.cfg",
      "requirements.txt",
      "Pipfile",
    ],
    installHint: "pip install ty",
  },
  ruff: {
    command: "ruff",
    args: ["server"],
    extensionToLanguage: {
      ".py": "python",
      ".pyi": "python",
    },
    rootMarkers: ["pyproject.toml", "ruff.toml", ".ruff.toml"],
    isLinter: true,
    installHint: "pip install ruff",
  },
  jdtls: {
    command: "jdtls",
    args: [],
    extensionToLanguage: {
      ".java": "java",
    },
    rootMarkers: [
      "pom.xml",
      "build.gradle",
      "build.gradle.kts",
      "settings.gradle",
      ".project",
    ],
    installHint: "install Eclipse jdtls",
  },
  "kotlin-lsp": {
    command: "kotlin-lsp",
    args: ["--stdio"],
    extensionToLanguage: {
      ".kt": "kotlin",
      ".kts": "kotlin",
    },
    rootMarkers: [
      "build.gradle",
      "build.gradle.kts",
      "pom.xml",
      "settings.gradle",
      "settings.gradle.kts",
    ],
    installHint: "install kotlin-lsp",
  },
  metals: {
    command: "metals",
    args: [],
    extensionToLanguage: {
      ".scala": "scala",
      ".sbt": "scala",
      ".sc": "scala",
    },
    rootMarkers: ["build.sbt", "build.sc", "build.gradle", "pom.xml"],
    initializationOptions: {
      statusBarProvider: "show-message",
      isHttpEnabled: true,
    },
    installHint: "cs install metals",
  },
  hls: {
    command: "haskell-language-server-wrapper",
    args: ["--lsp"],
    extensionToLanguage: {
      ".hs": "haskell",
      ".lhs": "haskell",
    },
    rootMarkers: [
      "stack.yaml",
      "cabal.project",
      "hie.yaml",
      "package.yaml",
      "*.cabal",
    ],
    settings: { haskell: { formattingProvider: "ormolu", checkProject: true } },
    installHint: "ghcup install hls",
  },
  ocamllsp: {
    command: "ocamllsp",
    args: [],
    extensionToLanguage: {
      ".ml": "ocaml",
      ".mli": "ocaml",
      ".mll": "ocaml",
      ".mly": "ocaml",
    },
    rootMarkers: ["dune-project", "dune-workspace", "*.opam", ".ocamlformat"],
    installHint: "opam install ocaml-lsp-server",
  },
  elixirls: {
    command: "elixir-ls",
    args: [],
    extensionToLanguage: {
      ".ex": "elixir",
      ".exs": "elixir",
      ".heex": "elixir",
      ".eex": "elixir",
    },
    rootMarkers: ["mix.exs", "mix.lock"],
    settings: { elixirLS: { dialyzerEnabled: true, fetchDeps: false } },
    installHint: "install elixir-ls from elixir-lsp/elixir-ls",
  },
  expert: {
    command: "expert",
    args: ["--stdio"],
    extensionToLanguage: {
      ".ex": "elixir",
      ".exs": "elixir",
      ".heex": "elixir",
      ".eex": "elixir",
    },
    rootMarkers: ["mix.exs", "mix.lock"],
    installHint: "mix escript.install hex expert",
  },
  erlangls: {
    command: "erlang_ls",
    args: [],
    extensionToLanguage: {
      ".erl": "erlang",
      ".hrl": "erlang",
    },
    rootMarkers: ["rebar.config", "erlang.mk", "rebar.lock"],
    installHint: "install erlang_ls from erlang-ls/erlang_ls",
  },
  gleam: {
    command: "gleam",
    args: ["lsp"],
    extensionToLanguage: {
      ".gleam": "gleam",
    },
    rootMarkers: ["gleam.toml"],
    installHint: "install Gleam from https://gleam.run",
  },
  solargraph: {
    command: "solargraph",
    args: ["stdio"],
    extensionToLanguage: {
      ".rb": "ruby",
      ".rake": "ruby",
      ".gemspec": "ruby",
    },
    rootMarkers: ["Gemfile", ".solargraph.yml", "Rakefile"],
    initializationOptions: { formatting: true },
    settings: {
      solargraph: {
        diagnostics: true,
        completion: true,
        hover: true,
        formatting: true,
        references: true,
        rename: true,
        symbols: true,
      },
    },
    installHint: "gem install solargraph",
  },
  "ruby-lsp": {
    command: "ruby-lsp",
    args: [],
    extensionToLanguage: {
      ".rb": "ruby",
      ".rake": "ruby",
      ".gemspec": "ruby",
      ".erb": "erb",
    },
    rootMarkers: ["Gemfile", ".ruby-version", ".ruby-gemset"],
    initializationOptions: { formatter: "auto" },
    installHint: "gem install ruby-lsp",
  },
  rubocop: {
    command: "rubocop",
    args: ["--lsp"],
    extensionToLanguage: {
      ".rb": "ruby",
      ".rake": "ruby",
    },
    rootMarkers: [".rubocop.yml", "Gemfile"],
    isLinter: true,
    installHint: "gem install rubocop",
  },
  bashls: {
    command: "bash-language-server",
    args: ["start"],
    extensionToLanguage: {
      ".sh": "shellscript",
      ".bash": "shellscript",
      ".zsh": "shellscript",
    },
    rootMarkers: [".git"],
    settings: { bashIde: { globPattern: "*@(.sh|.inc|.bash|.command)" } },
    installHint: "npm install -g bash-language-server",
  },
  "lua-language-server": {
    command: "lua-language-server",
    args: [],
    extensionToLanguage: {
      ".lua": "lua",
    },
    rootMarkers: [
      ".luarc.json",
      ".luarc.jsonc",
      ".luacheckrc",
      ".stylua.toml",
      "stylua.toml",
    ],
    settings: {
      Lua: {
        runtime: { version: "LuaJIT" },
        diagnostics: { globals: ["vim"] },
        workspace: { checkThirdParty: false },
        telemetry: { enable: false },
      },
    },
    installHint: "brew install lua-language-server",
  },
  intelephense: {
    command: "intelephense",
    args: ["--stdio"],
    extensionToLanguage: {
      ".php": "php",
      ".phtml": "php",
    },
    rootMarkers: ["composer.json", "composer.lock", ".git"],
    installHint: "npm install -g intelephense",
  },
  phpactor: {
    command: "phpactor",
    args: ["language-server"],
    extensionToLanguage: {
      ".php": "php",
    },
    rootMarkers: ["composer.json", ".phpactor.json", ".phpactor.yml"],
    installHint: "composer global require phpactor/phpactor",
  },
  omnisharp: {
    command: "omnisharp",
    args: [
      "-z",
      "--hostPID",
      "$PID",
      "--encoding",
      "utf-8",
      "--languageserver",
    ],
    extensionToLanguage: {
      ".cs": "csharp",
      ".csx": "csharp",
    },
    rootMarkers: ["*.sln", "*.csproj", "omnisharp.json", ".git"],
    settings: {
      FormattingOptions: { EnableEditorConfigSupport: true },
      RoslynExtensionsOptions: { EnableAnalyzersSupport: true },
    },
    installHint: "install OmniSharp from OmniSharp/omnisharp-roslyn",
  },
  yamlls: {
    command: "yaml-language-server",
    args: ["--stdio"],
    extensionToLanguage: {
      ".yaml": "yaml",
      ".yml": "yaml",
    },
    rootMarkers: [".git"],
    settings: {
      yaml: {
        validate: true,
        format: { enable: true },
        hover: true,
        completion: true,
      },
      redhat: { telemetry: { enabled: false } },
    },
    installHint: "npm install -g yaml-language-server",
  },
  terraformls: {
    command: "terraform-ls",
    args: ["serve"],
    extensionToLanguage: {
      ".tf": "hcl",
      ".tfvars": "hcl",
    },
    rootMarkers: [".terraform", "terraform.tfstate", "*.tf"],
    installHint: "brew install hashicorp/tap/terraform-ls",
  },
  dockerls: {
    command: "docker-langserver",
    args: ["--stdio"],
    extensionToLanguage: {
      ".dockerfile": "dockerfile",
      Dockerfile: "dockerfile",
    },
    rootMarkers: [
      "Dockerfile",
      "docker-compose.yml",
      "docker-compose.yaml",
      ".dockerignore",
    ],
    installHint: "npm install -g dockerfile-language-server-nodejs",
  },
  "helm-ls": {
    command: "helm_ls",
    args: ["serve"],
    extensionToLanguage: {
      ".yaml": "yaml",
      ".yml": "yaml",
      ".tpl": "helm",
    },
    rootMarkers: ["Chart.yaml", "Chart.yml"],
    installHint: "go install github.com/mrjosh/helm-ls@latest",
  },
  nixd: {
    command: "nixd",
    args: [],
    extensionToLanguage: {
      ".nix": "nix",
    },
    rootMarkers: ["flake.nix", "default.nix", "shell.nix"],
    installHint: "nix profile install nixpkgs#nixd",
  },
  nil: {
    command: "nil",
    args: [],
    extensionToLanguage: {
      ".nix": "nix",
    },
    rootMarkers: ["flake.nix", "default.nix", "shell.nix"],
    installHint: "nix profile install nixpkgs#nil",
  },
  ols: {
    command: "ols",
    args: [],
    extensionToLanguage: {
      ".odin": "odin",
    },
    rootMarkers: ["ols.json", ".git"],
    installHint: "build from odin-lang/ols",
  },
  dartls: {
    command: "dart",
    args: ["language-server", "--protocol=lsp"],
    extensionToLanguage: {
      ".dart": "dart",
    },
    rootMarkers: ["pubspec.yaml", "pubspec.lock"],
    initializationOptions: {
      closingLabels: true,
      flutterOutline: true,
      outline: true,
    },
    installHint: "install the Dart or Flutter SDK",
  },
  marksman: {
    command: "marksman",
    args: ["server"],
    extensionToLanguage: {
      ".md": "markdown",
      ".markdown": "markdown",
    },
    rootMarkers: [".marksman.toml", ".git"],
    installHint: "brew install marksman",
  },
  texlab: {
    command: "texlab",
    args: [],
    extensionToLanguage: {
      ".tex": "latex",
      ".bib": "bibtex",
      ".sty": "latex",
      ".cls": "latex",
    },
    rootMarkers: [
      ".latexmkrc",
      "latexmkrc",
      ".texlabroot",
      "texlabroot",
      "Tectonic.toml",
    ],
    settings: {
      texlab: {
        build: {
          executable: "latexmk",
          args: ["-pdf", "-interaction=nonstopmode", "-synctex=1", "%f"],
        },
        chktex: { onOpenAndSave: true },
      },
    },
    installHint: "brew install texlab",
  },
  graphql: {
    command: "graphql-lsp",
    args: ["server", "-m", "stream"],
    extensionToLanguage: {
      ".graphql": "graphql",
      ".gql": "graphql",
    },
    rootMarkers: [
      ".graphqlrc",
      ".graphqlrc.json",
      ".graphqlrc.yml",
      ".graphqlrc.yaml",
      "graphql.config.js",
    ],
    installHint: "npm install -g graphql-language-service-cli",
  },
  prismals: {
    command: "prisma-language-server",
    args: ["--stdio"],
    extensionToLanguage: {
      ".prisma": "prisma",
    },
    rootMarkers: ["schema.prisma", "prisma/schema.prisma"],
    installHint: "npm install -g @prisma/language-server",
  },
  vimls: {
    command: "vim-language-server",
    args: ["--stdio"],
    extensionToLanguage: {
      ".vim": "vim",
      ".vimrc": "vim",
    },
    rootMarkers: [".git"],
    initializationOptions: { isNeovim: true, diagnostic: { enable: true } },
    installHint: "npm install -g vim-language-server",
  },
  "emmet-language-server": {
    command: "emmet-language-server",
    args: ["--stdio"],
    extensionToLanguage: {
      ".html": "html",
      ".css": "css",
      ".scss": "scss",
      ".less": "less",
      ".jsx": "javascriptreact",
      ".tsx": "typescriptreact",
      ".vue": "vue",
      ".svelte": "svelte",
    },
    rootMarkers: [".git"],
    installHint: "npm install -g @olrtg/emmet-language-server",
  },
  "sourcekit-lsp": {
    command: "sourcekit-lsp",
    args: [],
    extensionToLanguage: {
      ".swift": "swift",
    },
    rootMarkers: [
      "Package.swift",
      "*.xcodeproj",
      "*.xcworkspace",
      "project.yml",
      ".swiftpm",
    ],
    installHint: "install Xcode or the Swift toolchain",
  },
  swiftlint: {
    command: "swiftlint",
    args: ["lint", "--quiet", "--reporter", "json"],
    extensionToLanguage: {
      ".swift": "swift",
    },
    rootMarkers: [
      ".swiftlint.yml",
      ".swiftlint.yaml",
      "Package.swift",
      "*.xcodeproj",
    ],
    isLinter: true,
    installHint: "brew install swiftlint",
  },
};
