---
title: "Version Managers: Install, Switch, Remove, and Clean Up"
domain: install-uninstall
tags: [version-managers, nvm, fnm, mise, asdf, pyenv, uv, rustup, go, sdkman, rbenv, volta, uninstall]
symptoms:
  - "uninstall an old Node, Python, Go, Java, or Rust version and free disk space"
  - "remove a version manager (nvm, pyenv, mise, asdf, rustup, sdkman, rbenv) without shell errors"
  - "nvm: command not found, or every new shell prints errors after deleting the manager directory"
  - "a toolchain still resolves to the old version after uninstalling a version or manager"
  - "find which directories hold toolchains, shims, global packages, and caches"
risk: medium
---

# Version Managers: Install, Switch, Remove, and Clean Up

## When to use

You installed language runtimes through a version manager and now need to remove an old version, reclaim disk space, uninstall the manager itself, or clean up after switching managers. This page covers the install and uninstall lifecycle of nvm, fnm, mise, asdf, pyenv, uv, rustup, the Go toolchain, SDKMAN, rbenv, and Volta. For choosing a manager, per-project pin resolution, and shell startup order, see [PATH and Version Managers](../dev/path-and-version-managers.md); for a binary that still resolves to the wrong copy, see [PATH Conflicts and Wrong Binaries](./path-conflicts-and-wrong-binaries.md).

## 30-second triage

1. See which managers are installed and what they currently resolve:
   ```sh
   type -a nvm fnm mise asdf pyenv rustup sdk rbenv volta 2>/dev/null
   command -v node python3 go rustc cargo java ruby 2>/dev/null
   node -v 2>/dev/null; python3 -V 2>/dev/null; go version 2>/dev/null; rustc -V 2>/dev/null
   ```
   `type nvm` saying "is a shell function" means nvm is active in this shell; `not found` means its init block is not loaded here.
2. Measure where the data lives before deleting anything:
   ```sh
   du -sh ~/.nvm ~/.local/share/fnm ~/.local/share/mise ~/.asdf ~/.pyenv ~/.rustup ~/.cargo \
     ~/.sdkman ~/.rbenv ~/go ~/.local/share/uv ~/.cache/uv ~/.cache/go-build 2>/dev/null
   ```
3. Decide the branch:
   - Remove one old runtime version, keep the manager: use the per-manager commands in **Root cause and investigation**.
   - Remove the manager completely: follow **Solutions → Safe default** (data directories plus shell rc lines).
   - Manager is gone but the wrong binary or errors remain: go to [PATH Conflicts and Wrong Binaries](./path-conflicts-and-wrong-binaries.md).

## Stop the bleeding

Back up shell startup files and record installed versions and global tools before removing anything:

```sh
for f in ~/.zshenv ~/.zprofile ~/.zshrc ~/.bash_profile ~/.bash_login ~/.bashrc ~/.profile ~/.config/fish/config.fish; do
  [ -f "$f" ] && cp "$f" "$f.bak.$(date +%Y%m%d%H%M%S)"
done
{
  echo "== node =="; node -v 2>/dev/null; npm ls -g --depth=0 2>/dev/null
  echo "== python =="; python3 -V 2>/dev/null; uv tool list 2>/dev/null
  echo "== rust =="; rustup toolchain list 2>/dev/null; cargo install --list 2>/dev/null
  echo "== go =="; go version 2>/dev/null; ls "$(go env GOPATH 2>/dev/null)/bin" 2>/dev/null
  echo "== java =="; sdk current 2>/dev/null
} > ~/version-manager-backup.txt
```

Move directories aside instead of deleting them immediately, and only delete after the new shell works:

```sh
mv ~/.nvm ~/.nvm.old    # example; keep the backup until you are sure nothing needs it
```

**DANGER:** `rm -rf ~/.nvm`, `~/.pyenv`, `~/.rustup`, `~/.asdf`, or `~/.local/share/mise` deletes every installed version, global CLI tools, and cached toolchains. Never run `rm -rf "$NVM_DIR/"` or `rm -rf "$PYENV_ROOT/"` when the variable might be unset: an empty variable turns the command into `rm -rf /`. Use `rm -rf "${NVM_DIR:?}/"` (the `:?` aborts when unset) or `mv` instead.

