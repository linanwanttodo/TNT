---
title: PATH and Version Managers
domain: dev
tags: [path, version-managers, nvm, mise, pyenv, rustup, toolchain, shell, ide, shims]
symptoms:
  - "command not found: node / zsh: command not found: pnpm / bash: go: command not found"
  - "wrong version of node, python3, go, or cargo runs in a new terminal, IDE, cron job, or CI"
  - "IDE or GUI-launched app cannot find the toolchain that works in the terminal"
  - "nvm: command not found or nvm works in one terminal but not in scripts"
  - "two version managers fight over the same tool and PATH order differs between shells"
risk: medium
---

# PATH and Version Managers

## When to use

You installed a tool or switched versions, but the shell, an IDE, a git hook, or CI still runs a different binary or reports `command not found`. This page helps you find which binary actually runs, fix the order and scope of `PATH`, and pin per-project tool versions with nvm, fnm, mise, asdf, pyenv, uv, rustup, or the Go toolchain so every context agrees.

## 30-second triage

1. See every copy of the tool the current shell resolves:
   ```sh
   type -a node python3 go cargo
   command -v node python3 go cargo
   echo "$PATH" | tr ':' '\n'
   ```
   A healthy result lists one deliberate path first (for example the shim or version-manager path) and system paths after it.
2. Compare versions in a fresh login shell, a non-interactive shell, and the IDE terminal:
   ```sh
   node -v; python3 -V; go version; cargo -V
   bash -lc 'command -v node; node -v'
   bash -c 'command -v node; node -v'
   ```
   If the interactive shell is right and `bash -c` or the IDE is wrong, the fix belongs in a non-interactive startup file or in the IDE/launcher, not in `~/.zshrc`.
3. Decide the branch:
   - Binary missing everywhere: install or add its `bin` directory to `PATH`.
   - Wrong version in one context only: jump to "Root cause and investigation" and check shell startup order and launcher environment.
   - Correct version in terminal but project pin ignored: check whether the manager is activated and whether the project version file exists and is committed.

## Stop the bleeding

Do not uninstall system Python, delete `/usr/local`, or remove version-manager directories to "clean up". First get a known-good shell and keep a copy of your shell startup files.

```sh
cp ~/.zshrc ~/.zshrc.bak.$(date +%Y%m%d%H%M%S) 2>/dev/null
cp ~/.bashrc ~/.bashrc.bak.$(date +%Y%m%d%H%M%S) 2>/dev/null
```

Open a shell that bypasses all startup files and uses only system paths:

```sh
env -i HOME="$HOME" TERM="$TERM" PATH="/usr/local/bin:/usr/bin:/bin" bash --noprofile --norc
```

In that clean shell, verify the system toolchain works (`/usr/bin/python3 -V`, `/usr/bin/git --version`). Use absolute paths in scripts and CI steps while you repair the interactive setup. If a broken `PATH`, alias, or function was exported by a startup file, start a new terminal after fixing the file; do not try to unwind it with `unset` in the broken shell.

**DANGER:** `rm -rf ~/.nvm`, `rm -rf ~/.pyenv`, or `pip uninstall` against system packages can remove toolchains other projects rely on. Move directories aside (`mv ~/.nvm ~/.nvm.old`) only after confirming nothing needs them.

## Root cause and investigation

### Which startup file does your shell read?

| Shell | Interactive non-login | Login | Non-interactive script |
| --- | --- | --- | --- |
| bash | `~/.bashrc` | `/etc/profile`, then first of `~/.bash_profile`, `~/.bash_login`, `~/.profile` | reads `$BASH_ENV` only |
| zsh | `~/.zshrc` (after `~/.zshenv`) | `/etc/zprofile`, `~/.zprofile`, then `~/.zshrc` | reads `~/.zshenv` only |
| fish | `~/.config/fish/config.fish` | same | `~/.config/fish/config.fish` |

List every place that mutates `PATH` or initializes a manager:

```sh
rg -n 'PATH|nvm|fnm|mise|asdf|pyenv|conda|rustup|GOROOT|GOPATH|corepack|volta' \
  ~/.zshenv ~/.zprofile ~/.zshrc ~/.bash_profile ~/.bash_login ~/.bashrc ~/.profile \
  ~/.config/fish/config.fish 2>/dev/null
```

Expected: a short, deliberate list. Two or more managers touching the same language is the usual cause of version flipping between shells.

