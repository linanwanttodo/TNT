---
title: Install Node.js and Switch Versions
domain: node
tags: [node, install, lts, nvm, fnm, volta, mise, corepack, path, global-install, eacces]
symptoms:
  - "node: command not found or zsh: command not found: node"
  - "node -v shows a different version in a new terminal, IDE, cron job, or CI"
  - "nvm: command not found, or nvm works in one shell but not in scripts"
  - "corepack: command not found on Node 25 or newer"
  - "npm error code EACCES ... permission denied, mkdir '/usr/local/lib/node_modules/...'"
  - "npm root -g or npm prefix -g points into /usr/local while node runs from ~/.nvm"
  - "which node and which npm resolve to different installations"
  - "切换 Node 版本不生效 / node 安装 / 全局 npm 包权限不足"
risk: medium
---

# Install Node.js and Switch Versions

## When to use

Use this page to install Node.js, move a project or machine to a supported release, pin a version per repository, or fix a mismatch where `node`, `npm`, a global CLI, an IDE, or CI each pick a different Node. As of January 2027 the supported lines are Node 26 "Lithium" (Active LTS), Node 24 "Krypton" (Maintenance LTS since October 2026), and Node 22 "Jod" (Maintenance LTS, end of life April 2027); Node 25 and older are end of life, and Node 27 is an Alpha. From Node 27 onward there is one major release per April, promoted to LTS in October, and every release becomes LTS.

## 30-second triage

1. Print what actually runs and where it lives:

   ```sh
   node -v
   npm -v
   which -a node npm
   type -a node npm
   readlink -f "$(command -v node)"
   ```

   Healthy output: one deliberate path first (version-manager bin or shim), `node` and `npm` from the same installation prefix, and a version that matches the project.

2. Compare the global npm prefix with the Node location:

   ```sh
   npm prefix -g
   npm root -g
   echo "$PATH" | tr ':' '\n' | nl | head -15
   ```

   Healthy output on a dev machine: the prefix sits under your home directory or the version manager (for example `~/.nvm/versions/node/v26.x.x`), not `/usr/local` or `/usr`. A root-owned prefix explains every `EACCES` on `npm install -g`.

3. List what manages Node and branch:

   ```sh
   nvm ls 2>/dev/null || fnm list 2>/dev/null || volta list 2>/dev/null || mise ls node 2>/dev/null || true
   corepack --version 2>/dev/null || echo "corepack not installed"
   ```

   - Nothing installed, or you want a clean supported setup: use **Safe default**.
   - Several versions exist but the wrong one wins: read **Root cause and investigation**.
   - `npm install -g` fails with `EACCES`: skip to the per-user prefix fix in **Safe default**.

## Stop the bleeding

- Do not run `sudo npm install -g`, `sudo chown -R` on `/usr/local` or your home directory, or delete `/usr/bin/node` to "clean up". Those actions break other tools and system services.
- Keep the current working Node installed until the new one builds and tests the project.
- Pin the current shell to a known-good binary without editing any startup file:

  ```sh
  export PATH="$HOME/.nvm/versions/node/v24.15.0/bin:$PATH"
  hash -r
  node -v && npm -v
  ```

- Back up shell startup files before editing them; a syntax error there breaks every new terminal:

  ```sh
  cp ~/.bashrc ~/.bashrc.bak.$(date +%F) 2>/dev/null || true
  cp ~/.zshrc ~/.zshrc.bak.$(date +%F) 2>/dev/null || true
  ```

- If global CLIs vanished after switching Node, they are still installed under the old prefix (`npm root -g` while running the old version). Reinstall them after the new Node works instead of copying `node_modules` between versions.

## Root cause and investigation

**`nvm` is a shell function, not a binary.** Non-interactive shells, cron, systemd units, git hooks, and many IDE terminals never source `~/.nvm/nvm.sh`. Confirm with `type nvm`. If it prints `nvm is a shell function`, scripts must call the real binary path or `nvm exec <version> <command>`; for shims that work everywhere, use fnm, Volta, or mise.

**PATH order and multiple installations.** Every copy of Node below can coexist:

| Source | Typical path |
| --- | --- |
| nvm | `~/.nvm/versions/node/v26.x.x/bin/node` |
| fnm | `~/.local/share/fnm/aliases/default/bin/node` |
| Volta | `~/.volta/bin/node` (shim) |
| mise | `~/.local/share/mise/shims/node` |
| Homebrew (macOS) | `/opt/homebrew/bin/node` or `/opt/homebrew/opt/node@24/bin/node` |
| Distro package / NodeSource | `/usr/bin/node` |

The first `node` on `PATH` wins. Check the real target with `readlink -f "$(command -v node)"` and `ls -l "$(command -v node)"`. If `/usr/bin/node` comes before a version manager's directory, or if a GUI/IDE has its own PATH, the terminal and the IDE disagree. Test a clean login and non-login shell:

```sh
bash -lc 'command -v node; node -v'
bash -c 'command -v node; node -v'
```

