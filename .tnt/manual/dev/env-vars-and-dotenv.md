---
title: Environment Variables and .env Files
domain: dev
tags: [environment-variables, dotenv, export, shell, secrets, precedence, direnv, systemd, ci]
symptoms:
  - "variable set in .env is undefined inside the app, script, or container"
  - "export FOO=bar works in one terminal but the IDE, cron job, or CI step does not see it"
  - "value has a trailing carriage return or quotes and breaks URLs, tokens, or auth"
  - "stale variable from an old shell or parent process overrides the new .env value"
  - "secret committed in .env or exposed through a client-side VITE_ / NEXT_PUBLIC_ variable"
risk: medium
---

# Environment Variables and .env Files

## When to use

A program reads the wrong value, ignores a `.env` file, or behaves differently across your terminal, IDE, tests, containers, and CI. This page shows how environment variables are inherited, how `.env` loaders resolve precedence, how to inspect what a running process actually sees, and how to keep secrets out of commits and client bundles.

## 30-second triage

1. Check whether the variable exists in the current shell and whether it is exported:
   ```sh
   echo "shell value: ${MY_VAR:-<unset>}"
   export -p | grep -E ' (MY_VAR|NODE_ENV|HTTP_PROXY|PATH)='
   printenv MY_VAR; echo "exit=$?"
   ```
   `echo` can show a shell-local variable that child processes never receive; `printenv` only sees exported variables. `exit=1` means it is not in the environment.
2. Check what a child process really inherits:
   ```sh
   env | sort | grep -E '^(MY_VAR|NODE_ENV|APP_)'
   bash -c 'echo "child sees: ${MY_VAR:-<unset>}"'
   ```
3. Decide the branch:
   - Value missing in children: it was never exported, or `.env` was never loaded by the program.
   - Value present but wrong: precedence conflict, stale parent process, quoting/CRLF, or duplicate keys.
   - Works locally but fails in CI/Docker/systemd: that launcher uses a different environment or working directory.

## Stop the bleeding

When a bad variable breaks basic commands (`PATH`, `LD_PRELOAD`, `NODE_OPTIONS`, `PYTHONPATH`, `GOPROXY`, `HTTP_PROXY`), do not debug inside the broken shell. Start a clean one:

```sh
env -i HOME="$HOME" TERM="$TERM" LANG=C.UTF-8 PATH="/usr/local/bin:/usr/bin:/bin" bash --login
```

Inspect the startup files that may be exporting the broken value:

```sh
rg -n 'export |^[A-Z_]+=' ~/.zshenv ~/.zshrc ~/.bashrc ~/.profile ~/.config/environment.d 2>/dev/null
```

Back up before editing, and unset the variable in the affected shell:

```sh
cp ~/.zshrc ~/.zshrc.bak.$(date +%Y%m%d%H%M%S)
unset NODE_OPTIONS LD_PRELOAD PYTHONPATH HTTP_PROXY HTTPS_PROXY ALL_PROXY
```

If `.env` was committed by accident, treat the values as compromised: remove the file from tracking, add it to `.gitignore`, commit a `.env.example` with placeholder keys, and rotate every credential it contained. **DANGER:** rewriting git history to purge the file is irreversible for collaborators; coordinate before force-pushing a rewritten branch.

## Root cause and investigation

### The inheritance model

A process receives a snapshot of its parent's environment at spawn time. Changing a variable later affects only new children of that shell, never already-running processes or sibling terminals. Common consequences:

- A dev server started before you edited `.env` keeps the old values until restarted.
- An IDE launched from the desktop dock never read your shell rc file.
- `sudo` strips most variables (`sudo -E` preserves them only if policy allows; `sudo FOO=bar cmd` sets one explicitly).
- systemd services, cron jobs, and containers get the unit, crontab, or `docker run -e` environment, not your interactive shell.

### Inspect a running process (Linux)

```sh
tr '\0' '\n' < /proc/<PID>/environ | grep -E '^(NODE_ENV|MY_VAR)='
ps eww -p <PID> | tr ' ' '\n' | grep -E '^MY_VAR='
```

Both are readable for processes owned by your user; other users' processes need root. The output shows the environment captured at exec time, which is the ground truth for debugging "it works in my terminal". On macOS use `ps eww -p <PID>`. On Windows, use `Get-ChildItem Env:` for the current session and `[Environment]::GetEnvironmentVariable('MY_VAR','User')` for persisted user values.

### Export versus shell-local

```sh
FOO=bar            # shell variable only: children do NOT see it
export FOO=bar     # exported: children see it
export FOO         # marks an existing variable for export
```

A `.env` file is not shell syntax. `source .env` works only if every line is valid shell and sets shell-local variables unless you enable `set -a`:

```sh
set -a; . ./.env; set +a   # works only for simple KEY=value lines
```

Values with spaces, `#` inside unquoted values, multiline strings, or `export KEY=value` lines break this pattern. Prefer the program's own loader (`node --env-file`, `python-dotenv`, `uv run --env-file`, `pnpm --env-file`, Docker Compose) or a tool such as direnv.

