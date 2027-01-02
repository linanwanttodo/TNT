---
title: Wheels, C Extensions, and Build Tools
domain: python
tags: [wheel, sdist, pip, build, compiler, gcc, python-dev, manylinux, musllinux, rust, maturin, windows, arm64, c-extension]
symptoms:
  - "Failed building wheel for ..."
  - "Could not build wheels for ..., which is required to install pyproject.toml-based projects"
  - "error: command 'gcc' failed with exit code 1"
  - "fatal error: Python.h: No such file or directory"
  - "error: Microsoft Visual C++ 14.0 or greater is required"
  - "ERROR: No matching distribution found for ..."
  - "ERROR: Could not find a version that satisfies the requirement ..."
  - "pip install compiles from source instead of using a wheel"
  - "error: can't find Rust compiler"
  - "安装包编译失败 / 缺少编译工具 / Python.h 找不到"
risk: medium
---

# Wheels, C Extensions, and Build Tools

## When to use

Use this page when `pip install` downloads a source distribution (`.tar.gz`) and fails while building a wheel, when a package has no wheel for your Python version, OS, or CPU architecture, or when you need to decide between prebuilt wheels, a local toolchain, conda, or a different base image. It covers C/C++ extensions, Rust-backed packages (maturin), manylinux/musllinux compatibility, and Windows/macOS toolchain differences.

## 30-second triage

1. Read the start of the verbose log to see whether pip selected a wheel or an sdist:

   ```sh
   python3 -m pip install -v <pkg> 2>&1 | head -40
   ```

   Look for `Using cached ... .whl` or `Downloading ... .tar.gz`. `Building wheel for ...` means pip is compiling from source. Capture the full log for a real failure: `python3 -m pip install -v <pkg> > /tmp/build.log 2>&1 || true`.

2. Check interpreter, architecture, and compatible wheel tags:

   ```sh
   python3 -c 'import sys, sysconfig, platform; print(sys.version); print(platform.machine()); print(sysconfig.get_platform()); print(sysconfig.get_config_var("SOABI"))'
   python3 -m pip debug --verbose 2>/dev/null | head -30
   ```

   Healthy: the compatible tag list includes your platform (for example `cp315-cp315-manylinux_2_28_x86_64`, `cp315-cp315-macosx_11_0_arm64`, or `cp315-cp315-win_amd64`). If the package publishes a wheel matching one of those tags, pip should pick it; if not, it builds from source.

3. Check the toolchain and headers for the exact interpreter:

   ```sh
   python3 -c 'import sysconfig, os; p = sysconfig.get_path("include"); print(p, os.path.exists(os.path.join(p, "Python.h")))'
   cc --version 2>/dev/null | head -1 || gcc --version 2>/dev/null | head -1 || true
   ldd --version 2>/dev/null | head -1 || true
   ```

   If `Python.h` is missing, install the matching `-dev`/`-devel` package or use a prebuilt wheel. If the compiler is missing, install the platform build tools. Branch below.

## Stop the bleeding

- Stop the install and read the *first* error in `/tmp/build.log`, not the final `error: subprocess-exited-with-error` wrapper. The first `fatal error:` or `Package ... not found` names the missing dependency.
- Do not pass `--no-build-isolation` as a reflex when a build fails. Build isolation installs the package's declared build dependencies (setuptools, Cython, numpy, maturin) in a temporary environment; disabling it usually creates new errors about missing `setuptools`, `Cython`, or numpy ABI mismatch.
- Do not loop `--force-reinstall` on a failing build. It wastes time and can leave a partially replaced package. If an install broke a working environment, restore it in the venv: `python -m pip install -r requirements.before.txt`.
- Do not install toolchains with `curl ... | sudo sh` from unverified URLs or random PPAs. Use distro packages, vendor installers (rustup, Visual Studio Build Tools), or a container image.
- **DANGER**: `--ignore-requires-python` forces installation of a package that explicitly does not support your Python version; compiled extensions may crash or silently corrupt data. Do not use it to work around "No matching distribution found" on a production project.
- Keep system-wide package installs minimal. Adding compilers and `-dev` packages is reversible but pulls large dependency trees; check with `apt-get -s install ...` before installing.

