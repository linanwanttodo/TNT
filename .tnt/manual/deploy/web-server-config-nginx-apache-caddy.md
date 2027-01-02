---
title: "Web Server Configuration: Nginx, Apache, and Caddy"
domain: deploy
tags: [nginx, apache, httpd, caddy, reverse-proxy, static-site, virtual-host, spa, websocket, proxy_pass, try_files, reload, 403, 404, 413, 502]
symptoms:
  - "nginx -t fails with unexpected end of file or unknown directive"
  - "Site shows default welcome page or wrong virtual host"
  - "403 Forbidden / directory index of /var/www/... is forbidden"
  - "SPA deep link returns 404 on refresh but works from the home page"
  - "Reverse proxy returns 502 Bad Gateway or 413 Request Entity Too Large"
  - "WebSocket connection fails through Nginx/Apache with 400 or closes immediately"
  - "Expected a JavaScript module script but the server responded with a MIME type of text/html"
risk: medium
---

# Web Server Configuration: Nginx, Apache, and Caddy

## When to use

You need to publish a static site (HTML/CSS/JS build output), put an application behind a reverse proxy, add a domain to an existing web server, or safely change and reload Nginx, Apache (`httpd`/`apache2`), or Caddy on Linux. This page covers server blocks / virtual hosts, SPA fallback, proxy headers, WebSockets, upload limits, and reload/rollback. For TLS certificates see [HTTPS, TLS, and Certbot](./https-tls-certbot-acme.md); for status-code triage see [HTTP Errors, Logs, and Monitoring](./http-errors-logs-and-monitoring.md).

## 30-second triage

1. Find which process owns ports 80 and 443:
   ```sh
   sudo ss -ltnp '( sport = :80 or sport = :443 )'
   ```
   Healthy output shows one server: `users:(("nginx",pid=...,fd=6))`, `users:(("caddy",...))`, or `users:(("apache2",...))`. Two servers on the same port means one failed to bind or a proxy sits in front.
2. Validate the current config before changing anything:
   ```sh
   sudo nginx -t                     # expect: syntax is ok / test is successful
   sudo apachectl configtest         # expect: Syntax OK (RHEL: sudo httpd -t)
   sudo caddy validate --config /etc/caddy/Caddyfile   # expect: Valid configuration
   ```
3. Ask the local server which site it serves for your Host header:
   ```sh
   curl -sSI -H 'Host: example.com' http://127.0.0.1/
   ```
   `HTTP/1.1 200 OK` means routing works; a `502`/`503` points to the upstream; a welcome page or `404` points to server-block matching or the document root.

## Stop the bleeding

Back up the live config before editing anything, then keep a known-good copy outside the include globs:

```sh
sudo cp -a /etc/nginx/sites-available/example.com /root/example.com.$(date +%F-%H%M%S).bak
sudo cp -a /etc/apache2/sites-available/example.com.conf /root/example.com.$(date +%F-%H%M%S).bak
sudo cp -a /etc/caddy/Caddyfile /root/Caddyfile.$(date +%F-%H%M%S).bak
```

If a reload already failed and the service is down, restore the newest backup, re-test, and reload: `sudo cp -a /root/example.com.<timestamp>.bak /etc/nginx/sites-available/example.com && sudo nginx -t && sudo systemctl reload nginx`.

**DANGER:** `systemctl restart nginx` drops every in-flight request and all keep-alive connections; use `reload` whenever the config tests cleanly. Never edit a config file and run `restart` without `nginx -t` / `configtest` first — a syntax error in a restart turns a config change into an outage. Do not restore a backup over a file that includes TLS paths managed by certbot without checking that those certificate files still exist.

## Root cause and investigation

### Step 1: Confirm which config files actually load

```sh
sudo nginx -T 2>/dev/null | grep -E '^# configuration file|server_name|root |proxy_pass|try_files'
ls -l /etc/nginx/sites-enabled /etc/nginx/conf.d
sudo apachectl -S                 # virtual host mapping and ports
sudo caddy adapt --config /etc/caddy/Caddyfile --pretty | head -40
```

Interpretation: `nginx -T` prints the merged config with the source file path above each block. If your edits do not appear, the file is not included (missing symlink in `sites-enabled/`, wrong extension, or a distro that reads `conf.d/*.conf` only). Apache `-S` shows the first vhost listed for a port as the default for unmatched `Host` headers.

### Step 2: Static sites and permission errors (403)

Check the file and every parent directory with `namei`:

```sh
namei -l /var/www/example.com/index.html
sudo -u www-data test -r /var/www/example.com/index.html && echo readable || echo NOT-readable   # RHEL: www-data -> nginx/apache
```

