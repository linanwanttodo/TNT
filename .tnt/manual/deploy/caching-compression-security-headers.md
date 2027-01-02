---
title: "Caching, Compression, Security Headers, and Performance"
domain: deploy
tags: [caching, cache-control, etag, cdn, gzip, brotli, zstd, compression, http2, http3, keepalive, security-headers, csp, hsts, x-frame-options, referrer-policy, permissions-policy, performance, ttfb]
symptoms:
  - "Users still see the old site after a deploy, or see a blank page with old asset hashes"
  - "Assets are not cached by the browser (cache-control missing or no-store)"
  - "Content-Encoding missing; large JS/CSS bundles transferred uncompressed"
  - "Security scanner reports missing CSP, X-Content-Type-Options, X-Frame-Options, Referrer-Policy, or HSTS"
  - "Page loads slowly: high TTFB or large downloads"
  - "Adding Content-Security-Policy broke inline scripts, styles, or third-party widgets"
  - "nginx add_header works at server level but disappears in a location block"
risk: medium
---

# Caching, Compression, Security Headers, and Performance

## When to use

You need to control browser/CDN caching so new deploys appear immediately while hashed assets stay cached for a year, enable gzip/zstd/brotli compression, add or fix security headers without breaking the app, or diagnose slow page loads (high TTFB versus large downloads). Commands below use Nginx, with Apache and Caddy equivalents noted. Related: [Web Server Configuration](./web-server-config-nginx-apache-caddy.md), [HTTPS and HSTS](./https-tls-certbot-acme.md).

## 30-second triage

1. Inspect the headers a real client receives:
   ```sh
   curl -sSI https://example.com/ | grep -iE 'cache-control|etag|content-encoding|strict-transport-security|content-security-policy|x-content-type-options|x-frame-options|referrer-policy|permissions-policy|server|x-powered-by'
   ```
   Expected for a well-configured SPA: HTML has `cache-control: no-cache` (or `max-age=0, must-revalidate`); hashed assets have `cache-control: public, max-age=31536000, immutable`; text assets include `content-encoding: gzip`, `br`, or `zstd`.
2. Check compression negotiation and transfer size:
   ```sh
   curl -sSI -H 'Accept-Encoding: br, gzip, zstd' https://example.com/assets/app.js | grep -iE 'content-encoding|vary|content-length'
   curl -sS -o /dev/null -w 'http=%{http_code} ttfb=%{time_starttransfer}s total=%{time_total}s bytes=%{size_download}\n' https://example.com/assets/app.js
   ```
   No `content-encoding` for a >1 KB JS/CSS file means compression is off, not enabled for that MIME type, or the file is already below `gzip_min_length`.
3. Decide: stale after deploy → HTML caching, service worker, or CDN cache; slow first byte → server/DB/TTFB; slow download → compression, asset size, or CDN; scanner finding → security headers.

## Stop the bleeding

- **Stale site after deploy:** verify the origin first, bypassing CDN/DNS, then purge the CDN cache if the origin is correct:
  ```sh
  curl -sSI --resolve example.com:443:<ORIGIN_IP> https://example.com/ | grep -iE 'HTTP/|cache-control|age|cf-cache-status|x-cache'
  ```
  If `cache-control` on HTML is long-lived (for example `max-age=86400`), lower it to `no-cache` and purge. If origin is fresh but the CDN serves old content, purge by URL (or "Purge Everything" only if you accept the origin load spike). Users with an old service worker may need a reload/update prompt.
- **Site broken right after adding headers:** remove the new header block first — CSP is the usual culprit (inline scripts/styles, third-party analytics, iframes). Restore the backup and reload:
  ```sh
  sudo cp -a /root/example.com.<timestamp>.bak /etc/nginx/sites-available/example.com
  sudo nginx -t && sudo systemctl reload nginx
  ```
  Reintroduce CSP as `Content-Security-Policy-Report-Only` before enforcing it.
- **DANGER:** HSTS cannot be undone from the server side. Never test with `max-age=31536000; includeSubDomains; preload` on a domain whose subdomains are not all HTTPS-ready; browsers will refuse HTTP for that duration even after you remove the header. Start with `max-age=300` and no `includeSubDomains`.

## Root cause and investigation

### Step 1: Browser, CDN, and server caching layers

