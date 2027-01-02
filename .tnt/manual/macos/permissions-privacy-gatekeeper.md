---
title: "Permissions, Privacy (TCC), Gatekeeper, and Quarantine"
domain: macos
tags: [macos, permissions, privacy, tcc, full-disk-access, gatekeeper, quarantine, codesign, notarization, acl]
symptoms:
  - "Operation not permitted when reading ~/Documents, ~/Desktop, ~/Downloads, or ~/Library"
  - "Permission denied when running a script or opening a file"
  - "Terminal or editor asks for access to files and folders, or never appears in Privacy settings"
  - "\"App\" is damaged and can't be opened. You should move it to the Trash"
  - "App cannot be opened because the developer cannot be verified"
  - "codesign or spctl verification fails"
risk: high
---

# Permissions, Privacy (TCC), Gatekeeper, and Quarantine

## When to use

A file or command fails with `Permission denied` or `Operation not permitted`, a terminal or editor cannot read protected folders, or macOS refuses to open a downloaded app. This page separates normal Unix permissions and ACLs from macOS privacy controls (TCC), Gatekeeper, code signing, and the quarantine extended attribute. For app removal, see [disk-apfs-uninstall-cleanup.md](./disk-apfs-uninstall-cleanup.md).

## 30-second triage

1. Classify the error and inspect the file:
   ```sh
   ls -leO@ /path/to/file
   stat -f '%Sp %Su:%Sg %N' /path/to/file
   ```
   Expected: mode string (`-rw-r--r--`), owner/group, ACL lines after the mode, flags, and extended attributes. `Operation not permitted` with normal mode bits usually means TCC, SIP, or a locked flag; `Permission denied` usually means mode, owner, or ACL.
2. Check whether macOS privacy protection is involved:
   ```sh
   ls -ldeO ~/Desktop ~/Documents ~/Downloads 2>&1
   ls ~/Library/Mail >/dev/null 2>&1 && echo "protected read OK" || echo "blocked by TCC or missing path"
   ```
   Expected: on macOS 10.15+, terminals and editors without consent or Full Disk Access are blocked from `~/Desktop`, `~/Documents`, `~/Downloads`, and protected `~/Library` areas.
3. For app-open failures, check quarantine, signature, and Gatekeeper:
   ```sh
   xattr -l /Applications/App.app
   codesign --verify --deep --strict --verbose=2 /Applications/App.app
   spctl -a -vvv -t exec /Applications/App.app
   ```
   Expected for a valid notarized app: `com.apple.quarantine` absent or present from download; `codesign` reports `valid on disk`; `spctl` reports `accepted` with `source=Notarized Developer ID`. If any check fails, follow the matching branch below.

## Stop the bleeding

Do not "fix" permissions by opening everything up or disabling system security. Record current state first:

```sh
stat -f '%Sp %Su:%Sg %N' /path/to/file | tee /tmp/perm-before.txt
ls -leO@ /path/to/file | tee -a /tmp/perm-before.txt
ls -leO@ /Applications/App.app | tee /tmp/app-perm-before.txt
```

**DANGER**: Never run `sudo chmod -R 777 /`, `sudo chmod -R 777 ~`, or `sudo chown -R "$USER" /`; they break system and app security, can make SSH and apps refuse to run, and are slow to reverse. Never edit `/var/db/TCC.db` or `~/Library/Application Support/com.apple.TCC/TCC.db`, and never disable SIP to fix an app permission error. **DANGER**: `sudo spctl --master-disable` disables Gatekeeper assessment machine-wide; it is not a repair, hides the real signature problem, and weakens protection for every app.

If a script or build is blocked mid-run, stop the process and copy the exact error text before retrying. If a file is locked with a flag, inspect flags with `ls -lO` before trying to unlock it.

## Root cause and investigation

### Unix mode, ownership, ACL, and flags

```sh
ls -leO@ /path/to/file
stat -f '%Sp %Su:%Sg %N' /path/to/file
id
```

- Mode bits: owner/group/other `rwx`. A script needs `x` (`chmod +x script.sh`); a private key or config should be `600`; a directory needs `x` to traverse.
- Ownership: files created under `sudo` become `root:wheel`. This commonly breaks `~/.npm`, `~/.cache`, `.git`, or project build directories. Fix only the affected user-owned directory, never a system path.
- ACLs: lines like `0: user:alice allow read` after the mode are ACL entries. `ls -le` shows them; `chmod -N file` removes all ACLs on that file (**DANGER**: removes intentional grants; inspect first).
- Flags (`-O`): `uchg` means the file is locked by its owner (`chflags nouchg file` unlocks it), `schg` is a system immutable flag requiring root and may be protected by SIP, and `restricted` is enforced by macOS. `ls -lO` displays these flags.

To confirm whether Unix permissions are the cause, test as the current user without modifying the file:

```sh
test -r /path/to/file && echo readable || echo "not readable by $USER"
test -w /path/to/file && echo writable || echo "not writable by $USER"
```

### TCC / Privacy & Security permissions

