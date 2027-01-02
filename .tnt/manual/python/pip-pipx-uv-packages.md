---
title: pip, pipx, and uv Package Management
domain: python
tags: [pip, pipx, uv, packages, externally-managed-environment, pep-668, dependency-resolution, requirements, cache, index, pipx, uv-tool]
symptoms:
  - "error: externally-managed-environment"
  - "This environment is externally managed"
  - "pip: command not found"
  - "Defaulting to user installation because normal site-packages is not writeable"
  - "ERROR: Could not install packages due to an OSError: [Errno 13] Permission denied"
  - "ERROR: Cannot install ... because these package versions have conflicting dependencies"
  - "ERROR: ResolutionImpossible"
  - "pip install is very slow or stuck resolving dependencies"
  - "pipx: command not found or No apps associated with package"
  - "pip 安装失败 / 权限不足 / 依赖冲突 / 外部管理环境"
risk: high
---

# pip, pipx, and uv Package Management

## When to use

Use this page to install, upgrade, inspect, and remove Python packages safely; to resolve `externally-managed-environment` and permission errors; to fix dependency conflicts; to configure indexes, mirrors, proxies, and caches; and to choose between `pip`, `pipx`, and `uv`/`uvx`. It applies to pip 26.x (current in early 2027) and uv 0.11+.

## 30-second triage

1. Check which interpreter and environment pip is bound to:

   ```sh
   which -a python python3 pip pip3 2>/dev/null
   python3 -m pip --version; python3 -c 'import sys; print(sys.prefix); print(sys.base_prefix)'
   ```

   Healthy output: `pip` reports the interpreter and `site-packages` you intend (for example `.venv/lib/python3.15/site-packages/pip (python 3.15)`). If `sys.prefix == sys.base_prefix`, you are using the system or user Python, not a venv.

2. Identify the failure class:

   ```sh
   python3 -c 'import sysconfig, pathlib; p = pathlib.Path(sysconfig.get_path("stdlib")) / "EXTERNALLY-MANAGED"; print(p, p.exists())'
   python3 -m pip check
   ```

   If `EXTERNALLY-MANAGED` exists (Debian/Ubuntu, recent Fedora, Homebrew Python), a global install will be refused by PEP 668. If `pip check` reports broken requirements, record them before changing anything.

3. Freeze the current working set before modifying an environment:

   ```sh
   python3 -m pip freeze > requirements.before.txt
   ```

   Then branch: PEP 668 → **Safe default** (create a venv or use pipx); `Permission denied` → **Root cause and investigation**; resolver conflicts → **Root cause and investigation**; CLI tools → pipx/uv tool in **Safe default**.

## Stop the bleeding

- Do not use `sudo pip install`, `sudo pip3 install`, or `python -m pip install --break-system-packages` as the first response to an install error. On Debian/Ubuntu, overwriting distro-managed libraries (`urllib3`, `requests`, `packaging`, `yaml`, `cryptography`) can break `apt`, `netplan`, `cloud-init`, Ansible, and other system tools.
- **DANGER**: `--break-system-packages` (or `PIP_BREAK_SYSTEM_PACKAGES=1`) lets pip modify the OS-managed Python. There is no clean rollback record; packages can be upgraded or removed under `apt`'s feet. Use it only in disposable containers or CI images, never on a workstation or server you maintain.
- Do not delete `/usr/lib/python3/dist-packages`, `/usr/local/lib/python3.*/dist-packages`, or `~/.local/lib/python3.*/site-packages` to "clean up". Uninstall only the specific package you added, through the same interpreter that installed it: `python3 -m pip uninstall <pkg>`.
- If a system Python is already damaged, capture evidence before changing anything:

  ```sh
  python3 -m pip check > /tmp/pip-check.txt 2>&1 || true
  python3 -m pip list --format=freeze > /tmp/pip-list.txt
  ls -lt /usr/lib/python3/dist-packages | head -20; tail -40 /var/log/apt/history.log 2>/dev/null || true
  ```

- Clear stale configuration variables in the current shell to test a clean resolution: `unset PIP_INDEX_URL PIP_EXTRA_INDEX_URL PIP_TRUSTED_HOST PIP_NO_INDEX PIP_FIND_LINKS`.

## Root cause and investigation

**PEP 668: `externally-managed-environment`.** Distributions mark the system Python with a file named `EXTERNALLY-MANAGED` in its standard library directory. pip 23+ refuses global installs with output like:

