---
title: Encoding, Locale, and CRLF Line Endings
domain: dev
tags: [encoding, utf-8, locale, crlf, lf, bom, mojibake, gitattributes, autocrlf, iconv, windows]
symptoms:
  - "garbled text (mojibake) such as ä¸­æ–‡ or Ã© in files, logs, or terminals"
  - "UnicodeDecodeError: 'ascii' codec can't decode byte / UnicodeEncodeError: 'ascii' codec can't encode character"
  - "bash: ./script.sh: /bin/bash^M: bad interpreter: No such file or directory"
  - "env: 'node\\r': No such file or directory or $'\\r': command not found"
  - "warning: setlocale: LC_ALL: cannot change locale (en_US.UTF-8)"
  - "JSON.parse fails with Unexpected token '' or Python raises JSONDecodeError: Unexpected UTF-8 BOM"
  - "git reports LF will be replaced by CRLF or CRLF would be replaced by LF"
risk: low
---

# Encoding, Locale, and CRLF Line Endings

## When to use

Text looks corrupted, scripts fail with `\r` errors, Python or Node throws encoding exceptions, JSON or CSV parsing breaks on a BOM or trailing `\r`, or tools behave differently across Linux, macOS, Windows, WSL, and containers because of locale settings. This page helps you identify the actual encoding and line endings, convert safely with backups, and make the settings consistent across git, editors, shells, and CI.

## 30-second triage

1. Check the locale and what the shell thinks the character encoding is:
   ```sh
   locale
   echo "LANG=${LANG:-<unset>} LC_ALL=${LC_ALL:-<unset>}"
   locale -a | grep -i -E 'utf-?8|^c$'
   ```
   Healthy: no `setlocale` warnings and `LC_CTYPE` is a UTF-8 locale such as `C.UTF-8`. On a minimal container `locale -a` may only list `C`, `C.utf8`, `POSIX`.
2. Identify the file encoding and line endings:
   ```sh
   file --mime-encoding path/to/file.txt
   file path/to/file.txt
   head -c 16 path/to/file.txt | od -An -tx1
   ```
   `charset=utf-8` is healthy. `iso-8859-1`, `unknown-8bit`, or `utf-16le` explains garbled text. `with CRLF line terminators` explains `^M` errors. Bytes `ef bb bf` at the start are a UTF-8 BOM; `ff fe` or `fe ff` indicate UTF-16.
3. Find CRLF files in a repository and check git's conversion setting:
   ```sh
   git ls-files --eol | rg 'w/crlf|i/crlf' | head -20
   git config --show-origin --get core.autocrlf
   rg -lU '\r$' --glob '!node_modules/**' . | head -20
   ```
4. Decide the branch: file-level encoding conversion (below), locale repair for warnings and non-UTF-8 tool behavior, or git line-ending normalization for cross-platform repos.

## Stop the bleeding

Do not run bulk `sed -i`, `iconv`, or `dos2unix` over a whole repository before you know which files are text and which are binary. Converting binaries corrupts them, and mass renormalization creates a huge unreviewable diff.

```sh
cp -a path/to/file.txt path/to/file.txt.bak
cp Makefile /tmp/Makefile.bak
```

If a script fails because its shebang or lines end in CRLF, run a converted copy without modifying the original:

```sh
tr -d '\r' < deploy.sh > /tmp/deploy.sh && bash /tmp/deploy.sh
```

If a terminal displays mojibake, do not "fix" the file yet. First determine whether the bytes are wrong or only the display is wrong: `file --mime-encoding` says `utf-8` while the terminal shows garbage means the terminal locale or font is the problem, not the file. If a garbled filename came from a zip archive, list it with `ls -b` before renaming anything.

**DANGER:** `iconv -c` and `iconv //IGNORE` silently drop bytes that cannot be converted, losing data. Never use them on the only copy of a file. Always keep a `.bak` until the converted output is verified.

## Root cause and investigation

### Mojibake patterns