## Root cause and investigation

**Wheel versus sdist.** PyPI projects usually publish wheels per platform and Python ABI tag, plus a source distribution. Pure-Python projects ship `py3-none-any.whl`. Compiled projects publish tags such as `cp315-cp315-manylinux_2_28_x86_64.whl` (Linux glibc), `cp315-cp315-musllinux_1_2_x86_64.whl` (Alpine/musl), `cp315-cp315-macosx_11_0_arm64.whl` (Apple Silicon), and `cp315-cp315-win_amd64.whl` (64-bit Windows). pip picks the best compatible wheel; if none matches, it downloads the sdist and runs the build backend. `pip debug --verbose` prints the exact tags pip accepts.

**Missing Python headers.** `fatal error: Python.h: No such file or directory` means the CPython development headers for the running interpreter are not installed. The headers must match the exact interpreter (minor version and source):

- Debian/Ubuntu: `sudo apt install python3-dev` installs headers for the distro default Python; for a specific version use `python3.14-dev`, `python3.13-dev`, and so on. `python3-dev` alone may not match a Python from deadsnakes or a manual build.
- Fedora/RHEL: `sudo dnf install python3-devel`.
- Arch: `sudo pacman -S python` (headers are included in the `python` package).
- macOS: headers come with python.org and Homebrew Python; run `xcode-select --install` for the compiler.
- uv-managed Python and python-build-standalone builds include headers under `sysconfig.get_path("include")`; verify with the triage command.
- Windows: the MSVC build tools include the Windows SDK; Python headers ship with the Python runtime for extension builds.

**Missing compiler or system libraries.** `error: command 'gcc' failed with exit code 1` is generic; the line above it is the real error. Map the first `fatal error:` to a package:

| Symptom in build log | Debian/Ubuntu package | Fedora/RHEL package | macOS (Homebrew) |
| --- | --- | --- | --- |
| `Python.h: No such file` | `python3-dev` / `python3.X-dev` | `python3-devel` | included; `xcode-select --install` |
| `openssl/ssl.h: No such file` / `cannot find -lssl` | `libssl-dev` | `openssl-devel` | `openssl@3` + `PKG_CONFIG_PATH` |
| `ffi.h: No such file` | `libffi-dev` | `libffi-devel` | `libffi` |
| `zlib.h: No such file` / `-lz` | `zlib1g-dev` | `zlib-devel` | `zlib` |
| `sqlite3.h`, `lzma.h`, `bzlib.h`, `readline/readline.h` | `libsqlite3-dev`, `liblzma-dev`, `libbz2-dev`, `libreadline-dev` | `sqlite-devel`, `xz-devel`, `bzip2-devel`, `readline-devel` | `sqlite`, `xz`, `readline` |
| `Package 'libxml-2.0' not found` | `libxml2-dev pkg-config` | `libxml2-devel pkgconf-pkg-config` | `libxml2 pkg-config` |
| `jpeglib.h`, `png.h`, `freetype` | `libjpeg-dev zlib1g-dev libfreetype-dev` | `libjpeg-turbo-devel freetype-devel` | `jpeg-turbo freetype` |
| `libpq-fe.h` | `libpq-dev` | `libpq-devel` | `libpq` |
| `portaudio.h` / `sndfile.h` | `portaudio19-dev` / `libsndfile1-dev` | `portaudio-devel` / `libsndfile-devel` | `portaudio` / `libsndfile` |

Keg-only Homebrew libraries (OpenSSL, zlib, readline) need explicit flags:

```sh
export LDFLAGS="-L$(brew --prefix openssl@3)/lib -L$(brew --prefix zlib)/lib"
export CPPFLAGS="-I$(brew --prefix openssl@3)/include -I$(brew --prefix zlib)/include"
export PKG_CONFIG_PATH="$(brew --prefix openssl@3)/lib/pkgconfig:$(brew --prefix zlib)/lib/pkgconfig"
```

**Windows compiler errors.** `error: Microsoft Visual C++ 14.0 or greater is required. Get it with "Microsoft C++ Build Tools": https://visualstudio.microsoft.com/visual-cpp-build-tools/` means MSVC is absent or not found. Install Visual Studio 2022 Build Tools and select the **Desktop development with C++** workload (includes MSVC and the Windows SDK), then open a new terminal and retry. Rust-backed packages may additionally need rustup (`rustup-init.exe` from rustup.rs). Prebuilt wheels avoid all of this when available.

**Rust, Cython, and build isolation.** Packages such as `cryptography`, `pydantic-core`, and `maturin`-built tools declare their build backend in `pyproject.toml`. pip creates an isolated build environment, installs `[build-system] requires` (for example `maturin`, `setuptools`, `cython`, `numpy`), and builds. `error: can't find Rust compiler` appears when a source build invokes Rust outside a managed environment or with `--no-build-isolation`; install rustup (`curl --proto '=https' --tlsv1.2 -sSf https://sh.rustup.rs | sh`) or use the prebuilt wheel. `BackendUnavailable: Cannot import 'setuptools.build_meta'` during isolated builds usually means the build environment could not download its build dependencies (index/proxy/SSL issue), not that setuptools is missing from your venv. Check the verbose log for network errors before trying `--no-build-isolation`.

**Linker errors and ABI mismatches.** `undefined reference to ...`, `cannot find -l...`, or a runtime `ImportError: ... undefined symbol: ...` after a successful build point to a missing library, a library built for another architecture, or a mismatch between a compiled extension and the interpreter or dependency (for example numpy built against a different ABI). Rebuild in a clean venv with build isolation enabled; avoid `--no-build-isolation` unless you have pinned matching build dependencies.

**Compiler killed (OOM).** `gcc: fatal error: Killed signal terminated program cc1plus` or `c++: fatal error: Killed` means the compiler ran out of memory. Limit parallelism and retry:

```sh
MAKEFLAGS=-j2 CMAKE_BUILD_PARALLEL_LEVEL=2 python3 -m pip install -v <pkg>
```

or use a prebuilt wheel, conda package, or a larger CI runner.

**No matching distribution / no compatible wheel.** The pair of errors `ERROR: Could not find a version that satisfies the requirement <pkg>` and `ERROR: No matching distribution found for <pkg>` has several causes:

- Typo in the package name, or the package is not on the configured index/mirror; run `python3 -m pip config debug` and retry with `--index-url https://pypi.org/simple` to test.
- `Requires-Python` excludes your interpreter (common when a package has not added Python 3.15 support yet). The error text usually lists the versions found and their supported Python range; either use an older Python (3.14 is the safe default in early 2027) or a newer package release.
- `--only-binary=:all:` is set in requirements or CI and the package has no wheel for your platform; drop the flag for that package or switch base image.
- Architecture mismatch: arm64 Python on Apple Silicon with an x86_64-only package, x86_64 Python under Rosetta, 32-bit Windows Python (`win32` vs `win_amd64`), or aarch64 Linux. Check `platform.machine()` and `sysconfig.get_platform()`.
- Alpine/musl: manylinux wheels do not install on musl libc. Use a `musllinux` wheel if published, install build tools (`apk add build-base python3-dev linux-headers pkgconf`), or switch to a Debian-based image (`python:3.15-slim`).
- glibc too old: `manylinux_2_28` wheels need glibc 2.28+; `ldd --version` shows the local version. Use a newer base image or conda.

## Solutions

### Safe default