```text
error: externally-managed-environment
× This environment is externally managed
╰─> To install Python packages system-wide, try apt install python3-xyz ...
note: ... you can override this, at the risk of breaking your Python installation or OS, by passing --break-system-packages.
hint: See PEP 668 for the detailed specification.
```

The exact `╰─>` text comes from the distro's marker file and differs on Fedora and Homebrew, but the error identifier `externally-managed-environment` and the `--break-system-packages` note are consistent. Confirm the marker as shown in triage. Note that `--user` is also blocked for an externally managed interpreter; the supported answers are a virtual environment, a distro package (`apt install python3-xyz`), or pipx for applications.

**`pip: command not found` or the wrong pip.** Debian/Ubuntu ships `pip` in a separate package (`sudo apt install python3-pip`), and minimal Python builds may omit it. Inside a venv, bootstrap with `python -m ensurepip --upgrade`; otherwise `python3 -m pip` always targets the same interpreter as `python3`. Check `which -a pip pip3` and `pip --version` when several Pythons exist.

**Permission denied.** There are four distinct cases:

1. Global install without root and without a venv: pip prints `Defaulting to user installation because normal site-packages is not writeable` and installs into `~/.local/lib/pythonX.Y/site-packages` (scripts in `~/.local/bin`). That is often acceptable, but on PEP 668 systems it is refused. Inside a venv, `--user` fails with `ERROR: Can not perform a '--user' install. User site-packages are not visible in this virtualenv.`
2. Root-owned files left by earlier `sudo pip`: errors mention `[Errno 13] Permission denied: '/usr/local/lib/python3.X/...'` or `Cannot uninstall ... Permission denied`. Inspect ownership with `ls -l` on the reported path. Do not `sudo rm -rf` directories; remove only confirmed stray files, or create a fresh venv and stop using system pip.
3. The environment or project directory is not writable by your user (files owned by root, or a shared `/opt` install). Create the venv in a directory you own and run as your user.
4. Windows: `pip` is not on `PATH`, or `python` resolves to a Store alias. Use `py -m pip` or `python -m pip`, and verify with `where.exe python` and `where.exe pip`.

**Dependency conflicts and `ResolutionImpossible`.** pip resolves the full dependency graph and backtracks when constraints clash. Typical output:

```text
ERROR: Cannot install pkg-a==1.0 and pkg-b==2.0 because these package versions have conflicting dependencies.
The conflict is caused by: ...
To fix this you could try to: 1. loosen the range ... 2. remove package versions ...
ERROR: ResolutionImpossible
```

Confirm the conflict before changing pins:

```sh
python3 -m pip install --dry-run pkg-a pkg-b
python3 -m pip check
python3 -m pip install --dry-run --report /tmp/report.json -r requirements.txt
```

Common causes: top-level pins that force incompatible transitive versions; a package that does not yet support Python 3.15 (`Requires-Python`); mixing conda-installed and pip-installed packages; a `requirements.txt` produced by `pip freeze` on another OS (pins like `pywin32`, `uvloop`, `colorama`); or a mirror that serves a partial/stale index. Use `--dry-run` and `-v` to see candidate versions and index URLs without modifying the environment.

**Slow installs, retries, and index problems.** pip's resolver can spend minutes backtracking on old packages, and network retries usually indicate proxy/TLS/index trouble. Diagnose configuration first:

```sh
python3 -m pip config debug
python3 -m pip config list
env | grep -iE '^PIP_|^HTTPS?_PROXY|^NO_PROXY' || true
```

`pip config debug` lists every config file that exists and the effective values (for example `global.index-url` from `~/.config/pip/pip.conf`). Config precedence is command line, environment variables, user config, site config, global config. Slow resolution: pin versions, pass `--only-binary=:all:` when wheels exist, or use uv. Network retries with `SSLError` or `CERTIFICATE_VERIFY_FAILED` are covered in [SSL Certificates, Proxies, and Network Trust](./ssl-certificates-and-network.md).

**pip versus pipx versus uv.** pip installs libraries into an environment and also installs console scripts into that environment's `bin`. pipx installs end-user applications (ruff, black, poetry, httpie) each in its own isolated venv and exposes only the app's commands on `PATH`; it uses uv as a backend when uv is available. `uv pip` is a pip-compatible interface that installs into a venv (it refuses to modify system Python unless explicitly told to), while `uv tool`/`uvx` is the equivalent of pipx/`npx`.