| Layer | Controlled by | Symptoms when wrong |
| --- | --- | --- |
| Browser cache | `Cache-Control`, `Expires`, `ETag` / `If-None-Match` (304) | Old HTML keeps loading old asset URLs; hashed assets re-downloaded every visit |
| CDN / shared cache | `Cache-Control: public, s-maxage=...`, `Vary`, provider cache rules | Stale page for all users, or personalized content served to the wrong user |
| Reverse proxy cache | Nginx `proxy_cache`, Caddy cache module | Stale API responses or cache never hits |
| Application cache | Redis/memory/DB query cache | Stale data independent of HTTP headers |

Key directives: `max-age` (freshness for browsers), `s-maxage` (shared caches/CDN), `no-cache` (store but revalidate every time — right for HTML), `no-store` (never store — right for secrets/private data), `private` (browser only, no CDN), `immutable` (never revalidate while fresh — right for content-hashed assets), `stale-while-revalidate` (serve stale while refreshing in background).

The standard SPA split: build tools emit `app.<hash>.js` with content hashes; serve `/assets/*` as `public, max-age=31536000, immutable`; serve `index.html` as `no-cache`; serve API responses as `no-store` or short `private` cache. A new deploy changes the HTML references, and browsers fetch the new hashes immediately.

### Step 2: Nginx `add_header` inheritance trap

`add_header` directives are inherited from the previous level only if the current level defines **no** `add_header` directives of its own. Adding `add_header Cache-Control "public, immutable";` inside `location /assets/` silently drops all security headers defined in `server`. Keep security headers in a snippet and include it at every level that defines headers:

```nginx
# /etc/nginx/snippets/security-headers.conf
add_header Strict-Transport-Security "max-age=31536000; includeSubDomains" always;
add_header X-Content-Type-Options "nosniff" always;
add_header Referrer-Policy "strict-origin-when-cross-origin" always;
add_header X-Frame-Options "SAMEORIGIN" always;
add_header Permissions-Policy "camera=(), microphone=(), geolocation=()" always;
```

`expires` does not affect `add_header` inheritance, but it does emit its own `Cache-Control`; do not combine `expires 1y` with a different `add_header Cache-Control` (you get two conflicting headers).

### Step 3: Compression

- Nginx: `gzip on;` compresses `text/html` automatically; add other text MIME types with `gzip_types` (do not list `text/html` — Nginx warns about a duplicate MIME type). `gzip_vary on;` adds `Vary: Accept-Encoding` so caches do not mix compressed and uncompressed variants. Brotli requires the third-party `ngx_brotli` module, which stock distro packages do not include; zstd/brotli may be available through a custom build or CDN.
- Apache 2.4.26+: `mod_deflate` (`AddOutputFilterByType DEFLATE text/css application/javascript application/json image/svg+xml`) and `mod_brotli` (`AddOutputFilterByType BROTLI_COMPRESS ...`, with `BrotliCompressionQuality`).
- Caddy: `encode zstd gzip` (Caddy does not ship Brotli; zstd and gzip are supported, and zstd is preferred when listed first). Caddy compresses by default when no `encode` directive is present; adding `encode zstd gzip` makes the choice explicit.
- Do not compress images, video, PDFs, or pre-compressed archives; they are already compressed and waste CPU. `gzip_min_length 1024` avoids overhead on tiny responses.

### Step 4: Security headers and what breaks

| Header | Recommended starting value | Notes |
| --- | --- | --- |
| `Strict-Transport-Security` | `max-age=31536000; includeSubDomains` only after HTTPS works everywhere | Roll out with `max-age=300` first; see [HTTPS and Certbot](./https-tls-certbot-acme.md) |
| `X-Content-Type-Options` | `nosniff` | Low risk; stops MIME sniffing of scripts/styles |
| `X-Frame-Options` | `SAMEORIGIN` (or `DENY`) | Breaks legitimate third-party iframe embedding; CSP `frame-ancestors` supersedes it |
| `Referrer-Policy` | `strict-origin-when-cross-origin` | Sends origin only to cross-origin destinations; `no-referrer` is stricter |
| `Permissions-Policy` | `camera=(), microphone=(), geolocation=()` | Disable features you do not use; can break maps/voice features if too broad |
| `Content-Security-Policy` | Start with `default-src 'self'` in Report-Only | Inline `<script>`, `onclick=`, `eval`, inline styles, third-party widgets, `data:`/`blob:` assets are common breakages |

CSP is the only header that routinely breaks working pages. Audit sources first (browser console violations, `Content-Security-Policy-Report-Only` reports), prefer nonces or hashes for inline scripts over `'unsafe-inline'`, and avoid `'unsafe-eval'` unless a framework requires it. Also hide version banners: Nginx `server_tokens off;`, Apache `ServerTokens Prod` and `ServerSignature Off`, and strip app headers (`X-Powered-By`) at the proxy or in the app.