1. Prefer prebuilt wheels and fail fast if none exists:

   ```sh
   python3 -m pip install --only-binary=:all: <pkg>
   python3 -m pip install --prefer-binary <pkg>
   python3 -m pip install --only-binary=:all: --dry-run -v <pkg>
   ```

   If `--only-binary=:all:` fails with "No matching distribution", either the package needs a build (continue below), your Python/platform is too new or unusual (try 3.14 or a different base image), or the package only ships an sdist.

2. Install the platform toolchain for the interpreter you actually run:

   ```sh
   # Debian/Ubuntu (example: system Python 3.14)
   sudo apt update
   sudo apt install -y build-essential pkg-config python3-dev python3.14-dev
   ```

   ```sh
   # Fedora/RHEL
   sudo dnf install -y gcc gcc-c++ make python3-devel pkgconf-pkg-config
   ```

   ```sh
   # Alpine
   sudo apk add build-base python3-dev linux-headers pkgconf
   ```

   ```sh
   # macOS
   xcode-select --install
   brew install openssl@3 readline sqlite xz zlib pkg-config
   ```

   Windows: install Visual Studio 2022 Build Tools with Desktop development with C++ and the Windows SDK; install rustup if the package needs Rust.

3. Verify the headers are visible to the interpreter, then rebuild with a verbose log:

   ```sh
   python3 -c 'import sysconfig, os; p = sysconfig.get_path("include"); print(p, os.path.exists(os.path.join(p, "Python.h")))'
   python3 -m pip install -v <pkg> 2>&1 | tee /tmp/build.log | tail -30
   ```

4. If compilation runs out of memory, limit parallel jobs:

   ```sh
   MAKEFLAGS=-j2 CMAKE_BUILD_PARALLEL_LEVEL=2 python3 -m pip install -v <pkg>
   ```

5. If the package is binary-heavy (numpy, scipy, pandas, pyarrow, GDAL, CUDA stacks), use conda-forge binaries instead of compiling:

   ```sh
   conda create -n sci -c conda-forge python=3.14 numpy scipy pandas pyarrow
   conda activate sci
   ```

6. For air-gapped or repeated deployments, build a wheel once on a matching platform and install offline:

   ```sh
   python3 -m pip wheel <pkg> -w ./wheels
   python3 -m pip install --no-index --find-links ./wheels <pkg>
   ```

### Alternatives and trade-offs

- **`--only-binary=:all:`**: prevents accidental source builds in CI and on developer machines, catching missing wheels early. Trade-off: fails for sdist-only packages; use per-requirement markers or omit it where compilation is expected.
- **`--prefer-binary`**: picks an older compatible wheel over a newer sdist; useful for fast installs, but may hold back versions. Review the resolved versions with `--dry-run`.
- **`--no-binary=:all:`**: forces local compilation, for custom `CFLAGS`/`LDFLAGS`, CPU-specific optimization, or debugging. Trade-offs: slow, needs the full toolchain and system libraries, and is hard to reproduce across machines.
- **Conda/pixi**: ships prebuilt binaries with bundled libraries (MKL, CUDA, HDF5, GDAL) and avoids compilers. Trade-offs: larger environments, separate solver, and mixing pip packages into conda envs requires care.
- **Containers**: build inside `python:3.15-slim` (Debian/glibc) or a builder stage with apt build dependencies; reproducible and keeps compilers out of production images. Trade-off: image size and build time.
- **Older Python or older package version**: when a package lags Python 3.15 wheel publication, targeting 3.14 is often the pragmatic fix. Check the PyPI "Download files" page for the exact `cp3XX` tags.
- **`--no-build-isolation`**: only for offline builds or when you must reuse pre-installed build dependencies (for example a specific numpy ABI). Trade-off: you own the build dependency versions and failures become harder to diagnose.
- **`--ignore-requires-python`**: **DANGER** bypasses metadata declaring unsupported Python versions; can install broken C extensions. Not a real fix.
- **musl vs glibc**: prefer Debian-based `slim` images for wheel compatibility; Alpine is small but many packages lack musllinux wheels and need compilation. If you must use Alpine, install `build-base python3-dev` in a builder stage and expect longer builds.

