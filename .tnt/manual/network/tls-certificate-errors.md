---
title: TLS and Certificate Errors
domain: network
tags: [tls, ssl, certificates, openssl, s_client, curl, ca-bundle, trust-store, lets-encrypt, sni, hostname-mismatch, corporate-proxy]
symptoms:
  - "curl: (60) SSL certificate problem: unable to get local issuer certificate"
  - "SSL certificate OpenSSL verify result: unable to get local issuer certificate (20)"
  - "SSL certificate problem: certificate has expired"
  - "SSL certificate problem: self-signed certificate"
  - "curl: (60) SSL: no alternative certificate subject name matches target hostname"
  - "curl: (35) TLS connect error: error:0A00010B:SSL routines::wrong version number"
  - "x509: certificate signed by unknown authority"
  - "UNABLE_TO_VERIFY_LEAF_SIGNATURE / ERR_TLS_CERT_ALTNAME_INVALID"
  - "handshake failure / tlsv1 alert protocol version / unknown ca"
  - "certificate works in a browser but not curl, or works on one machine only"
risk: medium
---

# TLS and Certificate Errors

## When to use

Use this page for HTTPS/TLS failures from curl, openssl, browsers, Go, Node, Python, or Java: expired, incomplete, self-signed, or wrong-name certificates; corporate TLS interception; TLS version/cipher mismatch; SNI and client certificate problems; and "works on one backend but not another". The goal is to decide which side must change: the server's certificate chain/name, the client's trust store or clock, or a network middlebox.

## 30-second triage

1. Read the certificate block curl saw:
   ```sh
   curl -sS -v -o /dev/null --max-time 10 https://example.com/ 2>&1 \
     | sed -n '/Server certificate:/,/SSL certificate verify/p'
   ```
   Healthy shows `subject:`, `start date:`, `expire date:`, `issuer:`, `subjectAltName: "example.com" matches cert's "example.com"`, and `SSL certificate verify ok.` Alternatively:
   ```sh
   curl -sS -o /dev/null -w 'code=%{http_code} verify=%{ssl_verify_result}\n' https://example.com/
   ```
   `verify=0` means OpenSSL verification succeeded; non-zero is an OpenSSL verify code (10 expired, 18 self-signed, 20 issuer unknown, 62 hostname mismatch).
2. Inspect the served chain and dates with openssl:
   ```sh
   echo | openssl s_client -connect example.com:443 -servername example.com \
     -showcerts 2>/dev/null | openssl x509 -noout -subject -issuer -dates -ext subjectAltName
   echo | openssl s_client -connect example.com:443 -servername example.com \
     -showcerts 2>/dev/null | grep -c 'BEGIN CERTIFICATE'
   ```
   Chain count of 2 or more is typical (leaf + intermediate); 1 suggests the server is not sending its intermediate.
3. Decision: "unable to get local issuer" with chain count 1 -> server chain fix; chain complete but verification fails -> client trust store or interception; expired -> renew and reload; hostname mismatch -> SAN or URL; `wrong version number` / `handshake failure` -> wrong port/scheme or protocol mismatch.

## Stop the bleeding

- Do not ship `curl -k` / `--insecure`, `NODE_TLS_REJECT_UNAUTHORIZED=0`, `verify=False`, or `InsecureSkipVerify: true` as the fix. They disable authentication and hide interception. If any of these exist in code or CI, revert them and fix trust properly.
- For a single failing internal client, keep verification on and trust only the specific CA or certificate:
  ```sh
  curl --cacert /path/to/corp-ca.pem https://internal.example.com/
  ```
  This is a per-command stopgap; roll the CA into the trust store for the actual service.
- **DANGER**: installing a root CA into the system trust store changes the trust boundary for every application on the host. Before doing it, obtain the CA from a trusted channel, verify its fingerprint out of band, and record what you added so it can be removed. Never install a CA copied from an error page or chat message.
- If the issuer is an unexpected corporate/interception CA, do not bypass it: confirm with the network/security team whether TLS inspection is intended on this network path.
- Before renewing or overwriting a certificate, save evidence: the `openssl s_client -showcerts` output and `-dates` output (public certificates only, never private keys).

## Root cause and investigation

### Decode the exact error

