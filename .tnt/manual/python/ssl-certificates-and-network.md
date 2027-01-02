---
title: SSL Certificates, Proxies, and Network Trust
domain: python
tags: [ssl, tls, certificates, certifi, truststore, pip, uv, requests, proxy, corporate, https, ca-bundle]
symptoms:
  - "[SSL: CERTIFICATE_VERIFY_FAILED] certificate verify failed: unable to get local issuer certificate"
  - "SSLError: HTTPSConnectionPool(host='pypi.org', port=443): Max retries exceeded"
  - "Could not fetch URL https://pypi.org/simple/...: There was a problem confirming the ssl certificate"
  - "certificate verify failed: self-signed certificate in certificate chain"
  - "certificate verify failed: certificate has expired"
  - "urllib.error.URLError: <urlopen error [SSL: CERTIFICATE_VERIFY_FAILED]>"
  - "pip SSL error behind corporate proxy / Zscaler / TLS inspection"
  - "pip SSL 证书错误 / 公司代理证书 / HTTPS 证书验证失败"
risk: medium
---

# SSL Certificates, Proxies, and Network Trust

## When to use

Use this page when pip, uv, conda, `requests`, `urllib`, or `httpx` fail TLS certificate verification, especially behind a corporate proxy that performs TLS inspection, with an internal package index that uses a private CA, or on a fresh macOS python.org installation. The goal is to restore HTTPS trust properly through the OS trust store or an explicit CA bundle, not to disable verification.

## 30-second triage

1. Capture the exact TLS error from the tool that fails:

   ```sh
   python3 -m pip install --dry-run -v requests 2>&1 | tail -30
   ```

   Look for the host, the failing check (`unable to get local issuer certificate`, `self-signed certificate in certificate chain`, `certificate has expired`, hostname mismatch), and whether a proxy is involved.

2. Inspect proxy, certificate, and config environment variables:

   ```sh
   env | grep -iE 'proxy|ssl_cert|requests_ca_bundle|curl_ca_bundle|pip_cert|pip_index|pip_trusted' || true
   python3 -m pip config debug
   python3 -c 'import ssl, certifi; print(ssl.get_default_verify_paths()); print(certifi.where())'
   ```

   Healthy: proxy variables match your network (or are unset on a direct connection), `pip config debug` shows the intended index and cert settings, and `certifi.where()` points to an existing PEM file.

3. Inspect the certificate chain the server actually presents:

   ```sh
   openssl s_client -connect pypi.org:443 -servername pypi.org -showcerts </dev/null 2>/dev/null | openssl x509 -noout -issuer -subject -dates
   ```

   If the issuer is a corporate CA (for example Zscaler, Netskope, or your company root), traffic is being inspected and that root CA must be trusted. If the issuer is a public CA and dates are invalid, check the system clock. If the issuer is self-signed and unexpected, stop and investigate the network or internal mirror before trusting it.

## Stop the bleeding

- Do not add `--trusted-host pypi.org --trusted-host files.pythonhosted.org`, `verify=False`, or `ssl._create_unverified_context()` as a permanent fix. Those options disable man-in-the-middle protection and hide the real trust problem. A one-off `--trusted-host` is acceptable only as a diagnostic to prove the TLS layer is the blocker, never in committed config, Dockerfiles, or CI.
- Save the presented chain before changing trust stores: `openssl s_client -connect pypi.org:443 -servername pypi.org -showcerts </dev/null > /tmp/chain.pem 2>/dev/null`.
- Back up any bundle or config file before editing (`cp ~/.config/pip/pip.conf ~/.config/pip/pip.conf.bak.$(date +%F)`), and never hand-edit `/etc/ssl/certs/ca-certificates.crt`; use the OS trust-store tooling.
- Test with stale overrides cleared in the current shell:

  ```sh
  unset REQUESTS_CA_BUNDLE CURL_CA_BUNDLE SSL_CERT_FILE SSL_CERT_DIR PIP_CERT
  ```

  If the error changes or disappears, a stale or incomplete bundle path in the environment is the cause.
- **DANGER**: `pip config set global.trusted-host pypi.org` or `conda config --set ssl_verify false` writes a permanent verification bypass. Do not use them as a workaround; remove them if you find them.

## Root cause and investigation

Python's TLS trust is fragmented: each tool loads certificates from a different place, so fixing one does not fix the others.