### Why `nvm: command not found` happens in scripts

nvm is a shell function sourced from `~/.nvm/nvm.sh`, not a binary in `PATH`. Non-interactive shells, cron, systemd units, git hooks, and some IDE terminals never load it. Confirm:

```sh
type nvm
```

`nvm is a shell function` means it works only where that file was sourced. `not found` means the current shell did not source it. Scripts and CI should call the real binary path (`~/.nvm/versions/node/v24.15.0/bin/node`) or use `nvm exec <version> <command>`, or switch to a shim-based manager such as mise or fnm.

### Stale command hash in the current shell

bash and zsh cache command locations. After installing a new binary, the current shell can keep reporting the old path:

```sh
hash -r
type -a node
```

If `hash -r` changes the answer, the new binary is already on `PATH` and only the cache was stale.

### GUI apps, IDEs, and daemons have a different environment

Terminal emulators read your shell rc files; desktop launchers, IDEs, systemd user services, and macOS `launchd` agents usually do not. Symptoms: `go` or `node` is missing in the IDE, or the IDE uses `/usr/bin/python3` instead of the pyenv or mise version.

- Linux desktop session: check what the session imported (`systemctl --user show-environment | rg '^(PATH|LANG)='`). Put persistent session variables in `~/.config/environment.d/*.conf` (`PATH=/home/you/.local/bin:/usr/local/bin:/usr/bin:/bin`), then log out and back in.
- macOS GUI apps: `launchctl getenv PATH` shows the GUI path. A session-only fix is `launchctl setenv PATH "/opt/homebrew/bin:/usr/local/bin:$PATH"`; persistent fixes belong in `/etc/paths.d/` or in the IDE's own toolchain setting.
- Windows: user `PATH` edited via System Properties or `setx PATH "%PATH%;C:\tools\bin"` only reaches processes started afterwards. Close and reopen terminals, IDEs, and Explorer-launched apps.

### Shim managers and shadowing

Shim managers (mise, asdf, pyenv, rustup, fnm) put a shim directory early in `PATH`; the shim reads a project pin file and dispatches to the real tool. When the pin is missing, the shim falls back to a global default, which may be an old version. Check:

```sh
mise ls 2>/dev/null; mise config ls 2>/dev/null
pyenv versions 2>/dev/null; pyenv which python 2>/dev/null
rustup show 2>/dev/null
uv python list 2>/dev/null | head
```

Expected: the active version matches the pin file in the current directory (`.nvmrc`, `.node-version`, `.mise.toml`, `.tool-versions`, `.python-version`, `rust-toolchain.toml`, `go.mod` `toolchain` line).

### Go toolchain resolution

Since Go 1.21, `GOTOOLCHAIN=auto` (the default) lets the `go` command download and run the toolchain named in `go.mod` or `GOTOOLCHAIN`. Confirm:

```sh
go env GOTOOLCHAIN GOROOT GOPATH GOMODCACHE
go version
```

If a build tries to download a toolchain on an offline or proxied machine, set `GOTOOLCHAIN=local` to force the installed toolchain, or install the requested version explicitly. `go: downloading go1.27.2` followed by a network error is this mechanism, not a corrupted install.

### Node package managers after Corepack removal

Corepack is no longer distributed starting with Node.js 25; Node 24 keeps it as experimental. A `packageManager` field in `package.json` no longer activates pnpm or yarn automatically on Node 25+. Install pnpm or yarn as standalone binaries (via mise, Volta, `npm install -g pnpm`, or the official installer), and confirm `pnpm -v` matches the `packageManager` field manually or with `mise` reading `package.json`.

### `sudo` and `su` reset `PATH`

`sudo` uses `secure_path` from `/etc/sudoers` and drops most variables. `sudo node -v` finding a different binary than `node -v` is expected. Prefer installing tools in user space and avoid `sudo npm install -g` or `sudo pip install`.

## Solutions

### Safe default

1. Pick one version manager per language and remove activation lines for the others from your shell rc files. A single manager such as mise or asdf can cover Node, Python, Go, and Rust at once.
2. Put the manager's activation in the file matching how you use the shell:
   ```sh
   # ~/.zshrc for interactive zsh
   eval "$(mise activate zsh)"
   # ~/.bashrc for interactive bash
   eval "$(mise activate bash)"
   ```
   For scripts, hooks, and CI, do not rely on activation. Use shims (`~/.local/share/mise/shims` on `PATH`) or explicit execution (`mise exec -- node -v`).
