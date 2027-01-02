---
title: 'VS Code: Extensions, Remote SSH/Containers/WSL, Tasks, and Debugging'
domain: ide
tags:
- vscode
- extensions
- remote-ssh
- devcontainers
- wsl
- debugging
- tasks
symptoms:
- VS Code extension cannot connect to Remote SSH or install on remote host
- interpreter/runtime not found in VS Code terminal or debugger
- debug configuration fails or tasks do not run
- remote container/WSL file watcher or extension issues
risk: medium
---

# VS Code: Extensions, Remote SSH/Containers/WSL, Tasks, and Debugging

## When to use

Use this page when VS Code extensions, Remote Development (SSH, Containers, WSL), tasks, debugging or interpreter selection misbehave. Local UI and remote workspace settings are separate; check which side is failing.

## 30-second triage

1. Check the Remote indicator and `Remote-SSH: Show Log` / Dev Containers log; inspect the Output panel channel for the extension.
2. Run the failing command in the integrated terminal (`which python`, `node -v`, `java -version`) and compare with the selected interpreter.
3. Open `.vscode/settings.json`, `launch.json` and `tasks.json` for workspace-specific overrides.

## Stop the bleeding

- Do not delete `~/.vscode-server` or container volumes before checking logs; back up remote workspace configs.
- Do not install untrusted extensions or disable workspace trust for unknown repositories.
- Do not expose remote debugging ports publicly; use SSH tunnels or local-only bindings.

## Root cause and investigation

### Extension installed locally vs remotely

Remote extensions run on the remote host/container/WSL; install them in the remote context (Extensions view shows Local/Remote sections).

### Remote server download blocked

Remote-SSH needs to download VS Code Server on the remote; proxy/TLS or architecture mismatch causes failures. Check Remote-SSH log and `~/.vscode-server` permissions.

### Wrong interpreter/runtime

Python/Node/Java extensions may pick a different interpreter; use `Python: Select Interpreter` or workspace `settings.json` and verify terminal PATH.

### Debug config missing program/args

`launch.json` needs correct `type`, `request`, `program`, `cwd`, `env`; use `Debug: Open Link`/auto-generated configs for verification.

### Remote file watcher limits

Linux inotify limits or container mount performance cause watcher warnings; exclude large dirs and raise limits if appropriate.

## Solutions

### Safe default

- For Remote-SSH: verify `ssh user@host` works, install `Remote - SSH`, connect via Command Palette, and inspect `Remote-SSH: Show Log` if server install fails.
- Install remote extensions from the Extensions view while connected to the remote; check the Remote section.
- Create `.vscode/launch.json` with explicit `type`, `request`, `program`, `cwd` and `env`; verify via Run and Debug.
- Select interpreter/runtime: `Python: Select Interpreter`, `Java: Configure Java Runtime`, or workspace settings; ensure the path exists on the remote.
- Exclude large generated directories in `files.watcherExclude` and `search.exclude` for remote/WSL workspaces.
### Alternatives and trade-offs

- Use Dev Containers for reproducible toolchains; keep `.devcontainer/devcontainer.json` in version control.
- Use `code --remote ssh-remote+host /path` or CLI `code` with Remote flags for repeatable connections.
- For lightweight editing, use VS Code tunnels (`code tunnel`) instead of exposing SSH; authenticate carefully.

## Verify the fix

- Remote indicator shows the expected host/container/WSL and terminal commands use the remote runtime.
- Selected interpreter/runtime matches `which`/`--version` in the integrated terminal.
- Debug configuration starts and hits breakpoints; tasks run from `Terminal > Run Task`.

## Rollback and aftercare

- Restore `.vscode/` files from VCS/backup and reconnect.
- Uninstall/disable the problematic extension and reload the window.
- Remove only the broken remote server directory after confirming no unsaved state; reconnect to reinstall.

## Common mistakes

- Installing a runtime extension locally when debugging on a remote host/container.
- Assuming workspace settings from local apply on the remote side.
- Disabling workspace trust or installing arbitrary extensions from a repo.
- Exposing debug ports on all interfaces.

## Official documentation

- [VS Code documentation](https://code.visualstudio.com/docs) — extensions, debugging, tasks and settings.
- [VS Code Remote Development](https://code.visualstudio.com/docs/remote/remote-overview) — Remote SSH, containers and WSL.
- [VS Code Remote SSH](https://code.visualstudio.com/docs/remote/ssh) — SSH connection and server troubleshooting.
- [VS Code debugging](https://code.visualstudio.com/docs/debugtest/debugging) — launch.json and debugger configuration.

## Related pages

- [IDE common errors](./ide-common-errors-performance.md)
- [SSH manual](../ssh/INDEX.md)
- [Dev environment manual](../dev/INDEX.md)