| Tool | Default trust source | Main overrides |
| --- | --- | --- |
| stdlib `ssl` / `urllib` | OpenSSL default paths (`/etc/ssl/certs` on Linux; bundled OpenSSL paths on macOS; Windows cert stores) | `SSL_CERT_FILE`, `SSL_CERT_DIR` |
| pip 24.2+ | certifi plus system certificates (via `truststore`) | `--cert`, `PIP_CERT`, `REQUESTS_CA_BUNDLE`, `CURL_CA_BUNDLE`, `--use-deprecated=legacy-certs` |
| `requests` | certifi bundle (`certifi.where()`) | `REQUESTS_CA_BUNDLE`, `CURL_CA_BUNDLE`, `verify="/path/ca.pem"` |
| `httpx` | certifi (or system with truststore integration) | `SSL_CERT_FILE`, `SSL_CERT_DIR`, `verify=` |
| uv | bundled roots by default | `--system-certs` / `UV_SYSTEM_CERTS=1` to load the platform store; `--allow-insecure-host` bypasses a host |
| conda | its own `cacert.pem` | `conda config --set ssl_verify /path/ca.pem` |

**Corporate TLS inspection.** Run the `openssl s_client` check from triage. When the issuer is your organization's root CA, obtain the root certificate from IT (PEM or `.crt`) and install it into the OS trust store, or build a combined bundle containing public roots plus the corporate root. Never trust an intercepting certificate you cannot verify out-of-band with IT.

**Missing certificates on macOS python.org builds.** The python.org installer ships its own OpenSSL and does not automatically use the macOS Keychain, so HTTPS fails with `unable to get local issuer certificate` until you run the bundled script:

```sh
ls /Applications/Python*/Install\ Certificates.command
/Applications/Python\ 3.15/Install\ Certificates.command
```

Adjust the version directory to the installed Python (for example `Python 3.14`). The script installs/updates `certifi` and links the framework's `cert.pem`. Homebrew Python and macOS system Python use their own OpenSSL and trust paths, so run the check per interpreter.

**Proxy configuration.** Most tools read `HTTPS_PROXY`/`HTTP_PROXY`/`NO_PROXY` and their lowercase variants; pip also has `--proxy` and `global.proxy`. Confirm what the process sees, especially under `sudo` (which strips environment variables) or in cron/systemd/CI:

```sh
env | grep -iE '^(https?_proxy|no_proxy|all_proxy)=' || true
curl -sSI -x "${HTTPS_PROXY:-}" https://pypi.org/simple/ | head -3
```

Set `NO_PROXY` for internal hosts and mirrors (`NO_PROXY=localhost,127.0.0.1,.corp.example,internal-mirror.corp.example`). If `sudo pip` is unavoidable on a server, configure the proxy in `/etc/pip.conf` or `/root/.config/pip/pip.conf` instead of relying on your user environment.

**Expired certificates or clock skew.** `certificate has expired` or `certificate is not yet valid` often means the machine clock is wrong (VM resumed from suspend, broken NTP, container time drift). Check `date -u`; on Linux `timedatectl status` shows NTP sync state.

**Hostname mismatch.** `Hostname mismatch, certificate is not valid for 'pypi.org'` usually indicates a captive portal, DNS hijack, or a proxy that intercepts without a trusted cert. Check `curl -v https://pypi.org/simple/` and DNS resolution (`getent hosts pypi.org`).

**Environment variables pointing at the wrong bundle.** `Could not find a suitable TLS CA certificate bundle, invalid path: ...` or OpenSSL `no such file` means `REQUESTS_CA_BUNDLE`, `PIP_CERT`, or `SSL_CERT_FILE` names a file that does not exist. Check the paths printed by `pip config debug` and `env`.

**Internal mirror with a private CA.** Prefer HTTPS with a CA installed in the OS store or passed with `--cert`. Use `--trusted-host` only for an isolated lab host that cannot present a valid certificate, and document the exception.

## Solutions

### Safe default