Remove the shell rc lines in the same change as the directory. Deleting a directory while its init block stays in `~/.zshrc` or `~/.bashrc` makes every new shell print errors such as `No such file or directory` or `command not found`. Find every line first:

```sh
rg -n 'NVM_DIR|nvm\.sh|fnm env|mise activate|mise hook-env|asdf\.sh|pyenv init|PYENV_ROOT|sdkman-init|rbenv init|VOLTA_HOME|GOROOT|GOPATH|\.local/share/mise' \
  ~/.zshenv ~/.zprofile ~/.zshrc ~/.bash_profile ~/.bash_login ~/.bashrc ~/.profile \
  ~/.config/fish/config.fish 2>/dev/null
```

## Root cause and investigation

### Manager inventory: data directories and removal commands

| Manager | Languages | Data directory | List versions | Remove one version | Remove the manager |
| --- | --- | --- | --- | --- | --- |
| nvm | Node | `~/.nvm` (`$NVM_DIR`) | `nvm ls` | `nvm uninstall 20` | rc block + `~/.nvm` |
| fnm | Node | `~/.local/share/fnm` (Linux), `~/Library/Application Support/fnm` (macOS), `%APPDATA%\fnm` (Windows) | `fnm list` | `fnm uninstall 20` | rc line + data dir |
| mise | Node, Python, Go, Rust, Java, ... | `~/.local/share/mise` (config `~/.config/mise`, cache `~/.cache/mise`) | `mise ls` | `mise uninstall node@20` | rc/shims + data, config, cache dirs |
| asdf | Multi-language | `~/.asdf` | `asdf list` | `asdf uninstall nodejs 20.11.0` | rc lines + `~/.asdf` |
| pyenv | Python | `~/.pyenv` (`$PYENV_ROOT`) | `pyenv versions` | `pyenv uninstall 3.12.0` | rc lines + `~/.pyenv` |
| uv | Python, CLI tools | `~/.local/share/uv` (Linux), `~/Library/Application Support/uv` (macOS), cache `~/.cache/uv` | `uv python list`, `uv tool list` | `uv python uninstall 3.12` | binaries `uv`/`uvx` + data/cache dirs |
| rustup | Rust | `~/.rustup`, `~/.cargo` | `rustup toolchain list` | `rustup toolchain uninstall nightly` | `rustup self uninstall` |
| Go | Go | `/usr/local/go` or distro path, `~/go`, `~/.cache/go-build` | `go version`, `go env` | remove a downloaded toolchain or wrapper | remove Go install + PATH line |
| SDKMAN | Java, Maven, Gradle, ... | `~/.sdkman` | `sdk current`, `sdk list java` | `sdk uninstall java <id>` | init line + `~/.sdkman` |
| rbenv | Ruby | `~/.rbenv` | `rbenv versions` | `rbenv uninstall 3.2.0` | init line + `~/.rbenv` |
| Volta | Node | `~/.volta` (Windows: `%LOCALAPPDATA%\Volta`) | `volta list` | `volta uninstall node@20` | system uninstaller + data dir |

Use the manager's own commands (`fnm env`, `pyenv root`, `rbenv root`, `rustup show`, `uv python dir`, `uv tool dir`, `uv cache dir`, `go env GOPATH GOMODCACHE GOCACHE`, `mise doctor`) to confirm the paths before deleting anything. Custom environment variables such as `NVM_DIR`, `PYENV_ROOT`, `FNM_DIR`, `MISE_DATA_DIR`, `UV_PYTHON_INSTALL_DIR`, or `CARGO_HOME` move these locations.

### Node: nvm, fnm, and Volta

- **nvm** is a shell function sourced from `~/.nvm/nvm.sh`, not a binary. It cannot uninstall the version currently in use: switch away first (`nvm use 24`, `nvm alias default 24`), then `nvm uninstall 20`. Clear its download cache with `nvm cache clear` and inspect it with `nvm cache dir`. To remove nvm, delete the `NVM_DIR`/`nvm.sh` lines from your rc file and remove `~/.nvm`. Note that `nvm ls-remote` and `nvm ls` need network access for remote listings; local listing works offline.
- **fnm** is a standalone binary with shims. Its init line is usually `eval "$(fnm env --use-on-cd --shell zsh)"` (use `bash`, `fish`, or `powershell` for other shells). Run `fnm list`, `fnm uninstall <version>`, and remove the rc line plus the data directory reported by `fnm env`. On Windows, `fnm` installed via winget/scoop is removed with that package manager.
- **Volta** manages Node, npm, yarn, and pnpm through shims. `volta list`, `volta uninstall node@20`; remove Volta itself through its installer or Settings → Apps, then delete `%LOCALAPPDATA%\Volta` (Windows) or `~/.volta` and remove the Volta `bin` directory from `PATH`.