### `.env` precedence and loader differences

| Loader | Real environment vs file | Notes |
| --- | --- | --- |
| Node `--env-file=.env` | real environment wins | relative to current working directory; `--env-file-if-exists` avoids failing when absent; `--env-file` is rejected inside `NODE_OPTIONS` (`node: --env-file= is not allowed in NODE_OPTIONS`) |
| `python-dotenv` `load_dotenv()` | real environment wins (`override=False`) | pass `override=True` only deliberately; searches from the caller's directory upward unless `dotenv_path` is set |
| `uv run --env-file .env` | real environment wins | relative to the working directory; `--no-env-file` disables it |
| `pnpm --env-file .env` | real environment wins | repeat the flag to layer files, later files override earlier ones |
| Docker Compose `.env` | shell environment wins for substitution | `.env` only substitutes `${VAR}` in `compose.yaml`; `env_file:` injects variables into the container, which is a separate mechanism |
| systemd `EnvironmentFile=` | later files override earlier files; `EnvironmentFile=` overrides `Environment=` | no `export` keyword; `KEY=VALUE` lines with optional quotes; not a shell; prefix the path with `-` to ignore a missing file |
| Vite / Next.js `.env*` | real environment wins over `.env` files | layered `.env`, `.env.local`, `.env.[mode]`, `.env.[mode].local`; only prefixed keys reach the browser (`VITE_*`, `NEXT_PUBLIC_*`) |

Verify precedence with a harmless variable instead of guessing:

```sh
printf 'MY_VAR=from_file\n' > /tmp/t.env
MY_VAR=from_env node --env-file=/tmp/t.env -e 'console.log(process.env.MY_VAR)'
# from_env
```

### Quoting, whitespace, and hidden characters

```sh
printf 'A=one\nB="two words"\nC=three # comment\nD=trailing \n' > /tmp/q.env
node --env-file=/tmp/q.env -e 'console.log(JSON.stringify({A:process.env.A,B:process.env.B,C:process.env.C,D:process.env.D}))'
```

Typical traps:

- `FOO = bar` creates a key with a trailing space in some parsers and fails in others.
- `FOO=bar ` (trailing space) is part of the value in POSIX `source`; Node's `--env-file` trims unquoted trailing whitespace.
- Windows CRLF (`\r\n`) leaves a trailing `\r` in the value. It shows up as broken tokens, `404` on URLs, or `KeyError: 'name\r'`. Check with `file .env` and `rg -nU '\r$' .env`.
- A UTF-8 BOM at the start of `.env` makes the first key name `\ufeffKEY`. Strip it or save as UTF-8 without BOM.
- An inline `#` in an unquoted value is a comment in most dotenv parsers but data in shell; quote values containing `#`, spaces, or `$`.

### Secrets and client-side exposure

Frontend frameworks inline prefixed variables at build time:

- Vite: `VITE_*` only.
- Next.js: `NEXT_PUBLIC_*` only.
- Create React App: `REACT_APP_*` only (legacy).

Anything with those prefixes ends up in the shipped JavaScript bundle. Never put API keys, database URLs, or signing secrets there. Server-only variables stay unprefixed and must be read in server code. Also remember that `NODE_ENV` in a `.env` file may be overridden by the bundler or test runner, and that `import.meta.env.*` values are frozen at build time, not read at runtime.

### Environment size and invalid names

- Linux limits a single argument/string to about 128 KiB and total env plus args (`ARG_MAX`, typically 2 MiB) at exec time. A huge JSON blob in an environment variable produces `Argument list too long` (`E2BIG`) on `execve`.
- Shell variable names are `[A-Za-z_][A-Za-z0-9_]*`. Names with dots or dashes (`app.port`) work in some dotenv parsers but cannot be exported by shells.
- `setx` on Windows truncates values at 1024 characters, and the total user environment block has a size limit; long `PATH` values silently lose entries.

## Solutions

### Safe default

1. Keep secrets in a gitignored `.env` and commit a `.env.example` listing every required key with safe placeholder values:
   ```sh
   printf '\n.env\n.env.*\n!.env.example\n' >> .gitignore
   cp .env .env.example && sed -i -E 's/=.*/=<set-me>/' .env.example
   ```
2. Load the file with the tool's native flag instead of relying on the shell:
   ```sh
   node --env-file-if-exists=.env server.js
   uv run --env-file .env python app.py
   pnpm --env-file .env run dev
   docker compose --env-file .env up
   ```
3. Validate required variables at startup so a missing value fails fast with a clear message:
   ```sh
   # shell
   : "${DATABASE_URL:?DATABASE_URL is required}"
   ```
   ```python
   # Python
   import os
   database_url = os.environ["DATABASE_URL"]  # KeyError names the missing key
   ```
   ```js
   // Node
   const databaseUrl = process.env.DATABASE_URL;
   if (!databaseUrl) throw new Error("DATABASE_URL is required");
   ```
