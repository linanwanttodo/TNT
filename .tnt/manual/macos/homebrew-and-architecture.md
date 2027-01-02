---
title: "Homebrew and Apple Silicon vs Rosetta"
domain: macos
tags: [macos, homebrew, brew, apple-silicon, rosetta, arm64, x86_64, casks, troubleshooting]
symptoms:
  - "zsh: command not found: brew"
  - "Bad CPU type in executable"
  - "Cannot install under Rosetta 2 in ARM default prefix (/opt/homebrew)"
  - "brew doctor reports broken symlinks, unlinked kegs, or permission warnings"
  - "brew install or brew upgrade fails after a macOS or Xcode upgrade"
  - "a tool fails with wrong architecture or cannot be found by another shell"
risk: medium
---

# Homebrew and Apple Silicon vs Rosetta

## When to use

You are installing, repairing, or auditing Homebrew on macOS, or a tool fails because the shell, Homebrew, and the binary disagree about CPU architecture. Use this for `brew: command not found`, mixed `/usr/local` and `/opt/homebrew` trees, Rosetta errors, broken links, and failed upgrades. For app removal, see [disk-apfs-uninstall-cleanup.md](./disk-apfs-uninstall-cleanup.md).

## 30-second triage

1. Confirm hardware, macOS, and current execution architecture:
   ```sh
   uname -m; sw_vers; arch
   sysctl -n sysctl.proc_translated 2>/dev/null || echo 0
   ```
   Expected: Apple Silicon prints `arm64`, Intel prints `x86_64`. `sysctl.proc_translated` is `0` for native execution and `1` under Rosetta.
2. Locate every Homebrew installation and check health:
   ```sh
   command -v brew || true
   ls -ld /opt/homebrew /usr/local/Homebrew 2>/dev/null
   brew --prefix 2>/dev/null; brew doctor 2>/dev/null
   ```
   Expected: native Apple Silicon prefix is `/opt/homebrew`; Intel prefix is `/usr/local`. `brew doctor` ends with `Your system is ready to brew.` or lists `Warning:` lines.
3. Decide the branch: missing `brew` → fix install or PATH in [zsh-path-and-runtimes.md](./zsh-path-and-runtimes.md); architecture error → Rosetta/prefix section; install/link/upgrade failure → `brew doctor` warnings below.

## Stop the bleeding

Save the current state before repairing anything:

```sh
brew --version
brew doctor 2>&1 | tee /tmp/brew-doctor.txt
brew list --versions | tee /tmp/brew-list.txt
brew list --cask 2>/dev/null | tee /tmp/brew-casks.txt
```

Expected: version output and saved inventories in `/tmp/brew-*.txt`. Restore packages from these lists if a repair removes them. Do not run `sudo brew`, and do not delete `/opt/homebrew` or `/usr/local` wholesale. **DANGER**: `rm -rf /opt/homebrew` or `rm -rf /usr/local/Homebrew` destroys every formula and may delete unrelated files under `/usr/local`; use `brew uninstall` and `brew cleanup` instead.

## Root cause and investigation

### Missing `brew` or wrong prefix

```sh
ls -l /opt/homebrew/bin/brew /usr/local/bin/brew 2>/dev/null
zsh -lic 'echo "$PATH"'
```

- Apple Silicon needs `/opt/homebrew/bin` on `PATH`; Intel needs `/usr/local/bin`.
- If `zsh -lic 'command -v brew'` works but an IDE/script fails, the tool is missing from non-login shells or `PATH` is set in the wrong startup file.

### Architecture mismatch and Rosetta

```sh
file "$(command -v brew)"
file "$(command -v node)" 2>/dev/null || true
arch
sysctl -n sysctl.proc_translated 2>/dev/null || echo 0
```

- `Mach-O 64-bit executable arm64` is native Apple Silicon; `x86_64` requires Rosetta on Apple Silicon.
- `Bad CPU type in executable` means an `x86_64` binary ran without Rosetta, or an `arm64` binary ran on Intel.
- If the terminal itself prints `proc_translated = 1`, uncheck **Open using Rosetta** in the terminal app's Get Info or Settings, then open a native shell.
- Test Rosetta without installing: `arch -x86_64 /usr/bin/true && echo "Rosetta works"`. Install only if needed: `softwareupdate --install-rosetta --agree-to-license`.

### Broken links, permission warnings, and duplicate trees

```sh
brew doctor
brew outdated
brew config
/opt/homebrew/bin/brew --prefix 2>/dev/null
/usr/local/bin/brew --prefix 2>/dev/null
```

- `You have unlinked kegs`: link the formula if it should be on `PATH`: `brew link <formula>`.
- `Broken symlinks`: usually a removed or upgraded tool; find the owner with `brew list --versions`, then `brew reinstall <formula>`.
- `is not in your PATH`: fix the shell profile, not Homebrew.
- Permission denied under a prefix: inspect `ls -ld /opt/homebrew /opt/homebrew/Cellar`; never `sudo chmod -R 777`. If another `brew` process is running (`pgrep -ifl brew`), wait rather than killing it mid-install.
- Both prefixes exist on Apple Silicon: Rosetta shells or Intel Homebrew under `/usr/local` may shadow native `/opt/homebrew`; choose one primary prefix.

