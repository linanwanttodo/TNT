---
title: Install and Switch Python Versions
domain: python
tags: [python, install, version-manager, pyenv, uv, conda, mise, path, python3, windows, pymanager]
symptoms:
  - "python: command not found"
  - "python --version shows an old version but the project needs 3.12+"
  - "python and python3 point to different interpreters"
  - "pyenv: python: command not found"
  - "uv python install did not change python3"
  - "conda activate: Your shell has not been properly configured"
  - "py --list or py list shows no runtimes on Windows"
  - "which python still points to /usr/bin/python3 after switching"
  - "切换 Python 版本不生效 / 多版本 Python 管理"
risk: medium
---

# Install and Switch Python Versions

## When to use

Use this page when you need to install CPython, switch versions per project or CI job, or fix a mismatch where `python`, `python3`, `pip`, an IDE, and a script each pick a different interpreter. It covers Linux distribution packages, pyenv, uv-managed Python, conda/Miniforge, mise/asdf, and the Python install manager on Windows, plus the macOS specifics. As of early 2027 the current stable line is Python 3.15 (released October 2026, latest 3.15.x), with 3.14 and 3.13 still maintained.

## 30-second triage

1. Print every interpreter entry point you actually have and where each resolves:

   ```sh
   python3 --version; which -a python python3 python3.15 2>/dev/null || true
   python3 -c 'import sys; print(sys.executable); print(sys.prefix); print(sys.base_prefix)'
   ```

   Healthy output: `python3` resolves to the interpreter you expect, its version satisfies the project, and `sys.executable` is that interpreter. If `sys.prefix != sys.base_prefix`, you are inside a virtual environment (see [Virtual Environments](./virtual-environments.md)).

2. Check the active manager and PATH order:

   ```sh
   printf '%s\n' "$PATH" | tr ':' '\n' | nl | head -15
   command -v pyenv uv conda mise 2>/dev/null || true
   ```

   Healthy output: the manager's shim directory appears before `/usr/bin` and `/usr/local/bin`, and only one manager owns Python on this machine.

3. Ask the manager what it thinks is active:

   ```sh
   pyenv versions 2>/dev/null || true; uv python list --only-installed 2>/dev/null || true
   conda env list 2>/dev/null || true
   ```

   If no interpreter is installed at all, jump to **Safe default**. If one tool reports the right version but `python3` does not, read **Root cause and investigation**.

## Stop the bleeding

- Do not uninstall or replace the system Python. On Debian/Ubuntu, `apt`, `cloud-init`, `netplan`, and many desktop tools depend on `/usr/bin/python3` and its `dist-packages`. On Fedora/RHEL the same is true of `/usr/bin/python3`. On macOS, `/usr/bin/python3` comes from Xcode Command Line Tools; removing it breaks `git` and developer tools.
- Keep at least one known-good interpreter path until the new one is verified. For a quick shell-only test, prepend a directory without editing any file:

  ```sh
  export PATH="$HOME/.local/bin:$PATH"
  hash -r
  ```

- Before editing `~/.bashrc`, `~/.zshrc`, or `~/.profile`, back it up: `cp ~/.bashrc ~/.bashrc.bak.$(date +%F)`. A syntax error there breaks every new shell.
- Never run `sudo pip install` to work around a missing interpreter or package; that writes root-owned files into the system Python and hides the real problem (see [pip, pipx, and uv Package Management](./pip-pipx-uv-packages.md)).
- **DANGER**: removing `/usr/lib/python3*`, `/usr/bin/python3`, or running `py uninstall --purge` on a work machine deletes every runtime and breaks system tooling. Only uninstall interpreters you installed yourself, after checking what depends on them.

## Root cause and investigation

**`python` versus `python3`.** Most Linux distributions ship only `python3` (PEP 394), while some tools and tutorials call `python`. macOS has `/usr/bin/python3` from Xcode CLT and possibly Homebrew's `python3.14`; Windows now gets `python` and `py` from the Python install manager. Confirm what exists before installing shims:

```sh
type -a python python3 2>&1 || true
python3 -m pip --version
```

If `python3 -m pip --version` reports a different Python than `python3 --version`, `pip` is bound to another interpreter; always use `python3 -m pip`.