- `ä¸­æ–‡`, `æµ‹è¯•`, `Ã©`, `â€™`: UTF-8 bytes were decoded as Latin-1 or Windows-1252, then re-encoded. The original UTF-8 can sometimes be recovered by re-encoding as Latin-1 and decoding as UTF-8, but only if no characters were lost.
- `????` or `` characters: the text passed through a conversion to a charset that lacked those characters (often GBK/ASCII), and information is gone.
- Chinese text showing as `\344\270\255` in `ls` output: valid UTF-8 bytes displayed with escaping because the terminal is in a non-UTF-8 locale or the filename was written in GBK on another system.
- A leading `ï»¿` or `` before `{`: UTF-8 BOM saved by Windows Notepad, Excel, or PowerShell. `JSON.parse('{"a":1}')` fails with `Unexpected token ''`; Python `json.load` raises `JSONDecodeError: Unexpected UTF-8 BOM (decode using utf-8-sig)`.

### Detecting and converting a legacy encoding

For Chinese legacy files, `GB18030` is the superset of `GBK` and `GB2312`; prefer it as the source encoding:

```sh
file --mime-encoding legacy.csv
# legacy.csv: unknown-8bit   (or iso-8859-1, gbk)
cp legacy.csv legacy.csv.bak
iconv -f GB18030 -t UTF-8 legacy.csv.bak > legacy.csv
echo "iconv exit=$?"
```

A non-zero `iconv` exit means invalid byte sequences; inspect the failing offset before choosing another source encoding. `uchardet` or Python's `charset_normalizer` (if installed) can suggest an encoding for unknown files. Verify the result before deleting the backup:

```sh
iconv -f UTF-8 -t UTF-8 legacy.csv > /dev/null && echo "valid UTF-8"
file --mime-encoding legacy.csv   # charset=utf-8
```

For a one-off recovery of double-encoded UTF-8:

```sh
python3 - <<'PY'
data = open("broken.txt", "rb").read()
try:
    fixed = data.decode("latin-1").encode("latin-1").decode("utf-8")
    print(fixed[:200])
except UnicodeError as exc:
    print("cannot round-trip cleanly:", exc)
PY
```

### Locale variables and their effects

| Variable | Controls | Typical failure when wrong |
| --- | --- | --- |
| `LANG` | default for all categories | unset in containers/systemd means `C` locale |
| `LC_ALL` | overrides every other `LC_*` and `LANG` | a value not present in `locale -a` prints `setlocale` warnings |
| `LC_CTYPE` | character classification and encoding | non-UTF-8 breaks multibyte text handling in shell tools |
| `LC_COLLATE` | sort order and ranges like `[a-z]` | `sort` output and glob ranges differ between machines |
| `LC_NUMERIC` | decimal separator | `sort -n`, `awk`, and `printf` misread `1,5` vs `1.5` |
| `LC_MESSAGES` | translated error messages | scripts parsing tool output break |

- `C` / `POSIX` is ASCII and byte collation. It is fast and deterministic, which is why `LC_ALL=C sort` is common in build scripts, but it is not a UTF-8 locale for applications that need one.
- `C.UTF-8` is built into glibc and musl and is available on virtually every modern Linux container. It is the safest default when `en_US.UTF-8` is not generated.
- `en_US.UTF-8` must exist in `locale -a`; on slim Debian/Ubuntu images it often does not, producing `warning: setlocale: LC_ALL: cannot change locale (en_US.UTF-8)`. Either generate it (`sudo locale-gen en_US.UTF-8`) or switch to `C.UTF-8`.
- systemd services and cron jobs often run without `LANG`. Set `Environment=LANG=C.UTF-8` in the unit or `LANG=C.UTF-8` in the crontab.
- Python 3.7+ coerces the C locale to UTF-8 (PEP 538) and enables UTF-8 mode when the locale is C or POSIX (PEP 540); check with `python3 -c "import sys; print(sys.flags.utf8_mode)"`. On Windows with a legacy code page or on older interpreters, set `PYTHONUTF8=1` and `PYTHONIOENCODING=utf-8`.
- Node.js uses UTF-8 for strings and file APIs by default; its problem is usually the bytes it receives from another tool (for example PowerShell output in UTF-16LE).

### Windows, PowerShell, and WSL specifics

