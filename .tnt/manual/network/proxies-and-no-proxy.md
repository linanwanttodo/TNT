---
title: Proxies and NO_PROXY
domain: network
tags: [proxy, http-proxy, https-proxy, all-proxy, no-proxy, curl, git, npm, pip, go, java, node, systemd, socks, tls-interception, 407]
symptoms:
  - "curl works with --proxy but not without, or works locally but not in CI"
  - "Uses proxy env variable ... but connection fails"
  - "407 Proxy Authentication Required"
  - "NO_PROXY is not honored / internal host still goes through the proxy"
  - "certificate error only behind the corporate proxy (self-signed certificate in certificate chain)"
  - "service works in my shell but not as a systemd service (proxy env missing)"
  - "Java/Node/Python app ignores HTTP_PROXY"
  - "ECONNREFUSED 127.0.0.1:7890 after leaving the VPN"
risk: medium
---

# Proxies and NO_PROXY

## When to use

Use this page when configuring or debugging an HTTP(S) forward proxy (HTTP `CONNECT` or SOCKS): proxy environment variables and `NO_PROXY` across curl, git, package managers, Go, Node, Python, Java, and systemd services; `407` proxy authentication errors; internal hosts being sent through the proxy; and TLS interception behind corporate proxies. The outcome is knowing which proxy a tool actually uses, fixing `NO_PROXY` syntax for that runtime, and avoiding credential leaks and insecure TLS bypasses.

## 30-second triage

1. See which proxy variables are set without printing credentials:
   ```sh
   env | grep -iE '^(http|https|all|no)_proxy=' \
     | sed -E 's#(://)[^/@]*@#\1<redacted>@#'
   ```
2. Ask curl which route it takes:
   ```sh
   curl -sS -v -o /dev/null --max-time 10 https://example.com/ 2>&1 \
     | grep -E 'Uses proxy|Trying|CONNECT|Connected to|proxy'
   ```
   Direct: `Trying [2001:...]:443` or `Trying 203.0.113.10:443`. Proxied: `Uses proxy env variable https_proxy == '...'`, `CONNECT example.com:443`, and `200 Connection established`.
3. Decision: wrong proxy selected -> fix `NO_PROXY`; proxy unreachable -> proxy host/port/network; `407` -> credentials/auth method; TLS error with an unexpected issuer -> trust the approved CA or bypass the proxy for that host; tool ignores env -> per-tool configuration (Java, Node, systemd, npm/git config).

## Stop the bleeding

- Do not disable TLS verification (`curl -k`, `--insecure`, `NODE_TLS_REJECT_UNAUTHORIZED=0`, `verify=False`, `InsecureSkipVerify`) to get through a proxy. Install the approved corporate CA or add the host to `NO_PROXY` when policy allows.
- Do not put proxy credentials in URLs committed to repositories, CI logs, or world-readable unit files. Command-line flags (`--proxy-user`, `-U user:pass`) are visible in `ps` and shell history; prefer a credential prompt, an `EnvironmentFile` with `chmod 600`, or your secret manager.
- If a proxy configuration change is breaking many processes, revert the source (shell profile, `/etc/environment`, systemd drop-in, CI variable) before debugging. To confirm the direct path works for one command:
  ```sh
  env -u http_proxy -u https_proxy -u HTTP_PROXY -u HTTPS_PROXY \
      -u all_proxy -u ALL_PROXY -u no_proxy -u NO_PROXY \
      curl -sS -o /dev/null -w '%{http_code} %{remote_ip}\n' https://example.com/
  ```
  or `curl --noproxy '*' ...` (bypasses the proxy for all hosts).
- Find where the variables come from: `/etc/environment`, `/etc/profile.d/*.sh`, `~/.bashrc`/`~/.profile`, `~/.curlrc`, systemd unit drop-ins (`systemctl cat <service>`), Docker config, or CI settings. `unset` in one shell only fixes that shell.
- No destructive action is required here; the main irreversible risk is leaking credentials, so rotate any proxy password that appeared in logs, shell history, or tickets.

## Root cause and investigation

### How curl selects a proxy