## Solutions

### Safe default

Use native Homebrew and load its `shellenv` from `~/.zprofile` so login shells and GUI-launched tools inherit it. Add the matching line:

```sh
# Apple Silicon
eval "$(/opt/homebrew/bin/brew shellenv)"
# Intel
eval "$(/usr/local/bin/brew shellenv)"
```

Then open a new terminal and verify:

```sh
command -v brew; brew --prefix; brew doctor
```

Expected: `/opt/homebrew/bin/brew` on Apple Silicon or `/usr/local/bin/brew` on Intel; `brew doctor` reports ready to brew. Repair one formula without touching the tree:

```sh
brew reinstall <formula>
brew link <formula>
brew services restart <formula>
```

Expected: reinstall ends with `Summary`, link prints `Linking ...` or `Already linked`. For an Intel-only tool, keep native shells on `arm64` and run only that command under Rosetta:

```sh
softwareupdate --install-rosetta --agree-to-license
arch -x86_64 /path/to/intel-tool --version
```

Expected: the tool prints its version; native development commands remain `arm64`.

### Alternatives and trade-offs

- **Intel Homebrew under `/usr/local` on Apple Silicon**: only for Intel-only formulae. It duplicates packages, requires Rosetta, and is slower; never put `/usr/local/bin` ahead of `/opt/homebrew/bin` in normal shells.
- **Clean reinstall of one prefix**: export `brew leaves > ~/brew-leaves.txt` and `brew list --cask > ~/brew-casks.txt`, then remove only the confirmed prefix (**DANGER**: `rm -rf /opt/homebrew` destroys all formulae), reinstall Homebrew, and reinstall packages.
- **Version managers instead of Homebrew** for Node/Python/Java/Go when projects need multiple versions; see [zsh-path-and-runtimes.md](./zsh-path-and-runtimes.md).
- **Manual ownership repair**: only on a genuinely misowned Homebrew prefix. **DANGER**: recursive `chown` changes every file below the path; never run it on `/usr/local` without knowing what else lives there.
- **`brew link --overwrite <formula>`**: replaces conflicting symlinks. Run `brew link --dry-run <formula>` first; overwriting another tool's symlink breaks that tool.

## Verify the fix

```sh
zsh -lic 'command -v brew && brew --version && brew --prefix'
zsh -lic 'brew doctor'
brew list --versions | wc -l
file "$(command -v brew)"
```

Expected: `brew` resolves to the chosen prefix, version prints, `brew doctor` is clean, and `file` shows `arm64` on Apple Silicon or `x86_64` on Intel for a native install. For a repaired formula, `brew list --versions <formula>` shows one version and `<command> --version` works without `Bad CPU type`.

## Rollback and aftercare

- Keep `~/brew-leaves.txt` and `~/brew-casks.txt` before upgrades; reinstall missing packages from them.
- To revert a version, use a versioned formula (`<formula>@<version>`) with `brew unlink`/`brew link`; cleaned old bottles are not retained by Homebrew.
- Revert shell changes by removing the `brew shellenv` line from `~/.zprofile` and opening a new terminal.
- `brew cleanup -n` previews old versions/cache; `brew cleanup` removes them. **DANGER**: `brew cleanup --prune=all` deletes all downloaded cache and `brew autoremove` can remove dependencies you installed intentionally; review dry runs first.

## Common mistakes

- Running `sudo brew install` or `sudo brew link`: creates root-owned prefix files and later permission errors.
- Adding both `/opt/homebrew/bin` and `/usr/local/bin` without knowing which wins; Intel tools silently shadow native ones.
- Pasting a Rosetta `/usr/local/bin/brew shellenv` line into an Apple Silicon `~/.zprofile`.
- Deleting `/opt/homebrew` or `/usr/local/Homebrew` to fix one broken formula.
- `brew link --overwrite` on keg-only formulae such as `openssl@3`; it can shadow system or managed binaries.
- Disabling Gatekeeper for a cask from an untrusted tap instead of verifying it (see [permissions-privacy-gatekeeper.md](./permissions-privacy-gatekeeper.md)).

## Official documentation

- [Homebrew Installation](https://docs.brew.sh/Installation) — official installer, prefix selection, and shell environment setup.
- [Homebrew Troubleshooting](https://docs.brew.sh/Troubleshooting) — `brew doctor` warnings, broken links, and failed installs.
- [Apple: About the Rosetta translation environment](https://developer.apple.com/documentation/apple-silicon/about-the-rosetta-translation-environment) — when Rosetta is required and its limits.

## Related pages

- [zsh Startup, PATH, and Java/Node/Python/Go Runtimes](./zsh-path-and-runtimes.md)
- [Xcode Command Line Tools, xcode-select, and Build Failures](./xcode-clt-and-build-tools.md)
- [Permissions, Privacy (TCC), Gatekeeper, and Quarantine](./permissions-privacy-gatekeeper.md)
- [Disk, APFS, Uninstall Leftovers, and Performance Cleanup](./disk-apfs-uninstall-cleanup.md)
- [macOS Manual Index](./INDEX.md)