- PowerShell 5.1 writes `>` and `Out-File` as UTF-16LE by default; PowerShell 7 writes UTF-8 without BOM. Files produced by 5.1 show as `utf-16le` or contain NUL bytes when read by Linux tools.
- `chcp` shows the console code page (often `936` for GBK on Chinese Windows, `437` elsewhere). `chcp 65001` switches the console to UTF-8 for the current session.
- `set-content`/`Out-File` default encoding differs by version; pass `-Encoding utf8` explicitly.
- WSL inherits a Windows `PATH` and may open files under `/mnt/c`, which keeps Windows CRLF and slows inotify watchers. Keep Linux-side checkouts in the Linux filesystem.
- CSV files opened and saved by Excel on a Chinese Windows system are often GBK/GB18030 or UTF-8 with BOM, and line endings become CRLF.

### CRLF in scripts, data, and git

- A shebang with CRLF fails as `/bin/bash^M: bad interpreter: No such file or directory` or, with `#!/usr/bin/env node`, as `env: 'node\r': No such file or directory`.
- A data file split with `line.split('\n')` leaves a trailing `\r` on every line: CSV headers become `'name\r'`, JSON keys fail to match, and tokens include an invisible character. In Node use `text.split(/\r?\n/)` or trim; in Python open with `newline=''` and the `csv` module, or `str.splitlines()` which handles both.
- `git` converts line endings according to `core.autocrlf` and `.gitattributes`:
  - `core.autocrlf=true` (common on Windows): CRLF in working tree, LF in the repository.
  - `core.autocrlf=input` (macOS/Linux): converts CRLF to LF on commit, does not convert on checkout.
  - `core.autocrlf=false`: no conversion; `.gitattributes` still applies.
  - Repository `.gitattributes` overrides user `core.autocrlf` for matching paths. `* text=auto eol=lf` normalizes text files to LF in the working tree on every platform.
- `warning: LF will be replaced by CRLF` and `warning: CRLF will be replaced by LF` are informational; `fatal: CRLF would be replaced by LF` means `core.safecrlf=true` is refusing a lossy conversion.

## Solutions

### Safe default

1. Standardize on UTF-8 without BOM and LF line endings in repositories. Add `.editorconfig` so editors agree:
   ```ini
   root = true
   [*]
   charset = utf-8
   end_of_line = lf
   insert_final_newline = true
   trim_trailing_whitespace = true
   [*.{bat,cmd}]
   end_of_line = crlf
   [Makefile]
   indent_style = tab
   ```
2. Commit a `.gitattributes` file at the repository root:
   ```gitattributes
   * text=auto eol=lf
   *.sh text eol=lf
   *.bat text eol=crlf
   *.cmd text eol=crlf
   *.ps1 text eol=crlf
   *.png binary
   *.pdf binary
   *.zip binary
   ```
   Set `git config --global core.autocrlf false` on Linux/macOS (or `input`) so git defers to `.gitattributes`.
3. Normalize existing tracked files once, in a dedicated commit, after telling collaborators:
   ```sh
   git add --renormalize .
   git diff --stat
   ```
   Review the diff for unexpected binary changes, then commit. Collaborators should commit or stash work first and re-checkout after pulling.
4. Convert individual files with a backup:
   ```sh
   cp script.sh script.sh.bak
   sed -i 's/\r$//' script.sh        # or: dos2unix script.sh
   chmod +x script.sh
   ```
   On Windows-generated CSV/JSON, strip a BOM in code: Python `open(path, encoding="utf-8-sig")`; Node `text.replace(/^\uFEFF/, "")` before `JSON.parse`.
5. Set a portable locale in every non-interactive context:
   ```sh
   export LANG=C.UTF-8                 # shell profile
   ENV LANG=C.UTF-8 LC_ALL=C.UTF-8     # Dockerfile
   Environment=LANG=C.UTF-8            # systemd unit
   ```
   Use `LC_ALL=C` only where byte order is required (stable sorting in build scripts), not as the session default.
6. For PowerShell on Windows, make UTF-8 explicit:
   ```powershell
   chcp 65001
   $OutputEncoding = [Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)
   $PSDefaultParameterValues['Out-File:Encoding'] = 'utf8'
   ```
7. Python: read and write with explicit `encoding="utf-8"`; set `PYTHONUTF8=1` in environments that may lack a UTF-8 locale. Write CSV with `newline=""` so the `csv` module controls line endings.

### Alternatives and trade-offs