| Error text | Likely cause |
| --- | --- |
| `(60) ... unable to get local issuer certificate (20)` / `SSL certificate problem: unable to get local issuer certificate` | Server omitted intermediate, or client lacks the issuing root/CA |
| `certificate has expired (10)` | Leaf or intermediate expired, or client clock is wrong |
| `self-signed certificate (18)` / `self-signed certificate in certificate chain` | Self-signed/internal CA not in trust store, or TLS interception |
| `SSL: no alternative certificate subject name matches target hostname 'x'` | Certificate SAN does not include the requested hostname |
| `(35) TLS connect error: ... wrong version number` | TLS sent to a plain-HTTP port (for example `https://host:80`), or a proxy/scheme mismatch |
| `(35) ... tlsv1 alert protocol version` / `handshake failure` | No common TLS version/cipher (old server or hardened client) |
| `(35) ... unknown ca` / Go `x509: certificate signed by unknown authority` | Client does not trust the issuer |
| Node `UNABLE_TO_VERIFY_LEAF_SIGNATURE`, `SELF_SIGNED_CERT_IN_CHAIN`, `CERT_HAS_EXPIRED` | Same trust/expiry causes in Node's TLS stack |
| Python `SSLCertVerificationError: ... unable to get local issuer certificate` | Python's CA bundle lacks the issuer |
| `(7)` or timeout before any TLS output | TCP failure, not TLS; see ports/routing pages |
| `(35) Recv failure: Connection reset by peer` during handshake | Middlebox/SNI filtering, firewall, or server crash |

Note: curl 8.18+ may print `curl: (60) SSL certificate OpenSSL verify result: certificate has expired (10)` where older curl printed `curl: (60) SSL certificate problem: certificate has expired`. The cause is the same; read the reason and the number in parentheses.

### Inspect certificate, chain, and protocol

```sh
echo | openssl s_client -connect example.com:443 -servername example.com -brief
echo | openssl s_client -connect example.com:443 -servername example.com \
  -verify_hostname example.com -verify_return_error 2>&1 | grep -E 'Verify return code|verify error'
echo | openssl s_client -connect example.com:443 -servername example.com -tls1_2 2>&1 | grep -E 'Protocol|Cipher|Verify return'
echo | openssl s_client -connect example.com:443 -servername example.com -tls1_3 2>&1 | grep -E 'Protocol|Cipher|Verify return'
echo | openssl s_client -connect example.com:443 -servername example.com -alpn h2,http/1.1 -brief 2>&1 | head -8
```
- `-servername` sets SNI. Connecting by IP without `-servername` returns the default vhost certificate and is a common false alarm. curl sends the URL hostname as SNI automatically; `--resolve host:443:ip` keeps SNI/Host intact.
- `-verify_hostname` checks the SAN explicitly; a mismatch prints `verify error:num=62:hostname mismatch`.
- `-tls1_2` / `-tls1_3` isolate protocol-version failures. Modern servers should support TLS 1.2 and 1.3.
- `-alpn h2,http/1.1` shows which application protocol the server selects.

Expiry checks for scripts:
```sh
echo | openssl s_client -connect example.com:443 -servername example.com 2>/dev/null \
  | openssl x509 -noout -dates -checkend 604800
```
`-checkend 604800` exits 0 if the certificate is valid for at least 7 more days, and 1 with `Certificate will expire` otherwise (`-checkend 0` tests already expired). Also check the clock: `date -u`, `timedatectl` on Linux, `w32tm /query /status` on Windows, `sntp`/`chronyc tracking` if available. A skewed clock produces "not yet valid" or "expired" errors on valid certs.

### Chain, intermediates, and reloads

- Servers must send the leaf plus intermediate(s); root certificates are normally in client trust stores. Missing intermediate shows chain count 1 and fails on curl/Go/Java/Python even if a browser with a cached intermediate succeeds.
- Check every backend behind a load balancer, because one stale node causes intermittent failures:
  ```sh
  for ip in 203.0.113.10 203.0.113.11; do
    echo "== $ip =="
    echo | openssl s_client -connect "$ip:443" -servername example.com 2>/dev/null \
      | openssl x509 -noout -subject -dates
  done
  ```
- After renewal, reload the server; old certificates can stay in memory until reload/restart: `sudo nginx -t && sudo systemctl reload nginx` or `sudo apachectl configtest && sudo systemctl reload apache2` (or `httpd`).
- Let's Encrypt/certbot: `sudo certbot certificates` lists cert names and expiry; `sudo certbot renew --dry-run` tests renewal; check the timer (`systemctl list-timers | grep -i certbot`). ACME HTTP-01 challenges fail if port 80 is blocked or redirected incorrectly; DNS-01 needs DNS API credentials.

