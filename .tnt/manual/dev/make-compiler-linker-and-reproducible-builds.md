---
title: Make, Compiler/Linker Errors, and Reproducible Builds
domain: dev
tags: [make, makefile, gcc, clang, linker, ld, rpath, glibcxx, cgo, pkg-config, reproducible-builds, source-date-epoch, trimpath]
symptoms:
  - "Makefile:12: *** missing separator. Stop."
  - "undefined reference to `foo' / collect2: error: ld returned 1 exit status"
  - "multiple definition of `x'; first defined here"
  - "cannot find -lfoo / fatal error: foo.h: No such file or directory"
  - "error while loading shared libraries: libfoo.so: cannot open shared object file"
  - "version `GLIBCXX_3.4.32' not found / version `GLIBC_2.38' not found"
  - "cc1plus: fatal error: Killed signal terminated program / build killed (OOM)"
  - "same source builds to different checksums on two machines or directories"
risk: medium
---

# Make, Compiler/Linker Errors, and Reproducible Builds

## When to use

`make` fails or rebuilds the wrong things, C/C++/Go/Rust builds stop at compile or link time, a binary fails to start because of a missing shared library or newer runtime symbols, or two builds of the same commit produce different checksums. This page shows how to read build logs from the first error, fix Makefile and linker problems at the root, and remove path, time, and ordering nondeterminism so builds are reproducible.

## 30-second triage

1. Capture the full log and find the **first** error, not the last:
   ```sh
   make 2>&1 | tee /tmp/build.log
   rg -n -m5 -i 'error:|fatal error:|undefined reference|multiple definition|No such file|cannot find|Killed' /tmp/build.log
   ```
   `collect2: error: ld returned 1 exit status` is only the linker wrapper reporting failure; the real message is a few lines above it.
2. See what `make` would run without running it:
   ```sh
   make -n target
   ```
   Expected: the exact compiler and linker commands. Check for missing `-I`, `-L`, `-l`, wrong source files, or commands that silently do nothing.
3. Classify the failure:
   - `missing separator`: Makefile syntax (spaces instead of tabs).
   - `No such file or directory` for a header: include path or missing `-dev` package.
   - `undefined reference` / `multiple definition` / `cannot find -lfoo`: link line or symbols.
   - `cannot open shared object file` / `GLIBCXX` at runtime: dynamic library path or runtime version mismatch.
   - `Killed` / `cc1plus: fatal error: Killed`: out of memory during parallel build.
   - Different checksums across builds: reproducibility issue, jump to the reproducibility section.

## Stop the bleeding

Keep the last known-good artifact before changing flags or cleaning anything:

```sh
cp build/app /tmp/app.good 2>/dev/null
cp Makefile /tmp/Makefile.bak
```

- Do not silence the build with `-w` (suppress warnings), `-fcommon` (legacy common symbols), `-Wl,--unresolved-symbols=ignore-all`, or `-Wl,--allow-shlib-undefined`. These produce binaries that crash or misbehave at runtime.
- Do not run `rm -rf $BUILD_DIR/` or `rm -rf $OUT/` from a shell where the variable may be empty; **DANGER:** an unset variable turns that into `rm -rf /` or a wiped working directory. Use `make clean` when it exists, or `rm -rf -- ./build` with a literal path.
- On OOM, stop the parallel build first (`make -j1` or `cargo build -j 1`) before touching compiler flags or adding swap.
- For `sudo make install`, prefer `make install DESTDIR=/tmp/stage` or `--prefix=$HOME/.local`; **DANGER:** `sudo make install` with an unset `PREFIX` can write into `/usr/local` or overwrite system libraries.

## Root cause and investigation

### Makefile failures

