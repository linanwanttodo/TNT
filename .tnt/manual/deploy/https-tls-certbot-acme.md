---
title: "HTTPS, TLS Certificates, and Certbot/ACME"
domain: deploy
tags: [https, tls, ssl, certificate, certbot, letsencrypt, acme, fullchain, renewal, mixed-content, hsts, openssl, chain]
symptoms:
  - "NET::ERR_CERT_DATE_INVALID or certificate has expired"
  - "NET::ERR_CERT_AUTHORITY_INVALID or unable to get local issuer certificate"
  - "NET::ERR_CERT_COMMON_NAME_INVALID or certificate is not valid for the requested name"
  - "certbot renew fails: Timeout during connect (likely firewall problem) or Invalid response from http://.../.well-known/acme-challenge/"
  - "Mixed Content: The page at https://... was loaded over HTTPS, but requested an insecure resource http://..."
  - "ssl_client: wrong version number / no protocols available / handshake failure"
  - "Let's Encrypt rate limit exceeded: too many certificates already issued"
risk: high
---

# HTTPS, TLS Certificates, and Certbot/ACME

## When to use

You are enabling HTTPS for a domain, renewing or troubleshooting a certificate, moving from HTTP to HTTPS, or diagnosing browser/curl TLS errors and mixed-content warnings. This page covers Let's Encrypt via certbot, Caddy's automatic HTTPS, chain and renewal failures, and safe HSTS rollout. For client-side trust stores (corporate proxy CA, `curl`/`git`/`npm`), see [Proxy and TLS Certificate Trust](../dev/proxy-and-tls-trust.md).

## 30-second triage

1. See what certificate the server actually presents, and when it expires:
   ```sh
   openssl s_client -connect example.com:443 -servername example.com </dev/null 2>/dev/null \
     | openssl x509 -noout -subject -issuer -dates -ext subjectAltName
   ```
   Check that the SAN contains every hostname you use (`example.com`, `www.example.com`) and that `notAfter` is in the future.
2. Check the chain and trust result:
   ```sh
   echo | openssl s_client -connect example.com:443 -servername example.com 2>/dev/null | grep 'Verify return code'
   curl -sSI --max-time 10 https://example.com | head -1
   ```
   `Verify return code: 0 (ok)` and `HTTP/2 200` (or `HTTP/1.1 200`) is healthy. `20`/`21` means an incomplete chain or untrusted issuer; `10` means expired.
3. Inventory local certificates and renewal timers:
   ```sh
   sudo certbot certificates
   systemctl list-timers --all | grep -Ei 'certbot|snap'
   ```
   Decide: no certificate → issue one; expired → renew and fix the timer; wrong names → reissue with the right `-d` list; browser-only failure → mixed content or HSTS; command-line-only failure → client trust store.

## Stop the bleeding

If a certificate has expired and the site must return quickly, renew only the affected lineage rather than everything:

```sh
sudo certbot renew --cert-name example.com --force-renewal
sudo nginx -t && sudo systemctl reload nginx    # or: sudo systemctl reload apache2
sudo certbot certificates | grep -A3 'Certificate Name: example.com'
```

**DANGER:** `--force-renewal` bypasses Let's Encrypt's duplicate-certificate rate limit check (about 5 duplicate certificates per week per domain). Never put `--force-renewal` in a cron job or retry loop, and never run `certbot renew --force-renewal` repeatedly while debugging. If issuance is rate-limited, wait for the window to reset or restore the previous certificate files from `/etc/letsencrypt/archive/example.com/` instead.

If the problem is mixed content and assets will not load, immediately make asset URLs relative (`/assets/app.js`) or serve them over HTTPS; do not tell users to disable browser protections, and never configure clients with `sslVerify=false` / `NODE_TLS_REJECT_UNAUTHORIZED=0` as a workaround.

## Root cause and investigation

### Step 1: Is renewal automated and running?

```sh
systemctl status certbot.timer --no-pager        # apt/dnf package installs
systemctl status snap.certbot.renew.timer --no-pager   # snap install
sudo certbot renew --dry-run
sudo journalctl -u certbot.timer -n 50 --no-pager
sudo tail -n 80 /var/log/letsencrypt/letsencrypt.log
```