**`node` and `npm` come from different installs.** `npm` is a script next to `node`; if `/usr/bin/npm` appears before the nvm `bin` directory, global packages install into `/usr/local/lib/node_modules` while `node` runs from nvm. Fix PATH order, not npm.

**`EACCES` on global installs.** The error looks like:

```text
npm error code EACCES
npm error syscall mkdir
npm error path /usr/local/lib/node_modules/pnpm
npm error errno -13
npm error Error: EACCES: permission denied, mkdir '/usr/local/lib/node_modules/pnpm'
```

Root cause: npm's global prefix is root-owned (distro or `/usr/local` install). Fix it with a version manager, or with a per-user prefix, never with `sudo`.

**Corepack and `packageManager`.** Corepack is bundled with Node through Node 24 and was removed from Node 25 and later. On Node 25+ `corepack` prints `command not found` until you install it (`npm install -g corepack`). When enabled, it creates `pnpm`/`yarn` shims next to the `node` binary and downloads the exact version named in `package.json`'s `packageManager` field. On a root-owned prefix, `corepack enable` fails with `EACCES`; put Node under your home directory first.

**Platform notes.** macOS with Homebrew: `brew install node` is the latest Current line; versioned formulae such as `node@24` are keg-only, so add `$(brew --prefix node@24)/bin` to `PATH`. Windows: nvm-windows keeps a symlink at `C:\Program Files\nodejs` and needs an elevated terminal for `nvm use`; `where node` shows all copies. Avoid installing nvm-windows and Volta for the same user.

## Solutions

### Safe default

1. Choose a supported line: Node 26 (Active LTS) for new work, Node 24 if a dependency has not caught up. Never pick an odd-numbered or Alpha release for production.

2. On Linux and macOS, install nvm, then Node 26. Download the installer to a file, read it, then run it with the version pinned by the nvm README (the 0.40.x series is current at the time of writing):

   ```sh
   curl -fsSL -o /tmp/nvm-install.sh https://raw.githubusercontent.com/nvm-sh/nvm/v0.40.8/install.sh
   less /tmp/nvm-install.sh
   bash /tmp/nvm-install.sh
   export NVM_DIR="$HOME/.nvm"
   . "$NVM_DIR/nvm.sh"
   nvm install 26
   nvm alias default 26
   nvm use 26
   node -v && npm -v
   ```

   The installer adds the `nvm.sh` source line to your shell rc file. Open a new terminal and confirm `command -v node` points into `~/.nvm/versions/node/v26...`.

3. Pin the version per project and commit it:

   ```sh
   echo 26 > .nvmrc
   nvm use          # reads .nvmrc
   ```

   Teammates then run `nvm use` after cloning. Add `"engines": { "node": ">=24" }` to `package.json` so installs warn on unsupported runtimes.

4. On Windows, pick one: the official MSI or `winget install OpenJS.NodeJS.LTS` (confirm the id with `winget search Node.js`), Volta, or nvm-windows. With nvm-windows, open an elevated PowerShell for `nvm install lts` and `nvm use lts`, then verify in a normal terminal with `node -v` and `where.exe node`.

5. For global CLIs, prefer Corepack on Node 24 or install them under the active version manager's prefix:

   ```sh
   corepack enable
   corepack use pnpm@12    # writes "packageManager" to package.json
   ```

   On Node 25+, run `npm install -g corepack` first. If you must keep a system Node whose prefix is root-owned, switch npm to a per-user prefix instead of using `sudo`:

   ```sh
   mkdir -p "$HOME/.npm-global"
   npm config set prefix "$HOME/.npm-global"
   export PATH="$HOME/.npm-global/bin:$PATH"
   hash -r
   npm install -g pnpm
   command -v pnpm
   ```

   Global packages from the old prefix are no longer on PATH; reinstall the ones you need.

6. Install from official binaries when you cannot use a manager. Verify the checksum before extracting:

   ```sh
   V=26.15.1   # confirm the current release at https://nodejs.org/dist/
   curl -fsSLO "https://nodejs.org/dist/v$V/node-v$V-linux-x64.tar.xz"
   curl -fsSLO "https://nodejs.org/dist/v$V/SHASUMS256.txt"
   grep "node-v$V-linux-x64.tar.xz" SHASUMS256.txt | sha256sum -c -
   mkdir -p "$HOME/.local"
   tar -xJf "node-v$V-linux-x64.tar.xz" -C "$HOME/.local"
   ln -sfn "$HOME/.local/node-v$V-linux-x64" "$HOME/.local/node"
   export PATH="$HOME/.local/node/bin:$PATH"
   node -v
   ```

   On macOS use `node-v$V-darwin-arm64.tar.gz` (or `darwin-x64` on Intel) and verify with `shasum -a 256 -c`. Check that the `grep` line prints `OK`.

### Alternatives and trade-offs