Every parent directory needs execute (`x`) permission for the web-server user, and the file needs read (`r`). Typical causes: the document root is inside `/root` or a home directory with mode `700`, a deploy uploaded files as `root:root` mode `600`, or SELinux labels are wrong on RHEL (`ls -Z /var/www/example.com/index.html`, `sudo restorecon -Rv /var/www/example.com`). Also confirm an index file exists and directory listing is intentionally off (`autoindex off` is the default; nginx logs `directory index of "..." is forbidden`).

### Step 3: Reverse proxy routing

Confirm the app listens where the proxy points:

```sh
sudo ss -ltnp | grep -E ':3000|:8080'
curl -sS -o /dev/null -w '%{http_code}\n' http://127.0.0.1:3000/healthz
```

Prefer `127.0.0.1:3000` over `localhost`: `localhost` can resolve to `::1` first, and an app bound only to IPv4 then returns `502` with `connect() failed (111: Connection refused)`.

Nginx path semantics matter: `proxy_pass http://127.0.0.1:3000;` (no URI part) forwards the full original path `/api/users`; `proxy_pass http://127.0.0.1:3000/;` (trailing slash / URI part) replaces the matched location prefix, so `location /api/` plus `/` strips `/api/` before forwarding. Choose deliberately and test with `curl -v`.

### Step 4: SPA fallback versus missing assets

A single-page app needs deep links to return `index.html`, but missing hashed assets must stay `404`; otherwise the browser receives HTML for a `.js` request and reports a MIME-type error.

Nginx: use `location /assets/ { try_files $uri =404; }` and `location / { try_files $uri $uri/ /index.html; }`. Apache: `FallbackResource /index.html` in the vhost (with `mod_dir`). Caddy: `try_files {path} /index.html` followed by `file_server`.

Order matters: define the API proxy `location /api/` before the catch-all `location /`, because nginx picks the longest matching prefix, and never let `/api/...` fall through to `index.html`.

### Step 5: WebSocket and streaming endpoints

Nginx needs HTTP/1.1 and the upgrade headers; Apache needs `mod_proxy_wstunnel` and `ProxyPass /ws/ ws://127.0.0.1:3000/ retry=0` (plus `ProxyPassReverse`); Caddy handles upgrades automatically.

```nginx
location /ws/ {
    proxy_pass http://127.0.0.1:3000;
    proxy_http_version 1.1;
    proxy_set_header Upgrade $http_upgrade;
    proxy_set_header Connection "upgrade";
    proxy_read_timeout 1h;
}
```

After any `reload`, check the error log (`/var/log/nginx/error.log`, `/var/log/apache2/error.log` or `/var/log/httpd/error_log`, or `journalctl -u caddy -n 50`) and `journalctl -u nginx -n 20 --no-pager` for reload failures.

## Solutions

### Safe default

Serve a static SPA and proxy `/api/` on Nginx (the most common single-server layout):

```nginx
# /etc/nginx/sites-available/example.com
server {
    listen 80;
    listen [::]:80;
    server_name example.com www.example.com;
    root /var/www/example.com;
    index index.html;

    location /assets/ {
        try_files $uri =404;
        expires 1y;
        add_header Cache-Control "public, immutable";
    }
    location /api/ {
        proxy_pass http://127.0.0.1:3000;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_read_timeout 60s;
        client_max_body_size 25m;
    }
    location / {
        try_files $uri $uri/ /index.html;
    }
}
```

Deploy steps:

```sh
sudo ln -sfn /etc/nginx/sites-available/example.com /etc/nginx/sites-enabled/example.com
sudo nginx -t && sudo systemctl reload nginx
sudo systemctl enable --now nginx
curl -sSI -H 'Host: example.com' http://127.0.0.1/
```

Apache equivalent (Debian/Ubuntu; run `sudo a2enmod proxy proxy_http headers rewrite`, `sudo a2ensite example.com.conf`, then `sudo apachectl configtest && sudo systemctl reload apache2`):

```apache
# /etc/apache2/sites-available/example.com.conf
<VirtualHost *:80>
    ServerName example.com
    ServerAlias www.example.com
    DocumentRoot /var/www/example.com
    ProxyPreserveHost On
    ProxyPass /api/ http://127.0.0.1:3000/api/
    ProxyPassReverse /api/ http://127.0.0.1:3000/api/
    FallbackResource /index.html
    <Directory /var/www/example.com>
        Require all granted
    </Directory>
</VirtualHost>
```

Caddy equivalent (automatic HTTPS once DNS points at the server; use `http://example.com` while testing without TLS; validate with `sudo caddy validate --config /etc/caddy/Caddyfile`, then `sudo systemctl reload caddy`):

```caddyfile
example.com {
    root * /var/www/example.com
    handle /api/* {
        reverse_proxy 127.0.0.1:3000
    }
    handle {
        try_files {path} /index.html
        file_server
    }
}
```

