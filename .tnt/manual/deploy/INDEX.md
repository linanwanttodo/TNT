# Deploy Manual Index

This domain covers getting websites and applications running and keeping them healthy in production: Nginx/Apache/Caddy configuration and reverse proxies, static sites, HTTPS/TLS with certbot and ACME, DNS and domains, firewalls and ports, systemd services, Docker Compose deployments, CI/CD with zero-downtime releases and rollback, caching/compression/security headers, performance, logging and monitoring, and the common HTTP errors (403, 404, 413, 502, 504, redirect loops, mixed content, TLS failures). Start with the page whose symptoms match, run its 30-second triage, and follow links for deeper configuration.

## Pages

| Page | Title | Use when / symptoms |
| --- | --- | --- |
| [web-server-config-nginx-apache-caddy.md](./web-server-config-nginx-apache-caddy.md) | Web Server Configuration: Nginx, Apache, and Caddy | Serving a static site or SPA; adding a virtual host; `nginx -t` errors; wrong vhost or default welcome page; `proxy_pass` routing and trailing-slash mistakes; WebSocket upgrade fails; 403/404/413/502 from proxy config; safe reload and rollback |
| [https-tls-certbot-acme.md](./https-tls-certbot-acme.md) | HTTPS, TLS Certificates, and Certbot/ACME | Enabling HTTPS; expired certificate; `NET::ERR_CERT_*`; incomplete chain; `certbot renew` failures (`Timeout during connect`, `Invalid response ... 404`); wildcard DNS-01; mixed content; HSTS rollout; TLS handshake errors |
| [http-errors-logs-and-monitoring.md](./http-errors-logs-and-monitoring.md) | HTTP Errors, Logs, and Monitoring | 403, 404, 413, 429, 499, 500, 502, 503, 504; redirect loops; where Nginx/Apache/Caddy/systemd/Docker logs live; `awk`/`journalctl` log analysis; logrotate and disk-full logs; health endpoint; uptime monitoring and alerts |
| [dns-domains-firewall-ports.md](./dns-domains-firewall-ports.md) | DNS, Domains, Firewall, and Ports | Domain resolves wrong or NXDOMAIN; stale AAAA; works on localhost but not from internet; `connection refused` vs `timed out`; ufw/firewalld/nftables; cloud security groups; `ss -ltnp`; Docker bypassing ufw; SSH lockout recovery |
| [systemd-service-deploy.md](./systemd-service-deploy.md) | Deploying App Services with systemd | Running an app binary as a service; `status=203/EXEC`, `200/CHDIR`, `217/USER`, `226/NAMESPACE`, `137`/OOM; `start request repeated too quickly`; env files; journalctl; `daemon-reload`; sandboxing; timers; Text file busy |
| [docker-compose-deployment.md](./docker-compose-deployment.md) | Docker Compose Deployment | Production `compose.yaml`; containers exited/unhealthy/restarting; `port is already allocated`; `depends_on` health conditions; volume permissions; published ports bypassing firewall; `exec format error`; image rollback; log size limits; Caddy in Compose |
| [ci-cd-zero-downtime-rollback.md](./ci-cd-zero-downtime-rollback.md) | CI/CD Deployment, Zero-Downtime Releases, and Rollback | Automating deploys from GitHub Actions; release directories and atomic symlink switch; health-gated activation and auto-rollback; blue-green and rolling deploys; backward-compatible migrations; SSH deploy keys; fast rollback commands |
| [caching-compression-security-headers.md](./caching-compression-security-headers.md) | Caching, Compression, Security Headers, and Performance | Stale site after deploy or uncached assets; `Cache-Control`/`ETag`/CDN cache; gzip/zstd/brotli; `add_header` inheritance trap; CSP, HSTS, X-Frame-Options, Referrer-Policy, Permissions-Policy; TTFB vs download time; HTTP/2 and upstream keepalive |

## Symptoms and keywords

### HTTP status codes and browser errors

- `403 Forbidden`, `directory index of ... is forbidden`, `Permission denied`, `namei -l`, `chmod 755/644`, SELinux `restorecon`
- `404 Not Found`, SPA deep link refresh 404, `try_files`, `FallbackResource`, `Expected a JavaScript module script but the server responded with a MIME type of text/html`
- `413 Request Entity Too Large`, `Content Too Large`, `client_max_body_size`, `LimitRequestBody`, Express `100kb`, upload limit
- `400 Bad Request`, `client sent too long header`, `405 Method Not Allowed`, `429 Too Many Requests`, `Retry-After`
- `499`, client closed request, `500 Internal Server Error`, `502 Bad Gateway`, `connect() failed (111: Connection refused)`, `upstream prematurely closed connection`, `no live upstreams`
- `503 Service Unavailable`, `504 Gateway Timeout`, `upstream timed out (110: Connection timed out)`, `proxy_read_timeout`
- `ERR_TOO_MANY_REDIRECTS`, redirect loop, `Location:` chain, `X-Forwarded-Proto`, Cloudflare Flexible SSL
- `Mixed Content`, `upgrade-insecure-requests`, `NET::ERR_CERT_DATE_INVALID`, `ERR_CERT_AUTHORITY_INVALID`, `ERR_CERT_COMMON_NAME_INVALID`, `unable to get local issuer certificate`, `wrong version number`, `no protocols available`