| Message | Cause | Check |
| --- | --- | --- |
| `Makefile:12: *** missing separator.  Stop.` (sometimes with `did you mean TAB instead of 8 spaces?`) | recipe line starts with spaces, not a tab | `cat -A Makefile | sed -n '10,14p'` shows `^I` for tabs and spaces otherwise |
| `make: *** No targets specified and no makefile found.  Stop.` | wrong directory or file name (`makefile`, `GNUmakefile`, `Makefile`) | `pwd; ls Makefile`; use `make -f path/to/Makefile` |
| `make: *** No rule to make target 'foo'.  Stop.` | target or prerequisite missing, typo, or pattern rule does not match | `make -p -q 2>/dev/null \| rg '^foo:'` or `make --debug=b` |
| `make: 'foo' is up to date.` | timestamps newer than sources, clock skew, or wrong target | `stat -c '%y %n' foo src/*`; `date`; use `make -B` to force |
| `make: warning: Clock skew detected.` | file mtimes in the future (NFS, VM snapshot, extracted archive) | `date`; `find . -newermt 'now' -maxdepth 2`; fix clock or `touch` files |
| `Nothing to be done for 'all'.` | target has no recipe and no prerequisites needing work | check target spelling and `.PHONY` |

Useful Makefile diagnostics:

```sh
make -n                 # dry run: print recipes without executing (note: $(shell ...) still runs)
make -B                 # unconditionally rebuild all targets
make -j1                # serialize: if it passes here but fails with -j, a dependency is missing
make -k                 # keep going after errors to see all failures
make --debug=b target   # basic debug: why targets are remade
make -p target          # dump rules and variables (large output; pipe to rg)
make --warn-undefined-variables
```

Common Makefile root causes:

- Missing prerequisite: `app: main.o util.o` does not list `config.h`, so editing `config.h` does not trigger a rebuild. Parallel `make -j` exposes missing dependencies as intermittent failures.
- Target name collides with a file or directory (`test`, `clean`, `build`); declare `.PHONY: clean test build`.
- Recipe prefix changed with `.RECIPEPREFIX`; check the Makefile header before assuming tabs.
- Variable flavors: `VAR = value` is recursive and re-expanded each use, `VAR := value` expands once, `VAR ?= value` only if unset. Environment variables are overridden by Makefile assignments unless you use `make -e` or `override`.
- `make -j` without `-l` can saturate memory; `make -j$(nproc)` is fine for small C files, not for heavy C++ template builds.

### Header and compile errors

- `fatal error: foo.h: No such file or directory`:
  ```sh
  pkg-config --cflags foo        # expected: -I/usr/include/foo
  dpkg -S foo.h 2>/dev/null      # which package owns it
  apt-file search foo.h          # if apt-file is installed
  gcc -E -v -x c /dev/null 2>&1 | sed -n '/search starts here:/,/End of search list./p'
  ```
  Install the development package (`libfoo-dev` on Debian/Ubuntu, `foo-devel` on RHEL/Fedora), add the missing `-I/path`, or check include case sensitivity on Linux.
- `cc: command not found` or Rust `error: linker 'cc' not found`: no C compiler installed. Install `build-essential` (Debian/Ubuntu) or `gcc`/`clang`; Go with `CGO_ENABLED=1` also needs it. For pure Go, build with `CGO_ENABLED=0`.
- `Package foo was not found in the pkg-config search path`: install `foo.pc` (`libfoo-dev`) or set `PKG_CONFIG_PATH=/path/to/lib/pkgconfig`; inspect with `pkg-config --list-all | grep foo`.
- Warnings promoted to errors (`-Werror`) fail on newer compilers with new warnings; fix the warning or pin the compiler version rather than removing `-Wall`.

### Linker errors

- `undefined reference to 'foo'` (C) / `undefined reference to 'foo(int)'` (C++):
  - Source or object file is missing from the link command; `make -n` shows it.
  - Static library order is wrong: GNU ld resolves left to right, so libraries go after the objects that use them (`gcc main.o -L. -lfoo`).
  - Missing library: `-lm` (math), `-lpthread`, `-ldl`, `-lz`; find the package with `ldconfig -p | grep libfoo`.
  - C/C++ linkage mismatch: a C header used from C++ needs `extern "C" { ... }` guards, otherwise the C++ compiler looks for mangled names.
  - Symbol really missing: check with `nm -C libfoo.a | grep foo` (static) or `nm -D /usr/lib/x86_64-linux-gnu/libfoo.so | grep foo` (dynamic). `ldd`/`readelf -d` show runtime dependencies.