### Trust stores and interception

- curl on Linux (OpenSSL build) prints `CAfile:` and `CApath:` in `-v`; on this class of system they are `/etc/ssl/certs/ca-certificates.crt` and `/etc/ssl/certs`. Environment overrides: `SSL_CERT_FILE`, `SSL_CERT_DIR`, `CURL_CA_BUNDLE`.
- Debian/Ubuntu system trust: copy a PEM CA to `/usr/local/share/ca-certificates/<name>.crt` and run `sudo update-ca-certificates`.
- RHEL/Fedora/Rocky: copy to `/etc/pki/ca-trust/source/anchors/<name>.pem` and run `sudo update-ca-trust extract`.
- Per-runtime overrides: Python requests `REQUESTS_CA_BUNDLE` (or `CURL_CA_BUNDLE`), Node `NODE_EXTRA_CA_CERTS=/path/ca.pem` (read at process start), Go system roots plus `SSL_CERT_FILE` on Linux, Java truststore via `keytool -importcert` or `-Djavax.net.ssl.trustStore`.
- macOS: Keychain Access, or `security find-certificate`; installing a CA: `sudo security add-trusted-cert -d -r trustRoot -k /Library/Keychains/System.keychain corp-ca.pem` (**DANGER**: admin-level trust change; verify the file first). Note macOS ships LibreSSL for `/usr/bin/openssl`; some flags such as `-brief` may be missing, so use `curl -v` or a Homebrew OpenSSL.
- Windows: `certutil -addstore -f Root corp-ca.cer` in an elevated prompt, or PowerShell `Import-Certificate -FilePath corp-ca.cer -CertStoreLocation Cert:\LocalMachine\Root` (**DANGER**: machine-wide trust change). Firefox keeps its own trust store in addition to the OS store.
- Interception check: if `curl -v` shows an issuer you do not expect (for example a corporate TLS inspection CA) and the server team confirms the origin certificate is publicly trusted, the proxy is re-signing traffic. The fix is to trust the approved corporate CA in the clients that need it, or to bypass the proxy for that host via `NO_PROXY` when policy allows. Certificate pinning will fail behind interception by design; do not disable pinning.
- Client certificates: `curl --cert client.pem --key client.key https://host/` (or PKCS#12 `--cert client.p12`); `openssl s_client -cert ... -key ...`. Errors like `certificate required` or `bad certificate` point to missing or untrusted client certs on the server side.

## Solutions

### Safe default

1. Run the triage commands and write down: error reason/code, issuer, SAN, dates, chain count, and whether every backend agrees.
2. Fix the server when the problem is server-side:
   - Missing intermediate: configure the full chain (leaf + intermediate) in nginx/apache/HAProxy/LB; reload; confirm chain count >= 2 and `Verify return code: 0 (ok)`.
   - Expired: renew (certbot/ACME or internal CA), install the new files, reload every server/LB instance, and confirm with `-checkend 0`.
   - Wrong hostname: reissue with all names in `subjectAltName` (CN is ignored by modern clients); fix the URL or vhost if the hostname is wrong.
   - Protocol/cipher: enable TLS 1.2 and 1.3 on the server, remove TLS 1.0/1.1 and obsolete ciphers, then test with `-tls1_2` and `-tls1_3`.
   - Wrong port/scheme: use `https://` only on a TLS listener; `wrong version number` usually means plain HTTP was expected on that port.
3. Fix the client trust when the server chain is valid but uses a private CA:
   ```sh
   # Debian/Ubuntu, after verifying the CA fingerprint out of band
   sudo cp corp-ca.crt /usr/local/share/ca-certificates/corp-ca.crt
   sudo update-ca-certificates
   curl -sS -o /dev/null -w 'code=%{http_code} verify=%{ssl_verify_result}\n' https://internal.example.com/
   ```
   For a single service, prefer an app-scoped trust setting (for example a systemd drop-in with `SSL_CERT_FILE=` or `NODE_EXTRA_CA_CERTS=`) over a machine-wide install.
4. Fix the clock: `sudo timedatectl set-ntp true`, then `timedatectl status`.
5. Verify with curl, openssl, and the real client runtime (Go/Node/Python/Java or browser), including every backend IP behind the LB.

### Alternatives and trade-offs

- `curl -k` / `--insecure`: only for a controlled local test to confirm the error is certificate-related. Never in production or CI; it disables both chain and hostname checks.
- `--cacert` / `--capath` per command: good for testing a new CA or a pinned internal CA without touching system state; must be configured for every service that needs it.
- `--pinnedpubkey sha256//...`: strong protection for high-value clients, but breaks on key rotation unless the same key is reused; high maintenance.
- `openssl s_client -CAfile corp-ca.pem -verify_return_error`: test a private CA end to end without installing it.
- System trust store vs app-specific env: system-wide fixes every tool but has the largest blast radius; app-specific limits scope but must be repeated per service/container/CI job.
- Trusting a corporate interception CA vs bypassing the proxy for that host: trusting is required if inspection is mandated; bypassing avoids interception risk if direct egress is permitted by policy. Decide with security, not by disabling checks.
- DNS-over-HTTPS / ECH can change what a middlebox sees; not a substitute for fixing certificate trust.

## Verify the fix

```sh
curl -sS -o /dev/null -w 'code=%{http_code} verify=%{ssl_verify_result}\n' https://example.com/
echo | openssl s_client -connect example.com:443 -servername example.com -verify_return_error 2>&1 \
  | grep -E 'Verify return code|verify error'
echo | openssl s_client -connect example.com:443 -servername example.com 2>/dev/null \
  | openssl x509 -noout -enddate -checkend 604800
```
Passing: curl prints `200 verify=0`; openssl prints `Verify return code: 0 (ok)`; `-checkend 604800` exits 0 with `Certificate will not expire`; the actual application client succeeds without `-k`/`verify=False`; and the same checks pass against each backend IP.

## Rollback and aftercare

- Server certificate rollback: keep the previous cert/key pair (root-only permissions) until the new one is verified; restore the files and reload the server. Remove old private keys securely once confirmed.
- Remove a mistakenly installed CA:
  ```sh
  sudo rm /usr/local/share/ca-certificates/corp-ca.crt && sudo update-ca-certificates --fresh
  # RHEL/Fedora:
  sudo rm /etc/pki/ca-trust/source/anchors/corp-ca.pem && sudo update-ca-trust extract
  ```
  **DANGER**: verify no service depends on that CA before removing it.
- Remove `--cacert`/env overrides that were only for testing; re-enable verification everywhere (search code/config for `verify=False`, `InsecureSkipVerify`, `NODE_TLS_REJECT_UNAUTHORIZED`, `-k`).
- Add expiry monitoring (`-checkend 1209600` = 14 days) and auto-renew timers; document private CA expiry and rotation; ensure reload hooks run after renewal.

## Common mistakes

- Shipping `-k`, `verify=False`, or `NODE_TLS_REJECT_UNAUTHORIZED=0` to make errors disappear.
- Installing a root CA without verifying its fingerprint or recording its origin.
- Fixing only one server behind a load balancer, leaving one stale node.
- Renewing a certificate but not reloading the web server or updating the LB.
- Serving only the leaf certificate (missing intermediate), which fails on curl/Go/Java/Python even if a browser works.
- Relying on the Common Name instead of `subjectAltName`; modern clients ignore CN.
- Editing `/etc/ssl/certs/ca-certificates.crt` directly instead of using `update-ca-certificates`.
- Testing with `openssl s_client` by IP without `-servername`, or ignoring clock skew on suspended VMs/containers.
- Using `https://host:80` or TLS on a plain-HTTP port and misreading the error.
- Disabling TLS 1.2 on clients to talk to an old server instead of fixing the server.

## Official documentation

- [RFC Editor](https://www.rfc-editor.org/) — official protocol specifications and errata.
- [curl documentation](https://curl.se/docs/) — official curl options, errors and protocol behavior.
- [OpenSSL documentation](https://docs.openssl.org/) — official command and library reference for certificates and TLS.

## Related pages

- [HTTP Debugging with curl](./http-debugging-with-curl.md)
- [Proxies and NO_PROXY](./proxies-and-no-proxy.md)
- [Ports, Listeners and Host Firewalls](./ports-listeners-and-firewalls.md)
- [DNS Resolution and Caching](./dns-resolution-and-caching.md)
- [Connection Timeouts, Retries, Load Balancers and Intermittent Failures](./connection-timeouts-retries-and-intermittent.md)
- [Packet Capture with tcpdump](./packet-capture-tcpdump.md)
