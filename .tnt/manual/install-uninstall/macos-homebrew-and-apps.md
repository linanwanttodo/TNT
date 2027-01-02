---
title: "macOS: Homebrew, App Bundles, Launch Agents, and Clean Removal"
domain: install-uninstall
tags: [macos, homebrew, brew, cask, app-bundle, launchd, pkgutil, gatekeeper, uninstall]
symptoms:
  - "brew install, brew link, or brew upgrade fails with permission or symlink errors"
  - "brew doctor reports missing dependencies, unlinked kegs, or broken symlinks"
  - "an app was dragged to the Trash but its background agent, login item, or helper still runs"
  - "remove a .pkg-installed app completely, including receipts and LaunchDaemons"
  - "app cannot be opened because the developer cannot be verified or it is damaged"
risk: medium
---

# macOS: Homebrew, App Bundles, Launch Agents, and Clean Removal

## When to use

You are installing, repairing, or removing software on macOS: Homebrew formulae and casks, drag-and-drop `.app` bundles, `.pkg` installers, App Store apps, background agents, and leftover files under `~/Library` and `/Library`. The page helps you uninstall an app fully without breaking Homebrew, Gatekeeper, or another app that shares its files.

## 30-second triage

1. Check architecture, Homebrew prefix, and Homebrew health:
   ```sh
   uname -m; sw_vers
   command -v brew && brew --prefix && brew --version
   brew doctor
   ```
   Apple Silicon normally uses `/opt/homebrew`; Intel uses `/usr/local`. "Your system is ready to brew." means Homebrew is healthy; any `Warning:` lines point to the section below that matches them.
2. Find every trace of the app before removing it:
   ```sh
   ls -d /Applications/<App>.app ~/Applications/<App>.app 2>/dev/null
   mdfind "kMDItemKind == 'Application' && kMDItemDisplayName == '*<App>*'"
   launchctl list | rg -i '<app|vendor>'
   brew list --cask 2>/dev/null | rg -i '<app>'
   pkgutil --pkgs | rg -i '<app|vendor>'
   ```
3. Decide the branch:
   - Homebrew formula or cask problem: follow **Solutions → Safe default**.
   - App installed by `.pkg` or drag-and-drop with no Homebrew entry: use the app-removal steps and `pkgutil` checks below.
   - Broken install, missing library, or permission error: go to [Broken Installs and Repair](./broken-installs-and-repair.md).
   - Freeing disk space or clearing caches: go to [Leftover Config, Caches, and Disk Space](./leftovers-disk-space-and-cleanup.md).

## Stop the bleeding

Quit the app and stop its background services before deleting anything. Deleting files under a running app or helper leaves processes writing back and can corrupt preferences or data.

```sh
osascript -e 'tell application "<App>" to quit' 2>/dev/null
pgrep -ifl '<App|vendor>' || echo "no matching processes"
```

Back up the Homebrew inventory and the app's configuration before uninstalling:

```sh
mkdir -p ~/uninstall-backup
brew bundle dump --file=~/uninstall-backup/Brewfile --force
cp -R ~/Library/Preferences/<bundle-id>.plist ~/uninstall-backup/ 2>/dev/null
```

**DANGER:** Never delete `/System`, `/usr` (except Homebrew-managed paths you understand), `/Library/Apple`, or disable System Integrity Protection (`csrutil disable`) to remove an app. Do not `sudo rm -rf` an app bundle or Library folder until you have confirmed the bundle ID and that no other app uses it. `brew uninstall --zap` and deleting `~/Library/Containers/<bundle-id>` remove user data and settings irreversibly.

## Root cause and investigation

### Homebrew prefixes, Intel vs Apple Silicon, and Rosetta

Homebrew installs into `/opt/homebrew` on Apple Silicon and `/usr/local` on Intel. On Apple Silicon, an Intel Homebrew can also exist under `/usr/local` when a terminal runs under Rosetta. Symptoms of mixing them: `brew` installs a package but `command -v` finds nothing, or two `brew` binaries report different prefixes.