- Explicit `--proxy`/`-x` wins, but `NO_PROXY` is still honored unless you pass `--noproxy ''`. Verified behavior: with `no_proxy=example.com` and `--proxy http://127.0.0.1:9`, curl still connects directly; adding `--noproxy ''` forces the proxy.
- Environment precedence: for `https://` URLs, `https_proxy` or `HTTPS_PROXY` (both accepted; lowercase is checked first); for `http://` URLs, only lowercase `http_proxy` is honored (uppercase `HTTP_PROXY` is ignored to avoid the httpoxy vulnerability); `all_proxy`/`ALL_PROXY` is the fallback for any scheme; `no_proxy`/`NO_PROXY` lists bypasses.
- Proxy URL forms: `http://proxy.example:3128`, `socks5h://127.0.0.1:1080` (SOCKS5 with remote DNS through the proxy), `socks5://127.0.0.1:1080` (DNS resolved locally). HTTPS proxies (`https://proxy:443`) require curl built with HTTPS-proxy support (`curl -V` Features line shows `HTTPS-proxy`).
- `curl -q` as the first argument ignores `~/.curlrc`; use it when a hidden config file might be injecting `proxy =` or `noproxy =`.
- `curl -v` prints `Uses proxy env variable <name> == '<value>'`; the value may include credentials, so redact before sharing.
- `407 Proxy Authentication Required`: `curl -v` shows the `CONNECT` request, `< HTTP/1.1 407 ...`, and `Proxy-Authenticate: Basic|NTLM|Negotiate ...`. Fix with `--proxy-user` (curl prompts for a missing password on a terminal), `--proxy-ntlm` / `--proxy-negotiate` for AD proxies, or tool-specific auth. `curl: (56) CONNECT tunnel failed, response 407` means the proxy refused the tunnel; `curl: (7) Failed to connect to <host> port 443 via <proxy>` means the proxy itself was unreachable.

### NO_PROXY matching rules

- Format: comma-separated hostnames, domain suffixes, IP addresses, or CIDR ranges. No scheme (`http://`), no path, and generally no ports; whitespace around entries is trimmed by most tools.
- `localhost`, `127.0.0.1`, and `::1` are bypassed by default in curl and Go; other tools may vary. Cloud metadata endpoints (`169.254.169.254`) and cluster service names are not bypassed unless listed.
- Domain suffix matching differs slightly: Go treats `foo.com` as matching `foo.com` and all subdomains, and `.foo.com` as matching subdomains only; curl accepts leading-dot domains and plain domains. When in doubt, list both `corp.example` and `.corp.example`.
- CIDR support varies: curl >= 7.86.0 supports IPv4/IPv6 CIDR in `NO_PROXY` (verified in curl docs); Go supports CIDR, optional ports, and `*` (verified in `httpproxy` docs). Python, wget, Java, and many libraries do not document CIDR support, so list explicit hostnames/IPs for portability.
- `NO_PROXY` does not resolve hostnames: `10.0.0.0/8` does not bypass `internal.example` even if that name resolves into `10.0.0.0/8`. List the hostname itself.
- `*` (curl, Go) bypasses the proxy for every host. Use only for debugging, not as a production setting.
- Case and empty values: set both lowercase and uppercase variants for compatibility; an empty `NO_PROXY=""` means "no bypass list", while an unset variable is different in some tools.
- For `NO_PROXY` to apply in a child process, the variable must be in that process's environment (shell, systemd unit, container, CI job).

### Per-tool configuration and common gotchas

