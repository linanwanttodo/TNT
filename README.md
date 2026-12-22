<p align="center">
  <picture>
    <source
      media="(prefers-color-scheme: dark)"
      srcset="https://raw.githubusercontent.com/linanwanttodo/TNT/main/media/tnt-mark-dark.svg"
    />
    <img src="media/tnt-mark-light.svg" alt="TNT" width="96" />
  </picture>
</p>

<h1 align="center">TNT</h1>

<p align="center">Pioneering open-source coding agent</p>

<div align="center">

<a href="https://opensource.org/licenses/Apache-2.0"><img src="https://img.shields.io/badge/License-Apache_2.0-blue.svg" /></a>
<a href="https://github.com/linanwanttodo/TNT/tree/main/docs"><img src="https://img.shields.io/badge/Docs-TNT-blue" /></a>
<a href="https://github.com/linanwanttodo/TNT/releases"><img src="https://img.shields.io/badge/Changelog-GitHub_Releases-blue" /></a>

</div>

## What is TNT?

> _TNT is a community fork of Continue, rebuilt around the CLI._

TNT is a coding agent that runs as a CLI: one engine driving the interactive terminal, headless runs, a local HTTP server, and ACP editors. The same engine in `core/` also powers the VS Code extension in `extensions/vscode`.

## Install

TNT is distributed as prebuilt tarballs on [GitHub Releases](https://github.com/linanwanttodo/TNT/releases); it is **not** published on npm. The install scripts download the matching platform archive and place the `tnt` binary on your PATH.

Linux:

```bash
curl -fsSL https://raw.githubusercontent.com/linanwanttodo/TNT/main/extensions/cli/scripts/install.sh | bash
```

Windows (PowerShell):

```powershell
irm https://raw.githubusercontent.com/linanwanttodo/TNT/main/extensions/cli/scripts/install.ps1 | iex
```

macOS has no published archive for the current releases: the release workflow
builds Linux and Windows archives only, because the macOS runners are
unavailable. The installer says so on macOS and names the newest release that
still shipped a macOS archive; building from a checkout works there today:

```bash
git clone https://github.com/linanwanttodo/TNT.git && cd TNT && bash extensions/cli/scripts/install-local.sh
```

Add a model to `~/.tnt/config.yaml`, then run `tnt` inside a repository. The
[quickstart](https://github.com/linanwanttodo/TNT/blob/main/docs/cli/quickstart.mdx)
takes it from there.

## Documentation

To learn how to configure TNT, how it works, and how to customize it, check out the [TNT Docs](https://linanwanttodo.github.io/TNT/).

## Editor and desktop clients

The VS Code extension at `extensions/vscode` embeds the shared engine
in-process. Zed and other ACP editors launch `tnt --acp`, and automation clients
use `tnt serve`. See [docs/CLIENTS.md](docs/CLIENTS.md) for the host boundary,
the serve endpoints and the engine contract.

## Release

[![GitHub Releases](https://img.shields.io/badge/Releases-181717?logo=github&logoColor=white)](https://github.com/linanwanttodo/TNT/releases) [![View source](https://img.shields.io/badge/View_source-181717?logo=github&logoColor=white)](extensions/cli)

TNT builds on the final Continue 2.0.0 release. This repository develops the CLI and the VS Code extension; other editors connect through ACP. Releases are built by the `cli-release.yml` workflow for linux-x64 and win32-x64; the darwin-x64 and darwin-arm64 entries are commented out while the macOS runners are unavailable, so the current releases carry no macOS archive.

## Open source and acknowledgements

TNT stands on several open-source projects. The codebases below are used as source, ported, or used as a design reference; each retains its own license and copyright.

| Project              | What TNT uses                                                                                                                                                                                                                                                                                  | Link                                                                                                                                                                         |
| -------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| continuedev/continue | The base fork: the shared engine in `core/`, LLM adapters, config formats, indexing, tool abstractions and the VS Code extension. TNT is a derivative work of the final 2.0.0 release.                                                                                                         | https://github.com/continuedev/continue                                                                                                                                      |
| Gemini CLI           | Terminal input components ported verbatim or trimmed: the text buffer, keypress provider, key bindings, vim buffer actions, TextInput rendering, terminal capability manager, terminal modes, clipboard and text utilities, completion parsing and the input echo model for the composer.      | https://github.com/google-gemini/gemini-cli                                                                                                                                  |
| pi                   | Tool and extension design research: subagent dispatch, team orchestration and long-context handling compared against `pi-subagents`, `@agimon-ai/po-team` and `billion-context`; featured entries in the plugin catalog and the subagent/team mechanisms were reviewed against these packages. | https://github.com/earendil-works/pi · https://pi.dev/packages/pi-subagents · https://pi.dev/packages/billion-context · https://pi.dev/packages/@agimon-ai/po-team?name=team |
| atomcode             | The terminal's shared conversation hub: the command-output notice and the input echo that keep the transcript and the live view in sync.                                                                                                                                                       | https://atomgit.com/atomgit_atomcode/atomcode                                                                                                                                |
| Claude Code plugins  | Declarative plugin layout and marketplace format for skills, commands, hooks, agents and output styles.                                                                                                                                                                                        | https://docs.anthropic.com/en/docs/claude-code/plugins                                                                                                                       |

Third-party npm dependencies and their licenses are declared by the packages that use them.

## Contributors

TNT is a derivative work built on Continue, which pioneered an open-source coding agent.

## Code friends

<a href="https://github.com/linanwanttodo/TNT/graphs/contributors">
  <img src="https://contrib.rocks/image?repo=linanwanttodo/TNT&max=500" />
</a>

## License

Apache 2.0 © 2023-2026 Continue Dev, Inc. and the respective upstream authors.
