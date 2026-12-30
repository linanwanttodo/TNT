// 随 TNT 打包的 "lsp" 插件里的语言服务器预置表：按 Claude Code 的
// extensionToLanguage 形状加上 rootMarkers 与 installHint，安装并启用插件后才会生效。
//
// 来源：core/plugins/bundledLspServers.ts
package plugins

// BundledLSPServers 是打包插件声明的语言服务器配置表（key 为服务器名）。
var BundledLSPServers = map[string]any{
	"rust-analyzer": map[string]any{
		"command": "rust-analyzer",
		"args":    []any{},
		"extensionToLanguage": map[string]any{
			".rs": "rust",
		},
		"rootMarkers": []any{"Cargo.toml", "rust-analyzer.toml"},
		"settings": map[string]any{
			"rust-analyzer": map[string]any{
				"checkOnSave": false,
			},
		},
		"installHint": "rustup component add rust-analyzer",
	},
	"tlaplus": map[string]any{
		"command": "tlapm_lsp",
		"args":    []any{"--stdio"},
		"extensionToLanguage": map[string]any{
			".tla":     "tlaplus",
			".tlaplus": "tlaplus",
		},
		"rootMarkers": []any{"*.tla"},
		"installHint": "install tlapm_lsp (tlaplus/tlapm)",
	},
	"clangd": map[string]any{
		"command": "clangd",
		"args":    []any{"--background-index", "--clang-tidy", "--header-insertion=iwyu"},
		"extensionToLanguage": map[string]any{
			".c":   "c",
			".h":   "c",
			".cpp": "cpp",
			".cc":  "cpp",
			".cxx": "cpp",
			".hpp": "cpp",
			".hxx": "cpp",
			".cu":  "cuda",
			".cuh": "cuda",
			".m":   "objective-c",
			".mm":  "objective-cpp",
		},
		"rootMarkers": []any{"compile_commands.json", "CMakeLists.txt", ".clangd", ".clang-format", "Makefile"},
		"installHint": "apt install clangd, xcode-select --install, or brew install llvm",
	},
	"zls": map[string]any{
		"command": "zls",
		"args":    []any{},
		"extensionToLanguage": map[string]any{
			".zig": "zig",
		},
		"rootMarkers": []any{"build.zig", "build.zig.zon", "zls.json"},
		"installHint": "brew install zls or download from zigtools/zls",
	},
	"gopls": map[string]any{
		"command": "gopls",
		"args":    []any{"serve"},
		"extensionToLanguage": map[string]any{
			".go":  "go",
			".mod": "go.mod",
			".sum": "go.sum",
		},
		"rootMarkers": []any{"go.mod", "go.work", "go.sum"},
		"settings": map[string]any{
			"gopls": map[string]any{
				"analyses": map[string]any{
					"unusedparams": true,
					"shadow":       true,
				},
				"staticcheck": true,
				"gofumpt":     true,
			},
		},
		"installHint": "go install golang.org/x/tools/gopls@latest",
	},
	"typescript-language-server": map[string]any{
		"command": "typescript-language-server",
		"args":    []any{"--stdio"},
		"extensionToLanguage": map[string]any{
			".ts":  "typescript",
			".tsx": "typescriptreact",
			".js":  "javascript",
			".jsx": "javascriptreact",
			".mjs": "javascript",
			".cjs": "javascript",
		},
		"rootMarkers": []any{"package.json", "tsconfig.json", "jsconfig.json"},
		"initializationOptions": map[string]any{
			"hostInfo": "omp-coding-agent",
			"preferences": map[string]any{
				"includeInlayParameterNameHints":         "all",
				"includeInlayVariableTypeHints":          true,
				"includeInlayFunctionParameterTypeHints": true,
			},
		},
		"installHint": "npm install -g typescript-language-server typescript",
	},
	"typescript-native": map[string]any{
		"command": "tsc",
		"args":    []any{"--lsp", "--stdio"},
		"extensionToLanguage": map[string]any{
			".ts":  "typescript",
			".tsx": "typescriptreact",
			".js":  "javascript",
			".jsx": "javascriptreact",
			".mjs": "javascript",
			".cjs": "javascript",
		},
		"rootMarkers": []any{"package.json", "tsconfig.json", "jsconfig.json"},
		"installHint": "npm install -g typescript@next",
	},
	"biome": map[string]any{
		"command": "biome",
		"args":    []any{"lsp-proxy"},
		"extensionToLanguage": map[string]any{
			".ts":    "typescript",
			".tsx":   "typescriptreact",
			".js":    "javascript",
			".jsx":   "javascriptreact",
			".mjs":   "javascript",
			".cjs":   "javascript",
			".json":  "json",
			".jsonc": "jsonc",
			".css":   "css",
		},
		"rootMarkers": []any{"biome.json", "biome.jsonc"},
		"isLinter":    true,
		"installHint": "npm install -g @biomejs/biome",
	},
	"eslint": map[string]any{
		"command": "vscode-eslint-language-server",
		"args":    []any{"--stdio"},
		"extensionToLanguage": map[string]any{
			".ts":     "typescript",
			".tsx":    "typescriptreact",
			".js":     "javascript",
			".jsx":    "javascriptreact",
			".mjs":    "javascript",
			".cjs":    "javascript",
			".vue":    "vue",
			".svelte": "svelte",
		},
		"rootMarkers": []any{".eslintrc", ".eslintrc.js", ".eslintrc.json", ".eslintrc.yml", "eslint.config.js", "eslint.config.mjs"},
		"isLinter":    true,
		"settings": map[string]any{
			"validate": "on",
			"run":      "onType",
		},
		"installHint": "npm install -g vscode-langservers-extracted",
	},
	"denols": map[string]any{
		"command": "deno",
		"args":    []any{"lsp"},
		"extensionToLanguage": map[string]any{
			".ts":  "typescript",
			".tsx": "typescriptreact",
			".js":  "javascript",
			".jsx": "javascriptreact",
		},
		"rootMarkers": []any{"deno.json", "deno.jsonc", "deno.lock"},
		"initializationOptions": map[string]any{
			"enable":   true,
			"lint":     true,
			"unstable": true,
		},
		"installHint": "install Deno from https://deno.com",
	},
	"vscode-html-language-server": map[string]any{
		"command": "vscode-html-language-server",
		"args":    []any{"--stdio"},
		"extensionToLanguage": map[string]any{
			".html": "html",
			".htm":  "html",
		},
		"rootMarkers": []any{"package.json", ".git"},
		"initializationOptions": map[string]any{
			"provideFormatter": true,
		},
		"installHint": "npm install -g vscode-langservers-extracted",
	},
	"vscode-css-language-server": map[string]any{
		"command": "vscode-css-language-server",
		"args":    []any{"--stdio"},
		"extensionToLanguage": map[string]any{
			".css":  "css",
			".scss": "scss",
			".sass": "sass",
			".less": "less",
		},
		"rootMarkers": []any{"package.json", ".git"},
		"initializationOptions": map[string]any{
			"provideFormatter": true,
		},
		"installHint": "npm install -g vscode-langservers-extracted",
	},
	"vscode-json-language-server": map[string]any{
		"command": "vscode-json-language-server",
		"args":    []any{"--stdio"},
		"extensionToLanguage": map[string]any{
			".json":  "json",
			".jsonc": "jsonc",
		},
		"rootMarkers": []any{"package.json", ".git"},
		"initializationOptions": map[string]any{
			"provideFormatter": true,
		},
		"installHint": "npm install -g vscode-langservers-extracted",
	},
	"tailwindcss": map[string]any{
		"command": "tailwindcss-language-server",
		"args":    []any{"--stdio"},
		"extensionToLanguage": map[string]any{
			".html":   "html",
			".css":    "css",
			".scss":   "scss",
			".js":     "javascript",
			".jsx":    "javascriptreact",
			".ts":     "typescript",
			".tsx":    "typescriptreact",
			".vue":    "vue",
			".svelte": "svelte",
		},
		"rootMarkers": []any{"tailwind.config.js", "tailwind.config.ts", "tailwind.config.mjs", "tailwind.config.cjs"},
		"installHint": "npm install -g @tailwindcss/language-server",
	},
	"svelte": map[string]any{
		"command": "svelteserver",
		"args":    []any{"--stdio"},
		"extensionToLanguage": map[string]any{
			".svelte": "svelte",
		},
		"rootMarkers": []any{"svelte.config.js", "svelte.config.mjs", "package.json"},
		"installHint": "npm install -g svelte-language-server",
	},
	"vue-language-server": map[string]any{
		"command": "vue-language-server",
		"args":    []any{"--stdio"},
		"extensionToLanguage": map[string]any{
			".vue": "vue",
		},
		"rootMarkers": []any{"vue.config.js", "nuxt.config.js", "nuxt.config.ts", "package.json"},
		"installHint": "npm install -g @vue/language-server",
	},
	"astro": map[string]any{
		"command": "astro-ls",
		"args":    []any{"--stdio"},
		"extensionToLanguage": map[string]any{
			".astro": "astro",
		},
		"rootMarkers": []any{"astro.config.mjs", "astro.config.js", "astro.config.ts"},
		"installHint": "npm install -g @astrojs/language-server",
	},
	"pyright": map[string]any{
		"command": "pyright-langserver",
		"args":    []any{"--stdio"},
		"extensionToLanguage": map[string]any{
			".py":  "python",
			".pyi": "python",
		},
		"rootMarkers": []any{"pyproject.toml", "pyrightconfig.json", "setup.py", "setup.cfg", "requirements.txt", "Pipfile"},
		"settings": map[string]any{
			"python": map[string]any{
				"analysis": map[string]any{
					"autoSearchPaths":        true,
					"diagnosticMode":         "openFilesOnly",
					"useLibraryCodeForTypes": true,
				},
			},
		},
		"installHint": "npm install -g pyright",
	},
	"basedpyright": map[string]any{
		"command": "basedpyright-langserver",
		"args":    []any{"--stdio"},
		"extensionToLanguage": map[string]any{
			".py":  "python",
			".pyi": "python",
		},
		"rootMarkers": []any{"pyproject.toml", "pyrightconfig.json", "setup.py", "requirements.txt"},
		"settings": map[string]any{
			"basedpyright": map[string]any{
				"analysis": map[string]any{
					"autoSearchPaths":        true,
					"diagnosticMode":         "openFilesOnly",
					"useLibraryCodeForTypes": true,
				},
			},
		},
		"installHint": "npm install -g basedpyright",
	},
	"pylsp": map[string]any{
		"command": "pylsp",
		"args":    []any{},
		"extensionToLanguage": map[string]any{
			".py": "python",
		},
		"rootMarkers": []any{"pyproject.toml", "setup.py", "setup.cfg", "requirements.txt", "Pipfile"},
		"installHint": "pip install python-lsp-server",
	},
	"ty": map[string]any{
		"command": "ty",
		"args":    []any{"server"},
		"extensionToLanguage": map[string]any{
			".py":  "python",
			".pyi": "python",
		},
		"rootMarkers": []any{"pyproject.toml", "ty.toml", "setup.py", "setup.cfg", "requirements.txt", "Pipfile"},
		"installHint": "pip install ty",
	},
	"ruff": map[string]any{
		"command": "ruff",
		"args":    []any{"server"},
		"extensionToLanguage": map[string]any{
			".py":  "python",
			".pyi": "python",
		},
		"rootMarkers": []any{"pyproject.toml", "ruff.toml", ".ruff.toml"},
		"isLinter":    true,
		"installHint": "pip install ruff",
	},
	"jdtls": map[string]any{
		"command": "jdtls",
		"args":    []any{},
		"extensionToLanguage": map[string]any{
			".java": "java",
		},
		"rootMarkers": []any{"pom.xml", "build.gradle", "build.gradle.kts", "settings.gradle", ".project"},
		"installHint": "install Eclipse jdtls",
	},
	"kotlin-lsp": map[string]any{
		"command": "kotlin-lsp",
		"args":    []any{"--stdio"},
		"extensionToLanguage": map[string]any{
			".kt":  "kotlin",
			".kts": "kotlin",
		},
		"rootMarkers": []any{"build.gradle", "build.gradle.kts", "pom.xml", "settings.gradle", "settings.gradle.kts"},
		"installHint": "install kotlin-lsp",
	},
	"metals": map[string]any{
		"command": "metals",
		"args":    []any{},
		"extensionToLanguage": map[string]any{
			".scala": "scala",
			".sbt":   "scala",
			".sc":    "scala",
		},
		"rootMarkers": []any{"build.sbt", "build.sc", "build.gradle", "pom.xml"},
		"initializationOptions": map[string]any{
			"statusBarProvider": "show-message",
			"isHttpEnabled":     true,
		},
		"installHint": "cs install metals",
	},
	"hls": map[string]any{
		"command": "haskell-language-server-wrapper",
		"args":    []any{"--lsp"},
		"extensionToLanguage": map[string]any{
			".hs":  "haskell",
			".lhs": "haskell",
		},
		"rootMarkers": []any{"stack.yaml", "cabal.project", "hie.yaml", "package.yaml", "*.cabal"},
		"settings": map[string]any{
			"haskell": map[string]any{
				"formattingProvider": "ormolu",
				"checkProject":       true,
			},
		},
		"installHint": "ghcup install hls",
	},
	"ocamllsp": map[string]any{
		"command": "ocamllsp",
		"args":    []any{},
		"extensionToLanguage": map[string]any{
			".ml":  "ocaml",
			".mli": "ocaml",
			".mll": "ocaml",
			".mly": "ocaml",
		},
		"rootMarkers": []any{"dune-project", "dune-workspace", "*.opam", ".ocamlformat"},
		"installHint": "opam install ocaml-lsp-server",
	},
	"elixirls": map[string]any{
		"command": "elixir-ls",
		"args":    []any{},
		"extensionToLanguage": map[string]any{
			".ex":   "elixir",
			".exs":  "elixir",
			".heex": "elixir",
			".eex":  "elixir",
		},
		"rootMarkers": []any{"mix.exs", "mix.lock"},
		"settings": map[string]any{
			"elixirLS": map[string]any{
				"dialyzerEnabled": true,
				"fetchDeps":       false,
			},
		},
		"installHint": "install elixir-ls from elixir-lsp/elixir-ls",
	},
	"expert": map[string]any{
		"command": "expert",
		"args":    []any{"--stdio"},
		"extensionToLanguage": map[string]any{
			".ex":   "elixir",
			".exs":  "elixir",
			".heex": "elixir",
			".eex":  "elixir",
		},
		"rootMarkers": []any{"mix.exs", "mix.lock"},
		"installHint": "mix escript.install hex expert",
	},
	"erlangls": map[string]any{
		"command": "erlang_ls",
		"args":    []any{},
		"extensionToLanguage": map[string]any{
			".erl": "erlang",
			".hrl": "erlang",
		},
		"rootMarkers": []any{"rebar.config", "erlang.mk", "rebar.lock"},
		"installHint": "install erlang_ls from erlang-ls/erlang_ls",
	},
	"gleam": map[string]any{
		"command": "gleam",
		"args":    []any{"lsp"},
		"extensionToLanguage": map[string]any{
			".gleam": "gleam",
		},
		"rootMarkers": []any{"gleam.toml"},
		"installHint": "install Gleam from https://gleam.run",
	},
	"solargraph": map[string]any{
		"command": "solargraph",
		"args":    []any{"stdio"},
		"extensionToLanguage": map[string]any{
			".rb":      "ruby",
			".rake":    "ruby",
			".gemspec": "ruby",
		},
		"rootMarkers": []any{"Gemfile", ".solargraph.yml", "Rakefile"},
		"initializationOptions": map[string]any{
			"formatting": true,
		},
		"settings": map[string]any{
			"solargraph": map[string]any{
				"diagnostics": true,
				"completion":  true,
				"hover":       true,
				"formatting":  true,
				"references":  true,
				"rename":      true,
				"symbols":     true,
			},
		},
		"installHint": "gem install solargraph",
	},
	"ruby-lsp": map[string]any{
		"command": "ruby-lsp",
		"args":    []any{},
		"extensionToLanguage": map[string]any{
			".rb":      "ruby",
			".rake":    "ruby",
			".gemspec": "ruby",
			".erb":     "erb",
		},
		"rootMarkers": []any{"Gemfile", ".ruby-version", ".ruby-gemset"},
		"initializationOptions": map[string]any{
			"formatter": "auto",
		},
		"installHint": "gem install ruby-lsp",
	},
	"rubocop": map[string]any{
		"command": "rubocop",
		"args":    []any{"--lsp"},
		"extensionToLanguage": map[string]any{
			".rb":   "ruby",
			".rake": "ruby",
		},
		"rootMarkers": []any{".rubocop.yml", "Gemfile"},
		"isLinter":    true,
		"installHint": "gem install rubocop",
	},
	"bashls": map[string]any{
		"command": "bash-language-server",
		"args":    []any{"start"},
		"extensionToLanguage": map[string]any{
			".sh":   "shellscript",
			".bash": "shellscript",
			".zsh":  "shellscript",
		},
		"rootMarkers": []any{".git"},
		"settings": map[string]any{
			"bashIde": map[string]any{
				"globPattern": "*@(.sh|.inc|.bash|.command)",
			},
		},
		"installHint": "npm install -g bash-language-server",
	},
	"lua-language-server": map[string]any{
		"command": "lua-language-server",
		"args":    []any{},
		"extensionToLanguage": map[string]any{
			".lua": "lua",
		},
		"rootMarkers": []any{".luarc.json", ".luarc.jsonc", ".luacheckrc", ".stylua.toml", "stylua.toml"},
		"settings": map[string]any{
			"Lua": map[string]any{
				"runtime": map[string]any{
					"version": "LuaJIT",
				},
				"diagnostics": map[string]any{
					"globals": []any{"vim"},
				},
				"workspace": map[string]any{
					"checkThirdParty": false,
				},
				"telemetry": map[string]any{
					"enable": false,
				},
			},
		},
		"installHint": "brew install lua-language-server",
	},
	"intelephense": map[string]any{
		"command": "intelephense",
		"args":    []any{"--stdio"},
		"extensionToLanguage": map[string]any{
			".php":   "php",
			".phtml": "php",
		},
		"rootMarkers": []any{"composer.json", "composer.lock", ".git"},
		"installHint": "npm install -g intelephense",
	},
	"phpactor": map[string]any{
		"command": "phpactor",
		"args":    []any{"language-server"},
		"extensionToLanguage": map[string]any{
			".php": "php",
		},
		"rootMarkers": []any{"composer.json", ".phpactor.json", ".phpactor.yml"},
		"installHint": "composer global require phpactor/phpactor",
	},
	"omnisharp": map[string]any{
		"command": "omnisharp",
		"args":    []any{"-z", "--hostPID", "$PID", "--encoding", "utf-8", "--languageserver"},
		"extensionToLanguage": map[string]any{
			".cs":  "csharp",
			".csx": "csharp",
		},
		"rootMarkers": []any{"*.sln", "*.csproj", "omnisharp.json", ".git"},
		"settings": map[string]any{
			"FormattingOptions": map[string]any{
				"EnableEditorConfigSupport": true,
			},
			"RoslynExtensionsOptions": map[string]any{
				"EnableAnalyzersSupport": true,
			},
		},
		"installHint": "install OmniSharp from OmniSharp/omnisharp-roslyn",
	},
	"yamlls": map[string]any{
		"command": "yaml-language-server",
		"args":    []any{"--stdio"},
		"extensionToLanguage": map[string]any{
			".yaml": "yaml",
			".yml":  "yaml",
		},
		"rootMarkers": []any{".git"},
		"settings": map[string]any{
			"yaml": map[string]any{
				"validate": true,
				"format": map[string]any{
					"enable": true,
				},
				"hover":      true,
				"completion": true,
			},
			"redhat": map[string]any{
				"telemetry": map[string]any{
					"enabled": false,
				},
			},
		},
		"installHint": "npm install -g yaml-language-server",
	},
	"terraformls": map[string]any{
		"command": "terraform-ls",
		"args":    []any{"serve"},
		"extensionToLanguage": map[string]any{
			".tf":     "hcl",
			".tfvars": "hcl",
		},
		"rootMarkers": []any{".terraform", "terraform.tfstate", "*.tf"},
		"installHint": "brew install hashicorp/tap/terraform-ls",
	},
	"dockerls": map[string]any{
		"command": "docker-langserver",
		"args":    []any{"--stdio"},
		"extensionToLanguage": map[string]any{
			".dockerfile": "dockerfile",
			"Dockerfile":  "dockerfile",
		},
		"rootMarkers": []any{"Dockerfile", "docker-compose.yml", "docker-compose.yaml", ".dockerignore"},
		"installHint": "npm install -g dockerfile-language-server-nodejs",
	},
	"helm-ls": map[string]any{
		"command": "helm_ls",
		"args":    []any{"serve"},
		"extensionToLanguage": map[string]any{
			".yaml": "yaml",
			".yml":  "yaml",
			".tpl":  "helm",
		},
		"rootMarkers": []any{"Chart.yaml", "Chart.yml"},
		"installHint": "go install github.com/mrjosh/helm-ls@latest",
	},
	"nixd": map[string]any{
		"command": "nixd",
		"args":    []any{},
		"extensionToLanguage": map[string]any{
			".nix": "nix",
		},
		"rootMarkers": []any{"flake.nix", "default.nix", "shell.nix"},
		"installHint": "nix profile install nixpkgs#nixd",
	},
	"nil": map[string]any{
		"command": "nil",
		"args":    []any{},
		"extensionToLanguage": map[string]any{
			".nix": "nix",
		},
		"rootMarkers": []any{"flake.nix", "default.nix", "shell.nix"},
		"installHint": "nix profile install nixpkgs#nil",
	},
	"ols": map[string]any{
		"command": "ols",
		"args":    []any{},
		"extensionToLanguage": map[string]any{
			".odin": "odin",
		},
		"rootMarkers": []any{"ols.json", ".git"},
		"installHint": "build from odin-lang/ols",
	},
	"dartls": map[string]any{
		"command": "dart",
		"args":    []any{"language-server", "--protocol=lsp"},
		"extensionToLanguage": map[string]any{
			".dart": "dart",
		},
		"rootMarkers": []any{"pubspec.yaml", "pubspec.lock"},
		"initializationOptions": map[string]any{
			"closingLabels":  true,
			"flutterOutline": true,
			"outline":        true,
		},
		"installHint": "install the Dart or Flutter SDK",
	},
	"marksman": map[string]any{
		"command": "marksman",
		"args":    []any{"server"},
		"extensionToLanguage": map[string]any{
			".md":       "markdown",
			".markdown": "markdown",
		},
		"rootMarkers": []any{".marksman.toml", ".git"},
		"installHint": "brew install marksman",
	},
	"texlab": map[string]any{
		"command": "texlab",
		"args":    []any{},
		"extensionToLanguage": map[string]any{
			".tex": "latex",
			".bib": "bibtex",
			".sty": "latex",
			".cls": "latex",
		},
		"rootMarkers": []any{".latexmkrc", "latexmkrc", ".texlabroot", "texlabroot", "Tectonic.toml"},
		"settings": map[string]any{
			"texlab": map[string]any{
				"build": map[string]any{
					"executable": "latexmk",
					"args":       []any{"-pdf", "-interaction=nonstopmode", "-synctex=1", "%f"},
				},
				"chktex": map[string]any{
					"onOpenAndSave": true,
				},
			},
		},
		"installHint": "brew install texlab",
	},
	"graphql": map[string]any{
		"command": "graphql-lsp",
		"args":    []any{"server", "-m", "stream"},
		"extensionToLanguage": map[string]any{
			".graphql": "graphql",
			".gql":     "graphql",
		},
		"rootMarkers": []any{".graphqlrc", ".graphqlrc.json", ".graphqlrc.yml", ".graphqlrc.yaml", "graphql.config.js"},
		"installHint": "npm install -g graphql-language-service-cli",
	},
	"prismals": map[string]any{
		"command": "prisma-language-server",
		"args":    []any{"--stdio"},
		"extensionToLanguage": map[string]any{
			".prisma": "prisma",
		},
		"rootMarkers": []any{"schema.prisma", "prisma/schema.prisma"},
		"installHint": "npm install -g @prisma/language-server",
	},
	"vimls": map[string]any{
		"command": "vim-language-server",
		"args":    []any{"--stdio"},
		"extensionToLanguage": map[string]any{
			".vim":   "vim",
			".vimrc": "vim",
		},
		"rootMarkers": []any{".git"},
		"initializationOptions": map[string]any{
			"isNeovim": true,
			"diagnostic": map[string]any{
				"enable": true,
			},
		},
		"installHint": "npm install -g vim-language-server",
	},
	"emmet-language-server": map[string]any{
		"command": "emmet-language-server",
		"args":    []any{"--stdio"},
		"extensionToLanguage": map[string]any{
			".html":   "html",
			".css":    "css",
			".scss":   "scss",
			".less":   "less",
			".jsx":    "javascriptreact",
			".tsx":    "typescriptreact",
			".vue":    "vue",
			".svelte": "svelte",
		},
		"rootMarkers": []any{".git"},
		"installHint": "npm install -g @olrtg/emmet-language-server",
	},
	"sourcekit-lsp": map[string]any{
		"command": "sourcekit-lsp",
		"args":    []any{},
		"extensionToLanguage": map[string]any{
			".swift": "swift",
		},
		"rootMarkers": []any{"Package.swift", "*.xcodeproj", "*.xcworkspace", "project.yml", ".swiftpm"},
		"installHint": "install Xcode or the Swift toolchain",
	},
	"swiftlint": map[string]any{
		"command": "swiftlint",
		"args":    []any{"lint", "--quiet", "--reporter", "json"},
		"extensionToLanguage": map[string]any{
			".swift": "swift",
		},
		"rootMarkers": []any{".swiftlint.yml", ".swiftlint.yaml", "Package.swift", "*.xcodeproj"},
		"isLinter":    true,
		"installHint": "brew install swiftlint",
	},
}