- **git**: uses libcurl, so it honors `http_proxy`, `https_proxy`, `no_proxy`, and `ALL_PROXY`; also `git config --get http.proxy` and `git config --show-origin --get-regexp '^http\.'`. Remove stale config with `git config --global --unset http.proxy` (and `https.proxy`). Debug with `GIT_CURL_VERBOSE=1 git ls-remote https://example.com/repo.git` (prints headers; do not share raw output).
- **apt**: `/etc/apt/apt.conf.d/80proxy` with `Acquire::http::Proxy "http://proxy.example:3128";` and `Acquire::https::Proxy "http://proxy.example:3128";`; check with `apt-config dump | grep -i proxy`.
- **pip**: honors `HTTP_PROXY`/`HTTPS_PROXY`/`NO_PROXY` via requests/urllib3 and `--proxy`; inspect with `pip config list`.
- **npm**: `npm config get proxy`, `npm config get https-proxy`, `npm config get noproxy`; stale values in `~/.npmrc` are a classic cause of `ECONNREFUSED 127.0.0.1:7890` after leaving the office/VPN. Clear with `npm config delete proxy && npm config delete https-proxy`.
- **Go**: `net/http` `ProxyFromEnvironment` reads `HTTP_PROXY`, `HTTPS_PROXY`, and `NO_PROXY` (lowercase prioritized). `NO_PROXY` supports IPs, CIDRs, domains (leading dot = subdomains only), optional ports, and `*`. Loopback is never proxied. `GOPROXY` is a module mirror, not an HTTP forward proxy.
- **Python**: `requests` honors environment proxies by default (`trust_env=True`); `session.trust_env = False` ignores them; per-request `proxies={...}` overrides. `NO_PROXY` matching is hostname/domain-based; do not rely on CIDR. TLS: `REQUESTS_CA_BUNDLE` / `CURL_CA_BUNDLE`.
- **Node.js**: native `fetch` and `http`/`https` ignore proxy env vars unless enabled: Node 24+ supports `NODE_USE_ENV_PROXY=1` or `--use-env-proxy` (fetch from 24.0, `http`/`https` from 24.5). Older Node needs `undici`'s `EnvHttpProxyAgent`/`ProxyAgent` or client-specific config; `node-fetch`, `got`, and some versions of `axios` do not honor env vars by default.
- **Java**: JVM does not read proxy environment variables. Pass system properties:
  ```sh
  java -Dhttp.proxyHost=proxy.example -Dhttp.proxyPort=3128 \
       -Dhttps.proxyHost=proxy.example -Dhttps.proxyPort=3128 \
       -Dhttp.nonProxyHosts="localhost|127.0.0.1|*.corp.example" -jar app.jar
  ```
  `http.nonProxyHosts` is pipe-separated, supports `*` wildcards, and does not support CIDR; `https.nonProxyHosts` falls back to `http.nonProxyHosts`. `JAVA_TOOL_OPTIONS` applies flags to all JVMs (they print "Picked up JAVA_TOOL_OPTIONS" to stderr).
- **systemd services**: do not inherit your shell environment or `/etc/environment`. Use a drop-in:
  ```sh
  sudo systemctl edit myservice
  # [Service]
  # Environment="HTTPS_PROXY=http://proxy.example:3128" "NO_PROXY=localhost,127.0.0.1,.corp.example"
  sudo systemctl daemon-reload && sudo systemctl restart myservice
  ```
  Verify with `systemctl show myservice -p Environment` (values are visible; do not store secrets in unit files — use `EnvironmentFile=` with `chmod 600`).
- **Docker**: daemon proxy via `/etc/systemd/system/docker.service.d/http-proxy.conf` with `[Service]` and `Environment="HTTP_PROXY=..." "HTTPS_PROXY=..." "NO_PROXY=..."`, then `sudo systemctl daemon-reload && sudo systemctl restart docker`. Containers get proxy settings from `~/.docker/config.json` (`proxies.default`) or explicit `-e` flags. Check `docker info | grep -i proxy`.
- **wget**: reads `http_proxy`/`https_proxy`/`no_proxy` and `~/.wgetrc` (`use_proxy = on`, `no_proxy = ...`); no CIDR support.
- **macOS/Windows**: system proxy settings (`scutil --proxy`, `netsh winhttp show proxy`, Settings > Proxy) are separate from shell environment variables; browsers and WinHTTP use system settings while most CLIs read env vars. In PowerShell set `$env:HTTPS_PROXY`/`$env:NO_PROXY` and call `curl.exe` (the `curl` alias is `Invoke-WebRequest` in Windows PowerShell 5.1).

### TLS interception behind a proxy

