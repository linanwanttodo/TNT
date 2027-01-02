---
title: Proxy and TLS Certificate Trust
domain: dev
tags: [proxy, tls, ssl, certificates, ca, curl, git, npm, pip, uv, go, cargo, mitm, no_proxy]
symptoms:
  - "curl: (60) SSL certificate problem: unable to get local issuer certificate"
  - "SSL certificate problem: self-signed certificate in certificate chain"
  - "npm error code SELF_SIGNED_CERT_IN_CHAIN or UNABLE_TO_GET_ISSUER_CERT_LOCALLY"
  - "fatal: unable to access ... server certificate verification failed. CAfile: none CRLfile: none"
  - "x509: certificate signed by unknown authority or tls: failed to verify certificate (Go)"
  - "SSLError SSLCertVerificationError certificate verify failed (Python / pip / uv)"
  - "curl: (5) Could not resolve proxy / (7) Failed to connect to proxy port / 407 Proxy Authentication Required"
risk: high
---

# Proxy and TLS Certificate Trust

## When to use

The browser reaches a site or registry, but `curl`, `git`, `npm`, `pnpm`, `yarn`, `pip`, `uv`, `go`, or `cargo` fail with TLS verification errors, proxy connection errors, or timeouts. This page helps you separate a proxy problem from a certificate-trust problem, confirm who signed the certificate you are receiving, and configure each CLI to use the corporate proxy and root CA without disabling verification globally.

## 30-second triage

1. List every proxy variable in the current environment (both cases matter):
   ```sh
   env | grep -i -E '^(http|https|all|no)_proxy=' | sort
   ```
   An empty value is not the same as unset for all tools; a stale `http_proxy` from an old VPN session is a common cause.
2. Ask curl what it actually does:
   ```sh
   curl -vI --max-time 15 https://example.com 2>&1 | grep -E 'Uses proxy|Trying |CONNECT|issuer:|subject:|SSL certificate verify|HTTP/'
   ```
   Healthy direct output ends with `SSL certificate verify ok` and `HTTP/2 200`. `Uses proxy env variable https_proxy == '...'` shows the proxy in effect. `issuer:` naming a corporate CA means TLS interception is in play.
3. Classify the failure:
   - `Could not resolve proxy`, `Failed to connect to ... port`, `407`, `502`/`503` from proxy: proxy address, credentials, or network.
   - `unable to get local issuer certificate`, `self-signed certificate in certificate chain`, `unable to verify the first certificate`: trust store or server chain.
   - `certificate has expired` or `certificate is not yet valid`: clock or server certificate.
   - Internal host failing while public hosts work: `NO_PROXY` is missing an entry.

## Stop the bleeding

First, stop leaking broken proxy settings into unrelated tools and preserve the current config files before editing:

```sh
cp ~/.gitconfig ~/.gitconfig.bak.$(date +%Y%m%d%H%M%S) 2>/dev/null
cp ~/.npmrc ~/.npmrc.bak.$(date +%Y%m%d%H%M%S) 2>/dev/null
cp ~/.config/pip/pip.conf ~/.config/pip/pip.conf.bak.$(date +%Y%m%d%H%M%S) 2>/dev/null
```

In the current shell, clear proxy variables that do not belong to this network:

```sh
unset http_proxy https_proxy HTTP_PROXY HTTPS_PROXY ALL_PROXY all_proxy
```

If you are behind a proxy that requires a CA you do not have yet, do **not** make `--insecure`, `strict-ssl=false`, `sslVerify=false`, `NODE_TLS_REJECT_UNAUTHORIZED=0`, or `GOINSECURE=*` the permanent fix. They disable the check for every request the tool makes, including package downloads. If you must unblock one command to fetch the CA certificate itself, scope it to that single invocation and remove it immediately after:

```sh
curl -kfsSL https://internal.example.com/corp-root-ca.pem -o /tmp/corp-root-ca.pem
```

**DANGER:** `git config --global http.sslVerify false`, `npm config set strict-ssl false`, and `NODE_TLS_REJECT_UNAUTHORIZED=0` in a shared `.env` or CI variable expose every install and push on that machine to interception. Never commit them.

## Root cause and investigation