**Caches.** pip stores downloaded wheels and HTTP responses under `pip cache dir` (Linux `~/.cache/pip`, macOS `~/Library/Caches/pip`, Windows `%LOCALAPPDATA%\pip\Cache`); uv keeps its own cache under `uv cache dir`. A corrupted cache can cause odd hash or extraction errors; `--no-cache-dir` bypasses it for one command. Clearing caches is safe but forces re-downloads.

## Solutions

### Safe default

1. Install libraries into a project virtual environment, always invoking pip through the interpreter:

   ```sh
   python3.15 -m venv .venv
   source .venv/bin/activate
   python -m pip install --upgrade pip
   python -m pip install -r requirements.txt
   python -m pip check
   ```

   Windows PowerShell: `py -3.15 -m venv .venv; .venv\Scripts\Activate.ps1; python -m pip install -r requirements.txt`.

2. Or use uv, which resolves faster and avoids activation:

   ```sh
   uv venv --python 3.15
   uv pip install -r requirements.txt       # pip-compatible into .venv
   # Project mode (recommended for applications and libraries):
   uv init --python 3.15
   uv add 'requests>=2.32,<3'
   uv sync
   uv run python -c 'import requests; print(requests.__version__)'
   ```

3. Install command-line applications in isolation with pipx or `uv tool` instead of globally:

   ```sh
   python3 -m pip install --user pipx
   python3 -m pipx ensurepath
   # open a new shell, then:
   pipx install ruff
   pipx list
   pipx upgrade-all
   ```

   ```sh
   uv tool install ruff
   uv tool list
   uvx ruff check .
   uv tool upgrade --all
   ```

4. For OS-integrated modules on Debian/Ubuntu (for example `python3-venv`, `python3-gi`, `python3-yaml`), prefer the distro package when it exists: `apt-cache search python3-<name>` then `sudo apt install python3-<name>`. Use a venv for everything else.

5. Only in a throwaway container or CI image where the base image has no venv workflow and you accept the risk:

   ```sh
   # DANGER: bypasses PEP 668; may break system tools; disposable environments only
   python3 -m pip install --break-system-packages <pkg>
   ```

   Prefer `python3 -m venv /tmp/venv` or pipx even in CI; `--break-system-packages` should never appear in a workstation or production server runbook.

6. To pin or override versions cleanly, keep top-level requirements in `requirements.in` and exact transitive pins in a lock file, or use constraints:

   ```sh
   python -m pip install -c constraints.txt -r requirements.in
   ```

### Alternatives and trade-offs

- **`pip install --user`**: installs into `~/.local/lib/pythonX.Y/site-packages` and `~/.local/bin` without root. Trade-offs: blocked by PEP 668 on externally managed interpreters; packages are per Python minor version and can shadow distro packages; scripts require `~/.local/bin` on `PATH` (Windows: `%APPDATA%\Python\PythonXY\Scripts`). Good for personal CLI tools on non-managed Pythons.
- **pipx**: mature, supports `pipx inject <app> <pkg>` to add plugins to an app's venv, `pipx run` for one-off execution, and `pipx install --python 3.12 <app>` to pin an interpreter. Trade-off: one venv per app uses more disk than global installs.
- **uv tool / uvx**: faster installs and resolution, shares uv's cache, `uvx` runs a tool without installing it permanently. Trade-off: another tool to install in CI and on developer machines; behavior and flags evolve quickly.
- **`uv pip`**: drop-in speedup for pip commands inside `.venv`; supports `--python`, `--system` (**DANGER**: modifies system Python; uv also has `--break-system-packages`), `--require-hashes`, `--only-binary`, `--dry-run`. Trade-off: it is not a lockfile workflow by itself; use `uv add`/`uv sync` for projects.
- **pip-tools / lockfiles**: `pip-compile` and `uv lock`/`poetry.lock` give reproducible installs; `pip freeze` is only a snapshot of the current environment and leaks platform-specific packages. See [Packaging and Reproducible Python Environments](./packaging-reproducible-environments.md).
- **`pip install --target ./vendor`**: bundles dependencies into a project directory for zip/lambda/plugin deployments; requires managing `PYTHONPATH` and has no dependency isolation. Use for packaging artifacts, not normal development.
- **conda/pixi**: better when packages need compiled binary dependencies (CUDA, GDAL, MKL). Mixing conda and pip is workable if conda installs first and pip only adds packages conda does not manage.
- **Mirrors and private indexes**: configure an HTTPS mirror in `pip.conf` (for example `python -m pip config set global.index-url https://pypi.tuna.tsinghua.edu.cn/simple`) when the default index is slow or blocked. Trade-offs: the mirror sees your package names and versions; avoid plain HTTP and avoid pairing a mirror with `trusted-host` unless its certificate is genuinely broken and the network is trusted. For private packages, use `--extra-index-url` carefully: pip may pick the highest version across all indexes, which enables dependency confusion if names collide. Prefer a single index or explicit index selection.
- **`--no-deps`, `--force-reinstall`, `--ignore-installed`**: useful for narrow repairs, but they bypass dependency checks and can leave an environment inconsistent. Use only with a lockfile or in a disposable env.

