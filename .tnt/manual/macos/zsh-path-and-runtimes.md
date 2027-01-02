---
title: "zsh Startup, PATH, and Java/Node/Python/Go Runtimes"
domain: macos
tags: [macos, zsh, path, shell-profile, java, node, python, go, nvm, rosetta, environment]
symptoms:
  - "zsh: command not found: node, java, python3, go, or a Homebrew CLI"
  - "a command works in Terminal but not in an IDE, script, cron job, or non-interactive shell"
  - "PATH changes in ~/.zshrc or ~/.zprofile do not take effect"
  - "the wrong Java, Node, Python, or Go version is used, or JAVA_HOME is empty"
  - "java -version says Unable to locate a Java Runtime"
  - "a runtime reports x86_64 under Rosetta on an Apple Silicon Mac"
risk: medium
---

# zsh Startup, PATH, and Java/Node/Python/Go Runtimes

## When to use

A command is missing or the wrong version of Java, Node.js, Python, or Go runs on macOS. This covers zsh startup files, `PATH` order and duplicates, the macOS `java_home` stub, version managers, and Apple Silicon architecture mismatches. For Homebrew itself, see [homebrew-and-architecture.md](./homebrew-and-architecture.md).

## 30-second triage

1. Identify shell, architecture, and translation state:
   ```sh
   echo "$SHELL"; dscl . -read "$HOME" UserShell
   uname -m; arch; sysctl -n sysctl.proc_translated 2>/dev/null || echo 0
   ```
   Expected: `/bin/zsh`, `arm64` on Apple Silicon, and `0` for a native shell (`1` means Rosetta).
2. Compare login and non-login PATHs, and list matches:
   ```sh
   zsh -lic 'print -l $path'
   zsh -c 'print -l $path'
   type -a node java python3 go 2>&1
   ```
   Expected: login shell includes `/opt/homebrew/bin`, `~/.local/bin`, and runtime directories; `type -a` shows every match in resolution order.
3. Decide: missing directory → shell startup fix; multiple versions → pin with manager/`JAVA_HOME`; works in Terminal but not IDE/scripts → non-login section; wrong CPU → Rosetta section.

## Stop the bleeding

Back up shell files and avoid leaking secrets (never paste raw `env` output; it may contain tokens):

```sh
for f in ~/.zshenv ~/.zprofile ~/.zshrc ~/.zlogin; do
  [ -f "$f" ] && cp "$f" "$f.bak.$(date +%Y%m%d%H%M%S)"
done
ls -la ~/.zsh* /etc/zshenv /etc/zprofile /etc/zshrc /etc/zlogin 2>/dev/null
```

Expected: timestamped backups beside existing files. Test a clean shell with `zsh -f`; if commands work there after setting `PATH` manually, a startup file is at fault. Do not delete runtime directories or run `sudo chmod -R 777`. **DANGER**: `sudo rm -rf /Library/Java/JavaVirtualMachines/<jdk>` or removing `/usr/local/go` deletes installed runtimes and breaks IDEs/build tools.

## Root cause and investigation

### zsh startup order and non-login shells

1. `/etc/zshenv`, `~/.zshenv` — always read, including scripts.
2. `/etc/zprofile`, `~/.zprofile` — login shells; macOS `/etc/zprofile` runs `path_helper`, which prepends `/etc/paths` and `/etc/paths.d`.
3. `/etc/zshrc`, `~/.zshrc` — interactive shells.
4. `/etc/zlogin`, `~/.zlogin` — login shells after `.zshrc`.

Terminal opens a login interactive shell (reads `.zprofile` and `.zshrc`). Scripts, IDE tasks, `ssh host command`, and cron often read only `.zshenv`. GUI apps from Finder/Dock read none of these files.

```sh
grep -nE 'PATH|path_helper|JAVA_HOME|NVM_DIR|GOROOT|GOPATH|brew shellenv|conda|pyenv|uv' \
  ~/.zshenv ~/.zprofile ~/.zshrc ~/.zlogin 2>/dev/null
print -l $path | sort | uniq -d
```

Expected: each tool configured once; `uniq -d` prints nothing. Duplicates usually come from adding a directory in both `.zprofile` and `.zshrc` or combining `brew shellenv` with a manual export.

### Java on macOS

`/usr/bin/java` is a launcher stub, not a JDK. Check installed JDKs and architecture:

```sh
/usr/libexec/java_home -V 2>&1
java -version 2>&1
java -XshowSettings:properties -version 2>&1 | grep -E 'java.home|os.arch'
```

Expected: `java_home -V` lists JDKs; `java -version` prints version; `os.arch` is `aarch64` for native Apple Silicon. `Unable to locate a Java Runtime` means no JDK is registered and `JAVA_HOME` is unset/invalid. For Homebrew OpenJDK (keg-only), link it so `java_home` finds it:

```sh
brew --prefix openjdk@21
sudo ln -sfn "$(brew --prefix openjdk@21)/libexec/openjdk.jdk" /Library/Java/JavaVirtualMachines/openjdk-21.jdk
/usr/libexec/java_home -V 2>&1
```

**DANGER**: `ln -sfn` replaces an existing symlink at that path; verify the path is not an existing JDK directory first.

### Node.js, Python, Go, and Rosetta

```sh
type -a node npm python3 pip3 go 2>&1
node -p 'process.execPath + " " + process.version + " " + process.arch' 2>/dev/null
python3 -c 'import sys, platform; print(sys.executable, sys.version.split()[0], platform.machine())' 2>/dev/null
go version 2>/dev/null; go env GOROOT GOPATH GOMODCACHE GOARCH 2>/dev/null
```

