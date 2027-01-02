---
title: Packaging and Reproducible Python Environments
domain: python
tags: [packaging, pyproject, lockfile, uv, poetry, pip-tools, build, wheels, sdist, docker, ci, reproducible, pypi, conda-lock]
symptoms:
  - "pyproject.toml is missing or has no [build-system]"
  - "Multiple top-level packages discovered in a flat-layout"
  - "Unable to determine which files to ship inside the wheel"
  - "ModuleNotFoundError: No module named 'pkg' after pip install ."
  - "uv.lock or poetry.lock is out of date"
  - "works on my machine but CI resolves different versions"
  - "python -m build fails: No module named build"
  - "twine upload returns 400/403 or InvalidDistribution"
  - "requirements.txt from pip freeze has platform-specific packages"
  - "如何打包 Python 项目 / 依赖锁定 / 可复现构建"
risk: medium
---

# Packaging and Reproducible Python Environments

## When to use

Use this page to turn a script into an installable package, write `pyproject.toml`, build and publish sdist/wheel artifacts, lock dependencies for applications and CI, and make Docker/CI installs reproducible. It separates library metadata (version ranges consumers resolve) from application lockfiles (exact versions you deploy), and covers uv, Poetry, pip-tools, pip hashes, conda, and conda-lock.

## 30-second triage

1. Inspect what the project currently has:

   ```sh
   ls -la
   head -50 pyproject.toml 2>/dev/null || true
   ls uv.lock poetry.lock requirements*.txt environment.yml 2>/dev/null || true
   python3 --version; uv --version 2>/dev/null; poetry --version 2>/dev/null || true
   ```

   Healthy: a `pyproject.toml` with `[build-system]` and `[project]` for packages, or a lockfile (`uv.lock`, `poetry.lock`, hashed requirements) for applications.

2. Check how the project is currently installed and whether the environment is consistent:

   ```sh
   python3 -m pip show <dist-name> 2>/dev/null | head -8; python3 -m pip check
   python3 -c 'import pkg; print(pkg.__file__)' 2>&1 || true
   ```

3. Test reproducibility in a throwaway environment:

   ```sh
   python3 -m venv /tmp/repro-check
   /tmp/repro-check/bin/python -m pip install -r requirements.txt
   /tmp/repro-check/bin/python -m pip check
   ```

   For uv projects, `uv lock --check` and `uv sync --locked` answer the same question without creating an ad-hoc venv.

## Stop the bleeding

- Before editing `pyproject.toml`, lockfiles, or dependency versions, back up or confirm the worktree state: `cp pyproject.toml pyproject.toml.bak.$(date +%F)` and `cp uv.lock uv.lock.bak 2>/dev/null || true`. If the repository uses git, review `git diff` before committing anything.
- Do not delete a lockfile to "fix" a resolution error. Read the conflict, adjust the constraint, regenerate deliberately, and inspect the diff (`git diff uv.lock | head -80`).
- **DANGER**: uploading to PyPI is effectively irreversible. A published filename/version cannot be replaced; you can only yank a release and publish a new version. Test with TestPyPI or an internal index first, and never paste API tokens into shell history or configs committed to git. Use Trusted Publishing (OIDC) in CI or a `~/.pypirc` with `chmod 600`.
- Do not publish from a dirty tree or without installing the built artifact in a clean environment; do not run `pip-sync` or `uv sync` in a shared/system environment (both remove unlisted packages). Delete generated `dist/` and `build/` before rebuilding to avoid stale-artifact errors.

## Root cause and investigation

**Two different jobs.** A library declares metadata and dependency ranges in `pyproject.toml` and publishes sdist/wheel; consumers resolve versions. An application pins the entire dependency graph in a lockfile and installs with locked/frozen mode in CI and production. Mixing the two — committing a `pip freeze` from a developer laptop as the only dependency spec, or letting a service resolve fresh versions at deploy time — is the root cause of most "works locally, breaks in CI" incidents.

**`pyproject.toml` structure (PEP 621).** A minimal modern package:

```toml
[build-system]
requires = ["hatchling"]
build-backend = "hatchling.build"

[project]
name = "my-pkg"
version = "0.1.0"
description = "Short description"
readme = "README.md"
requires-python = ">=3.12"
dependencies = ["requests>=2.32,<3", "typing-extensions>=4.12; python_version < '3.13'"]

[project.optional-dependencies]
dev = ["pytest>=8", "ruff>=0.9"]

[project.scripts]
my-cli = "my_pkg.cli:main"
```