### Web servers and reverse proxy

- Nginx, Apache, `httpd`, `apache2`, Caddy, `nginx -t`, `nginx -T`, `nginx -T` dump config, `apachectl configtest`, `apachectl -S`, `apachectl -M`, `caddy validate`, `caddy fmt`, `caddy reload`, `caddy adapt`
- virtual host, server block, `server_name`, `sites-available`, `sites-enabled`, `a2ensite`, `a2enmod`, default site, welcome page
- `proxy_pass`, trailing slash, `ProxyPass`, `ProxyPreserveHost`, `reverse_proxy`, `X-Forwarded-For`, `X-Forwarded-Proto`, `X-Real-IP`, `localhost` vs `127.0.0.1` (`::1` 502)
- WebSocket, `Upgrade`, `Connection "upgrade"`, `proxy_http_version 1.1`, `mod_proxy_wstunnel`, `ws://`
- static site, SPA fallback, `root`, `index`, `try_files`, `namei`, `www-data`, `nginx` user, `restart` vs `reload`
- 中文：反向代理、虚拟主机、静态网站、单页应用刷新 404、Nginx 配置、重载配置、WebSocket 代理

### HTTPS, certificates, and ACME

- HTTPS, TLS, SSL, certificate, cert, `fullchain.pem`, `privkey.pem`, `cert.pem`, chain, intermediate, SAN, `openssl s_client`, `openssl x509`
- certbot, Let's Encrypt, ACME, HTTP-01, DNS-01, TLS-ALPN-01, `certbot --nginx`, `certbot certonly --webroot`, `certbot renew --dry-run`, `--force-renewal`, `--deploy-hook`, `--cert-name`, `certbot certificates`, `certbot.timer`, `snap.certbot.renew.timer`
- `Timeout during connect (likely firewall problem)`, `Invalid response from http://.../.well-known/acme-challenge/`, `too many certificates already issued`, rate limit, duplicate certificate
- Caddy automatic HTTPS, `/data` volume for certificates, `_acme-challenge` TXT, wildcard certificate
- HSTS, `Strict-Transport-Security`, `includeSubDomains`, preload, mixed content, `Content-Security-Policy: upgrade-insecure-requests`
- 中文：证书过期、证书续期、自动续期、Let's Encrypt、申请证书、证书链不完整、混合内容、强制 HTTPS、HSTS、通配符证书

### DNS, domains, firewall, and ports

- DNS, domain, registrar, nameserver, NS, A record, AAAA record, CNAME, TXT, MX, TTL, propagation, `dig`, `dig +short`, `dig +trace`, `getent hosts`, `/etc/hosts`, `resolv.conf`, `resolvectl flush-caches`
- `ipconfig /flushdns`, macOS `dscacheutil`, DNS cache, NXDOMAIN, SERVFAIL, DNSSEC, CNAME at apex, stale AAAA, IPv6 `curl -6`
- firewall, ufw, `ufw allow`, `ufw status verbose`, `ufw reset` lockout, firewalld, `firewall-cmd --permanent`, `firewall-cmd --reload`, nftables, iptables, cloud security group, NSG, port forwarding, CGNAT
- ports, `ss -ltnp`, `ss -lunp`, `0.0.0.0` vs `127.0.0.1`, `[::]`, listening socket, `nc -vz`, `Connection refused`, `Connection timed out`, port 80, port 443, 443/udp, port 22, lockout
- 中文：域名解析、DNS 不生效、解析到旧 IP、防火墙、安全组、端口不通、端口占用、80 端口、443 端口、SSH 被防火墙拦住、内网能访问外网不能访问

### systemd services

- systemd, unit file, `myapp.service`, `systemctl`, `systemctl status`, `systemctl daemon-reload`, `systemctl enable --now`, `systemctl restart`, `systemctl reset-failed`, `systemctl cat`, `systemctl edit`, drop-in
- `EnvironmentFile`, `Environment=`, `ExecStart`, `WorkingDirectory`, `User=`, `Restart=on-failure`, `RestartSec`, `TimeoutStopSec`, `AmbientCapabilities=CAP_NET_BIND_SERVICE`, `ProtectSystem=strict`, `ProtectHome`, `ReadWritePaths`, `PrivateTmp`, `NoNewPrivileges`, `LoadCredential`
- `status=203/EXEC`, `status=200/CHDIR`, `status=217/USER`, `status=226/NAMESPACE`, `status=209/STDOUT`, `status=137`, OOM killer, `start request repeated too quickly`, `Result=exit-code`, `NRestarts`
- journald, `journalctl -u`, `journalctl -p err`, `journalctl --disk-usage`, `SystemMaxUse`, `StandardOutput=append:`
- timer, `OnCalendar`, `Persistent=true`, `systemctl list-timers`, `systemd-analyze security`, `systemd-analyze verify`, Text file busy
- 中文：开机自启、进程守护、systemd 服务、服务启动失败、退出码 203、环境变量文件、日志查看、定时任务、systemd timer

