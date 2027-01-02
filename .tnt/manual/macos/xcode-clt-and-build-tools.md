---
title: "Xcode Command Line Tools, xcode-select, and Build Failures"
domain: macos
tags: [macos, xcode, command-line-tools, xcode-select, clang, sdk, build, linker, apple-silicon]
symptoms:
  - "xcode-select: error: no developer tools were found"
  - "xcrun: error: invalid active developer path"
  - "fatal error: 'stdio.h' file not found"
  - "xcode-select --install says command line tools are already installed but builds fail"
  - "Agreeing to the Xcode/iOS license requires admin privileges"
  - "linker error: building for macOS-arm64 but attempting to link with file built for macOS-x86_64"
  - "clang, make, git, or xcrun picks the wrong SDK or toolchain"
risk: medium
---

# Xcode Command Line Tools, xcode-select, and Build Failures

## When to use

Compilers, headers, SDKs, or Apple developer tools are missing or broken on macOS. Use this for `xcode-select` errors, failed Command Line Tools installs after a macOS upgrade, unaccepted Xcode licenses, `xcrun` failures, missing C headers, and architecture linker errors on Apple Silicon. For shell PATH issues, see [zsh-path-and-runtimes.md](./zsh-path-and-runtimes.md).

## 30-second triage

1. Check selected developer directory, compiler, and SDK:
   ```sh
   xcode-select -p
   xcrun --find clang
   xcrun --show-sdk-path
   clang --version
   ```
   Expected: `/Library/Developer/CommandLineTools` (CLT only) or `/Applications/Xcode.app/Contents/Developer` (full Xcode); `xcrun --find clang` points inside it; SDK path ends in `MacOSX.sdk` and exists.
2. Check the CLT receipt:
   ```sh
   pkgutil --pkg-info=com.apple.pkg.CLTools_Executables
   ```
   Expected: `package-id: com.apple.pkg.CLTools_Executables`, a `version:`, and `location: /Library/Developer/CommandLineTools`. `No such file or directory` means CLT was never installed or the receipt is missing.
3. Decide: empty/dangling `xcode-select -p` → fix active path; missing/stale CLT after upgrade → reinstall/update; headers or linker errors → SDK and architecture checks; license errors → accept/run first launch.

## Stop the bleeding

Record the current state before changing anything:

```sh
xcode-select -p > /tmp/xcode-select-before.txt 2>&1 || true
pkgutil --pkg-info=com.apple.pkg.CLTools_Executables > /tmp/clt-before.txt 2>&1 || true
clang --version > /tmp/clang-before.txt 2>&1 || true
cat /tmp/xcode-select-before.txt /tmp/clt-before.txt
```

Expected: saved current path, CLT version, and compiler output. Stop running builds and clean only generated build output (`make clean` or project clean task). Do not delete `/Library/Developer/CommandLineTools` or `/Applications/Xcode.app` as a first step. **DANGER**: `sudo rm -rf /Library/Developer/CommandLineTools` removes the active toolchain until reinstall finishes; only do it for a confirmed corrupted CLT install, and never remove `/Applications/Xcode.app` unless you intend to reinstall full Xcode.

## Root cause and investigation

### Wrong or dangling developer directory

```sh
xcode-select -p
ls -ld "$(xcode-select -p)" 2>&1
ls -d /Applications/Xcode*.app /Library/Developer/CommandLineTools 2>/dev/null
xcodebuild -version 2>&1
```

- `xcode-select -p` points at `/Applications/Xcode.app/...`, but that app was moved/deleted: `xcrun: error: invalid active developer path`.
- Only CLT installed: select `/Library/Developer/CommandLineTools`. Full Xcode needed for `xcodebuild`, simulators, or extra SDKs: select `/Applications/Xcode.app/Contents/Developer` and accept its license.
- `xcode-select --install` may say `already installed` even when files are incomplete; the `pkgutil` receipt and `xcrun --find clang` reveal the truth.

### Stale CLT, missing headers, wrong SDK

```sh
sw_vers
softwareupdate --list 2>&1 | grep -i -A3 'command line tools' || true
pkgutil --pkg-info=com.apple.pkg.CLTools_Executables 2>&1
echo "${SDKROOT:-<unset>}"
xcrun --sdk macosx --show-sdk-path
xcrun --show-sdk-version
ls "$(xcrun --show-sdk-path)/usr/include/stdio.h" 2>&1
which -a clang
```

- After major macOS upgrades, CLT can be removed or left behind with a stale active path/SDK. `softwareupdate --list` shows a `Command Line Tools for Xcode` update when offered.
- A stale `SDKROOT` variable overrides the default SDK and causes `'stdio.h' file not found` or framework mismatches; unset it for the build if it points at a removed Xcode/old SDK.
- `which -a clang` should show `/usr/bin/clang` (Apple shim) or a path inside the selected toolchain. Homebrew LLVM earlier in `PATH` can bypass `xcrun` and Apple SDK defaults; use `xcrun clang` or remove the conflicting prefix for that build.
- Hard-coded `-isysroot /Applications/Xcode_15.app/...` flags break after Xcode upgrades; use `xcrun --show-sdk-path`.

### Architecture mismatch and license state

```sh
uname -m; arch
file /path/to/libfoo.a /path/to/libfoo.dylib 2>/dev/null
lipo -archs /path/to/libfoo.a 2>/dev/null
xcodebuild -checkFirstLaunchStatus; echo "first-launch status: $?"
```