Build backends: `hatchling` (common default for pure Python), `setuptools>=61` (`setuptools.build_meta`), `flit_core`, `pdm-backend`, `maturin` (Rust), and `scikit-build-core` (CMake). Legacy `setup.py` still works for exotic builds, but metadata belongs in `[project]`. `requires-python` is enforced at install time; environment markers (`python_version`, `sys_platform`, `platform_machine`) express conditional dependencies.

**Layout discovery errors.** `error: Multiple top-level packages discovered in a flat-layout` (setuptools) or `Unable to determine which files to ship inside the wheel` (hatchling) means the backend cannot guess which directories are packages — often because tests, docs, or multiple packages sit at the top level. Use a `src/` layout (`src/my_pkg/__init__.py`) and declare it:

Declare it with `[tool.hatch.build.targets.wheel] packages = ["src/my_pkg"]` (hatchling) or `[tool.setuptools.packages.find] where = ["src"]` (setuptools). `No module named 'pkg'` after `pip install .` usually means the package directory was not included in the wheel. Inspect the built wheel (`python3 -m zipfile -l dist/*.whl | head -30`), fix discovery, and rebuild; also confirm you installed into the intended environment.

**Lockfile workflows.** They share the same contract — resolve once, record exact versions (and usually hashes), install with a mode that fails if the lock is stale — but differ in commands and file names:

- **uv**: `uv init --python 3.15` creates a project; `uv add requests` edits `pyproject.toml` and updates `uv.lock`; `uv add --dev pytest` adds a dev dependency group; `uv lock` resolves; `uv lock --check` fails if the lock is out of date; `uv sync` installs exactly what the lock records; `uv sync --locked` refuses to modify the lock (fails if stale); `uv sync --frozen` uses the lock as-is without checking freshness (useful in Docker when copying only the lock); `uv export --format requirements.txt --no-dev --no-hashes -o requirements.txt` produces a pip-compatible file; `uv tree` shows the graph. `uv run` locks and syncs automatically unless `--locked`, `--frozen`, or `--no-sync` is passed.
- **Poetry**: `poetry init`, `poetry add requests`, `poetry add --group dev pytest`, `poetry lock`, `poetry install --sync`, `poetry show --tree`. Poetry 2 removed the built-in `export` command; install `poetry-plugin-export` if you need `requirements.txt`, or deploy with `poetry install --no-root --sync`.
- **pip-tools**: keep top-level requirements in `requirements.in`, run `pip-compile --generate-hashes requirements.in -o requirements.txt`, then install with `pip install --require-hashes -r requirements.txt` or `pip-sync requirements.txt`. It produces plain requirements files that work with any pip-based pipeline; it does not build or publish packages.
- **pip freeze**: `pip freeze > requirements.txt` snapshots whatever is installed in the current environment, including platform-specific packages (`pywin32`, `colorama`, `uvloop`) and unrelated tools. It has no cross-platform markers and no hashes. Use it only for a quick single-environment snapshot, and prefer `--exclude-editable` so your project does not appear as `-e .`.
- **conda and conda-lock**: `conda env export --from-history > environment.yml` writes only explicitly requested packages (portable but not fully pinned); `conda env export --no-builds > environment.yml` adds versions but drops build strings; a full export is tied to one platform. `conda-lock -f environment.yml -p linux-64 -p osx-arm64` generates `conda-lock.yml` for multiple platforms, and `conda-lock install --name myenv conda-lock.yml` installs it.

**Hash-checking mode.** `pip install --require-hashes -r requirements.txt` (implied when any requirement has `--hash=sha256:...`) requires every requirement, including transitive ones, to be pinned with `==` and a hash. It protects against index tampering and drift, but fails on unpinned requirements, direct URLs, or editable installs. `pip-compile --generate-hashes`, `uv export`, and `poetry export` can generate hashes.

**Building artifacts.** `python3 -m build` (from the `build` package) and `uv build` produce `dist/<name>-<version>.tar.gz` and `dist/<name>-<version>-py3-none-any.whl` (or platform tags for extensions). Verify before publishing:

```sh
python3 -m zipfile -l dist/*.whl | head -30
tar -tzf dist/*.tar.gz | head -30
python3 -m pip install twine && python3 -m twine check dist/*
```

Ensure tests, `.env`, credentials, `.venv`, and large data files are excluded; `.gitignore` does not control sdist contents. Use backend include/exclude settings or `MANIFEST.in` (setuptools). `twine check` catches malformed metadata (`InvalidDistribution: Metadata is missing required fields`), usually caused by a missing `README.md` referenced by `readme =`, a missing `version`, or invalid license metadata.