- **`core.autocrlf=true` on Windows without `.gitattributes`**: works for solo Windows projects, but produces mixed line endings when Linux contributors join and can corrupt files that should stay LF. `.gitattributes` is the durable fix.
- **`git ls-files --eol` and `git add --renormalize` vs manual `sed`**: git-aware normalization respects `.gitattributes` and binary detection; manual `sed` is faster for a single file but easy to misuse across a tree.
- **Store CRLF in repo (`* text eol=crlf`)**: only for Windows-only repositories (batch scripts, .NET solutions); it makes Linux tooling complain.
- **`dos2unix` / `unix2dos`**: convenient and safe (they detect binary files and skip them), but not installed everywhere; `sed -i 's/\r$//'` is universal on Linux and macOS.
- **`locale-gen en_US.UTF-8`**: gives familiar English messages and collation, at the cost of an image build step; `C.UTF-8` is smaller and deterministic.
- **`PYTHONIOENCODING=utf-8` vs `PYTHONUTF8=1`**: the first only fixes stdio encoding; the second enables Python's UTF-8 mode for file opens, `sys.argv`, and stdio. Prefer `PYTHONUTF8=1`.
- **`LC_ALL=C` for speed**: `grep`, `sort`, and `awk` run faster with byte semantics. Use it locally in commands that process ASCII identifiers, never as a global default for user-facing tools.

## Verify the fix

```sh
locale                                   # no warnings, LC_CTYPE ends in UTF-8
file --mime-encoding path/to/file.txt    # charset=utf-8
rg -lU '\r$' --glob '!node_modules/**' . # no unexpected matches
git ls-files --eol | rg 'w/crlf|i/crlf' | head   # only intended CRLF files
iconv -f UTF-8 -t UTF-8 path/to/file.txt >/dev/null && echo "valid UTF-8"
python3 -c 'import json; json.load(open("data.json", encoding="utf-8-sig")); print("json ok")'
bash -n deploy.sh && ./deploy.sh --help   # no ^M / bad interpreter error
```

Passing result: UTF-8 files report `charset=utf-8` without CRLF unless intended; scripts execute directly; the application reads the previously broken CSV/JSON without a BOM or `\r` error; tests that depend on sorting or parsing pass under both `C.UTF-8` and your CI locale.

## Rollback and aftercare

Restore individual files from `.bak` copies. If the renormalization commit caused problems, revert that commit (`git revert <sha>`) rather than rewriting history; collaborators then pull the revert. To undo a global git setting, run `git config --global --unset core.autocrlf`. To revert a temporary locale export, remove the `LANG`/`LC_ALL` line from the shell profile or unit file and restart the shell or service. Delete `.bak` files once verification passes, and check `git status` for stray converted files before committing.

## Common mistakes

- Running `sed -i 's/\r$//'` or `iconv` recursively over a repository, including binaries, `.git`, or `node_modules`; using `iconv -c` or `//IGNORE` silently drops characters.
- Adding `.gitattributes` without `git add --renormalize .`, so existing files keep their old CRLF in the repository.
- Fixing CRLF with `chmod +x`; the shebang still contains `\r`.
- Assuming `en_US.UTF-8` exists in every container; slim images often only ship `C.UTF-8`.
- Leaving `LC_ALL=C` as the global default and then wondering why non-ASCII filenames and messages break.
- Parsing CSV with `split('\n')` and matching headers without trimming `\r`.
- Editing a file with an editor that saves CRLF or BOM (Notepad, some Windows tools) without configuring `.editorconfig` or editor settings.
- Decoding GBK bytes as Latin-1 and saving the result, making the mojibake permanent.

## Official documentation

- [GNU Make manual](https://www.gnu.org/software/make/manual/) — official Makefile syntax and build behavior.
- [curl documentation](https://curl.se/docs/) — official curl command and library documentation.
- [Official documentation hub](../official-docs/INDEX.md) — curated official links for every toolchain.

## Related pages

- [Environment Variables and .env Files](./env-vars-and-dotenv.md)
- [Package Managers and Lockfiles](./package-managers-and-lockfiles.md)
- [Make, Compiler/Linker Errors, and Reproducible Builds](./make-compiler-linker-and-reproducible-builds.md)
- [Debuggers, Profilers, and IDE Diagnostics](./debuggers-profilers-and-ide-diagnostics.md)