3. Pin versions per project in a committed file:
   ```sh
   mise use node@24 python@3.13 go@1.26   # writes mise.toml
   node --version > .nvmrc                  # alternative for nvm users
   uv python pin 3.13                       # writes .python-version
   rustup override set 1.90                 # writes rust-toolchain.toml
   ```
4. Re-read the shell and refresh the command hash:
   ```sh
   exec zsh -l     # or: exec bash -l
   hash -r
   type -a node python3 go
   ```
5. For IDEs, set the toolchain explicitly instead of depending on inherited `PATH`. In VS Code, set the Go tools environment (`go.toolsEnvVars` with `PATH` and `GOROOT`), select the Python interpreter from the project venv, and open the repo at its root so `mise.toml` and `.python-version` are found.
6. For CI, install the pinned versions in a setup step and assert them before building:
   ```sh
   node -v && python3 -V && go version
   test "$(node -v)" = "v$(cat .nvmrc)"
   ```

### Alternatives and trade-offs

- **direnv**: loads per-directory environment when you `cd`, useful when projects need different `PATH`, proxies, or `GOPROXY` values. Requires a shell hook and `direnv allow` per project; it is not a version installer itself.
- **Containers or devcontainers**: give every contributor and CI the same toolchain with no host `PATH` work. Cost is Docker overhead and bind-mount permission quirks on Linux.
- **Nix dev shells**: `nix develop` gives a reproducible per-project toolchain. Steep learning curve and a large store; good when builds must be bit-reproducible.
- **`update-alternatives`**: switches system-wide binaries such as `java` or `gcc` with `sudo update-alternatives --config`. Fine for one system-wide version, poor for per-project pins, and risky when services depend on the current default.
- **fnm or Volta instead of nvm**: shim or binary-based Node managers that work in non-interactive shells. Migration cost is small; remove the nvm block from rc files to avoid two managers writing `PATH`.

## Verify the fix

```sh
type -a node python3 go cargo
node -v; python3 -V; go version; cargo -V
bash -c 'node -v; python3 -V'        # non-interactive shell agrees
(cd path/to/project && node -v)       # project pin is honored
```

Passing result: one expected path per tool, identical versions in the interactive shell, a non-interactive `bash -c`, the IDE terminal, and the project directory. For a GUI IDE, restart it completely after fixing session environment, then confirm its integrated terminal and language server use the expected interpreter or toolchain.

## Rollback and aftercare

Restore the startup files you backed up and open a new shell:

```sh
cp ~/.zshrc.bak.<timestamp> ~/.zshrc
exec zsh -l
```

If a manager override caused the problem, reset it (`mise unuse node`, `pyenv global system`, `rustup override unset`, `nvm alias default system`). Remove directories you moved aside only after confirming the new setup works for every project. Keep `PATH` edits in one file per shell and review shell rc changes with `git diff` if your dotfiles are versioned.

## Common mistakes

- Adding `export PATH=~/bin` without `:$PATH`, which drops system paths.
- Putting `PATH` exports in `~/.bashrc` and expecting cron, systemd, git hooks, or CI to see them.
- Editing `/etc/environment` and expecting the current shell to update; it has no shell expansion and is read at login.
- Sourcing both nvm and mise (or conda and pyenv) in the same rc file, so PATH order decides the winner.
- Using `sudo npm install -g` or `sudo pip install`, which creates root-owned files and hides the version-manager problem.
- Symlinking `/usr/local/bin/node` to a version-manager path that changes on every upgrade.
- Assuming `localhost` shell behavior equals IDE behavior; GUI-launched apps inherit a different environment.
- Leaving a `.nvmrc` in the repo without committing the manager's activation instructions for contributors and CI.

## Official documentation

- [GNU Make manual](https://www.gnu.org/software/make/manual/) — official Makefile syntax and build behavior.
- [curl documentation](https://curl.se/docs/) — official curl command and library documentation.
- [Official documentation hub](../official-docs/INDEX.md) — curated official links for every toolchain.

## Related pages

- [Environment Variables and .env Files](./env-vars-and-dotenv.md)
- [Package Managers and Lockfiles](./package-managers-and-lockfiles.md)
- [Debuggers, Profilers, and IDE Diagnostics](./debuggers-profilers-and-ide-diagnostics.md)