**PATH and startup files.** The first executable on `PATH` wins, and interactive shells, login shells, and cron read different files. Find the last writer and test a clean login shell:

```sh
rg -n 'python|pyenv|conda|uv|mise|PYTHON' ~/.bashrc ~/.profile ~/.bash_profile ~/.zshrc /etc/environment /etc/profile.d 2>/dev/null
bash -lc 'which python3; python3 -V; echo "$PATH"'
```

In the current shell, a stale command hash can keep the old path after a switch: run `hash -r`. `sudo` resets `PATH`; do not expect your user shims to apply to root commands.

**pyenv.** pyenv prepends `~/.pyenv/shims` and selects a version from `.python-version` in the current directory or its parents, then `~/.pyenv/version`. Check with `pyenv versions`, `pyenv version`, and `pyenv which python`. If `python` is still the system one, the shell hook is missing. pyenv 2.3+ can write the setup for you with `~/.pyenv/bin/pyenv init --install`; manual setup for bash is:

```sh
export PYENV_ROOT="$HOME/.pyenv"
export PATH="$PYENV_ROOT/bin:$PATH"
eval "$(pyenv init - bash)"
```

Use `zsh` or `fish` instead of `bash` for other shells, and put those lines at the end of the shell startup file that your shell actually reads. pyenv does not natively support Windows; use WSL, the Python install manager, or the pyenv-win fork. When `pyenv install` fails while compiling CPython, the missing pieces are usually OpenSSL, zlib, bz2, readline, sqlite, or libffi headers; see the pyenv Common Build Problems wiki page.

**uv-managed Python.** uv installs standalone CPython builds under its data directory (`uv python dir` prints it). It installs only versioned executables such as `python3.15` by default; `uv python install --default` adds the unversioned `python` and `python3` shims. If `python3` did not change after `uv python install 3.15`, that is expected unless you passed `--default` and the uv bin directory precedes the system path:

```sh
uv python dir
uv python list
uv python list --only-installed
uv python find 3.15
```

Pin a project with `uv python pin 3.15` (writes `.python-version`) and let uv create environments with it (`uv venv --python 3.15`). uv downloads Python automatically when a command requests a missing version; set `UV_PYTHON_DOWNLOADS=never` or pass `--no-python-downloads` on locked-down networks.

**conda, mamba, Miniforge.** Conda environments are not virtualenvs and do not use `.venv`. `conda activate` only works in shells where `conda init <shell>` has added the hook; in a fresh non-interactive shell use `eval "$(conda shell.bash hook)"` or `conda run -n <env> python ...`. Base environment auto-activation is controlled by `conda config --set auto_activate_base false`. For licensing and speed, Miniforge with conda-forge is the usual choice for development and CI.

**mise and asdf.** Both put shims on `PATH` and read project files (`.python-version`, `.tool-versions`, `mise.toml`). Check `mise current python` or `asdf current python`; if a project pin is missing, the global version applies. mise can install prebuilt Python builds and is convenient in polyglot repositories.

**Windows: Python install manager versus the Microsoft Store alias.** The Python install manager (python.org, versioned 26.x as of late 2026) is now the recommended CPython installer; the traditional `.exe` installer is deprecated. Common commands:

```powershell
py list; py list --online 3.15
py install 3.15
py install default
py -V:3.15 --version
py uninstall 3.15
```

`py list` shows installed runtimes and marks the current default; `py -V:3.15` launches a specific one; `PYTHON_MANAGER_DEFAULT` overrides the default. If `python` opens the Microsoft Store or prints nothing, a Store app-execution alias is shadowing the real install: check `where.exe python`, `where.exe py`, and disable the alias under Settings → Apps → Advanced app settings → App execution aliases. The classic launcher syntax `py -3.12` still works for traditional installers and for compatibility.

**macOS.** `/usr/bin/python3` is a stub from Xcode Command Line Tools and may prompt to install them. Homebrew's `python@3.14` is keg-only: it provides `python3.14`, and you add `$(brew --prefix python@3.14)/libexec/bin` to `PATH` for unversioned symlinks, or create a venv with `python3.14 -m venv .venv`. The python.org installer provides a universal2 framework build in `/Library/Frameworks/Python.framework/` and installs `/Applications/Python 3.15/Install Certificates.command` (run it if HTTPS fails; see the SSL page).

## Solutions