```sh
curl -sS -v -o /dev/null https://example.com/ 2>&1 | grep -E 'issuer:|SSL certificate'
echo | openssl s_client -connect example.com:443 -servername example.com -showcerts 2>/dev/null \
  | grep -E '^ [0-9]+ (s|i):'
```
- If the issuer is a corporate CA rather than the expected public CA, the proxy is re-signing TLS. With the CA trusted, curl prints `SSL certificate verify ok`; without it, `(60) unable to get local issuer certificate` or `self-signed certificate in certificate chain`.
- Fix: obtain the corporate root CA through a trusted channel, verify its fingerprint, install it in the OS trust store (TLS page) and in runtimes that use their own bundle (`NODE_EXTRA_CA_CERTS`, `REQUESTS_CA_BUNDLE`, `SSL_CERT_FILE`, Java truststore). Alternatively, add the destination to `NO_PROXY` if direct egress is permitted by policy.
- Certificate-pinned clients fail behind interception by design; do not disable pinning to work around it.

## Solutions

### Safe default

1. Decide which destinations must be proxied and which must be direct. Write an explicit list (both cases):
   ```sh
   PROXY=http://proxy.corp.example:3128
   BYPASS="localhost,127.0.0.1,::1,.corp.example,corp.example,10.0.0.0/8,192.168.0.0/16,172.16.0.0/12,.svc,.cluster.local"
   export http_proxy="$PROXY" https_proxy="$PROXY" HTTP_PROXY="$PROXY" HTTPS_PROXY="$PROXY"
   export no_proxy="$BYPASS" NO_PROXY="$BYPASS"
   ```
   Keep credentials out of the URL in shared configs; use tool-specific auth prompts or secret injection. Remember that CIDR entries only help tools that support them, so include critical internal hostnames explicitly.
2. Verify the split with curl:
   ```sh
   curl -sS -v -o /dev/null https://example.com/ 2>&1 | grep -E 'Uses proxy|CONNECT|Trying'
   curl -sS -v -o /dev/null https://git.corp.example/ 2>&1 | grep -E 'Uses proxy|CONNECT|Trying'
   ```
   External hosts should show `CONNECT`/proxy; internal hosts should connect directly (no `CONNECT`).
3. Configure runtimes that do not inherit env:
   - Java: `-Dhttp.proxyHost=... -Dhttps.proxyHost=... -Dhttp.nonProxyHosts=...` or `JAVA_TOOL_OPTIONS`.
   - Node 24+: `NODE_USE_ENV_PROXY=1`; older Node: undici `EnvHttpProxyAgent`/`ProxyAgent` or app config.
   - systemd: `Environment=` drop-in or `EnvironmentFile=`; then restart the unit.
   - Docker: daemon systemd drop-in plus container proxy config.
   - npm/git: remove stale proxy config or set it to the current proxy.
4. Handle proxy auth: use `--proxy-user` with a prompt for curl, `--proxy-ntlm` / `--proxy-negotiate` for AD proxies, and configure credentials in the tool's own credential store. Avoid plaintext in scripts and unit files.
5. For corporate TLS interception, install the approved CA (TLS page) or add the host to `NO_PROXY` when policy permits direct access.
6. Re-test each tool in its real environment (shell, CI runner, systemd service, container) and clean up temporary overrides.

### Alternatives and trade-offs

- Explicit per-command flags (`curl -x`, `pip --proxy`, `npm --proxy`) vs global env vars: explicit flags are predictable and do not leak into child processes; env vars are convenient but affect every tool that reads them.
- `NO_PROXY=*` / `curl --noproxy '*'`: quick direct-path test; disables the proxy for everything, so never ship it in production configs.
- Transparent/network-level proxy: no client configuration, but per-host bypass is controlled by the network and TLS interception still needs CA trust; harder to debug because curl does not show a `CONNECT` line.
- PAC files: browsers and WinHTTP support them; curl and most CLIs do not. Use explicit proxy/`NO_PROXY` for CLIs or a PAC-evaluating wrapper.
- SOCKS proxy (`socks5h://`): remote DNS avoids local DNS leaks and resolves internal names at the proxy; `socks5://` resolves locally. Requires an app that supports SOCKS; SSH dynamic forwarding (`ssh -D 1080 -N user@bastion`) provides a local SOCKS5 endpoint.
- Per-tool config vs environment: env vars are the common denominator for curl/git/pip/Go; Java, Node, systemd, and Docker need explicit config. Centralize in configuration management so drift does not leave stale proxies.
- Removing the proxy for internal-only hosts via `NO_PROXY`: avoids TLS interception for internal traffic when direct egress exists; requires accurate bypass lists and network routing.