**Publishing.** TestPyPI first (`twine upload --repository testpypi dist/*`), verify installation from TestPyPI with PyPI as an extra index, then upload to PyPI with `twine upload dist/*` (username `__token__`, scoped token) or `uv publish` (`UV_PUBLISH_TOKEN` or trusted publishing). `400 File already exists` / `403` means the version is already published or the token lacks scope; bump the version rather than overwriting. Prefer Trusted Publishing with GitHub Actions OIDC (`pypa/gh-action-pypi-publish`) so no long-lived token exists.

**CI and Docker reproducibility.** Pin the base image (`python:3.15-slim-bookworm` or a digest), the lockfile, and the installer version where build behavior matters. A typical uv Dockerfile:

```dockerfile
FROM python:3.15-slim AS builder
COPY --from=ghcr.io/astral-sh/uv:latest /uv /usr/local/bin/uv
WORKDIR /app
COPY pyproject.toml uv.lock ./
RUN uv sync --frozen --no-dev --no-install-project
COPY . .
RUN uv sync --frozen --no-dev
CMD [".venv/bin/python", "-m", "my_app"]
```

Without uv, export a pinned requirements file (`uv export --format requirements.txt --no-dev --no-hashes -o requirements.txt` or `pip-compile`) and install with `pip install --no-cache-dir -r requirements.txt`; add `--require-hashes` when hashes are present. Lockfiles pin Python packages, not the OS, glibc, or the Python interpreter — pin the base image too.

## Solutions

### Safe default

1. New application or service with uv:

   ```sh
   uv init my-app --python 3.15
   cd my-app
   uv add requests
   uv add --dev pytest ruff
   uv lock
   uv sync
   uv run python -c 'import requests; print(requests.__version__)'
   ```

   Commit `pyproject.toml`, `uv.lock`, and `.python-version` if created; ignore `.venv/`.

2. Library package with a src layout:

   ```sh
   mkdir -p src/my_pkg
   # create pyproject.toml (see example above) and src/my_pkg/__init__.py
   uv build                      # or: python3 -m build
   python3 -m zipfile -l dist/*.whl | head -30
   python3 -m venv /tmp/pkg-test
   /tmp/pkg-test/bin/python -m pip install dist/*.whl
   /tmp/pkg-test/bin/python -c 'import my_pkg; print(my_pkg.__version__)'
   ```

3. Reproducible CI install with uv: run `uv lock --check`, `uv sync --locked --no-dev`, and `uv run pytest -q`. For pip-only pipelines, export and install with `uv export --format requirements.txt --no-dev -o requirements.txt` followed by `python3 -m pip install -r requirements.txt` (add hashes when possible).

4. Poetry project:

   ```sh
   poetry init -n --python "^3.12"
   poetry add requests
   poetry add --group dev pytest
   poetry lock
   poetry install --sync
   poetry run pytest -q
   ```

5. pip-tools for a pip-first team:

   ```sh
   python3 -m pip install pip-tools
   printf 'requests>=2.32,<3\n' > requirements.in
   pip-compile --generate-hashes requirements.in -o requirements.txt
   python3 -m pip install --require-hashes -r requirements.txt
   ```

6. Publish through TestPyPI first:

   ```sh
   python3 -m pip install build twine
   rm -rf dist && python3 -m build
   python3 -m twine check dist/*
   python3 -m twine upload --repository testpypi dist/*
   python3 -m venv /tmp/testpypi-check
   /tmp/testpypi-check/bin/python -m pip install --index-url https://test.pypi.org/simple/ --extra-index-url https://pypi.org/simple/ my-pkg
   ```

   Only after that succeeds, upload to PyPI from CI using Trusted Publishing or a scoped token, and bump the version for every subsequent upload.

### Alternatives and trade-offs