### Safe default

Pick one project-level tool and pin the interpreter in the repository. uv is the fastest path on Linux, macOS, and Windows; use it unless your team already standardizes on pyenv or conda.

1. Install uv with the official installer or a package manager, open a new shell, and confirm `uv --version`:

   ```sh
   # Linux/macOS
   curl -LsSf https://astral.sh/uv/install.sh | sh
   # macOS alternative
   brew install uv
   # Windows (PowerShell)
   powershell -ExecutionPolicy ByPass -c "irm https://astral.sh/uv/install.ps1 | iex"
   ```

2. Install and pin the interpreter, then create the project environment:

   ```sh
   uv python install 3.15
   uv python pin 3.15          # writes .python-version
   uv venv --python 3.15       # creates .venv
   uv run python -V            # expect Python 3.15.x
   ```

   Commit `.python-version` (and `pyproject.toml`/`uv.lock` once you add dependencies). Do not commit `.venv/`.

3. If you prefer pyenv, install the build prerequisites first, then pyenv and a version:

   ```sh
   # Debian/Ubuntu (typical; add tk-dev if you need tkinter)
   sudo apt update && sudo apt install -y build-essential libssl-dev zlib1g-dev \
     libbz2-dev libreadline-dev libsqlite3-dev libffi-dev liblzma-dev
   # Fedora/RHEL
   sudo dnf install -y gcc make openssl-devel bzip2-devel libffi-devel zlib-devel \
     readline-devel sqlite-devel xz-devel
   # macOS
   xcode-select --install
   brew install openssl@3 readline sqlite3 xz zlib
   # install pyenv and a Python version
   curl -fsSL https://pyenv.run | bash
   ~/.pyenv/bin/pyenv init --install
   exec "$SHELL"
   pyenv install --list | grep -E '^[[:space:]]*3\.15\.' | tail -3
   pyenv install 3.15.3
   pyenv global 3.15.3
   pyenv local 3.15.3          # per project; writes .python-version
   pyenv which python
   ```

4. On Debian/Ubuntu servers that only need one Python, install the distribution packages and never touch the system interpreter outside a venv:

   ```sh
   sudo apt update
   sudo apt install -y python3 python3-venv python3-pip
   python3 -m venv .venv && . .venv/bin/activate
   python -V
   ```

   Fedora/RHEL: `sudo dnf install -y python3 python3-pip python3-devel`. Arch: `sudo pacman -S --needed python python-pip`. macOS Homebrew: `brew install python@3.14`. Windows: install the Python install manager from python.org/downloads, then run `py install 3.15` and `py install default` in PowerShell.

5. Make the choice durable for every consumer: record `requires-python = ">=3.15"` in `pyproject.toml`, add the same version to the CI matrix, and point your IDE at `.venv/bin/python` (Windows: `.venv\Scripts\python.exe`) rather than relying on the shell.

### Alternatives and trade-offs

- **uv-managed Python**: fastest install, no compiler or OpenSSL headers needed, works the same on all three OSes, and `uv venv` uses it automatically. Trade-off: it is a standalone build, not your distro's patched Python; some corporate environments require the OS build or an internal mirror (`UV_PYTHON_INSTALL_DIR`, `UV_PYTHON_DOWNLOADS=never`). Choose it for new projects and CI.
- **pyenv**: mature, supports many CPython and PyPy versions, and works with plain `python -m venv`. Trade-offs: compiles from source (slow, needs headers), adds shims to every Python invocation, and is Unix-only (WSL/pyenv-win on Windows). Choose it when a team already uses it or needs exact CPython patch versions across projects.
- **conda/Miniforge**: manages non-Python binaries too (CUDA, MKL, GDAL, R, HDF5), which is decisive for data science and geospatial stacks. Trade-offs: heavy installs, slower solver unless using mamba/libmamba, and mixing pip into conda environments needs care. Use Miniforge/conda-forge to avoid Anaconda defaults channel terms of service for commercial use.
- **mise/asdf**: one version manager for many languages, reading `.python-version`/`.tool-versions`/`mise.toml`. Good for polyglot repos; adds a shim layer and one more tool to debug in CI.
- **Docker or CI images**: most reproducible; pin `python:3.15-slim` or an internal base image and set the version in the image rather than in shell profiles. Trade-off: slower local feedback and extra image maintenance.
- **System packages only**: simplest for single-app servers and best for OS integration (`python3-gi`, `python3-apt`). Trade-off: version is tied to the distro release (Debian 12 ships 3.11, Ubuntu 24.04 ships 3.12), so modern projects usually still need uv or pyenv for development.