macOS TCC gates access to Desktop, Documents, Downloads, removable volumes, Photos, Contacts, Calendars, Camera, Microphone, Screen Recording, Accessibility, Automation, and Full Disk Access. Permission is granted to the *responsible process*: when you run a script from Terminal, Terminal's permission (or its absence) is checked, not the script's.

Inspect the prompts and grants:

```sh
ls -ldeO ~/Desktop ~/Documents ~/Downloads
ls ~/Library/Mail >/dev/null 2>&1 && echo "Mail readable" || echo "Mail blocked"
tccutil reset Camera com.example.app 2>&1
```

- `Operation not permitted` when listing `~/Library/Mail`, `~/Library/Safari`, Time Machine backups, or other protected locations means Full Disk Access is not granted to the calling app.
- A terminal or editor missing from System Settings → Privacy & Security → **Files and Folders** or **Full Disk Access** may have been denied earlier, or the binary was replaced by an update and needs to be re-added.
- `tccutil reset` resets grants/prompts for the named service and bundle ID; `tccutil reset All` resets all app privacy decisions and is disruptive. Use it only when a prompt is stuck or you intentionally want apps to ask again.
- Apps must usually be quit and reopened after changing privacy permissions. If a permission toggle stays off or the app does not appear, restart the app; if still missing, remove and re-add it in System Settings.

### Gatekeeper, quarantine, and signatures

```sh
xattr -l /Applications/App.app
xattr -p com.apple.quarantine /Applications/App.app 2>/dev/null
mdls -name kMDItemWhereFroms /Applications/App.app 2>/dev/null
spctl --status
codesign -dv --verbose=4 /Applications/App.app 2>&1
codesign --verify --deep --strict --verbose=2 /Applications/App.app 2>&1
spctl -a -vvv -t exec /Applications/App.app 2>&1
```

- `com.apple.quarantine` is set by browsers and some download tools. Its value is metadata (flags;timestamp;agent;UUID), not a virus scanner. An app downloaded from the internet carries it and Gatekeeper checks signature/notarization on first launch.
- `spctl --status` expected: `assessments enabled`. `spctl -a -vvv -t exec` expected for a valid notarized app: `accepted`, `source=Notarized Developer ID`, and an `origin=` line.
- `codesign --verify --deep --strict --verbose=2` expected: `valid on disk` and `satisfies its Designated Requirement`. `code object is not signed at all` or `invalid signature` means the app was modified, corrupted, or unsigned; removing quarantine does not repair an invalid signature.
- `App is damaged and can't be opened` is the generic Gatekeeper message for a failed assessment, including quarantine mismatch or broken signature. Verify the download source and checksum first; for a trusted app blocked only by quarantine, removing the attribute is a deliberate choice.

### Full Disk Access and SIP

```sh
csrutil status
```

Expected: `System Integrity Protection status: enabled.` If SIP is disabled, re-enable it in Recovery (`csrutil enable`) unless you have a specific, documented reason; SIP protects system files and TCC databases. Full Disk Access is a user-granted TCC permission and is the correct fix for terminals and backup/developer tools that need protected folders, not disabling SIP.

## Solutions

### Safe default

Use the narrowest permission that solves the problem:

1. **Script not executable**: `chmod +x ./script.sh`, then run `./script.sh`. Expected: script executes; `ls -l` shows `-rwxr-xr-x` (or your chosen mode).
2. **File owned by root by mistake** inside your home or project directory: inspect first, then change ownership only on that path:
   ```sh
   ls -ld /path/to/dir
   # DANGER: recursive chown changes every file below the path; confirm the path is user-owned project data.
   sudo chown -R "$USER":staff /path/to/dir
   ```
   Expected: `stat -f '%Su:%Sg' /path/to/dir` shows your username and `staff`; you can edit files without `sudo`. On Apple Silicon and Intel macOS, the primary user group is `staff` (check `id -gn`).
3. **Terminal or editor blocked by TCC**: open System Settings → Privacy & Security → **Full Disk Access**, click **+**, add the exact app you launch (for example Terminal or your editor app), toggle it on, quit the app completely, and reopen it. Then test:
   ```sh
   ls ~/Library/Mail >/dev/null && echo "protected read OK"
   ```
   Expected: `protected read OK`. For access only to Documents/Desktop/Downloads, grant **Files and Folders** entries instead of Full Disk Access when the app offers them.
4. **Trusted app blocked by quarantine**: confirm the vendor and checksum, then remove only the quarantine attribute from that app bundle (no `sudo` needed if you own it):
   ```sh
   xattr -p com.apple.quarantine /Applications/App.app 2>/dev/null
   xattr -dr com.apple.quarantine /Applications/App.app
   open /Applications/App.app
   ```
   Expected: `xattr -l /Applications/App.app` no longer lists `com.apple.quarantine`, and the app opens. **DANGER**: only remove quarantine from an app you trust and verified; never run `xattr -cr` on arbitrary apps (it clears all extended attributes, not just quarantine).
5. **Unidentified developer with a valid signature**: use Finder right-click → **Open**, or try to open once and approve under System Settings → Privacy & Security → **Open Anyway**. Expected: macOS records the exception for that app; prefer a vendor-signed/notarized build when available.

### Alternatives and trade-offs