- **uv**: one fast tool for interpreter, venv, lockfile, build, and publish; `uv.lock` resolves across platforms and is human-readable TOML. Trade-off: a relatively new tool; some organizations standardize on Poetry or pip-tools, and `uv sync` enforces its own model (manual `pip install` into `.venv` gets removed).
- **Poetry**: mature, good lockfile and dependency groups, strong library publishing support. Trade-offs: slower resolution on large graphs, Poetry 2 has no built-in `shell` or `export` (plugins exist), and its lockfile is Poetry-specific.
- **pip-tools**: plain `requirements.txt` output, minimal concepts, works with existing pip workflows. Trade-offs: no build/publish, cross-platform resolution and hashes are harder, `pip-sync` removes unlisted packages from the environment (**DANGER** in shared envs).
- **pip freeze**: zero extra tools; only valid as a snapshot of one environment, not a cross-platform lockfile.
- **conda + conda-lock**: required when dependencies include non-Python binaries (CUDA, GDAL, MKL); produces per-platform lockfiles. Trade-off: heavier tooling and slower installs.
- **Build backends and workspaces**: hatchling for pure Python, setuptools for compatibility, flit_core for simple modules, maturin for Rust, scikit-build-core for CMake; uv workspaces and Poetry path dependencies handle monorepos at the cost of extra configuration.
- **Docker versus lockfile only**: a lockfile pins Python packages, while an image digest plus lockfile pins the OS, Python, and native libraries. Use both for production services.
- **TestPyPI versus internal index (devpi/Artifactory)**: TestPyPI is public and periodically cleaned, so never upload private code there; use an internal index for private packages.

## Verify the fix

```sh
uv lock --check
uv sync --locked --no-dev
uv run python -c 'import my_pkg; print(my_pkg.__version__)'
python3 -m pip check
```

For artifacts, install the built wheel in a fresh venv and inspect it as shown in **Safe default**; `twine check dist/*` must print `PASSED` for every file. For pip-based projects, verify a clean install with `python3 -m venv /tmp/verify-lock && /tmp/verify-lock/bin/python -m pip install --require-hashes -r requirements.txt && /tmp/verify-lock/bin/python -m pip check`. In CI, confirm the lockfile does not change during install (`uv sync --locked` fails on drift, which is the desired passing behavior) and run the test suite against the installed package, not the source tree.

## Rollback and aftercare

- Revert a lockfile change with version control (review `git diff <lockfile>` first; avoid discarding local edits you need) or restore the `.bak` copy; regenerate with `uv lock`/`poetry lock`/`pip-compile` after fixing the constraint.
- A published release cannot be replaced: yank it on PyPI, publish a new patch version, and notify consumers. On an internal index that permits deletion, deleting an artifact does not remove copies already cached by consumers.
- Remove generated build outputs with `rm -rf dist/ build/ *.egg-info src/*.egg-info` after checking `ls` (**DANGER**: only generated directories; never point this at source folders).
- Aftercare: keep lockfiles under review, use Dependabot/Renovate for updates, run CI on the target Python/OS matrix, store tokens in CI secrets or use Trusted Publishing, and document the release checklist (tests, build, twine check, TestPyPI, PyPI).

## Common mistakes

- `pip freeze > requirements.txt` from a polluted system Python and treating it as a reproducible lockfile.
- Pinning only top-level dependencies while transitive dependencies float freely.
- Deleting `uv.lock`/`poetry.lock` when resolution fails instead of reading the conflict message.
- Committing `.venv/`, `dist/`, `*.egg-info/`, or a `.pypirc` with a token.
- Publishing from a dirty tree, or without installing the built wheel in a clean environment.
- Using `--no-deps` or `--ignore-installed` to "fix" conflicts in production.
- Expecting `pip install -e .` to pick up new entry points or changed dependencies without reinstalling/syncing.
- Using `latest` Docker tags or unpinned base images and forgetting OS-level native libraries.
- Editing files under `.venv/lib/.../site-packages` instead of the source repository.
- Running `pip-sync` in a shared environment; it removes every package not listed in the requirements file.

## Official documentation

- [Packaging Python Projects](https://packaging.python.org/en/latest/tutorials/packaging-projects/) — `pyproject.toml`, building sdist/wheel, and uploading to TestPyPI and PyPI.
- [uv: Locking and syncing](https://docs.astral.sh/uv/concepts/projects/sync/) — `uv lock --check`, `--locked` versus `--frozen`, and automatic sync behavior.
- [pip: Secure installs](https://pip.pypa.io/en/stable/topics/secure-installs/) — hash-checking mode, `--require-hashes`, and constraints.

## Related pages

- [Virtual Environments: venv, uv, Poetry, and Conda](./virtual-environments.md)
- [pip, pipx, and uv Package Management](./pip-pipx-uv-packages.md)
- [Wheels, C Extensions, and Build Tools](./wheels-and-c-extensions.md)
- [Import Errors, sys.path, Encoding, and Locale](./import-path-and-errors.md)
- [Package Managers and Lockfiles](../dev/package-managers-and-lockfiles.md)