## Verify the fix

Run these in a fresh shell and again in the project directory:

```sh
which -a python python3
python3 -c 'import sys; print(sys.executable); print(sys.version)'
python3 -m pip --version
```

For the manager you chose, confirm the project interpreter directly:

```sh
uv run python -V                 # uv project
pyenv version && pyenv which python   # pyenv
conda run -n myenv python -V     # conda
py -V:3.15 --version             # Windows install manager
```

Passing result: the project directory resolves to the intended version in a new shell, `sys.executable` is the expected path (`.venv/bin/python`, `~/.pyenv/versions/...`, or the uv-managed path), and `python3 -m pip --version` names the same interpreter. Also check your IDE's selected interpreter separately; shell changes do not update IDE settings.

## Rollback and aftercare

- uv: remove the project pin (`rm .python-version`) or change it with `uv python pin <old>`; uninstall unused runtimes with `uv python uninstall 3.15`; uninstall uv itself by deleting the `uv` binary or running `uv self uninstall` if supported by your install method. uv never modified the system Python.
- pyenv: set the previous version with `pyenv global <old>` or remove the project's `.python-version`; `pyenv uninstall 3.15.3` removes that build; to disable pyenv entirely, restore your shell rc backup and open a new shell (`pyenv init --install` edits startup files).
- conda: `conda env remove -n <name>` deletes an environment; `conda init --reverse` removes the shell hook; set `conda config --set auto_activate_base false` to stop activating base.
- Windows: `py uninstall 3.15` removes one runtime; `py uninstall --purge` removes all manager-managed runtimes (**DANGER**, only on a machine you control).
- Distribution packages: remove only what you installed (`sudo apt remove python3-venv`), never the system `python3`; on macOS do not delete `/usr/bin/python3` (remove Xcode CLT only if you accept losing `git` and other tools).
- Aftercare: document the required version in README, `pyproject.toml`, and CI; keep the previous interpreter installed until the new one has built and passed tests; avoid global `PATH` hacks in favor of project pins.

## Common mistakes

- Running `sudo pip install` or `sudo python -m pip install` to compensate for a missing environment; this creates root-owned files and often hits PEP 668 (see the pip page).
- Replacing `/usr/bin/python3` with `update-alternatives` or a symlink on Debian/Ubuntu; OS scripts and package tools break in subtle ways.
- Expecting `uv python install 3.15` to replace `python3` without `--default` and PATH ordering.
- Adding `pyenv init` lines before other `PATH` edits or to the wrong startup file, then not restarting the shell or running `hash -r`.
- Installing `python3` from apt on Ubuntu 24.04+ and then trying to `pip install` globally; the environment is externally managed (PEP 668).
- Mixing conda base activation with pip global installs, or installing a second version manager that shadows the first.
- Forgetting `python3-venv` on Debian/Ubuntu (`ensurepip is not available` when creating a venv).
- On Windows, leaving the Microsoft Store `python` alias enabled so `python` never reaches the Python install manager runtime.
- Uninstalling the old interpreter before confirming the new one runs the project's tests.

## Official documentation

- [Python Setup and Usage](https://docs.python.org/3/using/index.html) — platform-specific install and configuration guides for Unix, macOS, and Windows, including the Python install manager commands.
- [uv: Installing and managing Python](https://docs.astral.sh/uv/guides/install-python/) — `uv python install`, version pinning, `--default`, and managed Python locations.
- [pyenv](https://github.com/pyenv/pyenv) — installation, shell setup (`pyenv init --install` or `eval "$(pyenv init - bash)"`), and the Common Build Problems wiki for compile dependencies.

## Related pages

- [Virtual Environments: venv, uv, Poetry, and Conda](./virtual-environments.md)
- [pip, pipx, and uv Package Management](./pip-pipx-uv-packages.md)
- [Import Errors, sys.path, Encoding, and Locale](./import-path-and-errors.md)
- [PATH and Version Managers](../dev/path-and-version-managers.md)