### Step 5: Performance — separate TTFB from download time

```sh
curl -sS -o /dev/null -w 'dns=%{time_namelookup} connect=%{time_connect} tls=%{time_appconnect} ttfb=%{time_starttransfer} total=%{time_total} bytes=%{size_download}\n' https://example.com/
```

- **High TTFB** (time from request to first byte): slow server code, DB queries without indexes or N+1 queries, synchronous external API calls, no app cache, cold serverless start, or a distant origin. Fix the server or put a CDN in front; compression does not help TTFB.
- **High total minus TTFB**: large uncompressed bundles, unoptimized images, too many requests. Enable compression, split bundles, serve WebP/AVIF with `srcset`, lazy-load below-the-fold images, `font-display: swap`, and cache hashed assets.
- **Protocol and connection:** enable HTTP/2 (`http2 on;` on Nginx 1.25.1+; Caddy enables HTTP/2 and HTTP/3 by default for HTTPS) and keep upstream connections alive with `upstream { keepalive 32; }` plus `proxy_http_version 1.1; proxy_set_header Connection "";`. Open UDP 443 if you enable HTTP/3.
- **Measure before optimizing:** use `curl -w`, browser DevTools Lighthouse/Performance, and real-user metrics (LCP, INP, CLS). Load-test only staging or with explicit permission — **DANGER:** load-testing production without coordination can take the site down for real users.

## Solutions

### Safe default

Nginx server with snippet-based headers, gzip, and correct cache policy:

```nginx
# /etc/nginx/snippets/security-headers.conf — as defined in Step 2

server {
    listen 443 ssl;
    http2 on;
    server_name example.com;

    ssl_certificate     /etc/letsencrypt/live/example.com/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/example.com/privkey.pem;
    server_tokens off;

    include /etc/nginx/snippets/security-headers.conf;

    gzip on;
    gzip_vary on;
    gzip_comp_level 5;
    gzip_min_length 1024;
    gzip_types text/css application/javascript application/json image/svg+xml application/wasm;

    root /var/www/example.com;
    index index.html;

    location /assets/ {
        try_files $uri =404;
        add_header Cache-Control "public, max-age=31536000, immutable" always;
        include /etc/nginx/snippets/security-headers.conf;
    }

    location = /index.html {
        add_header Cache-Control "no-cache" always;
        include /etc/nginx/snippets/security-headers.conf;
    }

    location /api/ {
        proxy_pass http://127.0.0.1:3000;
        proxy_http_version 1.1;
        proxy_set_header Connection "";
        add_header Cache-Control "no-store" always;
        include /etc/nginx/snippets/security-headers.conf;
    }

    location / {
        try_files $uri $uri/ /index.html;
    }
}
```

Apache equivalents (enable `headers`, `deflate`, `expires`): `Header always set X-Content-Type-Options "nosniff"` inside the vhost, `AddOutputFilterByType DEFLATE text/css application/javascript application/json image/svg+xml`, and `ExpiresByType` or `Header set Cache-Control` inside `<LocationMatch "^/assets/">`.

Caddy equivalent:

```caddyfile
example.com {
    encode zstd gzip
    header {
        Strict-Transport-Security "max-age=31536000; includeSubDomains"
        X-Content-Type-Options "nosniff"
        Referrer-Policy "strict-origin-when-cross-origin"
        X-Frame-Options "SAMEORIGIN"
        Permissions-Policy "camera=(), microphone=(), geolocation=()"
        -Server
    }
    root * /var/www/example.com
    @assets path /assets/*
    header @assets Cache-Control "public, max-age=31536000, immutable"
    header /index.html Cache-Control "no-cache"
    try_files {path} /index.html
    file_server
}
```

Deploy and check:

```sh
sudo nginx -t && sudo systemctl reload nginx
curl -sSI https://example.com/ | grep -iE 'cache-control|content-security|strict-transport|x-content-type|x-frame|referrer|permissions'
curl -sSI -H 'Accept-Encoding: br, gzip, zstd' https://example.com/assets/app.js | grep -iE 'content-encoding|vary'
```

### Alternatives and trade-offs

