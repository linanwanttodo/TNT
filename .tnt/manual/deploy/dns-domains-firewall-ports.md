---
title: "DNS, Domains, Firewall, and Ports"
domain: deploy
tags: [dns, dig, a-record, aaaa, cname, ttl, propagation, domain, nameserver, firewall, ufw, firewalld, nftables, security-group, ports, ss, connection-refused, timeout]
symptoms:
  - "Domain resolves to the wrong IP or does not resolve at all (NXDOMAIN)"
  - "Works on the server via curl 127.0.0.1 but not from the internet"
  - "Connection timed out / connection refused on port 80 or 443"
  - "certbot HTTP-01 fails with Timeout during connect (likely firewall problem)"
  - "IPv4 works but IPv6 hangs (or the reverse)"
  - "ufw is active but Docker-published ports are still reachable"
  - "Locked out of SSH after enabling the firewall"
risk: high
---

# DNS, Domains, Firewall, and Ports

## When to use

A domain does not resolve or resolves to the wrong server, a site works locally but not from the internet, a new server is unreachable on 80/443, or you need to open ports without locking yourself out. This page covers DNS record checks and propagation, host firewall configuration (ufw, firewalld, nftables), cloud security groups, listening sockets, and the difference between "refused" and "timed out".

## 30-second triage

1. Ask public DNS what it returns for IPv4, IPv6, and aliases:
   ```sh
   dig +short A example.com
   dig +short AAAA example.com
   dig +short CNAME www.example.com
   ```
   Expected: `A` is your server's public IPv4. An empty `AAAA` is fine; a stale `AAAA` pointing at an old server is a classic cause of intermittent failures on IPv6-capable clients.
2. On the server, check what is listening and on which address:
   ```sh
   sudo ss -ltnp | grep -E ':(80|443|3000)\b'
   ```
   `0.0.0.0:80` or `[::]:80` is reachable from outside (subject to firewall). `127.0.0.1:3000` is loopback-only and must sit behind a reverse proxy.
3. Check the local firewall, then from an external network:
   ```sh
   sudo ufw status verbose          # Debian/Ubuntu
   sudo firewall-cmd --list-all     # RHEL/Fedora
   curl -vI --max-time 10 http://example.com 2>&1 | grep -E 'Trying |Connected|HTTP/|timed out|refused'
   ```
   Decide: wrong DNS → fix records; `Connection refused` → nothing listening or firewall REJECT; `Connection timed out` → firewall DROP, cloud security group, or wrong IP; HTTP response → network is fine, debug the app/proxy.

## Stop the bleeding

- **Never flush or reset a firewall over SSH without a fallback.** Add SSH access before enabling anything, keep the current SSH session open, and open a second session to prove access works before closing the first.
  ```sh
  sudo ufw allow 22/tcp          # or: sudo ufw allow OpenSSH
  sudo ufw status verbose
  ```
  **DANGER:** `sudo ufw reset`, `sudo iptables -F`, and `sudo nft flush ruleset` can remove the rule that keeps your SSH session alive. On a cloud VM you may recover through the provider's serial console or rescue mode, but there is no guarantee — never run these casually over a remote shell.
- **DNS migration gone wrong:** restore the old record immediately and keep the old server running until the TTL window has passed. If you planned ahead, the record TTL was lowered to 300 seconds before the change; if not, some resolvers will keep the old answer for hours.
- **Database or internal service accidentally exposed:** bind it to `127.0.0.1` (or a private network interface) and block the port at the firewall immediately. **DANGER:** do not test "is it exposed" by scanning the public internet; check `ss -ltnp` and your cloud security group rules instead.

## Root cause and investigation

### Step 1: DNS records and authoritative answers

```sh
dig example.com +noall +answer          # full answer with TTL
dig +short NS example.com               # which nameservers are authoritative
dig +short example.com @1.1.1.1         # public resolver view
dig +short example.com @8.8.8.8
dig +trace example.com | tail -20       # delegation path from the root
```