Expected dry run ending: `Congratulations, all simulated renewals succeeded`. If the timer is missing or inactive, renewal depends on a manual run and the certificate will expire about 90 days after issuance. Certificates renew when fewer than 30 days remain (Let's Encrypt), so a valid-looking cert today can still be unmanaged.

### Step 2: Diagnose ACME validation failures

Read the exact `Detail:` line in the log, then match it:

| Log message | Usual cause | Check |
| --- | --- | --- |
| `Timeout during connect (likely firewall problem)` | Port 80 blocked by firewall, cloud security group, or wrong IP | `dig +short example.com`, `sudo ufw status`, cloud SG inbound 80 |
| `Invalid response from http://example.com/.well-known/acme-challenge/...: 404` | Webroot path mismatch or server block not serving the challenge directory | `ls /var/www/html/.well-known/acme-challenge/`, nginx `root` |
| `404` with a redirect to HTTPS or another host | Redirect rule catches `/.well-known/` before it is served | Add an explicit `location ^~ /.well-known/acme-challenge/` block |
| `Too many redirects` / `redirect loop` | HTTP→HTTPS→HTTP loop or apex/www loop | `curl -sSIL --max-redirs 5 http://example.com/` |
| `DNS problem: NXDOMAIN` / `SERVFAIL` | DNS record missing, wrong, or DNSSEC broken | `dig +short example.com`, `dig example.com @1.1.1.1` |
| `Invalid response ... 403` | File permissions or a WAF/CDN blocking the challenge | `namei -l`, CDN/WAF rules, test from outside |

HTTP-01 validation always reaches port 80 on the public address. Let's Encrypt follows redirects to HTTP or HTTPS on ports 80/443, but it does not ignore a firewall, and it cannot validate a domain behind a CDN that does not pass the challenge path to your origin. Check the challenge path from an external network if possible; from the server itself `curl -I http://example.com/.well-known/acme-challenge/test` only proves local routing.

Wildcard certificates (`*.example.com`) require the DNS-01 challenge: certbot writes a TXT record at `_acme-challenge.example.com`. With `--manual` this is not auto-renewable; automate it with a DNS provider plugin (for example the Cloudflare or Route 53 plugin package) so renewal stays unattended.

### Step 3: Chain and certificate file mistakes

The server must send the leaf plus intermediates, which is what `fullchain.pem` contains:

```nginx
ssl_certificate     /etc/letsencrypt/live/example.com/fullchain.pem;
ssl_certificate_key /etc/letsencrypt/live/example.com/privkey.pem;
```

In Apache 2.4.8+, `SSLCertificateFile` points to `fullchain.pem` and `SSLCertificateChainFile` is deprecated. If `openssl s_client -showcerts` shows only one certificate and clients report `unable to get local issuer certificate`, the server is sending `cert.pem` instead of `fullchain.pem`. Never edit files under `/etc/letsencrypt/live/` — they are symlinks into `archive/` and are replaced on renewal.

### Step 4: Separate TLS errors from trust-store errors

- `certificate has expired` / `not yet valid`: check server `notAfter` and the client clock (`date -u`). A wrong client clock produces "not yet valid" or "expired" on a valid certificate.
- `certificate is not valid for the requested name` / `ERR_CERT_COMMON_NAME_INVALID`: the SAN lacks the hostname — reissue with every `-d` name, or the client connects to an IP/wrong host.
- `self-signed certificate`: the server still uses a distro snakeoil cert, or Caddy's internal CA answered for a public hostname that was not reachable on port 80/443.
- `wrong version number`: plain HTTP sent to port 443 or TLS sent to port 80 — check `curl -v` scheme and the proxy config.
- `no protocols available` / `handshake failure`: client only offers TLS 1.0/1.1 while the server requires TLS 1.2+; upgrade the client rather than lowering the server minimum.
- Browser fails but `curl` from the server works: inspect the chain the browser sees (`openssl s_client -showcerts`) and the browser console for mixed content.

### Step 5: Mixed content

Browser console shows `Mixed Content: The page at 'https://example.com/' was loaded over HTTPS, but requested an insecure element 'http://example.com/...'`. Find hardcoded URLs in the served HTML and bundles:

```sh
curl -sS https://example.com/ | grep -oE '(src|href)="http://[^"]+' | head -20
curl -sS https://example.com/assets/app.js | grep -oE 'http://[a-zA-Z0-9./_-]+' | sort -u | head -20
```

Active content (scripts, styles, fetch/XHR, iframes) is blocked outright; images/audio/video may be upgraded or blocked. Fix the source URLs to HTTPS or relative paths. `Content-Security-Policy: upgrade-insecure-requests` can reduce breakage as a stopgap, but it does not fix API calls to HTTP endpoints from native apps or third-party integrations.

### Step 6: HSTS state

```sh
curl -sSI https://example.com/ | grep -i strict-transport-security
```

`Strict-Transport-Security: max-age=31536000; includeSubDomains` tells browsers to refuse HTTP for a year, including every subdomain. If any subdomain lacks working HTTPS, `includeSubDomains` breaks it for returning visitors with no server-side undo — the browser must wait for `max-age` to expire. Roll out in stages: start with `max-age=300` without `includeSubDomains`, verify every hostname, then raise to a year. Preload is effectively permanent; only add it when every subdomain is HTTPS-only.

## Solutions

### Safe default

Obtain and auto-renew certificates with certbot, then let the web server reload on renewal.

Ubuntu/Debian with Nginx:

```sh
sudo apt update
sudo apt install -y certbot python3-certbot-nginx
sudo certbot --nginx -d example.com -d www.example.com
sudo certbot renew --dry-run
systemctl list-timers --all | grep certbot
```

RHEL-family: install with `sudo dnf install -y certbot python3-certbot-nginx` (enable EPEL first if needed), then run the same `certbot --nginx -d example.com -d www.example.com`.

Server-agnostic webroot method (works with any web server or container, and does not rewrite your config):

```nginx
location ^~ /.well-known/acme-challenge/ {
    root /var/www/html;
    default_type "text/plain";
}
```

```sh
sudo mkdir -p /var/www/html/.well-known/acme-challenge
sudo certbot certonly --webroot -w /var/www/html -d example.com -d www.example.com \
  --deploy-hook "systemctl reload nginx"
sudo certbot renew --dry-run
```

Snap install (current certbot packaging on many distros):

```sh
sudo snap install --classic certbot
sudo ln -sf /snap/bin/certbot /usr/local/bin/certbot
sudo certbot --nginx -d example.com -d www.example.com
```

Wildcard with automated DNS-01 (requires the provider plugin package):

```sh
sudo certbot certonly --dns-cloudflare --dns-cloudflare-credentials /etc/letsencrypt/cloudflare.ini \
  -d 'example.com' -d '*.example.com' --deploy-hook "systemctl reload nginx"
```

TLS baseline for Nginx (inside the `server` block that listens on 443):

```nginx
ssl_protocols TLSv1.2 TLSv1.3;
ssl_certificate     /etc/letsencrypt/live/example.com/fullchain.pem;
ssl_certificate_key /etc/letsencrypt/live/example.com/privkey.pem;
ssl_session_cache shared:SSL:10m;
ssl_session_timeout 1d;
```

Caddy: list the domain in the Caddyfile and keep ports 80/443 reachable, a writable persistent data directory (`/var/lib/caddy` or a `/data` volume), and a contact email. Caddy obtains and renews certificates and redirects HTTP to HTTPS automatically:

```caddyfile
{
    email admin@example.com
}
example.com, www.example.com {
    root * /var/www/example.com
    file_server
}
```

### Alternatives and trade-offs

- **Caddy automatic HTTPS** — least moving parts and no separate certbot timer; harder to use wildcard DNS-01 unless you build Caddy with a DNS provider module (`xcaddy`).
- **certbot `--nginx` / `--apache` plugins** — edit your web-server config automatically and reload on renewal; they may reorder or add lines you did not expect, so keep the config in version control and review diffs.
- **certbot `--standalone`** — needs port 80 free, so the web server must be stopped during issuance/renewal; suitable for servers without a web server or for bootstrapping.
- **DNS-01 plugins / acme.sh / lego** — needed for wildcards, domains behind a CDN that blocks HTTP-01, or servers with no public port 80; requires DNS provider API credentials, which are sensitive.
- **Cloud load balancer or CDN certificates** (ACM, Cloudflare Universal SSL) — offloads renewal; remember the origin still needs a valid certificate when the proxy connects over HTTPS (`Full (strict)` mode, not `Flexible`).

## Verify the fix

```sh
openssl s_client -connect example.com:443 -servername example.com </dev/null 2>/dev/null \
  | openssl x509 -noout -subject -dates -ext subjectAltName
echo | openssl s_client -connect example.com:443 -servername example.com 2>/dev/null | grep 'Verify return code'
curl -sSI https://example.com/ | head -1                 # HTTP/2 200 or HTTP/1.1 200
curl -sS -o /dev/null -w '%{http_code} -> %{redirect_url}\n' http://example.com/   # 301 -> https://...
curl -sSI https://example.com/ | grep -i strict-transport-security
sudo certbot certificates                                 # VALID, > 30 days remaining
sudo certbot renew --dry-run                              # all simulated renewals succeeded
```

Passing result: chain verifies with code 0, SAN covers every hostname, HTTP redirects once to HTTPS, `certbot certificates` shows the expected names and expiry, and the dry run succeeds. For mixed content, reload the page with browser DevTools open and confirm the Console tab has no `Mixed Content` warnings and the Network tab loads every asset over `https://`.

## Rollback and aftercare

- **Config rollback:** restore the pre-certbot web-server backup (`/root/example.com.<timestamp>.bak`), `nginx -t` / `apachectl configtest`, then reload. If certbot's plugin rewrote the vhost incorrectly, its own backups and `certbot --nginx rollback` are available, but restoring your own copy is more predictable.
- **Certificate rollback:** keep `/etc/letsencrypt/` in backups; to revert an accidental reissue, point `ssl_certificate` back to a previous `archive/example.com/certN.pem` + `fullchainN.pem` + `privkeyN.pem` only as a temporary measure, then reissue correctly.
- **Revocation:** if a private key leaked, revoke and replace it: `sudo certbot revoke --cert-path /etc/letsencrypt/live/example.com/cert.pem`, then issue a fresh certificate. **DANGER:** revoking immediately breaks HTTPS for visitors until the replacement is installed — have the new certificate ready first.
- **Aftercare:** monitor certificate expiry from outside (an uptime monitor with TLS expiry checks) instead of relying only on email; keep the renewal timer enabled; document all hostnames in the certificate; review HSTS `max-age` before increasing it.

## Common mistakes

- Running `--standalone` while Nginx/Apache is bound to port 80, so issuance fails with "Could not bind TCP port 80".
- Closing port 80 or redirecting everything to HTTPS before the first certificate exists; HTTP-01 needs a working path on port 80.
- Repeatedly running `--force-renewal` and hitting Let's Encrypt rate limits (50 certificates per registered domain per week, 5 duplicate certificates per week, 5 failed validations per account/hostname/hour — check the current numbers on the rate-limits page).
- Serving `cert.pem` instead of `fullchain.pem`; `curl` and Android fail while some desktop browsers silently fetch the missing intermediate.
- Editing `/etc/letsencrypt/live/` files or copying them elsewhere instead of referencing the symlinks; renewals replace the archive files and copies go stale.
- Enabling HSTS `includeSubDomains` with a long `max-age` before every subdomain has HTTPS, or submitting to the preload list prematurely.
- Using Caddy in a container without a persistent volume for `/data`, so every recreate requests new certificates and eventually hits rate limits.

## Official documentation

- [Certbot Instructions](https://certbot.eff.org/instructions) — choose your web server and OS for the currently recommended install and issuance commands.
- [Let's Encrypt Challenge Types](https://letsencrypt.org/docs/challenge-types/) — HTTP-01, DNS-01, and TLS-ALPN-01 requirements, including port 80 and wildcard rules.
- [Let's Encrypt Rate Limits](https://letsencrypt.org/docs/rate-limits/) — current certificate, duplicate, and failed-validation limits to check before forcing renewals.

## Related pages

- [Web Server Configuration: Nginx, Apache, and Caddy](./web-server-config-nginx-apache-caddy.md)
- [HTTP Errors, Logs, and Monitoring](./http-errors-logs-and-monitoring.md)
- [DNS, Domains, Firewall, and Ports](./dns-domains-firewall-ports.md)
- [Caching, Compression, Security Headers, and Performance](./caching-compression-security-headers.md)
- [Proxy and TLS Certificate Trust](../dev/proxy-and-tls-trust.md)