### Multi-language: mise and asdf

- **mise** installs tools under `~/.local/share/mise/installs/<tool>/<version>` and reads config from `~/.config/mise` and project `mise.toml`. `mise ls` lists installed versions and active sources; `mise uninstall node@20` removes one version; `mise prune` removes versions no longer referenced by any config. `mise cache clear` clears downloads, and `mise doctor` reports activation and PATH problems. To remove mise completely, delete its `activate` or `hook-env` line (and any `~/.local/share/mise/shims` PATH entry), then remove `~/.local/share/mise`, `~/.config/mise`, and `~/.cache/mise` after backing up `mise.toml` files.
- **asdf** stores plugins and versions in `~/.asdf`. In asdf 0.16 and newer, set versions with `asdf set nodejs 24.11.0` (project) or `asdf set --home nodejs 24.11.0` (user default); older guides use `asdf global` and `asdf local`. Remove a version with `asdf uninstall nodejs 20.11.0`, remove a plugin with `asdf plugin remove nodejs`, and refresh shims with `asdf reshim`. To remove asdf, delete the `asdf.sh`/`asdf.fish` source lines and `~/.asdf`; keep project `.tool-versions` files because they document the versions other contributors need.

### Python: pyenv and uv

- **pyenv** compiles Python into `~/.pyenv/versions`; `pyenv uninstall 3.12.0` removes one version and its packages, `pyenv versions` lists them, and `pyenv rehash` rebuilds shims. Virtualenvs created with the pyenv-virtualenv plugin live under `~/.pyenv/versions/<version>/envs`; list them with `pyenv virtualenvs` and delete with `pyenv virtualenv-delete <name>`. Removing pyenv means deleting the `PYENV_ROOT`/`pyenv init` lines and `~/.pyenv`.
- **uv** can install standalone Python builds and CLI tools without pyenv. Check `uv python list` (it marks managed versus system interpreters), `uv python dir`, `uv tool list`, `uv tool dir`, and `uv cache dir`. Remove a Python with `uv python uninstall 3.12` (or `--all` for every uv-managed version), remove a CLI tool with `uv tool uninstall <tool>`, and free cache space with `uv cache prune` (keeps cache entries still in use) or `uv cache clean` (removes everything). To uninstall uv itself, remove the `uv` and `uvx` binaries (usually `~/.local/bin/uv` and `~/.local/bin/uvx`), remove any PATH line added by `uv python update-shell`, and delete the data and cache directories printed by `uv python dir`, `uv tool dir`, and `uv cache dir`. If uv was installed by Homebrew, pipx, or a package manager, uninstall it through that manager instead.

### Rust: rustup

`rustup toolchain list` shows installed toolchains, `rustup toolchain uninstall nightly` removes one, `rustup component remove rust-docs` and `rustup target remove <triple>` trim a toolchain, and `rustup self uninstall` removes rustup and all toolchains. `rustup self uninstall -y` skips the confirmation prompt.

- `rustup self uninstall` removes rustup's proxy binaries from `~/.cargo/bin`, but leaves `cargo install` binaries and the registry cache in `~/.cargo`. List installed tools with `cargo install --list` before deleting `~/.cargo`.
- Do not delete `~/.rustup` manually while `~/.cargo/bin/rustc` remains: the proxy stays on PATH and fails with errors about a missing toolchain. Use `rustup self uninstall` instead.

### Go toolchains

```sh
go env GOROOT GOPATH GOMODCACHE GOCACHE GOTOOLCHAIN
readlink -f "$(command -v go)"
```