A linker warning such as `ignoring file '/usr/local/lib/libfoo.dylib': found architecture 'x86_64', required architecture 'arm64'` means an Intel dependency (often from `/usr/local` or Intel Homebrew) is linked into an `arm64` build. `lipo -archs` prints `x86_64`, `arm64`, or `x86_64 arm64` (universal). Rebuild the dependency natively, point the build at `/opt/homebrew`, or build/run for `x86_64` under Rosetta only when required. `Agreeing to the Xcode/iOS license requires admin privileges` means full Xcode's license was never accepted; a non-zero first-launch status means components are still pending.

## Solutions

### Safe default

Select the installed toolchain, accept required licenses, and reinstall CLT only when the receipt or files are actually broken:

```sh
# CLT-only machine
sudo xcode-select --switch /Library/Developer/CommandLineTools
# Full Xcode machine (adjust app name if needed)
sudo xcode-select --switch /Applications/Xcode.app/Contents/Developer
sudo xcodebuild -license accept
sudo xcodebuild -runFirstLaunch
```

Expected: `xcode-select -p` prints the selected path; `xcodebuild -version` prints an Xcode version (full Xcode only); `xcrun --find clang` resolves.

If CLT is missing or `softwareupdate --list` shows an update:

```sh
xcode-select --install
# If the GUI dialog is unavailable (for example over SSH):
softwareupdate --list
sudo softwareupdate --install -a
```

Expected: installer completes and `pkgutil --pkg-info=com.apple.pkg.CLTools_Executables` shows a version matching or newer than before. `sudo softwareupdate --install -a` installs every available update; review the list first.

For a corrupted CLT where reinstall is required:

```sh
# DANGER: removes the active Command Line Tools; reinstall immediately afterward.
sudo rm -rf /Library/Developer/CommandLineTools
xcode-select --install
```

Expected after reinstall: `clang --version` prints `Apple clang version ...`, `xcrun --show-sdk-path` points at an existing `MacOSX.sdk`, and `stdio.h` exists. For an architecture mismatch, rebuild native dependencies against the same prefix as the compiler; for CMake point `CMAKE_PREFIX_PATH` at `/opt/homebrew`, not `/usr/local`.

### Alternatives and trade-offs

- **Full Xcode**: required for `xcodebuild`, simulators, and some SDKs; large (tens of GB). CLT is enough for C/C++/Rust/Go builds through clang.
- **Switch between Xcode and CLT**: `xcode-select --switch` is immediate and affects all terminals/IDEs; switch back to CLT if Xcode is removed or you want to avoid license prompts.
- **Use `xcrun` in scripts**: `xcrun --sdk macosx clang` follows the active developer directory and SDK, avoiding stale hard-coded paths; it does not fix missing CLT.
- **Intel builds on Apple Silicon**: `arch -x86_64` with x86_64 dependencies under Rosetta, or universal builds. Slower and requires Rosetta; limit to tools that truly need Intel.
- **Offline/remote CLT install**: download the matching Command Line Tools package from Apple Developer downloads and install it locally; do not use random third-party toolchain bundles.

## Verify the fix

```sh
xcode-select -p
xcrun --find clang
clang --version
xcrun --show-sdk-path
test -f "$(xcrun --show-sdk-path)/usr/include/stdio.h" && echo "stdio.h OK"
printf '#include <stdio.h>\nint main(void){puts("ok");return 0;}\n' > /tmp/t.c
clang /tmp/t.c -o /tmp/t && /tmp/t
```

Expected: active path exists, `clang --version` prints an Apple clang version with target matching your Mac, `stdio.h OK` prints, and `/tmp/t` prints `ok`. This proves headers, linker, and runtime work.

## Rollback and aftercare

- Restore the previous selection from `/tmp/xcode-select-before.txt` if that path still exists: `sudo xcode-select --switch "$(cat /tmp/xcode-select-before.txt)"`.
- If a full Xcode update breaks builds, select CLT temporarily, finish updating Xcode, then switch back.
- After macOS upgrades, check `softwareupdate --list` and the CLT receipt.
- Clean only project build directories (`make clean`, project `build/`); never clean shared SDK directories. Remove test files with `rm -f /tmp/t.c /tmp/t`.

## Common mistakes

- Assuming `xcode-select --install` succeeded because the dialog closed; verify with `pkgutil` and `xcrun --find clang`.
- Pointing `xcode-select` at `/Applications/Xcode.app` instead of `/Applications/Xcode.app/Contents/Developer`.
- Leaving a stale `SDKROOT` exported after switching Xcode versions.
- Putting Homebrew LLVM `clang` ahead of `/usr/bin/clang` and losing Apple SDK/framework behavior.
- Mixing Intel `/usr/local` libraries with an `arm64` build on Apple Silicon.
- Running `sudo xcodebuild -runFirstLaunch` when only CLT is installed; that command belongs to full Xcode.

## Official documentation

- [Apple: Installing the command-line tools](https://developer.apple.com/documentation/xcode/installing-the-command-line-tools) — official CLT installation, `xcode-select --install`, and verification.
- [Apple Technical Note TN2339: Building from the Command Line with Xcode FAQ](https://developer.apple.com/library/archive/technotes/tn2339/_index.html) — `xcodebuild`, SDK selection, `xcrun`, and command-line build behavior.
- [Apple: Xcode Support](https://developer.apple.com/support/xcode/) — Xcode versions, macOS compatibility, and download links.

## Related pages

- [Homebrew and Apple Silicon vs Rosetta](./homebrew-and-architecture.md)
- [zsh Startup, PATH, and Java/Node/Python/Go Runtimes](./zsh-path-and-runtimes.md)
- [Permissions, Privacy (TCC), Gatekeeper, and Quarantine](./permissions-privacy-gatekeeper.md)
- [macOS Manual Index](./INDEX.md)