- **CDN in front (Cloudflare, Fastly, CloudFront)** — global caching, TLS, HTTP/3, and compression at the edge; adds cache-invalidation complexity and requires correct `Cache-Control`/`Vary` so personalized content is never cached publicly.
- **Brotli at the origin** — 10–20% smaller text assets than gzip, but Nginx needs a custom module build; Caddy supports zstd/gzip natively. Many teams use gzip at origin and let the CDN serve Brotli.
- **Application-level headers (helmet, Go/Spring middleware)** — travels with the app and applies in every environment; headers set only in the app may be missing on web-server-generated errors (404/502), so set critical headers at the proxy too.
- **CSP with nonces or hashes** — strongest XSS defense without `'unsafe-inline'`, but requires templating/SSR support to inject a fresh nonce per response.
- **Image CDN / modern formats** — large bandwidth savings; another dependency to configure and monitor.

## Verify the fix

```sh
# HTML: revalidated, security headers present
curl -sSI https://example.com/ | grep -iE 'cache-control|strict-transport|x-content-type|x-frame|referrer|permissions'
# Hashed asset: immutable long cache + compression
curl -sSI -H 'Accept-Encoding: gzip' https://example.com/assets/app.js | grep -iE 'cache-control|content-encoding|vary'
# Compare transfer size before/after compression
curl -sS -o /dev/null -w 'bytes=%{size_download}\n' -H 'Accept-Encoding: gzip' https://example.com/assets/app.js
# API: not cached
curl -sSI https://example.com/api/healthz | grep -i cache-control
```

Passing result: HTML is `no-cache`, `/assets/*` is `public, max-age=31536000, immutable` with `content-encoding: gzip` (or `br`/`zstd`) and `vary: Accept-Encoding`, API responses are `no-store`, all security headers appear on both normal and error responses (`curl -sSI https://example.com/does-not-exist`), and the browser console shows no CSP or mixed-content errors. Add these `curl` assertions to CI so header regressions fail the pipeline.

## Rollback and aftercare

- **Rollback:** restore the config backup, `sudo nginx -t && sudo systemctl reload nginx`, and purge the CDN cache if headers or content changed. If CSP was just enforced and broke the app, switch to `Content-Security-Policy-Report-Only` instead of deleting it entirely so you keep collecting violations while fixing them.
- **HSTS:** cannot be undone client-side; reduce `max-age` only affects future responses, not browsers that already cached the longer policy. Roll back by fixing HTTPS on the affected hostnames.
- **Aftercare:** keep security headers in a versioned snippet; add a CI check that curls production/staging headers; watch CDN cache hit ratio and TTFB after changes; review CSP reports weekly; purge CDN after emergency config changes so cached responses with old headers do not linger.

## Common mistakes

- Long-caching `index.html` (or caching it at the CDN) so users stay on an old build; or marking hashed assets `no-cache`, forcing revalidation of content that never changes.
- Putting `no-store` on everything, which disables bfcache and makes repeat visits slow.
- Setting `add_header` in a `location` and losing all server-level security headers (Nginx inheritance rule).
- Listing `text/html` in `gzip_types` (duplicate MIME type warning) or forgetting `gzip_vary on`, letting a proxy serve a gzip body to a client that did not ask for it.
- Enabling `default-src 'self'` CSP directly in production instead of Report-Only first, breaking inline scripts, styles, or third-party widgets.
- Using `X-Frame-Options: DENY` when the app must be embedded in a partner iframe, or `includeSubDomains` HSTS while an HTTP-only subdomain exists.
- Caching API responses with `Cache-Control: public` when they contain user-specific data (`Set-Cookie`, auth headers).
- Turning off `server_tokens` and thinking version leakage is solved while the app still sends `X-Powered-By` or framework debug headers.

## Official documentation

- [MDN: Cache-Control](https://developer.mozilla.org/en-US/docs/Web/HTTP/Reference/Headers/Cache-Control) — directive semantics including `no-cache`, `no-store`, `immutable`, `s-maxage`, and `stale-while-revalidate`.
- [Nginx ngx_http_gzip_module](https://nginx.org/en/docs/http/ngx_http_gzip_module.html) — `gzip`, `gzip_types`, `gzip_vary`, and compression level/length options.
- [OWASP Secure Headers Project](https://owasp.org/www-project-secure-headers/) — recommended security headers, browser support, and deployment pitfalls.

## Related pages

- [Web Server Configuration: Nginx, Apache, and Caddy](./web-server-config-nginx-apache-caddy.md)
- [HTTPS, TLS Certificates, and Certbot/ACME](./https-tls-certbot-acme.md)
- [HTTP Errors, Logs, and Monitoring](./http-errors-logs-and-monitoring.md)
- [CI/CD Deployment, Zero-Downtime Releases, and Rollback](./ci-cd-zero-downtime-rollback.md)