- A tarball install puts Go in `/usr/local/go` with `export PATH=$PATH:/usr/local/go/bin` in `/etc/profile.d/go.sh` or a shell rc file. Remove the directory and the PATH line together. A distribution install is owned by the package manager (`dpkg -S`, `rpm -qf`); remove the owning package instead of deleting files under `/usr/lib/go-*`.
- `GOTOOLCHAIN=auto` downloads the toolchain named in `go.mod` into the module cache (`~/go/pkg/mod/golang.org/toolchain@*`). `go clean -modcache` removes those downloads and all module cache entries (they re-download on the next build); `go clean -cache` clears the build cache (`GOCACHE`); `go clean -testcache` clears test results.
- The `golang.org/dl` wrapper (`go install golang.org/dl/go1.26.8@latest && go1.26.8 download`) stores SDKs under `~/sdk/go1.26.8`. Remove the wrapper binary in `$(go env GOPATH)/bin` and the `~/sdk/go<version>` directory if you no longer need that version. Set `GOTOOLCHAIN=local` to stop automatic toolchain downloads.

### Java and Ruby: SDKMAN and rbenv

- **SDKMAN**: `sdk list java` shows candidates, `sdk current` shows the active version, `sdk default java <id>` switches it, and `sdk uninstall java <id>` removes one. `sdk flush archives` and `sdk flush temp` clear downloaded archives and temporary files in `~/.sdkman`. To remove SDKMAN, delete the `sdkman-init.sh` source line from your rc file and `~/.sdkman`.
- **rbenv**: `rbenv versions` lists installed Rubies, `rbenv uninstall 3.2.0` removes one (with its gems), and `rbenv rehash` refreshes shims. Installing versions needs the `ruby-build` plugin. To remove rbenv, delete the `rbenv init` line and `~/.rbenv`.

### Windows version managers

- **nvm-windows** is a different project from nvm: `nvm list`, `nvm install 24`, `nvm use 24`, `nvm uninstall 20`, and `nvm root` to find its directory. It creates a symlink at `C:\Program Files\nodejs`, so switching versions often needs an elevated terminal.
- **fnm, mise, and Volta** on Windows are best installed and removed through winget or Scoop, with the same data-directory cleanup as above. Check `where.exe node` and disable conflicting App Execution Aliases under Settings → Apps → Advanced app settings before debugging further.

### Why leftovers and conflicts survive an uninstall

Three things outlive `uninstall` commands: shell rc activation lines, shims or symlinks in a `bin` directory that is still on PATH, and caches/downloads under `~/.cache`, `~/Library/Caches`, or `%LOCALAPPDATA%`. A second manager for the same language causes the opposite problem: the uninstalled version stays hidden, but another manager's shim still provides the tool. `type -a <tool>` lists every copy in PATH order, so it tells you whether the survivor is a leftover shim or a second manager.

## Solutions

### Safe default

1. Record global tools and versions (the backup block in **Stop the bleeding**). Global CLIs are the part people forget to reinstall.
2. Remove old versions with each manager's own uninstall command from the inventory table. Confirm with the list command that only the versions you want remain:
   ```sh
   nvm uninstall 20 && nvm ls
   fnm uninstall 20 && fnm list
   mise uninstall node@20 && mise ls
   asdf uninstall nodejs 20.11.0 && asdf list nodejs
   pyenv uninstall 3.12.0 && pyenv versions
   uv python uninstall 3.12 && uv python list
   rustup toolchain uninstall nightly && rustup toolchain list
   sdk uninstall java <id> && sdk current java
   rbenv uninstall 3.2.0 && rbenv versions
   ```
3. Prune caches that are safe to rebuild: `mise prune`, `uv cache prune`, `sdk flush archives`, `nvm cache clear`, `go clean -cache`, `rustup self update` (no cache command needed). Rebuildable caches cost download time later, not data.
4. Remove a manager completely:
   - Delete its activation lines from every shell rc file shown by the `rg` search, and remove its `bin` or `shims` directory from `PATH` exports.
   - Open a fresh shell and confirm `command -v <manager>` is empty and no startup error appears.
   - Move data directories aside (`mv ~/.pyenv ~/.pyenv.old`), run the tools you still rely on for a few days, then delete the moved directory.
   - On Windows, uninstall through winget/Scoop/Settings → Apps and remove the leftover `%APPDATA%` or `%LOCALAPPDATA%` folder after backing up config.