## Verify the fix

```sh
which python pip
python -m pip -V
python -m pip check
python -c 'import pkg; print(pkg.__version__, pkg.__file__)'   # replace pkg
pipx list                                                       # if using pipx
uv pip check && uv pip list                                     # if using uv
```

Passing result: `python -m pip -V` points into the intended environment, `pip check` prints `No broken requirements found.`, the imported module's `__file__` is inside that environment's `site-packages`, and the package version matches the requirement. For a clean-room check, create a temporary venv and install from your requirements/lock file:

```sh
python3 -m venv /tmp/pip-verify
/tmp/pip-verify/bin/python -m pip install -r requirements.txt
/tmp/pip-verify/bin/python -m pip check
```

## Rollback and aftercare

- Uninstall with the same interpreter that installed: `python -m pip uninstall -y <pkg>`; restore a snapshot with `python -m pip install -r requirements.before.txt` inside the environment.
- pipx: `pipx uninstall <app>`, `pipx reinstall <app>`; uv tools: `uv tool uninstall <tool>`, `uv tool upgrade <tool> --python ...` to rebuild with another interpreter.
- If `sudo pip` damaged system Python on Debian/Ubuntu, identify the owning package of a file with `dpkg -S <path>` and reinstall the distro package (`sudo apt install --reinstall python3-<name>`) rather than running `pip uninstall` on a distro package. On Fedora use `rpm -qf <path>` and `sudo dnf reinstall <package>`.
- Remove stale caches if disk space or corruption is suspected: `pip cache info`, `pip cache purge` (clears all wheels), `uv cache size`, `uv cache prune`, `uv cache clean <pkg>`. Caches only cost re-download time.
- Aftercare: keep one venv per project, record dependencies in a lockfile, run `pip check` in CI, avoid `sudo pip` and `--break-system-packages` in runbooks, and use pipx/`uv tool` for CLI applications.

## Common mistakes

- Running `sudo pip install` to silence permission errors; it writes root-owned files and can break OS tooling.
- Treating `--break-system-packages` as a routine flag instead of a disposable-container escape hatch.
- Calling `pip` while `python` points to a different interpreter (for example `/usr/bin/pip` with `.venv/bin/python`); always use `python -m pip`.
- `pip freeze > requirements.txt` from a system or polluted environment, producing huge files with OS-specific pins.
- Installing CLI apps like `ruff`, `black`, or `poetry` globally with pip instead of pipx/`uv tool`.
- Adding `--trusted-host` permanently to silence certificate errors instead of fixing the CA (see the SSL page).
- Deleting cache directories while an install is running, or assuming a stale cache is the reason a new release is not picked up (test with `--no-cache-dir`).
- Mixing `conda install` and `pip install` for the same package, or letting pip upgrade a conda-managed library.
- Using `--force-reinstall` or `--no-deps` without a lockfile and ending up with an inconsistent environment.

## Official documentation

- [pip install](https://pip.pypa.io/en/stable/cli/pip_install/) — full option reference including `--break-system-packages`, `--user`, `--dry-run`, `--require-hashes`, constraints, and index options.
- [pipx](https://pipx.pypa.io/latest/) — isolation model, install/run/inject/upgrade commands, and uv backend behavior.
- [uv: Tools](https://docs.astral.sh/uv/guides/tools/) — `uv tool install`, `uvx`, upgrading and uninstalling CLI applications.

## Related pages

- [Virtual Environments: venv, uv, Poetry, and Conda](./virtual-environments.md)
- [Install and Switch Python Versions](./install-and-switch-python.md)
- [SSL Certificates, Proxies, and Network Trust](./ssl-certificates-and-network.md)
- [Wheels, C Extensions, and Build Tools](./wheels-and-c-extensions.md)
- [Packaging and Reproducible Python Environments](./packaging-reproducible-environments.md)