## Verify the fix

```sh
curl -sS -o /dev/null -w 'external=%{http_code} ip=%{remote_ip}\n' https://example.com/
curl -sS -o /dev/null -w 'internal=%{http_code} ip=%{remote_ip}\n' https://git.corp.example/
env -u http_proxy -u https_proxy -u HTTP_PROXY -u HTTPS_PROXY -u all_proxy -u ALL_PROXY \
  curl -sS -o /dev/null -w 'direct=%{http_code}\n' https://example.com/
curl -sS -v -o /dev/null https://example.com/ 2>&1 | grep -E 'Uses proxy|CONNECT|SSL certificate verify'
```
Passing: external requests show the expected proxy and `SSL certificate verify ok`; internal hosts connect directly; tool-specific checks succeed (Java app starts and reaches the API, Node service logs a 200, `systemctl show` lists the proxy env, `docker info` shows the proxy); no `-k`/`verify=False` exists in configs. Confirm `407` no longer appears and no credentials are printed in logs.

## Rollback and aftercare

- Remove exported variables from shell profiles/CI; revert systemd drop-ins (`sudo rm /etc/systemd/system/myservice.service.d/proxy.conf && sudo systemctl daemon-reload && sudo systemctl restart myservice`); restore Docker drop-in and restart Docker (restarts containers); delete stale `npm`/`git` proxy config; restore `/etc/apt/apt.conf.d/80proxy` from backup; remove a test CA when no longer needed (TLS page).
- Rotate proxy credentials if they were pasted into commands, committed, or logged.
- Keep `NO_PROXY` in configuration management and update it when new internal domains/services appear; audit proxy logs for unexpected internal traffic; document which tools require explicit proxy config.

## Common mistakes

- Embedding proxy credentials in URLs in repos, CI logs, or unit files; they leak through `ps`, history, and logs.
- Setting only uppercase `HTTP_PROXY` and expecting curl to proxy `http://` URLs (curl ignores uppercase `HTTP_PROXY` for http).
- Using CIDR in `NO_PROXY` with tools that do not support it (Python, wget, Java, many libraries) and assuming internal hosts bypass the proxy.
- Writing `NO_PROXY` with `http://` prefixes, paths, or ports and expecting matches.
- Leaving stale `npm config proxy` or `git config http.proxy` after leaving a VPN/office network.
- Expecting Java, Node, or systemd services to inherit shell proxy variables.
- Disabling TLS verification behind a corporate proxy instead of trusting the approved CA.
- Confusing `GOPROXY`/npm registry/apt mirror settings with HTTP forward proxy settings.
- Shipping `NO_PROXY=*` in production to "make it work".
- Using `socks5://` when remote DNS is required, so internal names fail to resolve locally.

## Official documentation

- [RFC Editor](https://www.rfc-editor.org/) — official protocol specifications and errata.
- [curl documentation](https://curl.se/docs/) — official curl options, errors and protocol behavior.
- [OpenSSL documentation](https://docs.openssl.org/) — official command and library reference for certificates and TLS.

## Related pages

- [DNS Resolution and Caching](./dns-resolution-and-caching.md)
- [TLS and Certificate Errors](./tls-certificate-errors.md)
- [HTTP Debugging with curl](./http-debugging-with-curl.md)
- [Connection Timeouts, Retries, Load Balancers and Intermittent Failures](./connection-timeouts-retries-and-intermittent.md)
- [Ports, Listeners and Host Firewalls](./ports-listeners-and-firewalls.md)
- [Packet Capture with tcpdump](./packet-capture-tcpdump.md)