- **fnm**: fast Rust manager with automatic switching on `cd`. Install from the fnm README or `brew install fnm`, add `eval "$(fnm env --use-on-cd --shell zsh)"` (use `--shell bash` for bash) to your rc file, then `fnm install 26`, `fnm default 26`, and commit `.node-version`. Trade-off: one more shell hook; verify it is added only once.
- **Volta**: shim-based, works on Linux, macOS, and Windows without a shell hook. `volta install node@26 pnpm@12`, then `volta pin node@26` inside a repo writes the `volta` field in `package.json`. Trade-off: pins live in `package.json` rather than `.nvmrc`, and it manages only tools you install through it.
- **mise**: polyglot version manager (Node, Python, Go, and more). `mise use -g node@26` sets the default, `mise use node@24` writes `mise.toml` for the project, `mise install` installs pinned tools. Trade-off: more moving parts than a Node-only manager.
- **pnpm runtime**: pnpm 12 can manage Node itself with `pnpm runtime set node 26 -g` or save a runtime in `devEngines.runtime`. Useful when pnpm is already the team's package manager.
- **Distro packages and NodeSource**: one Node for all users and services, suitable for servers and containers. Trade-offs: distro packages often lag LTS, the global prefix is root-owned (the `EACCES` trap), and upgrades move every app at once. Prefer official Node Docker images or a version manager.
- **Homebrew (macOS)**: `brew install node@24` gives a keg-only formula; add `$(brew --prefix node@24)/bin` to `PATH` in your shell rc. `brew install node` tracks the latest release, which may be Current rather than LTS.

## Verify the fix

Run these in a fresh terminal, then repeat the first two in a non-interactive shell and in your IDE:

```sh
node -v
npm -v
command -v node
readlink -f "$(command -v node)"
npm prefix -g
node -e 'console.log(process.execPath, process.versions.modules)'
bash -lc 'command -v node; node -v'
bash -c 'command -v node; node -v'
```

Passing result: the version matches the LTS line you chose (for example `v26.15.1`), `command -v node` and `npm prefix -g` agree on the installation, `npm prefix -g` is not `/usr/local` unless intentional, and the non-interactive shell resolves the same binary. Then check a global CLI (`pnpm -v` or `npx --version`) and `node --version` inside your IDE terminal. On Node 24, `corepack --version` should print a version; on Node 25+, it prints one only after `npm install -g corepack`.

## Rollback and aftercare

- Switch the default back: `nvm alias default 24` (or `nvm use 24`), `fnm default 24`, `volta pin node@24`, or `mise use -g node@24`.
- Remove a project pin by deleting `.nvmrc`, `.node-version`, `mise.toml`, or the `volta` block, and update `engines.node` if it changed.
- Shell changes: restore the `.bak` file or remove the added `nvm.sh` / `fnm env` line, then open a new terminal.
- Per-user npm prefix: `npm config delete prefix`, remove the PATH line, and reinstall global packages under the previous prefix.
- Corepack: `corepack disable` removes its shims from the Node `bin` directory; `npm uninstall -g corepack` removes the package.
- Aftercare: commit the pin file, the `engines` field, the CI Node version, and the Docker base image tag (`node:26-bookworm-slim`, not `node:latest`) together. Track the release calendar: Node 22 reaches end of life in April 2027, Node 24 in April 2028, and Node 26 in April 2029.

## Common mistakes

- `sudo npm install -g` "fixes" one install and leaves root-owned files that cause `EACCES` for every future npm command.
- Running `sudo chown -R $(whoami) /usr/local` or `~/.npm`; this can break system packages and hide the real prefix problem.
- Installing nvm, fnm, Volta, and a Homebrew Node on the same account; PATH order then changes between shells and IDE versions.
- Expecting `nvm use` to affect scripts, cron, git hooks, or IDE tasks; `nvm` is only a shell function.
- Editing `~/.bashrc` on macOS zsh, or forgetting a new terminal after editing the rc file.
- Piping an install script from a search result without reading it or pinning a version.
- Using Node 25 (already EOL) or an Alpha release in production, or assuming Node 25+ still ships Corepack.
- Forgetting that changing npm's global prefix hides previously installed global CLIs until they are reinstalled.

## Official documentation

- [Node.js Releases](https://nodejs.org/en/about/previous-releases) — check which lines are Active LTS or Maintenance LTS and their end-of-life dates before choosing a version.
- [Node.js Downloads](https://nodejs.org/en/download) — official installers, binary archives, checksums, and platform-specific instructions.
- [nvm README](https://github.com/nvm-sh/nvm) — current install script version, shell setup, `.nvmrc` usage, and `nvm` commands.

## Related pages

- [PATH and Version Managers](../dev/path-and-version-managers.md)
- [npm, pnpm, Yarn, and Bun: Package Managers, Lockfiles, and Installs](./package-managers-lockfiles-and-installs.md)
- [ESM vs CommonJS, package.json exports, and Module Resolution Errors](./esm-cjs-and-package-exports.md)
- [Security Audits, Dependency Upgrades, and Supply-Chain Hardening](./security-audit-and-upgrades.md)
- [Runtime Errors: Ports, OpenSSL, TLS, and Network](./runtime-network-tls-and-openssl-errors.md)