1. Install the corporate or internal root CA into the OS trust store (this is the cleanest fix because pip 24.2+, system tools, uv with `--system-certs`, and most libraries consult it):

   ```sh
   # Debian/Ubuntu
   sudo cp corporate-root-ca.crt /usr/local/share/ca-certificates/corporate-root-ca.crt
   sudo update-ca-certificates
   ```

   ```sh
   # RHEL/Fedora/CentOS
   sudo cp corporate-root-ca.crt /etc/pki/ca-trust/source/anchors/corporate-root-ca.crt
   sudo update-ca-trust extract
   ```

   ```sh
   # macOS (System keychain; prompts for admin)
   sudo security add-trusted-cert -d -r trustRoot -k /Library/Keychains/System.keychain corporate-root-ca.crt
   ```

   ```powershell
   # Windows (elevated PowerShell)
   Import-Certificate -FilePath .\corporate-root-ca.crt -CertStoreLocation Cert:\LocalMachine\Root
   ```

   Then verify with `curl -sSI https://pypi.org/simple/ | head -3` and `python3 -m pip install --dry-run --no-cache-dir requests`.

2. For tools that use their own bundle (requests/certifi, conda, or pip when system certs are not used), build a combined PEM bundle from the public roots plus the corporate root:

   ```sh
   python3 - <<'PY'
   import certifi, pathlib
   public = pathlib.Path(certifi.where()).read_text(encoding="utf-8")
   corporate = pathlib.Path("corporate-root-ca.crt").read_text(encoding="utf-8")
   out = pathlib.Path.home() / ".config" / "ca-bundle.pem"
   out.parent.mkdir(parents=True, exist_ok=True)
   out.write_text(public.rstrip() + "\n" + corporate, encoding="utf-8")
   print(out)
   PY
   ```

   Point the tools at it (add exports to your shell profile only after testing in the current shell):

   ```sh
   export PIP_CERT="$HOME/.config/ca-bundle.pem"
   export REQUESTS_CA_BUNDLE="$HOME/.config/ca-bundle.pem"
   export SSL_CERT_FILE="$HOME/.config/ca-bundle.pem"
   python3 -m pip config set global.cert "$HOME/.config/ca-bundle.pem"
   ```

   `CURL_CA_BUNDLE` is also honored by pip and requests; `SSL_CERT_DIR` is an alternative for a hashed certificate directory on Linux.

3. Configure the proxy and index persistently in pip config. Linux/macOS user file `~/.config/pip/pip.conf`, Windows `%APPDATA%\pip\pip.ini`:

   ```ini
   [global]
   index-url = https://pypi.org/simple
   cert = /home/you/.config/ca-bundle.pem
   proxy = http://proxy.corp.example:8080
   ```

   Set proxy environment variables for the session as well:

   ```sh
   export HTTPS_PROXY="http://proxy.corp.example:8080"
   export HTTP_PROXY="http://proxy.corp.example:8080"
   export NO_PROXY="localhost,127.0.0.1,.corp.example,internal-mirror.corp.example"
   ```

4. Tell uv to use the platform trust store (after installing the CA into the OS store):

   ```sh
   uv --system-certs pip install requests
   export UV_SYSTEM_CERTS=1
   uv pip install requests
   ```

   For an internal mirror, pass its URL with `uv pip install --default-index https://mirror.corp.example/simple` (or configure it in `pyproject.toml`/`uv.toml`).

5. For conda, point it at the bundle (or the OS store):

   ```sh
   conda config --show ssl_verify
   conda config --set ssl_verify "$HOME/.config/ca-bundle.pem"
   ```

### Alternatives and trade-offs

- **`truststore` package**: makes Python's `ssl`/`requests`/`httpx` use the operating system trust store directly. pip 24.2+ already uses system certificates via truststore. For applications, `import truststore; truststore.inject_into_ssl()` avoids shipping a separate CA file. Trade-off: depends on the OS store being correct and on platform support; env vars like `REQUESTS_CA_BUNDLE` still take precedence when set.
- **Per-command `--cert` / `pip config global.cert`**: scoped, no environment pollution, easy to audit; only affects pip. Use it when you cannot modify the OS trust store.
- **Combined bundle via environment variables**: works without admin rights and across tools; trade-off is having to rebuild the bundle when certifi or the system roots rotate, and GUI apps/cron may not inherit shell exports.
- **macOS `Install Certificates.command`**: required baseline for python.org builds; does not cover Homebrew Python or corporate roots by itself.
- **`--trusted-host` / `verify=False` / `ssl_verify: false`**: **DANGER** security bypass; allows man-in-the-middle interception. Acceptable only for an isolated internal host with no sensitive traffic and explicit security approval, never as a permanent setting on a developer machine or in CI.
- **Internal HTTP mirror**: avoids certificate setup but sends package metadata and tokens in cleartext; not recommended unless the network segment is fully isolated and authenticated by other means.
- **Proxy environment variables versus pip config**: env vars are per shell/session and easy to test; config files are durable for services and `sudo`. Configure both consistently so interactive and automated runs behave the same.