Request body limits differ by server: Nginx defaults to `client_max_body_size 1m`; Apache defaults `LimitRequestBody` to 1 GiB; Caddy has no default limit unless you add `request_body { max_size 25MB }` or the app enforces one. Set the limit at the edge and keep the app's own limit consistent.

### Alternatives and trade-offs

- **Caddy** — least configuration for automatic HTTPS and WebSockets, but fewer people know its Caddyfile and third-party modules need a custom build.
- **Apache** — best when you inherit `.htaccess`, `mod_php`, or per-directory auth; heavier per-request overhead and `AllowOverride` is off by default, so `.htaccess` may be silently ignored.
- **Nginx** — explicit, widely documented, good static-file performance; you must repeat security headers in any location that declares its own `add_header` (see [Caching and Security Headers](./caching-compression-security-headers.md)).
- **Managed reverse proxy/CDN or tunnel** — removes open inbound ports and certificate work, but adds a vendor dependency and needs `X-Forwarded-For` trust to see real client IPs.

## Verify the fix

```sh
sudo nginx -t
curl -sSI -H 'Host: example.com' http://127.0.0.1/ | head -1          # HTTP/1.1 200 OK
curl -sS -o /dev/null -w '%{http_code}\n' -H 'Host: example.com' http://127.0.0.1/client/route   # 200 (SPA fallback)
curl -sS -o /dev/null -w '%{http_code}\n' -H 'Host: example.com' http://127.0.0.1/assets/missing.js  # 404
curl -sS -H 'Host: example.com' http://127.0.0.1/api/healthz          # app health response
sudo tail -n 20 /var/log/nginx/error.log                              # no new errors
```

For WebSockets, use `curl --http1.1 -i -N -H 'Connection: Upgrade' -H 'Upgrade: websocket' -H 'Sec-WebSocket-Version: 13' -H 'Sec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==' http://127.0.0.1/ws/` and expect `101 Switching Protocols`. Passing result: status codes match the list above, `Server` is your chosen server, and error logs stay quiet during the checks.

## Rollback and aftercare

Restore the backup you made, test, and reload:

```sh
sudo cp -a /root/example.com.<timestamp>.bak /etc/nginx/sites-available/example.com
sudo nginx -t && sudo systemctl reload nginx
curl -sSI -H 'Host: example.com' http://127.0.0.1/ | head -1
```

Keep server configs in version control (a private config repo or infrastructure-as-code) and avoid hand edits that only exist on one server. After the fix, re-check certificate renewal hooks (certbot's nginx plugin edits server blocks), and confirm that any new location block repeats required security headers. If the site is behind a firewall or cloud security group, verify ports 80/443 there as well — see [DNS, Domains, Firewall, and Ports](./dns-domains-firewall-ports.md).

## Common mistakes

- Editing `sites-available` without the symlink in `sites-enabled`, or forgetting `reload`; `nginx -t` passes but the old config is still live.
- Adding `try_files $uri /index.html` for all paths and serving HTML for missing `/assets/*.js`, causing "Expected a JavaScript module script but the server responded with a MIME type of text/html".
- Using `proxy_pass http://127.0.0.1:3000/;` with a trailing slash inside `location /api/` and accidentally stripping `/api/` from every upstream request.
- Pointing the proxy at `localhost` while the app binds only `127.0.0.1`, producing intermittent `502` on hosts where `localhost` resolves to `::1`.
- Uploading a new build with `rsync` as root and mode `600`, then "fixing" it with `chmod -R 777` instead of correct ownership and directory execute bits.

## Official documentation

- [Nginx Beginner's Guide](https://nginx.org/en/docs/beginners_guide.html) — server blocks, static content roots, and the first reverse-proxy example; check when setting up a new vhost.
- [Nginx ngx_http_proxy_module](https://nginx.org/en/docs/http/ngx_http_proxy_module.html) — exact `proxy_pass` URI rules, `proxy_set_header`, timeouts, and WebSocket examples.
- [Caddy reverse_proxy directive](https://caddyserver.com/docs/caddyfile/directives/reverse_proxy) — Caddy's upstream syntax, load balancing, headers, and transport options.

## Related pages

- [HTTPS, TLS Certificates, and Certbot/ACME](./https-tls-certbot-acme.md)
- [HTTP Errors, Logs, and Monitoring](./http-errors-logs-and-monitoring.md)
- [Caching, Compression, Security Headers, and Performance](./caching-compression-security-headers.md)
- [DNS, Domains, Firewall, and Ports](./dns-domains-firewall-ports.md)
- [Deploying App Services with systemd](./systemd-service-deploy.md)
- [Docker Compose Deployment](./docker-compose-deployment.md)
- [CI/CD Deployment, Zero-Downtime Releases, and Rollback](./ci-cd-zero-downtime-rollback.md)