- `multiple definition of 'x'; first defined here`: the same symbol is defined in two objects, usually a non-`inline` function or global variable in a header included by several `.c` files. Declare `extern` in the header and define once in a `.c` file, or use `static inline`. GCC 10+ defaults to `-fno-common`, exposing code that relied on common symbols. Fix the code; `-fcommon` is a temporary compatibility flag for third-party legacy code only.
- `cannot find -lfoo: No such file or directory` or `skipping incompatible /path/libfoo.so`:
  ```sh
  ldconfig -p | grep foo
  file /path/to/libfoo.so        # expect ELF 64-bit LSB shared object, x86-64
  gcc -dumpmachine; uname -m
  ```
  Missing `-L/path`, missing development package, or wrong architecture (32-bit vs 64-bit, ARM vs x86, musl vs glibc).
- `relocation R_X86_64_PC32 ... can not be used when making a shared object; recompile with -fPIC`: objects linked into a shared library must be compiled with `-fPIC`.

### Runtime shared library and symbol version errors

- `error while loading shared libraries: libfoo.so.1: cannot open shared object file: No such file or directory`:
  ```sh
  ldd ./app | grep 'not found'
  readelf -d ./app | grep -E 'RPATH|RUNPATH|NEEDED'
  ```
  The loader does not search the build directory. Fixes, in order of preference:
  1. Embed a relative or absolute runtime path at link time: `-Wl,-rpath,/opt/foo/lib` or `-Wl,-rpath,'$ORIGIN/../lib'` (single quotes keep the shell from expanding `$ORIGIN`).
  2. System-wide install for system libraries: add `/opt/foo/lib` to `/etc/ld.so.conf.d/foo.conf`, run `sudo ldconfig`, verify with `ldconfig -p | grep foo`.
  3. Session-only fallback: `LD_LIBRARY_PATH=/opt/foo/lib ./app`. Do not put `LD_LIBRARY_PATH` in shell profiles globally; it affects every process and is ignored for setuid binaries.
- `version 'GLIBCXX_3.4.32' not found` or `version 'GLIBC_2.38' not found`: the binary was built against a newer libstdc++ or glibc than the target machine has.
  ```sh
  strings /usr/lib/x86_64-linux-gnu/libstdc++.so.6 | grep '^GLIBCXX_' | sort -V | tail -3
  objdump -T ./app | grep -E 'GLIBCXX|GLIBC_' | sort -u | tail
  ```
  Build on the oldest distribution you support (often in a container), link libstdc++ statically (`-static-libstdc++ -static-libgcc`) when licensing and size allow, or ship the matching runtime. glibc itself is not safely statically linked for general programs.
- `ldd` executes the dynamic loader on some binaries; do not run `ldd` on untrusted files. Use `readelf -d` or `objdump -p` instead.

### Out-of-memory builds

```sh
dmesg -T | grep -i -E 'oom|killed process' | tail -5
free -h; nproc
```

Typical message: `cc1plus: fatal error: Killed signal terminated program cc1plus` or `gcc: fatal error: Killed`. Causes: too many parallel compiler jobs, heavy template code, or linkers loading large debug info. Reduce parallelism (`make -j2`, `cargo build -j 2`), build debug info at `-g1` instead of `-g3`, add swap or a larger machine, and compile the heaviest files separately.

### Reproducible builds

A build is reproducible when the same source, toolchain, and declared inputs produce bit-identical artifacts on different machines, directories, and times. Common sources of nondeterminism:

- Absolute paths embedded in debug info, `__FILE__`, panic messages, and build scripts (`/home/alice/proj` vs `/home/bob/proj`).
- Timestamps: `__DATE__`, `__TIME__`, archive member mtimes, zip/gzip headers, generated version files, embedded build dates.
- Build IDs generated randomly (`--build-id=uuid`) or from varying inputs.
- Unsorted file lists and locale-dependent sorting (`find`, shell globs, `LC_COLLATE`).
- Unpinned toolchains and floating dependency versions; `npm install` rewriting the lockfile; Go auto-downloading a toolchain.
- VCS metadata (`-buildvcs`, commit time, dirty working tree) embedded into binaries.
- Environment-dependent output (`env`, hostname, user, umask, `SOURCE_DATE_EPOCH` unset so tools use the wall clock).