Record types you will actually touch:

| Type | Purpose | Notes |
| --- | --- | --- |
| `A` | Hostname → IPv4 | One or more IPs; round-robin if multiple |
| `AAAA` | Hostname → IPv6 | Remove it if the server has no working IPv6 or the firewall does not allow 443 on IPv6 |
| `CNAME` | Alias → another name | Common for `www` → apex; most providers forbid a CNAME at the zone apex, use ALIAS/ANAME/flattening there |
| `TXT` | Verification, SPF/DKIM/DMARC, ACME DNS-01 | For wildcard certificates, `_acme-challenge.example.com` TXT |
| `MX` / `NS` | Mail routing / delegation | Nameservers must match the registrar's delegation for your zone |

If `dig` against the authoritative nameserver returns the new value but `@1.1.1.1` returns the old one, the change is propagating and cached per the old TTL. If `dig NS example.com` shows nameservers different from the ones configured at your registrar, the registrar's delegation is overriding your DNS provider's zone. `SERVFAIL` usually means DNSSEC is misconfigured (missing or wrong `DS` record, or an unsigned zone with a stale DS) — check with your DNS provider before assuming the domain is broken.

### Step 2: Local resolver versus public DNS

```sh
getent hosts example.com           # what the OS resolver (NSS) returns, honors /etc/hosts
cat /etc/hosts
resolvectl status 2>/dev/null | head -30
```

`getent` is the right check for "what will this machine connect to"; `dig` bypasses `/etc/hosts` and NSS. Flush local caches when a stale entry lingers:

- Linux (systemd-resolved): `sudo resolvectl flush-caches`
- macOS: `sudo dscacheutil -flushcache; sudo killall -HUP mDNSResponder`
- Windows (Admin PowerShell): `ipconfig /flushdns`

To test the server without waiting for DNS, bypass resolution on the command line:

```sh
curl -sSI --resolve example.com:80:<SERVER_IP> http://example.com/
curl -sSI --resolve example.com:443:<SERVER_IP> https://example.com/
```

If `--resolve` works and plain `curl https://example.com` does not, the problem is DNS (or CDN), not the server.

### Step 3: Listening sockets and bind addresses

```sh
sudo ss -ltnp
sudo ss -ltnp '( sport = :80 or sport = :443 )'
curl -sSI http://127.0.0.1:3000/          # local app check
curl -sSI http://<SERVER_PUBLIC_IP>:3000/ # from another machine if testing exposure
```

- `127.0.0.1:3000` — loopback only; fine behind a host reverse proxy, invisible externally.
- `0.0.0.0:3000` — all IPv4 interfaces; reachable from anywhere the firewall permits.
- `[::]:3000` — IPv6 (often dual-stack depending on `net.ipv6.bindv6only`).
- Nothing listening — the app is not running, crashed, or bound to a different port; check `journalctl -u myapp` or `docker compose ps`.

Docker note: `ports: ["8080:80"]` publishes on all interfaces and Docker inserts its own forwarding rules that bypass ufw/firewalld on many Linux setups. Bind explicitly to loopback for anything behind a proxy: `ports: ["127.0.0.1:3000:3000"]`, and never publish database ports publicly. See [Docker Ports, Networks, and DNS](../docker/ports-networks-dns.md).

### Step 4: Firewall layers, from the host outward

1. **Host firewall** — `ufw` (Debian/Ubuntu), `firewalld` (RHEL/Fedora), raw `nftables`/`iptables`. Check the active backend first: `sudo ufw status verbose`, `sudo firewall-cmd --state`, `sudo nft list ruleset | head -40`.
2. **Cloud security group / network firewall** — AWS Security Groups, GCP VPC firewall rules, Azure NSGs, Alibaba/Tencent security groups, Hetzner Cloud Firewall. These are separate from the OS firewall and block traffic before it reaches the NIC. Both layers must allow the port.
3. **Provider or router** — home servers need port forwarding on the router; if the ISP uses CGNAT you have no inbound public IPv4 and need a tunnel or a VPS.
4. **CDN/WAF in front** — if DNS points to a CDN, the origin may only accept the CDN's IP ranges; requests hitting the origin IP directly are not the real user path.