```sh
which -a brew
brew --prefix
arch; arch -x86_64 /usr/local/bin/brew --prefix 2>/dev/null
ls -ld /opt/homebrew /usr/local/Homebrew 2>/dev/null
```

Use one Homebrew installation. If you want the native one, put its `shellenv` line in `~/.zprofile` and remove the other prefix's line:

```sh
echo 'eval "$(/opt/homebrew/bin/brew shellenv)"' >> ~/.zprofile
eval "$(/opt/homebrew/bin/brew shellenv)"
```

### Homebrew failure patterns

- `Warning: You have unlinked kegs in your Cellar` or `Could not symlink ...`: link the formula again with `brew link <formula>`; use `brew link --overwrite <formula>` only when the conflicting files belong to an old install of the same tool.
- `Warning: Some installed formulae are missing dependencies`: run `brew missing`, then `brew install <missing>` or `brew reinstall <formula>`.
- `Error: Permission denied` under `/opt/homebrew` or `/usr/local`: check ownership with `ls -ld "$(brew --prefix)" "$(brew --prefix)/Cellar"`. Homebrew's prefix should belong to your user. Fix only Homebrew-owned directories:
  ```sh
  ls -ld "$(brew --prefix)" "$(brew --prefix)/Cellar" "$(brew --prefix)/bin"
  sudo chown -R "$(whoami)" "$(brew --prefix)/Cellar" "$(brew --prefix)/Homebrew" "$(brew --prefix)/bin" \
    "$(brew --prefix)/etc" "$(brew --prefix)/include" "$(brew --prefix)/lib" "$(brew --prefix)/share" \
    "$(brew --prefix)/var/homebrew" 2>/dev/null
  ```
  Never `chmod -R 777` the prefix or `chown -R` all of `/usr/local` if other software lives there.
- Broken or stale Homebrew repositories: `brew update-reset` restores the Homebrew taps to a clean state; then run `brew update`.
- Xcode Command Line Tools missing or pointing at a deleted path: `xcode-select -p` should print a valid path; reinstall with `xcode-select --install` or reset with `sudo xcode-select -s /Library/Developer/CommandLineTools`.
- Quarantine blocks a downloaded app with "cannot be opened because the developer cannot be verified" or "is damaged": verify the source first, then inspect and remove only the quarantine attribute for that app: `xattr -l /Applications/<App>.app` and `xattr -dr com.apple.quarantine /Applications/<App>.app`. Removing quarantine skips a security check; never do it for software you have not verified.

### What a complete macOS uninstall includes

A macOS app can leave files in five places. Check each one before declaring the uninstall done:

1. The bundle: `/Applications/<App>.app` or `~/Applications/<App>.app`.
2. Background services: `~/Library/LaunchAgents`, `/Library/LaunchAgents`, `/Library/LaunchDaemons`, and privileged helpers in `/Library/PrivilegedHelperTools`.
3. Installer receipts: `pkgutil --pkgs` entries, usually `com.vendor.app` or `com.vendor.app.pkg`.
4. User data and settings: `~/Library/Application Support`, `~/Library/Caches`, `~/Library/Preferences`, `~/Library/Containers`, `~/Library/Group Containers`, `~/Library/Saved Application State`, `~/Library/Logs`, `~/Library/HTTPStorages`, `~/Library/WebKit`.
5. System-wide data: `/Library/Application Support`, `/Library/Caches`, `/Library/Preferences`, `/Library/Logs`.

Find the bundle identifier first; most Library paths use it instead of the app name:

```sh
defaults read /Applications/<App>.app/Contents/Info CFBundleIdentifier
# or: mdls -name kMDItemCFBundleIdentifier /Applications/<App>.app
```

### Packages installed by `.pkg`

`pkgutil` tracks receipts, not files. A receipt tells you which package ID was installed and which files it wrote, but `pkgutil --forget` only deletes the receipt: it never deletes the files.