### Step 1: Confirm what certificate the server sends

```sh
openssl s_client -connect registry.npmjs.org:443 -servername registry.npmjs.org -showcerts </dev/null 2>/dev/null \
  | grep -E '^ *[0-9]+ s:|i:|Verify return code'
```

Interpretation:

- `Verify return code: 0 (ok)` with a public issuer means the server chain is fine and the problem is local trust or the proxy.
- `Verify return code: 20 (unable to get local issuer certificate)` or `21 (unable to verify the first certificate)`:
  - Only one certificate printed and issuer is a public CA: the server forgot to send its intermediate. Fix the server; no client setting should be needed.
  - Issuer is your organization's CA (for example `CN=Corp TLS Inspection CA`): a TLS-intercepting proxy is in the path and its root CA is not in the tool's trust store.
- `Verify return code: 10 (certificate has expired)` or `9 (not yet valid)`: check `date -u` and `timedatectl` first. Fixing the clock usually resolves it; if the server certificate expired, the server owner must renew it.

### Step 2: Know which trust store each tool uses

| Tool | Default trust | Custom CA setting |
| --- | --- | --- |
| curl | OpenSSL bundle on Linux; Secure Transport or LibreSSL on macOS | `--cacert file`, `CURL_CA_BUNDLE`, `SSL_CERT_FILE` (OpenSSL builds) |
| git | libcurl backend; on Windows `schannel` can use the Windows store | `http.sslCAInfo`, `http.sslCAPath`, `GIT_SSL_CAINFO`; `http.sslBackend` on Windows |
| Node.js (and npm) | bundled Mozilla roots | `NODE_EXTRA_CA_CERTS=/abs/path/ca.pem` (appends to bundled roots); `--use-system-ca` or `NODE_USE_SYSTEM_CA=1` to use the OS store |
| npm | Node's TLS; npm `cafile` overrides | `npm config set cafile /abs/path/ca.pem --location=user` |
| pnpm | Node's TLS; certificate settings in `.npmrc` | `cafile=/abs/path/ca.pem` in `~/.npmrc`, or `NODE_EXTRA_CA_CERTS` |
| Yarn Berry (2+) | own HTTP client; does not read proxy env vars | `.yarnrc.yml`: `httpsCaFilePath`, `httpProxy`, `httpsProxy`, `npmRegistryServer` |
| pip | certifi plus system store via `truststore` (pip 24.2+) | `PIP_CERT`, `--cert`, `REQUESTS_CA_BUNDLE`, `CURL_CA_BUNDLE`, or OS store |
| uv | bundled Mozilla roots on Linux; system store on macOS/Windows | `SSL_CERT_FILE` / `SSL_CERT_DIR`, `UV_SYSTEM_CERTS=true` / `--system-certs`, newer `UV_TLS_CA_STORE=system` / `--tls-ca-store system` |
| Go | OS roots on macOS/Windows; files on Linux | OS store, or `SSL_CERT_FILE` / `SSL_CERT_DIR` on Linux (Go 1.27+ honors them on macOS/Windows too) |
| Cargo | system/libcurl trust | `[http] cainfo = "/abs/path/ca.pem"` in `~/.cargo/config.toml`, or `CARGO_HTTP_CAINFO` |
| Browser | OS store (Firefox uses its own by default) | Browser settings or enterprise policy |

Because each row is independent, a browser trusting the corporate proxy proves nothing about Node, Python, or Go.

### Step 3: Proxy configuration and `NO_PROXY`

Proxy environment variables are read differently by each tool:

- curl: `http_proxy` (lowercase only for HTTP), `HTTPS_PROXY` / `https_proxy`, `ALL_PROXY`, `NO_PROXY`. `NO_PROXY` entries match a hostname or domain suffix; `*` matches everything; CIDR notation such as `192.168.0.0/16` works since curl 7.86; IPv6 addresses are written without brackets.
- git: `http_proxy`, `https_proxy`, `all_proxy`, or `http.proxy`; per-host override `git config --global http.https://host.example/.proxy http://proxy:8080`.
- npm: `proxy`, `https-proxy`, `noproxy` config keys, or `HTTP_PROXY`/`HTTPS_PROXY`/`NO_PROXY`.
- pnpm 12: `httpsProxy`, `httpProxy`, `noProxy`, `strictSsl` in `pnpm-workspace.yaml`, falling back to `proxy`/`https-proxy` in `.npmrc` and then environment variables.
- Yarn Berry: ignores `HTTP_PROXY`/`HTTPS_PROXY`; set `httpProxy` and `httpsProxy` in `.yarnrc.yml` (or `YARN_HTTP_PROXY`, `YARN_HTTPS_PROXY`).
- Python/pip/uv: standard `HTTP_PROXY`, `HTTPS_PROXY`, `NO_PROXY`; pip also `PIP_PROXY`; uv also `ALL_PROXY`.
- Go: `HTTP_PROXY`, `HTTPS_PROXY`, `NO_PROXY` for module and HTTP downloads; `ALL_PROXY` is not supported. `GOPROXY` is the module registry, not an HTTP proxy.
- Cargo: `http_proxy`/`https_proxy`/`HTTP_PROXY`/`HTTPS_PROXY`, or `[http] proxy`; `[net] git-fetch-with-cli = true` makes git dependencies use the `git` binary and its proxy/SSH setup.
- Node.js built-in `http`/`https`/`fetch`: ignore proxy env vars unless `NODE_USE_ENV_PROXY=1` or `--use-env-proxy` is set (Node 24+). Many npm libraries such as `undici` or `axios` have their own proxy handling; do not assume environment variables are honored.

Always include local addresses in `NO_PROXY`:

```sh
export NO_PROXY="localhost,127.0.0.1,::1,.internal.example.com,192.168.0.0/16"
export no_proxy="$NO_PROXY"
```

Without it, requests to local dev servers and internal registries are sent to the proxy and fail with `502`, `503`, or `CONNECT tunnel failed`.

### Step 4: Common proxy error signatures

| Error | Meaning | Check |
| --- | --- | --- |
| `curl: (5) Could not resolve proxy: proxy.corp` | proxy hostname not resolvable | DNS, VPN, typo, missing `http://` scheme |
| `curl: (7) Failed to connect to proxy port 8080` | proxy host/port wrong or proxy down | `nc -vz proxy 8080`, VPN connected |
| `curl: (56) CONNECT tunnel failed, response 407` | proxy demands authentication | URL-encode user and password in `http://user:pass@proxy:8080`; keep `http://` for the proxy itself |
| `curl: (56) CONNECT tunnel failed, response 403` | proxy policy blocks destination | ask network team; try the approved mirror |
| `npm error code ETIMEDOUT` / `ECONNREFUSED` | proxy not set for npm or wrong port | `npm config get proxy https-proxy` |
| `npm error code ENOTFOUND registry.example.com` | DNS or `NO_PROXY` misconfiguration | `getent hosts registry.example.com` |
| `x509: certificate is valid for other.example.com, not registry.example.com` | wrong host or transparent proxy redirect | `openssl s_client -connect host:443 -servername host` |

URL-encode credentials before putting them in a proxy URL: `@` becomes `%40`, `#` becomes `%23`, `:` in the password becomes `%3A`. Do not encode the colon separating username and password, and do not put the password in a committed file; use `~/.npmrc` with `chmod 600` or environment variables injected by the CI secret store.

### Step 5: CA bundle file sanity

A CA file must be PEM text (`-----BEGIN CERTIFICATE-----`), contain the root certificate (and any intermediate the proxy presents), and be readable by the process:

```sh
head -1 /path/to/corp-ca.pem
openssl x509 -in /path/to/corp-ca.pem -noout -subject -issuer -dates
file /path/to/corp-ca.pem
```

If `head -1` shows HTML, DER binary, or a Windows shortcut, you downloaded the wrong file. Convert DER with `openssl x509 -inform DER -in cert.cer -out corp-ca.pem`. Combine a root and intermediate by concatenating PEM blocks into one file.

## Solutions

### Safe default