- **Remove quarantine recursively with `xattr -dr com.apple.quarantine /Applications/App.app`**: common for trusted internal builds. It bypasses the first-launch Gatekeeper check for that bundle; re-downloading or updating the app restores quarantine.
- **Ad-hoc sign a locally built app**: `codesign --force --deep --sign - /Applications/MyApp.app` is for local development builds only. **DANGER**: `--deep` signing is discouraged for distribution; ad-hoc signatures do not satisfy Gatekeeper notarization requirements and must be re-applied after every build.
- **Grant Full Disk Access to the terminal**: fixes all scripts run from that terminal, including tools that legitimately need protected folders. Trade-off: every process launched by that terminal inherits broad access; prefer per-app Files and Folders grants or run untrusted tools in a separate terminal without FDA.
- **Reset TCC for one app**: `tccutil reset All com.example.app` then relaunch the app to get fresh prompts. Trade-off: the app loses all previously granted permissions (camera, microphone, files, accessibility) and may need reconfiguration.
- **Use `ditto` instead of `cp -R` when copying app bundles**: `ditto /path/Source.app /Applications/Source.app` preserves metadata and signatures better than plain recursive copy. Trade-off: copied apps may still carry quarantine from the source.
- **Ask the vendor for a signed/notarized build**: the only durable fix for `developer cannot be verified` and broken signatures. Do not rely on disabling Gatekeeper machine-wide.

## Verify the fix

```sh
stat -f '%Sp %Su:%Sg %N' /path/to/file
ls -leO@ /path/to/file
./script.sh
ls ~/Library/Mail >/dev/null 2>&1 && echo "TCC protected read OK"
codesign --verify --deep --strict --verbose=2 /Applications/App.app
spctl -a -vvv -t exec /Applications/App.app
xattr -p com.apple.quarantine /Applications/App.app 2>/dev/null || echo "no quarantine"
spctl --status
```

Expected: file permissions match your intent; the script runs; protected reads succeed only after the correct TCC grant; `codesign` reports `valid on disk`; `spctl` reports `accepted`; no quarantine remains for a manually trusted app; `spctl --status` still says `assessments enabled`. If `spctl` still rejects a trusted app, do not disable Gatekeeper—verify the signature and notarization or contact the vendor.

## Rollback and aftercare

- Restore file modes from `/tmp/perm-before.txt` (`chmod <mode> /path/to/file`, `chown <user>:<group> /path/to/file`). If you added an ACL, remove it with `chmod -a "user:NAME allow read" /path/to/file` or inspect with `ls -le`.
- Re-lock a file that was originally immutable with `chflags uchg /path/to/file` (only if it was locked before).
- Remove Full Disk Access or Files and Folders entries in System Settings → Privacy & Security by selecting the app and clicking **−**, then relaunch the app.
- Re-apply quarantine to an untrusted download by downloading it again; do not try to hand-craft the attribute.
- Re-enable any TCC permission you reset by launching the app and triggering the feature, then approving the prompt.
- If an app's signature is broken after an update, reinstall from the verified source rather than re-signing a vendor app in place.

## Common mistakes

- `sudo chmod -R 777` or `sudo chown -R` on home/system paths; it creates a security hole and breaks apps that expect strict permissions.
- Running `sudo xattr -cr /Applications/App.app` to fix "damaged"; it clears every extended attribute and does not repair an invalid code signature.
- Disabling Gatekeeper (`spctl --master-disable`) or SIP to open one app; both weaken the whole machine and hide the root cause.
- Editing TCC databases directly or killing `tccd`; permissions are protected by SIP and changes do not survive or can corrupt privacy state.
- Granting Full Disk Access to every editor and terminal, then running untrusted build scripts with that broad access.
- Fixing `Permission denied` on `~/.npm` or `~/.cache` with `sudo` commands instead of correcting ownership of the specific directory.
- Forgetting to restart the app after changing Privacy & Security toggles; the new grant may not take effect until relaunch.
- Copying an app with `cp -R` and losing bundle metadata or signature validity.

## Official documentation

- [Apple: Control access to files and folders on Mac](https://support.apple.com/guide/mac-help/control-access-to-files-and-folders-on-mac-mchld5a35146/mac) — Files and Folders, Full Disk Access, and privacy permission controls in System Settings.
- [Apple: Open a Mac app from an unidentified developer](https://support.apple.com/guide/mac-help/open-a-mac-app-from-an-unidentified-developer-mh40616/mac) — official Finder and System Settings workflow for opening apps blocked by Gatekeeper.
- [Apple: Notarizing macOS software before distribution](https://developer.apple.com/documentation/security/notarizing-macos-software-before-distribution) — code signing, notarization, and Gatekeeper assessment requirements for developers.

## Related pages

- [Homebrew and Apple Silicon vs Rosetta](./homebrew-and-architecture.md)
- [Xcode Command Line Tools, xcode-select, and Build Failures](./xcode-clt-and-build-tools.md)
- [Disk, APFS, Uninstall Leftovers, and Performance Cleanup](./disk-apfs-uninstall-cleanup.md)
- [macOS Manual Index](./INDEX.md)
