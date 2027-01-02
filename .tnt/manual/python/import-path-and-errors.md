---
title: Import Errors, sys.path, Encoding, and Locale
domain: python
tags: [import, module-not-found, sys-path, pythonpath, encoding, locale, unicode, shadowing, circular-import, utf-8]
symptoms:
  - "ModuleNotFoundError: No module named 'requests'"
  - "ImportError: cannot import name 'x' from 'y'"
  - "ImportError: cannot import name 'x' from partially initialized module (most likely due to a circular import)"
  - "ImportError: attempted relative import with no known parent package"
  - "AttributeError: module 'x' has no attribute 'y'"
  - "ModuleNotFoundError works in terminal but not in IDE, cron, or systemd"
  - "UnicodeDecodeError: 'utf-8' codec can't decode byte"
  - "UnicodeEncodeError: 'ascii' codec can't encode character"
  - "locale.Error: unsupported locale setting"
  - "模块导入失败 / 编码错误 / 中文乱码 / locale 报错"
risk: medium
---

# Import Errors, sys.path, Encoding, and Locale

## When to use

Use this page when Python cannot find or import a module, when the same code works in one context and fails in another, or when text I/O fails with encoding or locale errors. It covers interpreter mismatches, `sys.path`, package layouts, module shadowing, circular imports, and the UTF-8/locale behavior changes in Python 3.15 (PEP 686 made UTF-8 mode the default).

## 30-second triage