1. Get the organization's root CA certificate from IT as PEM and verify its fingerprint through a second channel before trusting it.
2. Install it once in the OS trust store so pip (24.2+), Go (Linux system bundle and macOS/Windows system store), git with `schannel`, and system tools pick it up:
   ```sh
   # Debian/Ubuntu
   sudo cp corp-root-ca.pem /usr/local/share/ca-certificates/corp-root-ca.crt
   sudo update-ca-certificates
   # RHEL/Fedora
   sudo cp corp-root-ca.pem /etc/pki/ca-trust/source/anchors/corp-root-ca.pem
   sudo update-ca-trust
   ```
   macOS: add to the System keychain and mark it trusted (`sudo security add-trusted-cert -d -r trustRoot -k /Library/Keychains/System.keychain corp-root-ca.pem`). Windows (admin): `certutil -addstore -f Root corp-root-ca.cer`.
3. Point tools that keep their own bundle at the same PEM using absolute paths:
   ```sh
   # Node, npm, pnpm, Yarn scripts (append to bundled roots)
   export NODE_EXTRA_CA_CERTS="$HOME/.config/certs/corp-root-ca.pem"
   # git
   git config --global http.sslCAInfo "$HOME/.config/certs/corp-root-ca.pem"
   # pip (also honors REQUESTS_CA_BUNDLE and the system store)
   export PIP_CERT="$HOME/.config/certs/corp-root-ca.pem"
   # uv (custom CA overrides selected stores)
   export SSL_CERT_FILE="$HOME/.config/certs/corp-root-ca.pem"
   # Cargo
   printf '[http]\ncainfo = "%s"\n' "$HOME/.config/certs/corp-root-ca.pem" >> ~/.cargo/config.toml
   ```
   For Yarn Berry, add `httpsCaFilePath: /home/you/.config/certs/corp-root-ca.pem` to `.yarnrc.yml` (or `~/.yarnrc.yml`). For npm specifically, `npm config set cafile "$HOME/.config/certs/corp-root-ca.pem" --location=user` is an alternative to `NODE_EXTRA_CA_CERTS`.
4. Configure the proxy where it is needed and add local bypasses:
   ```sh
   export HTTP_PROXY="http://proxy.corp.example:8080"
   export HTTPS_PROXY="http://proxy.corp.example:8080"
   export NO_PROXY="localhost,127.0.0.1,::1,.corp.example,.internal.example"
   ```
   Put these in the shell profile only if the machine is always behind that proxy; otherwise set them per project (direnv) or in tool configs. For Yarn Berry, write `httpProxy` and `httpsProxy` into `.yarnrc.yml`.
5. For an internal registry that uses a private CA and HTTP (not recommended), scope exceptions to that host only: npm `//registry.internal.example/:strict-ssl=false` is still insecure; prefer installing the CA. For uv use `--allow-insecure-host registry.internal.example` only if TLS cannot be fixed.

### Alternatives and trade-offs

- **Temporary bypass for one command**: `curl -k`, `pip install --trusted-host host`, `uv pip install --allow-insecure-host host`, `GOINSECURE=internal.example.com`, `git -c http.sslVerify=false clone ...`. Each disables verification for that invocation only. Useful to fetch a missing CA from an internal server; never leave in scripts or CI.
- **Mirror registries**: if the proxy blocks a registry, configure an approved mirror instead: `npm config set registry https://registry.npmmirror.com --location=user`, `GOPROXY=https://goproxy.cn,direct`, pip `index-url` in `~/.config/pip/pip.conf`. Mirrors add a third party to your supply chain; verify integrity via lockfiles and checksums (`go mod verify`, `npm ci`, `uv sync --frozen`).
- **Proxy only in tool configs**: set `http.proxy` in git, `httpsProxy` in pnpm, `proxy`/`https-proxy` in npm, `[http] proxy` in Cargo, and leave global env vars unset. Avoids breaking tools that talk directly to internal services; more places to maintain.
- **SSH instead of HTTPS for git**: `git config --global url."git@github.com:".insteadOf "https://github.com/"` avoids HTTPS proxy and CA issues entirely, provided SSH port 22 or 443 is allowed (`ssh.github.com:443`).
- **`NODE_USE_ENV_PROXY=1`**: makes Node's built-in `http`, `https`, and `fetch` honor `HTTP_PROXY`/`HTTPS_PROXY`/`NO_PROXY`. Not honored by every third-party HTTP library.
- **Containers**: pass proxy as build args (`--build-arg HTTP_PROXY=...`) and copy the CA into the image and run `update-ca-certificates`. Remember that `docker build` does not inherit your shell proxy unless configured in Docker or build args.

