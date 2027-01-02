---
title: 'IntelliJ IDEA: Plugins, Licensing, Offline Use, Proxy, and Settings Sync'
domain: ide
tags:
- intellij
- idea
- plugins
- license
- offline
- proxy
- settings-sync
symptoms:
- plugin marketplace does not load or plugin is incompatible
- IDEA license activation fails or offline activation needed
- corporate proxy/TLS blocks plugin downloads or updates
- settings sync or backup/restore issues
risk: low
---

# IntelliJ IDEA: Plugins, Licensing, Offline Use, Proxy, and Settings Sync

## When to use

Use this page when IntelliJ plugin installation, license activation, proxy/TLS access, offline environments or settings sync fail. Verify IDEA version before installing plugins.

## 30-second triage

1. Check IDEA version: `Help > About`; plugin compatibility is tied to build number.
2. Open `Settings > Appearance & Behavior > System Settings > HTTP Proxy` and `Help > Show Log` for network/TLS errors.
3. Check license status: `Help > Register` / `Help > Manage Licenses`.

## Stop the bleeding

- Do not download plugins from unofficial sites or disable TLS verification globally.
- Do not paste license keys/tokens into chat or commit them.
- Back up IDE settings before migrating or syncing.

## Root cause and investigation

### Plugin incompatible with IDE build

Plugin marketplace lists compatibility; install a version matching your IDEA build or upgrade IDEA.

### Proxy/TLS trust failure

Corporate proxy or TLS interception requires proxy config and trusted CA in the IDE/JDK truststore.

### Offline environment

No internet means marketplace unavailable; download plugin ZIP from JetBrains Marketplace on a connected machine and install from disk.

### License activation limits

Offline activation requires a license voucher/activation code from the vendor portal; account login needs browser/device flow.

### Settings sync conflicts

Sync merges settings; conflicting plugins or newer IDE versions can overwrite preferences. Export settings before changes.

## Solutions

### Safe default

- Install plugins via `Settings > Plugins > Marketplace` or `Install Plugin from Disk...` for verified ZIP files.
- Configure proxy: `Settings > Appearance & Behavior > System Settings > HTTP Proxy`, test connection; import corporate CA into the JDK/IDE truststore if needed.
- Offline license: obtain offline activation code from the JetBrains account/license portal and enter it in `Help > Register`; never share the code.
- Back up settings: `File > Manage IDE Settings > Export Settings...`; restore with `Import Settings...`.
- For plugin troubleshooting, disable all third-party plugins, restart, then re-enable one at a time.
### Alternatives and trade-offs

- Use `Help > Check for Updates` or Toolbox App to keep IDEA updated; verify plugin compatibility before upgrading.
- Team settings can be shared via Settings Sync or versioned config export; avoid syncing machine-specific paths.
- In locked-down environments, maintain an internal plugin repository or approved ZIP bundle.

## Verify the fix

- Plugin appears enabled and IDE starts without plugin errors in `idea.log`.
- License shows active and the IDE remains activated after restart.
- Proxy test succeeds; marketplace/updates load or offline install completes.

## Rollback and aftercare

- Disable/uninstall the problematic plugin and restart.
- Restore exported settings or previous license state.
- Revert proxy/truststore changes if other tools break.

## Common mistakes

- Installing random plugin ZIPs from untrusted sources.
- Disabling TLS verification to work around corporate certificates.
- Sharing license keys or account tokens in tickets/screenshots.
- Upgrading IDEA without checking plugin compatibility.

## Official documentation

- [IntelliJ IDEA plugins](https://www.jetbrains.com/help/idea/managing-plugins.html) — installing, updating and disabling plugins.
- [JetBrains licensing](https://www.jetbrains.com/help/idea/licensing.html) — activation, accounts and offline codes.
- [IntelliJ IDEA proxy settings](https://www.jetbrains.com/help/idea/settings-http-proxy.html) — HTTP proxy and connection diagnostics.

## Related pages

- [IDEA performance](./intellij-indexes-caches-performance.md)
- [Proxy and TLS trust](../dev/proxy-and-tls-trust.md)
- [Install/uninstall manual](../install-uninstall/INDEX.md)