4. For variables a non-shell launcher must see (systemd, Docker, CI), declare them in that launcher:
   - systemd unit: `EnvironmentFile=/etc/myapp/env` or `Environment="LANG=C.UTF-8"`. After editing a unit: `systemctl daemon-reload` and restart the service.
   - Docker: `docker run --env-file .env ...`; Compose: `env_file: [.env]` for container variables, `.env` for `${VAR}` substitution.
   - CI: define variables in the pipeline settings, not in a committed file; mask secrets in logs.
5. Debug by printing presence, not values: `console.log("token set:", Boolean(process.env.API_TOKEN))`.

### Alternatives and trade-offs

- **direnv**: put `export` lines in `.envrc`, run `direnv allow` once, and the shell loads and unloads variables when you enter or leave the directory. Great for per-project `PATH`, proxy, and `GOPROXY`; requires a hook in every shell and stores values in plaintext on disk. It does not help IDEs or CI unless they source the same file.
- **systemd `EnvironmentFile`**: clean for services, but parsing is not shell parsing (no command substitution, no `export`), and you must reload the unit after changes. Use `systemd-run --user --setenv=KEY=value cmd` for one-off tests.
- **macOS `launchctl setenv KEY value`**: affects GUI-launched apps until logout, not shell rc files. Use `launchctl unsetenv KEY` to revert.
- **Windows registry / `setx`**: persists for new processes only; it never updates the current terminal or already-open IDE. Prefer setting variables in the project's run configuration or `.env` loader.
- **Secret managers** (`op run --env-file`, `sops exec-env`, Vault agent, cloud secret managers): inject values into the process at runtime without a plaintext `.env`. More setup and a dependency on the secret service; worth it for production and shared staging.
- **`set -a; source .env; set +a`**: zero dependencies, but only for shell-compatible files and only inside that shell. Do not mix it with a framework that already loads `.env`, or values may be applied twice with different quoting rules.

## Verify the fix

```sh
# shell sees the expected exported value
bash -lc 'echo "${MY_VAR:-<unset>}"'

# Node loader reads the file and real env wins
MY_VAR=from_env node --env-file=.env -e 'console.log(process.env.MY_VAR)'

# Python loader reads the file
python3 -c 'from dotenv import load_dotenv; import os; load_dotenv(); print(bool(os.environ.get("DATABASE_URL")))'

# Compose renders the substituted configuration without starting anything
docker compose config | rg -n 'MY_VAR|DATABASE_URL'

# systemd shows the service's effective environment after restart
systemctl show myapp.service -p Environment -p EnvironmentFiles
```

Passing result: the same value appears in the shell, the program's own loader, the test runner, and the launcher (IDE run configuration, systemd unit, Compose service). Secret values never appear in logs or in the browser bundle; search the built assets for a key prefix (`rg -l 'sk_live_|API_KEY' dist/`) and expect no matches.

## Rollback and aftercare

Restore the backed-up `.env`, `.envrc`, or shell rc file, then restart the affected process or reload the unit. Remove variables from the current shell with `unset KEY`; remove direnv with `direnv deny .envrc` and delete `.envrc`. If you changed systemd, run `systemctl daemon-reload`; for Docker, recreate the container (`docker compose up -d --force-recreate`). Delete temporary test files (`/tmp/t.env`, `/tmp/q.env`) and check `git status` to confirm no `.env` file is staged.

## Common mistakes

- Writing `source .env` without `set -a`; the app's child process never sees the values.
- Assuming `.env` is read automatically by a plain shell, cron, systemd, or `docker run`.
- Editing `.env` and not restarting the dev server, or editing it in the IDE while the process runs in Docker with its own `env_file`.
- Putting a trailing space or CRLF in a `.env` value; tokens and URLs fail with confusing auth or 404 errors.
- Prefixing a secret with `VITE_` or `NEXT_PUBLIC_` and assuming it stays server-side.
- Using `sudo -E` blindly to preserve a broken `PATH` or `PYTHONPATH`, which propagates the problem to root.
- Exporting huge values (certificates, JSON blobs, base64 bundles) and hitting `E2BIG` on spawn.
- Committing `.env` and only deleting it in a later commit; the secret stays in history and must be rotated.
- Setting variables in `~/.zshrc` and expecting a desktop-launched IDE to inherit them.

## Official documentation

- [GNU Make manual](https://www.gnu.org/software/make/manual/) — official Makefile syntax and build behavior.
- [curl documentation](https://curl.se/docs/) — official curl command and library documentation.
- [Official documentation hub](../official-docs/INDEX.md) — curated official links for every toolchain.

## Related pages

- [PATH and Version Managers](./path-and-version-managers.md)
- [Proxy and TLS Certificate Trust](./proxy-and-tls-trust.md)
- [Encoding, Locale, and CRLF Line Endings](./encoding-locale-crlf.md)
- [Ports and Dev Servers](./ports-and-dev-servers.md)