## Verify the fix

Run one check per tool you configured; all should succeed without `-k` or `--insecure`:

```sh
curl -sS -o /dev/null -w 'curl: %{http_code}\n' https://example.com
git ls-remote https://github.com/git/git HEAD | head -1
npm ping --registry https://registry.npmjs.org/
python3 -m pip index versions pip | head -2
printf 'requests\n' | uv pip compile - | head -3
go list -m -versions golang.org/x/text | head -1
cargo search serde --limit 1
```

Expected: `curl: 200`, a commit hash from `git ls-remote`, `PONG` from `npm ping`, a version list from pip and Go, resolved pins from uv (`certifi==...`), and a crate entry from `cargo search`. Then confirm the proxy is bypassed for local hosts with `curl -sS -o /dev/null -w 'local: %{http_code}\n' http://127.0.0.1:3000/`. If that returns a connection error while the server is running, add `127.0.0.1` and `localhost` to `NO_PROXY`. To verify the certificate path itself: `openssl s_client -connect host:443 -servername host -CAfile ~/.config/certs/corp-root-ca.pem -verify_return_error </dev/null 2>&1 | grep 'Verify return code'` should print `0 (ok)`.

## Rollback and aftercare

Restore config backups and remove the CA if it was installed only for a test:

```sh
# Debian/Ubuntu
sudo rm /usr/local/share/ca-certificates/corp-root-ca.crt && sudo update-ca-certificates --fresh
# RHEL/Fedora
sudo rm /etc/pki/ca-trust/source/anchors/corp-root-ca.pem && sudo update-ca-trust
# macOS
sudo security delete-certificate -c "Corp Root CA" /Library/Keychains/System.keychain
# Windows (admin, replace with the real thumbprint)
certutil -delstore Root <THUMBPRINT>
```

Remove variables from shell rc files and open new terminals; restart IDEs and long-running daemons because they keep the environment they were started with. Delete temporary PEM files from `/tmp` and check `git status` to ensure no `.npmrc`, `.yarnrc.yml`, or proxy URL with credentials was committed. Rotate proxy credentials if they appeared in a log, screenshot, or commit.

## Common mistakes

- Using `https://` for the proxy URL when the proxy speaks plain HTTP; use `http://proxy.corp.example:8080`.
- Forgetting to URL-encode `@`, `#`, or `:` in proxy passwords, or pasting real passwords into committed configs.
- Disabling TLS verification globally (`--insecure`, `strict-ssl=false`, `sslVerify=false`, `NODE_TLS_REJECT_UNAUTHORIZED=0`, `GOINSECURE=*`) instead of trusting the CA.
- Setting `NODE_EXTRA_CA_CERTS` to a relative path or a file with multiple formats; it must be an absolute path to a PEM bundle.
- Expecting `npm config set proxy` to configure pnpm 12 or Yarn Berry; each reads different settings.
- Leaving `NO_PROXY` empty, so `localhost` and internal registries are routed through the corporate proxy.
- Editing `~/.gitconfig` or `~/.npmrc` while the failure is a wrong system clock (`certificate is not yet valid`).
- Assuming `SSL_CERT_FILE` works for every tool: curl, Python, Go, and uv honor it, but Node needs `NODE_EXTRA_CA_CERTS` or `--use-system-ca`, and Cargo needs `cainfo`.
- Copying a `.cer` DER file into a PEM slot without converting it.

## Official documentation

- [GNU Make manual](https://www.gnu.org/software/make/manual/) — official Makefile syntax and build behavior.
- [curl documentation](https://curl.se/docs/) — official curl command and library documentation.
- [Official documentation hub](../official-docs/INDEX.md) — curated official links for every toolchain.

## Related pages

- [Environment Variables and .env Files](./env-vars-and-dotenv.md)
- [Package Managers and Lockfiles](./package-managers-and-lockfiles.md)
- [Ports and Dev Servers](./ports-and-dev-servers.md)
- [PATH and Version Managers](./path-and-version-managers.md)