## Verify the fix

```sh
python3 -c 'import pkg; print(pkg.__version__, pkg.__file__)'
python3 -m pip show pkg | grep -E 'Name|Version|Location'
python3 -m pip check
```

Passing result: the import succeeds, `pip show` points into the intended environment, and the verbose install log shows a wheel being used or a clean build with exit code 0. For a compiled extension, `pkg.__file__` points to a `.so` (Linux/macOS) or `.pyd` (Windows) inside `site-packages`. Prove reproducibility in a clean environment:

```sh
python3 -m venv /tmp/verify-build
/tmp/verify-build/bin/python -m pip install <pkg>
/tmp/verify-build/bin/python -c 'import pkg; print(pkg.__version__)'
```

## Rollback and aftercare

- Undo a failed or partial install in a venv: `python -m pip uninstall -y <pkg>`, then restore the previous version or `python -m pip install -r requirements.before.txt`; if the environment is tangled, rebuild `.venv` from the lockfile (**DANGER**: `rm -rf .venv` deletes the environment; confirm the path first).
- Remove build tools only if nothing else needs them; simulate first with `apt-get -s remove <pkg>` (Debian/Ubuntu) or `dnf remove --assumeno <pkg>` (Fedora). Removing compilers can pull reverse dependencies.
- Remove Rust with `rustup self uninstall` if it was installed only for one build (this deletes `~/.rustup` and the cargo bin directory).
- Remove any `--no-build-isolation` or `--ignore-requires-python` flags added to scripts/CI during debugging.
- Aftercare: document build prerequisites in the README or Dockerfile, add a CI job that installs on each target OS/Python, keep compilers in builder stages only, and pin package versions so a later release without a wheel does not surprise deployments.

## Common mistakes

- Installing `python3-dev` for the distro Python while running a different minor version (3.15, uv-managed, or deadsnakes) and still missing `Python.h`.
- Looking only at the last line of the build log (`error: subprocess-exited-with-error`) instead of the first `fatal error:`.
- Using `--no-build-isolation` to "fix" missing build dependencies, then failing on `setuptools`, `Cython`, or numpy ABI mismatches.
- Running `pip install --upgrade` inside a conda environment and breaking conda-managed binaries.
- Building on Alpine and expecting manylinux wheels, or mixing x86_64 and arm64 interpreters/wheels.
- Using `sudo pip install` for build tools or packages, leaving root-owned files in site-packages.
- Compiling large C++ extensions on a small CI runner without limiting parallelism; OOM kills look like random compiler crashes.
- Forcing an unsupported install with `--ignore-requires-python` instead of choosing a compatible Python version.
- Leaving build logs full of local paths or environment secrets in shared artifacts; keep `/tmp/build.log` local.

## Official documentation

- [pip install](https://pip.pypa.io/en/stable/cli/pip_install/) — `--only-binary`, `--no-binary`, `--prefer-binary`, `--no-build-isolation`, and related build options.
- [pip debug](https://pip.pypa.io/en/stable/cli/pip_debug/) — `pip debug --verbose` shows compatible wheel tags and platform details.
- [Building C and C++ Extensions](https://docs.python.org/3/extending/building.html) — how CPython extension modules are compiled and packaged, including headers and build requirements.

## Related pages

- [pip, pipx, and uv Package Management](./pip-pipx-uv-packages.md)
- [Virtual Environments: venv, uv, Poetry, and Conda](./virtual-environments.md)
- [Packaging and Reproducible Python Environments](./packaging-reproducible-environments.md)
- [SSL Certificates, Proxies, and Network Trust](./ssl-certificates-and-network.md)
- [Make, Compiler, Linker, and Reproducible Builds](../dev/make-compiler-linker-and-reproducible-builds.md)