```sh
pkgutil --pkgs | rg -i '<vendor|app>'
pkgutil --pkg-info com.vendor.<app>
pkgutil --files com.vendor.<app> | head -40
sudo pkgutil --forget com.vendor.<app>
```

If the vendor ships an uninstaller (often inside `/Applications/<App>.app/Contents/Resources` or a separate `Uninstall <App>.app`), use it first; it knows about privileged helpers and system extensions that a manual removal misses.

### Launch agents, daemons, and login items

```sh
launchctl list | rg -i '<app|vendor>'
ls -la ~/Library/LaunchAgents /Library/LaunchAgents /Library/LaunchDaemons 2>/dev/null | rg -i '<app|vendor>'
```

To stop and unregister a user agent, boot it out before deleting its plist:

```sh
launchctl bootout "gui/$(id -u)" ~/Library/LaunchAgents/com.vendor.<app>.plist
rm -i ~/Library/LaunchAgents/com.vendor.<app>.plist
```

For a system daemon, use `sudo launchctl bootout system /Library/LaunchDaemons/com.vendor.<app>.plist` and then remove the plist. Remove login items in System Settings → General → Login Items. System extensions and network filters appear in System Settings → General → Login Items & Extensions and should be removed there first.

## Solutions

### Safe default

**Homebrew formula or cask**

1. Check what depends on the formula before removing it:
   ```sh
   brew uses --installed <formula>
   brew leaves | rg '^<formula>$'      # top-level formula (not a dependency)
   ```
   If other installed formulae use it, uninstall those first or keep it.
2. Uninstall the package and its now-unused dependencies:
   ```sh
   brew uninstall <formula>
   brew uninstall --cask <cask>
   brew autoremove
   brew cleanup -n          # preview; then run without -n to remove old downloads and versions
   brew cleanup
   ```
   For a cask, `brew uninstall --cask --zap <cask>` also removes files listed in the cask's `zap` stanza (preferences, caches, application support). Inspect that stanza with `brew cat --cask <cask>` first; `--zap` is irreversible for user data.
3. Stop and clean Homebrew services:
   ```sh
   brew services list
   brew services stop <formula>
   brew services cleanup
   ```
4. Verify: `brew list --versions <formula>` prints nothing, `command -v <tool>` is empty, and `brew doctor` still says the system is ready to brew.

**Drag-and-drop app bundle**

1. Quit the app and stop any launch agents (commands above). Record the bundle ID now, while the app still exists:
   ```sh
   bid="$(defaults read /Applications/<App>.app/Contents/Info CFBundleIdentifier 2>/dev/null)"
   echo "$bid"
   ```
2. Move the bundle to the Trash from Finder (recommended) or remove it explicitly:
   ```sh
   ls -ld /Applications/<App>.app
   rm -rf /Applications/<App>.app     # DANGER: confirm the exact path first
   ```
   For App Store apps, remove them from Launchpad or Finder; do not attempt to delete protected system apps.
3. Remove the app's user data using the bundle ID from step 1. Preview each path before deleting; back up anything you may want later:
   ```sh
   ls -d ~/Library/Application\ Support/*<App>* ~/Library/Caches/"$bid"* ~/Library/Preferences/"$bid"* \
     ~/Library/Containers/"$bid"* ~/Library/Group\ Containers/*<TeamID>* ~/Library/Saved\ Application\ State/"$bid"* \
     ~/Library/Logs/*<App>* 2>/dev/null
   ```
   Delete only the paths that belong to this app. Use `mv` to a staging folder if you are unsure:
   ```sh
   mkdir -p ~/uninstall-staging
   mv ~/Library/Caches/"$bid" ~/uninstall-staging/ 2>/dev/null
   ```
4. Remove the receipt if you want the installer to treat the app as never installed: `sudo pkgutil --forget com.vendor.<app>` (files are not deleted).
5. Verify with `launchctl list | rg -i '<app>'`, `pgrep -ifl '<app>'`, and `ls /Applications | rg -i '<app>'`; all should be empty.

### Alternatives and trade-offs