## Verify the fix

```sh
curl -sSI https://pypi.org/simple/ | head -3
python3 -m pip install --dry-run --no-cache-dir requests
python3 - <<'PY'
import ssl, urllib.request, certifi
print(ssl.get_default_verify_paths())
print("certifi:", certifi.where())
with urllib.request.urlopen("https://pypi.org/simple/", timeout=10) as r:
    print("urllib status:", r.status)
PY
```

Passing result: curl returns HTTP 200/301, pip resolves without `SSLError`/retry lines, and urllib prints `urllib status: 200` with no warnings. Also test each tool you use (`uv pip install --dry-run requests`, `conda search --override-channels -c conda-forge numpy` if conda is in use, and a `requests.get` call) because each may consult a different trust source. Confirm no `InsecureRequestWarning` or `--trusted-host` appears in verbose output.

## Rollback and aftercare

- Remove an installed CA from the OS store only if you added it: Debian/Ubuntu `sudo rm /usr/local/share/ca-certificates/corporate-root-ca.crt && sudo update-ca-certificates --fresh`; RHEL/Fedora `sudo rm /etc/pki/ca-trust/source/anchors/corporate-root-ca.crt && sudo update-ca-trust extract`; macOS `security delete-certificate -c "<CA common name>" /Library/Keychains/System.keychain`; Windows remove it from Trusted Root Certification Authorities in `certlm.msc`. **DANGER**: removing the wrong root CA breaks other applications; verify subject and fingerprint first.
- Unset temporary environment variables and restore shell backups; remove pip settings with `python3 -m pip config unset global.cert` (or edit `pip.conf`); reset conda with `conda config --remove-key ssl_verify`.
- If you appended a CA directly to certifi's `cacert.pem`, restore it by reinstalling certifi (`python3 -m pip install --force-reinstall certifi`) rather than leaving a locally modified package.
- Aftercare: document the proxy variables, CA bundle path, and internal index in onboarding docs and CI secrets/config; centralize CA installation in MDM or a bootstrap script; track corporate root expiry; test pip, uv, requests, and conda after any trust change.

## Common mistakes

- Copying `--trusted-host pypi.org --trusted-host files.pythonhosted.org` into every command or `pip.conf`; verification is disabled permanently and silently.
- Setting `verify=False` in `requests` and suppressing `InsecureRequestWarning`.
- Editing `certifi/cacert.pem` in place; the change disappears on the next certifi upgrade and breaks package integrity assumptions.
- Setting `SSL_CERT_FILE` to a bundle containing only the corporate CA, which removes all public roots and breaks every other HTTPS site.
- Forgetting to run `update-ca-certificates` or `update-ca-trust` after copying a CA into the OS directory.
- Running `sudo pip` without proxy environment variables; `sudo` strips them.
- Fixing pip only and assuming `requests`, `uv`, or conda will also trust the new CA; each tool has its own store.
- Ignoring an expired certificate caused by clock skew or an expired corporate root.
- Using an internal HTTP mirror with credentials in the URL, leaking credentials into logs and config files.

## Official documentation

- [pip: HTTPS Certificates](https://pip.pypa.io/en/stable/topics/https-certificates/) — `--cert`, `PIP_CERT`, `REQUESTS_CA_BUNDLE`, system certificate support since pip 24.2, and `--use-deprecated=legacy-certs`.
- [requests: SSL Cert Verification](https://requests.readthedocs.io/en/latest/user/advanced/) — `REQUESTS_CA_BUNDLE`, `CURL_CA_BUNDLE`, the `verify` parameter, and proxy configuration.
- [ssl — TLS/SSL wrapper for socket objects](https://docs.python.org/3/library/ssl.html) — `ssl.get_default_verify_paths()`, `SSL_CERT_FILE`/`SSL_CERT_DIR`, and `create_default_context()`.

## Related pages

- [pip, pipx, and uv Package Management](./pip-pipx-uv-packages.md)
- [Wheels, C Extensions, and Build Tools](./wheels-and-c-extensions.md)
- [Proxy and TLS Certificate Trust](../dev/proxy-and-tls-trust.md)
- [HTTP Debugging with curl](../network/http-debugging-with-curl.md)