### Docker Compose deployment

- Docker, Compose, `docker compose`, `compose.yaml`, `compose.production.yaml`, `.env`, `docker compose config`, `docker compose ps`, `docker compose up -d`, `--wait`, `--no-deps`, `docker compose pull`, `docker compose logs`, `docker compose exec`, `docker compose down -v`
- restart policy, `unless-stopped`, healthcheck, `depends_on`, `condition: service_healthy`, `unhealthy`, `OOMKilled`, exit code, `exec format error`
- ports, `127.0.0.1:3000:3000`, `port is already allocated`, Docker bypasses ufw, `host.docker.internal`, `host-gateway`, service name DNS
- volumes, named volume, bind mount, permission denied, `user: "1000:1000"`, SELinux `:Z`, `pg_dump`, `docker system df`, `json-file` `max-size`, `max-file`, `docker system prune`
- Caddy in Compose, `/data` volume, reverse proxy container, blue-green in Compose
- 中文：容器部署、Docker Compose 上线、容器起不来、容器不健康、端口冲突、数据卷权限、容器日志占满磁盘、Docker 绕过防火墙

### CI/CD, zero-downtime, rollback

- CI/CD, pipeline, GitHub Actions, workflow, `actions/checkout`, `environment: production`, `concurrency`, deploy job, secrets, `DEPLOY_SSH_KEY`, `known_hosts`, `StrictHostKeyChecking`
- rsync, `rsync -az --delete`, release directory, `/srv/myapp/releases`, `current` symlink, `previous`, atomic symlink swap, `ln -sfn`, `mv -Tf`, `readlink -f`
- zero-downtime, zero downtime, blue-green, rolling deploy, socket activation, health check gate, automatic rollback, rollback drill, smoke test
- migration, expand-contract, backward-compatible migration, `CREATE INDEX CONCURRENTLY`, backup before migration, `sudoers` deploy user, `visudo -cf`
- 中文：自动部署、持续部署、上线、发布、零停机、蓝绿部署、滚动发布、回滚、发布失败、软链接切换版本、数据库迁移回滚、部署脚本

### Caching, compression, security headers, performance

- caching, cache, `Cache-Control`, `max-age`, `s-maxage`, `no-cache`, `no-store`, `private`, `immutable`, `stale-while-revalidate`, `ETag`, `If-None-Match`, 304, `Expires`, `Vary: Accept-Encoding`
- CDN, `cf-cache-status`, `x-cache`, purge cache, stale after deploy, hashed assets, `index.html` no-cache, service worker stale
- compression, gzip, brotli, zstd, `gzip on`, `gzip_types`, `gzip_vary`, `gzip_min_length`, `ngx_brotli`, Apache `mod_deflate`, `mod_brotli`, `AddOutputFilterByType`, Caddy `encode zstd gzip`, `Content-Encoding`
- security headers, `Strict-Transport-Security`, `X-Content-Type-Options`, `nosniff`, `X-Frame-Options`, `Referrer-Policy`, `Permissions-Policy`, CSP, `Content-Security-Policy`, `Report-Only`, nonce, `add_header` inheritance, `server_tokens off`, `X-Powered-By`
- performance, TTFB, `time_starttransfer`, HTTP/2, `http2 on`, HTTP/3, QUIC, keepalive, upstream keepalive, bundle size, WebP, AVIF, LCP, INP, CLS, Lighthouse
- 中文：缓存、浏览器缓存、CDN 缓存、发布后还是旧页面、静态资源缓存、gzip 压缩、Brotli、安全响应头、内容安全策略 CSP、性能优化、首字节时间 TTFB、开启 HTTP/2

### Logs, monitoring, and incidents

- access log, error log, `/var/log/nginx/access.log`, `/var/log/nginx/error.log`, `/var/log/apache2/`, `/var/log/httpd/`, `journalctl -u caddy`, `docker compose logs`
- log analysis, `awk '$9'`, top 5xx URLs, slow requests, `$request_time`, `upstream_response_time`, JSON logs, `jq`
- logrotate, `copytruncate`, `postrotate`, `/etc/logrotate.d/`, `logrotate --debug`, disk full, `No space left on device`, `journalctl --vacuum-size`, `df -h`, `lsof +L1`, `truncate -s 0`
- monitoring, health check, `/healthz`, `/readyz`, uptime monitor, TLS expiry monitoring, alerting, 5xx rate, Prometheus, `stub_status`, Sentry, Loki
- 中文：日志、错误日志、访问日志、日志切割、日志占满磁盘、磁盘满了、健康检查、监控告警、网站挂了、5xx 告警、上线后回滚