1. Ask which interpreter is running and where it looks for modules:

   ```sh
   python3 -c 'import sys; print(sys.executable); print(*sys.path, sep="\n")'
   python3 -c 'import pkg; print(pkg.__file__)' 2>&1 || true
   python3 -m pip show -f <distribution-name> 2>&1 | head -20
   ```

   Healthy: `sys.executable` is the environment you intended and `pkg.__file__` points into its `site-packages` (or the project's `src/`), not into the current directory or a different Python version.

2. Check environment variables and shadowing:

   ```sh
   echo "PYTHONPATH=${PYTHONPATH:-<unset>}"
   python3 -c 'import importlib.util; print(importlib.util.find_spec("pkg"))'
   ```

   If `find_spec` reports a path under your working directory, a local file or folder is shadowing the installed package. If `PYTHONPATH` points at an unrelated checkout, unset it for the test.

3. Check text encoding settings:

   ```sh
   python3 -c 'import sys, locale; print(sys.version_info[:2]); print(sys.flags.utf8_mode); print(sys.getdefaultencoding()); print(locale.getpreferredencoding(False)); print(locale.getencoding()); print(sys.stdout.encoding)'
   ```

   Healthy on Python 3.15: UTF-8 for default and locale encoding (`utf8_mode` is 1). On Python 3.14 and earlier, UTF-8 mode may be 0 and locale encoding may be `UTF-8` on Linux/macOS or `cp1252`/`cp936` on Windows. Branch according to the failing error below.

## Stop the bleeding

- Do not delete or rename installed packages inside `site-packages` to fix an import. Capture `python3 -c 'import sys; print(sys.path)'` and `python3 -m pip show -f <dist>` first.
- Do not scatter `sys.path.append(...)` or `sys.path.insert(0, ...)` through application code before checking for an interpreter mismatch; those hacks hide packaging bugs and fail once the code is installed.
- Never set `PYTHONPATH=.` globally in shell startup files; it shadows installed packages in every project and every Python process.
- Before rewriting a file that failed to decode, copy it: `cp data.csv data.csv.bak`. Write re-encoded output to a new file and verify it before replacing the original.
- Avoid blanket `errors="ignore"` to make `UnicodeDecodeError`/`UnicodeEncodeError` disappear; it silently drops data.
- On Python 3.15, do not disable UTF-8 mode globally (`PYTHONUTF8=0`) as a first response to legacy code failures; fix explicit encodings or use `encoding="locale"` where locale encoding is truly required.

## Root cause and investigation

**Wrong interpreter or environment (most common).** `ModuleNotFoundError` almost always means the package is installed for a different Python than the one running the code. Confirm in the exact context that fails (cron, systemd, IDE, notebook, CI container), not only in your interactive shell:

```sh
python3 -m pip show requests | grep -E 'Name|Version|Location'
pip show requests | grep -E 'Name|Version|Location'
python3 -c 'import sys; print(sys.executable)'
```

Non-interactive shells (cron, systemd, CI, SSH commands) often do not read `~/.bashrc`, so virtualenv activation is missing. Use the environment's absolute interpreter (`.venv/bin/python`, `.venv\Scripts\python.exe`) in service definitions and cron entries, and check `which python3` inside the failing job's environment. Site-packages are per minor version: a package installed for 3.14 in `~/.local/lib/python3.14/site-packages` is invisible to 3.15.

**How `sys.path` is built.** Python puts the script's directory at `sys.path[0]` when running `python path/to/script.py` (not the current working directory), while `python -m package.module` puts the current directory first. It then adds `PYTHONPATH`, the standard library, and `site-packages` (including user site). Useful checks:

```sh
python3 -c 'import sys; print(sys.flags.safe_path, sys.flags.isolated, sys.flags.no_site)'
python3 -P -c 'import sys; print(sys.path[0])'      # do not prepend cwd/script dir
PYTHONSAFEPATH=1 python3 -c 'import sys; print(sys.path[0])'
python3 -I -c 'import sys; print(sys.path)'         # isolated: ignores PYTHONPATH, user site, cwd
```

`-I` (isolated) implies `-E`, `-P`, and `-s`. If imports work with `-I`, an environment variable, user-site package, or current-directory file is interfering. If they work in one directory but not another, you are relying on the current directory instead of an installed package; run modules with `python -m` from the project root or install the project (`python -m pip install -e .`).

**Package layout and `python -m`.** A package directory needs `__init__.py` for a regular package (directories without it are namespace packages and can behave differently under editable installs and `python -m`). Running `python pkg/module.py` executes the file as `__main__` with `pkg/` as `sys.path[0]`, so relative imports fail with `ImportError: attempted relative import with no known parent package`. Run `python -m pkg.module` from the directory containing `pkg/`, or install the package and use its entry point. `ModuleNotFoundError: No module named 'pkg.mod'; 'pkg' is not a package` means `pkg.py` (a module) is shadowing the `pkg/` directory.

**Module shadowing.** A file in the script directory or current directory named like a stdlib or third-party module wins over `site-packages`. Frequent offenders: `requests.py`, `json.py`, `types.py`, `email.py`, `logging.py`, `queue.py`, `select.py`, `test.py`, `site.py`, `random.py`, `copy.py`. Symptoms include `AttributeError: module 'requests' has no attribute 'get'` and `ImportError: cannot import name 'Session' from partially initialized module 'requests' (most likely due to a circular import)`. Confirm with `python3 -c 'import requests; print(requests.__file__)'`; if it prints `./requests.py`, rename the local file and remove stale `__pycache__` entries for it.

**Circular imports.** When module A imports B and B imports A at module top level, the second import sees a partially initialized module. The traceback ends with `ImportError: cannot import name 'X' from partially initialized module 'a' (most likely due to a circular import)`. Fix by moving one import inside the function that needs it, importing only the module (`import a`) instead of a name, or restructuring shared types into a third module. `if TYPE_CHECKING:` imports are fine for type checkers because they do not run at runtime.

**Distribution name versus import name.** `pip show` uses the distribution name, which may differ from the module name: `Pillow` → `PIL`, `PyYAML` → `yaml`, `scikit-learn` → `sklearn`, `beautifulsoup4` → `bs4`, `python-dateutil` → `dateutil`, `opencv-python` → `cv2`. `python -m pip show -f <distribution>` lists the installed top-level modules. A package can also be installed but broken (missing compiled extension, partial uninstall); `python -m pip check` and reinstalling into a clean venv confirm it.

**Encoding and decoding errors.**

- `UnicodeDecodeError: 'utf-8' codec can't decode byte 0x?? in position N: invalid start byte` means the bytes are not UTF-8. Common sources: GBK/GB18030 files from Chinese Windows/Excel, Latin-1/CP1252 legacy data, UTF-16 with BOM, or binary data opened in text mode. Inspect bytes and test candidate codecs without overwriting anything:

  ```sh
  python3 -c 'import pathlib; b = pathlib.Path("data.csv").read_bytes(); print(len(b), b[:80])'
  file -i data.csv 2>/dev/null || true
  python3 -c 'import pathlib; print(pathlib.Path("data.csv").read_text(encoding="gb18030")[:200])'
  ```

  GB18030 is a superset of GBK/GB2312; prefer it over `gbk`. Use `utf-8-sig` when a UTF-8 file starts with a BOM (`\ufeff`), common in CSV/JSON exported from Excel. Convert to a new file, verify, then replace:

  ```sh
  python3 -c 'import pathlib; p = pathlib.Path("data.csv"); pathlib.Path("data.utf8.csv").write_text(p.read_text(encoding="gb18030"), encoding="utf-8")'
  ```

- `UnicodeEncodeError: 'ascii' codec can't encode character ...` or `'gbk' codec can't encode character` happens when writing text to a stream or file whose encoding cannot represent the characters. On Python 3.14 and earlier, `open()` defaults to the locale encoding (often cp1252/cp936 on Windows, ASCII under `LC_ALL=C`), and pipes/redirected stdout may be ASCII. Always pass `encoding="utf-8"` for files you control; for stdout use `PYTHONUTF8=1` / `PYTHONIOENCODING=utf-8`, or reconfigure in code: `sys.stdout.reconfigure(encoding="utf-8", errors="backslashreplace")`. On Windows legacy consoles, `chcp 65001` or Windows Terminal avoids mojibake; `PYTHONLEGACYWINDOWSSTDIO` is obsolete.

- **Python 3.15 change (PEP 686).** UTF-8 mode is enabled by default, so default file, stdio, and pipe encodings are UTF-8 on every OS, and `locale.getpreferredencoding(False)` returns UTF-8. Code that relied on the locale encoding (for example reading GBK files on Chinese Windows without `encoding=`) now fails differently or misdecodes. To migrate: pass explicit `encoding="utf-8"` for UTF-8 data and the actual legacy encoding for legacy data; use `encoding="locale"` when you explicitly want the platform locale encoding; `locale.getencoding()` returns the locale encoding regardless of UTF-8 mode. For a temporary compatibility test only, run with `PYTHONUTF8=0` or `-X utf8=0`.

- `LookupError: unknown encoding: <name>` is a typo or missing codec (for example `utf8` is a valid alias, `utf-8-sig` handles BOM, `gb2312` is narrower than `gb18030`). Check with `python3 -c 'import codecs; print(codecs.lookup("gb18030"))'`.

- `locale.Error: unsupported locale setting` comes from `locale.setlocale(locale.LC_ALL, "")` or a tool reading `LANG`/`LC_ALL` when that locale is not installed (minimal containers, SSH clients exporting an unavailable locale). Check `locale -a`; set a guaranteed locale such as `export LC_ALL=C.UTF-8 LANG=C.UTF-8` (most Debian/Ubuntu images ship it) or generate `en_US.UTF-8` on Debian/Ubuntu with `sudo locale-gen en_US.UTF-8`. In Dockerfiles, set `ENV LANG=C.UTF-8 PYTHONUTF8=1`. Do not rely on `LC_ALL` inside libraries; parse numbers/dates with explicit formats (`decimal`, `datetime.fromisoformat`) and format with `babel`/ICU when locale-aware output is required.

## Solutions

### Safe default

1. Run and install with the project's interpreter, and make the project importable properly:

   ```sh
   python3.15 -m venv .venv
   source .venv/bin/activate
   python -m pip install -e .
   python -c 'import pkg; print(pkg.__file__)'
   ```

   Run package modules with `python -m pkg.module` from the project root (or rely on entry points), and avoid `sys.path` manipulation in library code.

2. Debug resolution when the cause is not obvious:

   ```sh
   python3 -X importtime -c 'import pkg' 2>&1 | tail -20
   python3 -v -c 'import pkg' 2>&1 | grep -E 'pkg|codec' | head -20
   python3 -m pip show -f <distribution> | head -30
   ```

   `-X importtime` shows which imports are slow; `-v` shows every path searched and the file eventually loaded. If a local file shadows the package, rename it and delete the matching `__pycache__` file.

3. Break circular imports by moving the offending import into the function or module that uses it, or by extracting shared symbols into a dependency-free module. After editing, rerun the failing import and the test suite.

4. Fix text I/O by being explicit about encodings:

   ```python
   from pathlib import Path

   text = Path("data.csv").read_text(encoding="gb18030")
   Path("data.utf8.csv").write_text(text, encoding="utf-8")
   ```

   For code that must run on Python 3.14 and 3.15, always pass `encoding="utf-8"` (or the real encoding) to `open()`, `Path.read_text()`, `Path.write_text()`, `subprocess.run(..., text=True, encoding="utf-8")`, and `sys.stdout.reconfigure(...)`. Verify the converted file before replacing the original.

5. Fix locale errors in containers and remote shells:

   ```sh
   locale -a | head -20
   export LC_ALL=C.UTF-8 LANG=C.UTF-8
   python3 -c 'import locale; locale.setlocale(locale.LC_ALL, ""); print("ok")'
   ```

   For systemd units or Dockerfiles, set `LANG=C.UTF-8` in the environment explicitly.

### Alternatives and trade-offs

- **`PYTHONPATH`**: quick for scripts and plugin directories, but it leaks across projects and shells. Prefer `python -m` or an editable install; use `PYTHONPATH` only for short-lived overrides.
- **`pip install --target ./vendor` + `PYTHONPATH`**: useful for AWS Lambda layers and plugin bundles; trade-off is manual path management and no isolation.
- **Editable installs (`pip install -e .`)**: best for developing a package in place; trade-off is stale metadata after renaming packages or changing entry points (reinstall/sync to refresh `.pth`/editable finders).
- **`-P` / `PYTHONSAFEPATH=1`**: prevents the script/current directory from shadowing installed packages, useful for services; trade-off: scripts that import sibling files without being a package stop working.
- **`-I` (isolated mode)**: ignores `PYTHONPATH`, user site, and cwd; ideal for reproducing "works on my machine" bugs and for running untrusted scripts; trade-off: cannot see user-installed packages.
- **Codec choices**: `gb18030` for GBK/GB2312 legacy data; `utf-8-sig` for BOM-prefixed UTF-8; `cp1252`/`latin-1` for Western legacy data; `utf-16`/`utf-16-le` for Excel Unicode exports. Avoid `errors="ignore"`; use `errors="surrogateescape"` only when round-tripping raw bytes, and `errors="replace"` only for display/logs.
- **Locale-independent formatting**: use `decimal`, `datetime` ISO formats, `zoneinfo`, and `babel` for localized display instead of `locale.setlocale`; libraries should never mutate the global locale.
- **Comparing 3.14 and 3.15 behavior**: run the same test under both interpreters, or temporarily `PYTHONUTF8=0` on 3.15 to isolate encoding-related regressions.

## Verify the fix

```sh
python3 -c 'import sys, pkg; print(sys.executable); print(pkg.__file__)'
python3 -m pip check
cd /tmp && python3 -c 'import pkg; print(pkg.__file__)'   # proves it is installed, not cwd-dependent
python3 -c 'import pathlib; print(pathlib.Path("data.utf8.csv").read_text(encoding="utf-8")[:100])'
python3 -c 'import sys; print(sys.stdout.encoding)'
```

Passing result: the import resolves to the intended location from any working directory, `pip check` is clean, the converted file reads without errors as UTF-8, and stdout reports UTF-8 when you set `PYTHONUTF8=1`/`PYTHONIOENCODING=utf-8` (or on Python 3.15 by default). Run the project's tests once more to catch imports that only worked in the interactive shell.

## Rollback and aftercare

- Undo shell-level changes: restore the rc backup (`~/.bashrc.bak.*`) or remove the `PYTHONPATH`/`PYTHONUTF8`/`LC_ALL` exports and open a new shell.
- Undo an editable install with `python -m pip uninstall <pkg>`; if a stale `.pth` or `__editable__` file remains in `site-packages`, inspect it before removing it manually.
- Restore original data from `data.csv.bak` if downstream tools reject the converted encoding; keep the original until consumers are verified.
- Aftercare: add `requires-python` to `pyproject.toml`, test on the target Python versions in CI, pass explicit encodings in all file and subprocess I/O, avoid stdlib names for local files, and run services with absolute interpreter paths and `-P` where appropriate.

## Common mistakes

- Adding `sys.path.append(...)` instead of installing the package or using the right interpreter.
- Naming a script `test.py`, `json.py`, `email.py`, `requests.py`, or `logging.py`, then chasing mysterious `AttributeError` or circular-import errors.
- Running `python pkg/module.py` and expecting relative imports to work.
- Installing a package globally and debugging a venv where it is missing (or the reverse); check `sys.executable` first.
- Confusing the distribution name with the import name (`Pillow`/`PIL`, `PyYAML`/`yaml`).
- Relying on the default encoding when opening files; on Windows and pre-3.15 Python it is not UTF-8.
- Using `errors="ignore"` to silence `UnicodeDecodeError`, which drops characters silently.
- Setting `LC_ALL` to a locale that does not exist in a container and then failing on `locale.Error`.
- Editing a data file in an editor that saves GBK or UTF-16 and then treating it as UTF-8.

## Official documentation

- [The import system](https://docs.python.org/3/reference/import.html) — packages, `sys.path`, module resolution, and namespace packages.
- [Command line and environment](https://docs.python.org/3/using/cmdline.html) — `-m`, `-P`, `-I`, `PYTHONPATH`, `PYTHONUTF8`, and `PYTHONIOENCODING`.
- [Unicode HOWTO](https://docs.python.org/3/howto/unicode.html) — codecs, encodings, and Python text I/O; pair with PEP 686 for the Python 3.15 UTF-8 default.

## Related pages

- [Virtual Environments: venv, uv, Poetry, and Conda](./virtual-environments.md)
- [Install and Switch Python Versions](./install-and-switch-python.md)
- [Wheels, C Extensions, and Build Tools](./wheels-and-c-extensions.md)
- [Encoding, Locale, and CRLF Line Endings](../dev/encoding-locale-crlf.md)