5. Verify with the checks below.

### Alternatives and trade-offs

- **Uninstall through the original install channel**: Homebrew, winget, Scoop, or apt removal deletes the manager's binaries and shims, but never deletes version directories under your home directory. Use it to remove the program, then delete the data directories manually.
- **Consolidate on one manager**: mise or asdf can replace nvm, pyenv, rbenv, and SDKMAN. Migrate project pins (`mise use node@24 python@3.13`), remove the old managers' rc lines, and uninstall the old data directories once projects build. The cost is re-downloading runtimes and learning one more tool.
- **Keep versions, delete only caches**: if disk space is the problem, `mise prune`, `uv cache prune`, `go clean -cache`, `nvm cache clear`, and `sdk flush archives` recover space without removing runtimes or global tools.
- **Pin with system fallback**: keep a distro or system install as fallback (`pyenv global system`, `nvm alias default system`) so scripts still work after removing a user-space version. Distro versions are usually older; do not mix them with shims unless PATH order is deliberate.

## Verify the fix

```sh
type -a node python3 go rustc java ruby 2>&1
command -v nvm fnm mise asdf pyenv rustup sdk rbenv 2>/dev/null
bash -lc 'echo shell-ok; command -v node; node -v' 2>&1
```

Passing result: no `No such file or directory` or `command not found` errors when a new login shell starts, removed versions no longer appear in the manager's list command, and each remaining tool resolves to one deliberate path. For removed managers, `command -v <manager>` is empty and the data directory no longer exists (or is only the `.old` staging copy you chose to keep). Check disk space with `du -sh` on the directories from the triage step.

## Rollback and aftercare

- Restore shell rc files from the `.bak.<timestamp>` copies and open a new shell. Move a staged directory back (`mv ~/.nvm.old ~/.nvm`) before deleting it.
- Reinstall the manager and versions, then reinstall global tools from `~/version-manager-backup.txt`: `npm install -g <tool>`, `uv tool install <tool>`, `cargo install <tool>`, `sdk install java <id>`.
- Project pin files (`.nvmrc`, `.node-version`, `.python-version`, `.tool-versions`, `mise.toml`, `rust-toolchain.toml`, `go.mod`) stay in the repository, so reinstalling the manager and running its install command restores the pinned versions.
- Aftercare: remove `.old` staging directories once everything works, keep only one manager per language, and keep caches bounded with a periodic prune command instead of waiting for disk pressure.

## Common mistakes

- Deleting a manager directory but leaving its init lines in the rc file, which produces errors in every new shell.
- Using unguarded `rm -rf "$NVM_DIR/"` or `rm -rf "$PYENV_ROOT/"`; an unset variable makes the target `/`.
- Removing `~/.rustup` by hand instead of running `rustup self uninstall`, leaving broken `rustc`/`cargo` proxies in `~/.cargo/bin`.
- Deleting `~/.cargo` when other tools were installed with `cargo install`; list them first.
- Keeping nvm and mise (or pyenv and conda) active for the same language and debugging PATH order instead of removing one.
- Running `sudo npm install -g` inside an nvm setup, which creates root-owned files and breaks later version switches.
- Editing rc files without `hash -r` or a fresh shell and concluding the change did nothing.
- Removing a distro `nodejs` or `python3` package that system tools depend on while trying to clean up a version manager.

## Official documentation

- [nvm: Node Version Manager](https://github.com/nvm-sh/nvm) — install script, shell setup, `nvm uninstall`, cache commands, and default alias behavior.
- [uv: Python versions](https://docs.astral.sh/uv/concepts/python-versions/) — managed Python installs, `uv python uninstall`, install directories, and `UV_PYTHON_INSTALL_DIR`.
- [rustup book](https://rust-lang.github.io/rustup/) — toolchain and component removal, overrides, and `rustup self uninstall`.

## Related pages

- [PATH and Version Managers](../dev/path-and-version-managers.md)
- [PATH Conflicts and Wrong Binaries](./path-conflicts-and-wrong-binaries.md)
- [Leftover Config, Caches, and Disk Space](./leftovers-disk-space-and-cleanup.md)
- [Broken Installs and Repair](./broken-installs-and-repair.md)