### Step 5: Refused versus timed out

- **Connection refused** (`curl: (7) Failed to connect ... Connection refused`): the packet reached the host and was actively rejected — usually nothing listening on that port, or a firewall rule with `REJECT`. Confirm with `sudo ss -ltnp` and local `curl`.
- **Connection timed out** (`curl: (28) Connection timed out`): packets are dropped or routed nowhere — firewall `DROP` policy, cloud security group missing the rule, wrong IP, server offline, or upstream network filtering. Test from a second external network (phone hotspot) to rule out your local network.
- **TLS-specific failures** on 443 mean the port is reachable; see [HTTPS, TLS, and Certbot](./https-tls-certbot-acme.md).

```sh
nc -vz -w 5 example.com 443        # or: timeout 5 bash -c '</dev/tcp/example.com/443' && echo open
curl -4 -sSI --max-time 10 https://example.com | head -1
curl -6 -sSI --max-time 10 https://example.com | head -1
```

## Solutions

### Safe default

1. **Set DNS correctly.** At your DNS provider create `A example.com -> <SERVER_IP>` and either `A www.example.com -> <SERVER_IP>` or `CNAME www -> example.com`. Delete stale `AAAA` records unless IPv6 is configured and firewalled end to end. Use a low TTL (300s) while migrating, then raise it to 3600+ once stable. Wait for propagation and verify from multiple resolvers:
   ```sh
   dig +short A example.com @1.1.1.1
   dig +short A example.com @8.8.8.8
   dig +short AAAA example.com @1.1.1.1
   ```
2. **Open only 22, 80, and 443 on the host firewall.** ufw:
   ```sh
   sudo ufw allow 22/tcp
   sudo ufw allow 80/tcp
   sudo ufw allow 443/tcp
   sudo ufw enable
   sudo ufw status verbose
   ```
   firewalld:
   ```sh
   sudo firewall-cmd --permanent --add-service=ssh
   sudo firewall-cmd --permanent --add-service=http
   sudo firewall-cmd --permanent --add-service=https
   sudo firewall-cmd --reload
   sudo firewall-cmd --list-all
   ```
   Keep `ufw enable` / `--reload` in a session where you already have a second SSH connection open and tested. If you use HTTP/3 (QUIC), also allow `443/udp`.
3. **Open the same ports in the cloud security group**, scoped to `0.0.0.0/0` and `::/0` for 80/443 only. Restrict SSH (22) to your admin IP ranges or use a bastion/VPN; never expose 3306, 5432, 6379, 27017, or 9200 to the internet.
4. **Verify from outside** with `curl -vI http://example.com` and `curl -vI https://example.com`, plus `curl -6` if you kept an AAAA record.

### Alternatives and trade-offs

- **CDN/proxy in front (Cloudflare, CloudFront, Fastly)** — hides the origin IP, adds DDoS protection and TLS, and lets you close origin ports 80/443 to everyone except the CDN's ranges. Trade-off: you must trust and configure `X-Forwarded-For`/real-IP restoration and keep the CDN in "Full (strict)" TLS mode.
- **Tunnel instead of inbound ports (Cloudflare Tunnel, Tailscale Funnel, ngrok)** — works behind CGNAT or when you refuse to open ports; the provider becomes part of your request path and uptime.
- **Cloud load balancer** — terminate TLS and health-check backends; security groups only allow the load balancer, backends stay private. More moving parts and cost.
- **Changing the app to listen on port 80/443 directly** — avoids a proxy but requires root or `CAP_NET_BIND_SERVICE` and loses static caching, TLS automation, and easy zero-downtime reloads.
- **IPv6-only or dual-stack** — dual-stack is ideal if your host and firewall rules cover both families; otherwise publish only `A` records to avoid clients picking a broken `AAAA`.