## Solutions

### Safe default

1. Fix the Makefile at the source:
   ```makefile
   .PHONY: all build test clean
   CFLAGS := -O2 -g -Wall -Wextra -ffile-prefix-map=$(CURDIR)=.
   build: app
   app: main.o util.o config.h
   	$(CC) $(CFLAGS) -o $@ main.o util.o -L./lib -lfoo -Wl,-rpath,'$$ORIGIN/../lib'
   clean:
   	rm -f app *.o
   ```
   Use `cat -A Makefile | sed -n '1,40p'` to confirm tabs show as `^I`, and add `[Makefile] indent_style = tab` to `.editorconfig`.
2. Build with a known toolchain and explicit link line; inspect with `make -n`. Prefer `-Wl,-rpath` over `LD_LIBRARY_PATH` for non-system libraries. Install `-dev` packages instead of hardcoding include paths.
3. Make builds reproducible:
   ```sh
   export SOURCE_DATE_EPOCH="$(git log -1 --format=%ct)"
   export LC_ALL=C TZ=UTC
   umask 022
   ```
   - C/C++: `-ffile-prefix-map=$(CURDIR)=.` (covers debug and `__FILE__` paths), `-frandom-seed=build`, `-Wl,--build-id=sha1`, avoid `__DATE__`/`__TIME__` in favor of `SOURCE_DATE_EPOCH`-aware code, use `ar rcD` (deterministic archive: zero mtimes and uids; GNU ar defaults to deterministic mode on most distros).
   - Go: `go build -trimpath -buildvcs=false -ldflags="-s -w -buildid=" -o dist/app ./cmd/app`; pin `GOTOOLCHAIN` and the `go` line in `go.mod`; `CGO_ENABLED=0` removes host C library variance. Verify embedded metadata with `go version -m dist/app`.
   - Rust: `RUSTFLAGS="--remap-path-prefix=$PWD=/build --remap-path-prefix=$HOME/.cargo=/cargo" cargo build --locked --release`; pin the toolchain in `rust-toolchain.toml`; commit `Cargo.lock`.
   - JavaScript: `npm ci`, `pnpm install --frozen-lockfile`, or `yarn install --immutable` from the committed lockfile; pin the package manager with `packageManager`; pass build timestamps from `SOURCE_DATE_EPOCH` instead of `Date.now()`.
   - Python: `uv sync --frozen` or `pip install --require-hashes`; `PYTHONHASHSEED=0` when code output depends on set or dict iteration order; wheel builders that honor `SOURCE_DATE_EPOCH` produce stable zip timestamps.
   - Containers: pin base images by digest, copy lockfiles before source, use frozen installs, and pass `SOURCE_DATE_EPOCH` as a build arg. (Container build details belong to the container domain.)
4. Build twice in different paths and compare:
   ```sh
   cp -a project /tmp/build-a && cp -a project /tmp/build-b
   (cd /tmp/build-a && make clean >/dev/null 2>&1; make -s)
   (cd /tmp/build-b && make clean >/dev/null 2>&1; make -s)
   sha256sum /tmp/build-a/app /tmp/build-b/app
   ```
   Expected: identical hashes. If they differ, `strings /tmp/build-a/app | grep /tmp/build-a` or `readelf -p .comment app` points at the leaked varying input.

### Alternatives and trade-offs