- `node` resolves to `/opt/homebrew/bin/node` while nvm lives in `~/.nvm`: nvm is a shell function loaded in `~/.zshrc`; run `nvm use` or remove the duplicate global install.
- `python3` resolves to `/usr/bin/python3`: without CLT it is an install prompt stub; with CLT it is Apple's Python at `/Library/Developer/CommandLineTools/usr/bin/python3`. Use Homebrew, `uv`, or `pyenv` for project work.
- `go` missing after the official `.pkg`: it installs `/usr/local/go/bin/go`; add `/usr/local/go/bin` to `PATH` in `~/.zprofile`.
- `externally-managed-environment` from `pip install`: Homebrew Python follows PEP 668; use a venv or `uv`, never `sudo pip`.
- Expected native results: `arm64`/`aarch64` from Node/Python/Go/Java. If any reports `x64`/`x86_64`/`amd64`, that process runs under Rosetta. Check the terminal app's **Open using Rosetta** option and test `arch -arm64 /bin/zsh -lic 'arch'`.

## Solutions

### Safe default

Put shared PATH setup and version selectors in `~/.zprofile`, interactive manager hooks in `~/.zshrc`, and deduplicate with zsh's `typeset -U`:

```sh
# ~/.zprofile
typeset -U path PATH
eval "$(/opt/homebrew/bin/brew shellenv)"   # /usr/local/bin/brew on Intel
export PATH="$HOME/.local/bin:$PATH"
export PATH="$PATH:/usr/local/go/bin"       # official Go pkg; omit for Homebrew Go
if [ -x /usr/libexec/java_home ]; then
  export JAVA_HOME="$(/usr/libexec/java_home -v 21 2>/dev/null)"
fi
```

```sh
# ~/.zshrc (only if using nvm)
export NVM_DIR="$HOME/.nvm"
[ -s "$NVM_DIR/nvm.sh" ] && . "$NVM_DIR/nvm.sh"
```

Open a new terminal (or `exec zsh -l`) and verify:

```sh
zsh -lic 'command -v brew java node python3 go'
zsh -lic 'java -version; node -v; python3 --version; go version'
```

Expected: paths resolve to intended installs and versions print without errors. For Python projects use a per-project environment:

```sh
python3 -m venv .venv && source .venv/bin/activate
python -m pip install -U pip
```

Expected: prompt shows the environment and `python -c 'import sys; print(sys.prefix)'` points inside `.venv`.

### Alternatives and trade-offs

- **PATH export in `~/.zshenv`**: visible to scripts and IDEs. Keep it tiny and side-effect free; slow commands run for every script, `scp`, and automation call.
- **Version managers** (`nvm`, `pyenv`/`uv`, `go toolchain`, `java_home -v`): best for multiple versions, but add startup time and must be initialized in the right shell type.
- **Go toolchain switching**: Go 1.21+ downloads the toolchain named in `go.mod`; set `GOTOOLCHAIN=local` to prevent downloads on offline/controlled machines.
- **GUI app environment**: Finder-launched apps do not inherit `~/.zprofile`. Set variables in app settings; for temporary debugging use `launchctl setenv JAVA_HOME "$JAVA_HOME"` and relaunch the app (lasts until reboot; never put secrets there).
- **Symlinks into `/usr/local/bin`**: useful for fixed-PATH GUI tools, but creates a second source of truth; keep one owner and check with `type -a`.

## Verify the fix

```sh
zsh -lic 'print -l $path | head -20'
zsh -lic 'command -v node java python3 go'
zsh -lic 'node -v; java -version; python3 --version; go version'
zsh -c 'command -v node; command -v python3'
print -l $path | sort | uniq -d
```

Expected: intended paths resolve, versions match the project, non-interactive checks find tools placed in `.zshenv` or absolute paths, and no duplicate PATH entries print. Restart any open IDE completely after changing shell files.

## Rollback and aftercare

- Restore a backup (`cp ~/.zprofile.bak.YYYYMMDDHHMMSS ~/.zprofile`) and open a new terminal. If edits break commands, launch `/bin/zsh -f`, fix the file, then `exec zsh -l`.
- Remove runtimes with their own manager (`brew uninstall`, `nvm uninstall <version>`, `pyenv uninstall <version>`, `uv python uninstall <version>`); do not delete shared JDK directories blindly.
- Pin project versions in `.nvmrc`, `.python-version`, `go.mod`, `.java-version`, or `.tool-versions`, and document the required `JAVA_HOME`.
- Run `hash -r` if the current shell keeps using an old path.

## Common mistakes

- Editing `~/.bash_profile` or `~/.bashrc` when the login shell is zsh.
- Putting slow `nvm`/`conda` initialization in `~/.zshenv`; every non-interactive `zsh` call slows down or prints noise.
- Exporting a hard-coded `JAVA_HOME` pointing at an uninstalled JDK.
- Using `sudo pip install` or mixing Homebrew Python with system Python.
- Forgetting that IDE tasks and GUI apps may not source `~/.zshrc`.
- Installing an x86_64 runtime under Rosetta and then hitting architecture build errors.

## Official documentation

- [zsh: Startup Files](https://zsh.sourceforge.io/Doc/Release/Files.html) — authoritative order and conditions for zsh startup files.
- [Python: Using Python on a Mac](https://docs.python.org/3/using/mac.html) — macOS Python installation and environment notes.
- [Go: Download and install](https://go.dev/doc/install) — official macOS package and `/usr/local/go/bin` PATH setup.

## Related pages

- [Homebrew and Apple Silicon vs Rosetta](./homebrew-and-architecture.md)
- [Xcode Command Line Tools, xcode-select, and Build Failures](./xcode-clt-and-build-tools.md)
- [Permissions, Privacy (TCC), Gatekeeper, and Quarantine](./permissions-privacy-gatekeeper.md)
- [macOS Manual Index](./INDEX.md)