- **Vendor uninstaller vs manual removal**: vendor uninstallers handle helpers, kernel/system extensions, and receipts correctly. Manual removal is a fallback when the vendor has none; it is easy to miss a daemon or leave receipts behind.
- **`brew uninstall --zap` vs manual Library cleanup**: `--zap` is faster and complete for casks, but it deletes preferences and caches without listing them first. Manual cleanup lets you keep license files, presets, or project data.
- **Keep settings for a reinstall**: instead of deleting `~/Library/Application Support/<App>` and `~/Library/Preferences/<bundle-id>.plist`, move them to `~/uninstall-staging/`. Restoring them after reinstalling brings back your configuration.
- **Homebrew cask vs direct download**: casks give one-command upgrades and uninstalls; direct downloads often self-update and may install privileged helpers that `brew` does not track.
- **`brew bundle cleanup`**: compares installed packages against a Brewfile and, with `--force`, uninstalls everything not listed. That is destructive if the Brewfile is incomplete; run without `--force` first to see the list.

## Verify the fix

```sh
brew list --versions <formula>            # empty
brew list --cask | rg -i '<cask>'         # empty
command -v <tool>                         # empty
launchctl list | rg -i '<app|vendor>'     # empty
pgrep -ifl '<app|vendor>'                 # no processes
pkgutil --pkgs | rg -i '<vendor>'         # empty if you forgot the receipt
ls /Applications ~/Applications 2>/dev/null | rg -i '<app>'   # empty
brew doctor                               # "Your system is ready to brew."
```

For a reinstall check, `brew reinstall <formula>` should finish without permission errors and `<tool> --version` should print the expected version.

## Rollback and aftercare

- Reinstall Homebrew packages from the backup: `brew bundle install --file=~/uninstall-backup/Brewfile`.
- Restore app data moved to staging: `mv ~/uninstall-staging/<item> ~/Library/...`. If you deleted preferences, most apps recreate defaults on next launch.
- Re-add a launch agent by moving its plist back and running `launchctl bootstrap "gui/$(id -u)" ~/Library/LaunchAgents/<label>.plist` (system daemons: `sudo launchctl bootstrap system /Library/LaunchDaemons/<label>.plist`). Empty the Trash only after you are confident, then clear Homebrew's cache with `brew cleanup --prune=all` and review `~/Library/Caches` with `du -xh -d 1 ~/Library/Caches | sort -h | tail`.
- If you removed a `.pkg` receipt but kept files, reinstall the vendor package so future installers and updates see a consistent state.

## Common mistakes

- Running `sudo brew ...`. Homebrew refuses to run as root, and `sudo` creates root-owned files that break later installs.
- Deleting `/opt/homebrew` or `/usr/local` wholesale to "clean up" Homebrew; this removes every formula and breaks other tools installed there.
- Dragging an app to the Trash while its LaunchAgent or login item is still registered; the service keeps launching or shows errors in Console.
- Removing `com.apple.quarantine` from unknown apps or disabling Gatekeeper globally to make an app open.
- Forgetting the Rosetta Homebrew under `/usr/local` on Apple Silicon, then reinstalling the same tool twice from two prefixes.

## Official documentation

- [Homebrew FAQ](https://docs.brew.sh/FAQ) — prefixes, permissions, `brew` vs `sudo`, and common Homebrew questions.
- [Homebrew Troubleshooting](https://docs.brew.sh/Troubleshooting) — `brew doctor` warnings, broken links, missing dependencies, and Xcode CLT fixes.
- [Apple Support: Uninstall apps on Mac](https://support.apple.com/guide/mac-help/uninstall-apps-mh35835/mac) — removing App Store and other apps, and why some system apps cannot be removed.

## Related pages

- [Linux Package Managers: Install, Repair, and Remove](./linux-package-managers.md)
- [Broken Installs and Repair](./broken-installs-and-repair.md)
- [Leftover Config, Caches, and Disk Space](./leftovers-disk-space-and-cleanup.md)
- [Safe Uninstall Checklists: Services, Containers, Packages](./uninstall-checklists-and-services.md)