- **`-fcommon`**: lets old C code with tentative definitions in headers link on GCC 10+. It weakens diagnostics and can mask real duplicate-symbol bugs; fix headers instead.
- **`-static-libstdc++ -static-libgcc`**: removes the `GLIBCXX` runtime dependency for C++ binaries. Increases binary size and can conflict with system libraries that allocate/free across the boundary; glibc version symbols remain.
- **Building inside the target distribution's container**: the most reliable fix for glibc/libstdc++ version errors. Costs a container build step and matching CPU architecture.
- **`LD_LIBRARY_PATH` wrapper scripts**: acceptable for developer machines and one-off runs; unsuitable for system services, setuid binaries, or reproducible packaging.
- **`-Wl,-rpath,'$ORIGIN/...'` vs absolute rpath**: `$ORIGIN` makes a relocatable bundle; absolute paths are simpler for fixed install prefixes. Both are better than relying on the caller's environment.
- **Nix or hermetic build systems**: give bit-reproducible builds by construction, with a steep learning curve and large store. Good for release pipelines that need audited reproducibility.
- **`-O0` for debugging vs `-Og`**: `-Og` keeps reasonable optimization while preserving debuggability; `-O0` is simpler for stepping but can change timing-sensitive behavior.
- **`SOURCE_DATE_EPOCH` from commit time vs release timestamp**: commit time is automatic; a release pipeline may prefer the tag date or a fixed value for stable rebuilds across amended tags.

## Verify the fix

```sh
make clean && make -j"$(nproc)"         # succeeds without missing-separator/linker errors
ldd ./build/app | grep 'not found'      # no output
./build/app --version                   # runs without shared library or GLIBCXX errors
readelf -d ./build/app | grep -E 'RPATH|RUNPATH'   # expected runtime path only
go version -m ./dist/app 2>/dev/null    # Go: vcs and module info as intended
sha256sum /tmp/build-a/app /tmp/build-b/app        # identical hashes
strings ./build/app | grep -F "$HOME"   # no output: no local paths leaked
```

Passing result: the build is clean from scratch, the binary starts on a clean target machine, and two builds from different directories at different times produce the same checksum. For runtime version errors, run the binary on the oldest supported distribution or container image, not only on the build machine.

## Rollback and aftercare

Restore `Makefile` from `/tmp/Makefile.bak` or `git restore Makefile` (after reviewing your own uncommitted edits), then rebuild. Remove experimental flags from `CFLAGS`, `RUSTFLAGS`, `GOFLAGS`, and CI variables. Clean generated output with `make clean` or `cargo clean`; `go clean -cache` is safe but slows the next build. Remove temporary copies in `/tmp/build-a` and `/tmp/build-b` and large core dumps. If you added a system library path under `/etc/ld.so.conf.d/`, remove the file and run `sudo ldconfig` to restore the loader cache.

## Common mistakes

- Reading only the last line of a linker failure (`collect2: error: ld returned 1 exit status`) and missing the real undefined symbol above it.
- Indenting recipes with spaces in an editor that converts tabs.
- Adding `-lfoo` before the object files that use it.
- Adding `-fcommon`, `-w`, or `--unresolved-symbols=ignore-all` to silence a real bug.
- Setting `LD_LIBRARY_PATH` globally in `~/.bashrc` to work around a missing rpath.
- Deploying a binary built on a newer distribution than the target, then hitting `GLIBCXX`/`GLIBC` version errors.
- Running `make -j$(nproc)` on a memory-constrained CI runner and getting killed by the OOM killer.
- Testing reproducibility by rebuilding in the same directory at the same second; paths and timestamps must differ to prove anything.
- Hardcoding a build timestamp (`date`) into generated files while claiming the build is reproducible.
- Using `sudo make install` with an unset prefix, writing build artifacts into `/usr/local`.

## Official documentation

- [GNU Make manual](https://www.gnu.org/software/make/manual/) — official Makefile syntax and build behavior.
- [curl documentation](https://curl.se/docs/) — official curl command and library documentation.
- [Official documentation hub](../official-docs/INDEX.md) — curated official links for every toolchain.

## Related pages

- [Package Managers and Lockfiles](./package-managers-and-lockfiles.md)
- [Debuggers, Profilers, and IDE Diagnostics](./debuggers-profilers-and-ide-diagnostics.md)
- [Encoding, Locale, and CRLF Line Endings](./encoding-locale-crlf.md)
- [PATH and Version Managers](./path-and-version-managers.md)