## Verify the fix

```sh
dig +short A example.com @1.1.1.1              # expected server IP
dig +short AAAA example.com @1.1.1.1           # empty or correct IPv6
sudo ss -ltnp | grep -E ':(80|443)\b'          # server listening on 0.0.0.0/[::]
sudo ufw status verbose                        # 22/80/443 ALLOW IN
curl -4 -sSI --max-time 10 http://example.com | head -1
curl -4 -sSI --max-time 10 https://example.com | head -1
curl -6 -sSI --max-time 10 https://example.com | head -1   # only if AAAA exists
nc -vz -w 5 example.com 443
```

Passing result: public resolvers return the expected IPs, the server listens on the right interface, each layer's firewall shows the intended rules, and curl from an external network gets an HTTP response rather than a timeout. Check from a phone on cellular data if possible — it bypasses your office/VPN network and DNS caches.

## Rollback and aftercare

- **DNS:** revert to the previous record value; keep the old server serving until the old TTL has expired everywhere. Restore the TTL only after verification.
- **Firewall:** remove a specific rule with `sudo ufw delete allow 80/tcp` or `sudo firewall-cmd --permanent --remove-service=http && sudo firewall-cmd --reload`. If you are locked out, use the cloud provider's web console/serial console or rescue mode to run `sudo ufw disable` or fix the rules; this is why the second SSH session test matters.
- **Aftercare:** document every DNS record and its purpose, enable registrar auto-renew and expiry alerts, record firewall rules as code where possible, audit open ports quarterly (`sudo ss -ltnp`, cloud SG review), and disable password SSH login in favor of keys.

## Common mistakes

- Forgetting the cloud security group because `ufw` says the port is allowed; both layers must permit traffic.
- Leaving a stale `AAAA` record from an old server; IPv6-capable clients (and Let's Encrypt validation) hit the dead address.
- Enabling `ufw` before allowing SSH, or running `ufw reset` over SSH and getting locked out.
- Assuming ufw blocks Docker-published ports; Docker writes its own forwarding rules — bind published ports to `127.0.0.1` instead.
- Publishing `0.0.0.0:5432:5432` or `0.0.0.0:6379:6379` for "debugging" and exposing the database to the internet.
- Putting a `CNAME` at the zone apex, which many DNS providers reject or silently break.
- Using `dig` to test what the local machine connects to (it ignores `/etc/hosts`) or editing `/etc/hosts` and expecting public DNS to change.
- Changing DNS with a 86400 TTL right before a migration and expecting instant cutover.
- Testing a port from inside the same host and concluding it is reachable from the internet.

## Official documentation

- [dig(1) manual page](https://manpages.debian.org/bookworm/bind9-dnsutils/dig.1.en.html) — query syntax, `+short`, `+trace`, `@server`, and record-type options.
- [ufw(8) manual page](https://manpages.ubuntu.com/manpages/noble/man8/ufw.8.html) — rule syntax, `status verbose`, application profiles, and reset behavior.
- [firewalld documentation](https://firewalld.org/documentation/) — zones, services, runtime vs permanent rules, and `firewall-cmd` usage.

## Related pages

- [Web Server Configuration: Nginx, Apache, and Caddy](./web-server-config-nginx-apache-caddy.md)
- [HTTPS, TLS Certificates, and Certbot/ACME](./https-tls-certbot-acme.md)
- [HTTP Errors, Logs, and Monitoring](./http-errors-logs-and-monitoring.md)
- [Docker Compose Deployment](./docker-compose-deployment.md)
- [Docker Ports, Networks, and DNS](../docker/ports-networks-dns.md)
- [Ports and Dev Servers](../dev/ports-and-dev-servers.md)
