---
title: Ports, Listeners and Host Firewalls
domain: network
tags: [ports, ss, lsof, nc, ufw, firewalld, nftables, iptables, firewall, connection-refused, docker, security-groups, lockout]
symptoms:
  - "curl: (7) Failed to connect to host port 443: Connection refused"
  - "connection refused on localhost but works remotely, or works locally but not remotely"
  - "port is listening but external clients cannot connect"
  - "ufw is active but a Docker-published port is still reachable"
  - "firewall-cmd --permanent rule not active until reload"
  - "nftables rule does not match; iptables rule order wrong"
  - "locked myself out of SSH after enabling the firewall"
  - "port is open on 0.0.0.0 but unreachable from another host"
risk: high
---

# Ports, Listeners and Host Firewalls

## When to use

Use this page when a service is unreachable on a TCP/UDP port: to separate "nothing is listening" from "the host firewall rejects or drops it" from "a cloud security group or Docker rule blocks it", and to open or close ports with ufw, firewalld, nftables, or iptables without locking yourself out. It covers listener checks (`ss`, `lsof`, `nc`) and the most common Linux firewall managers, with macOS/Windows notes where they differ.

## 30-second triage

1. On the server, check what is listening and on which address:
   ```sh
   sudo ss -ltnp 'sport = :8080'
   sudo ss -tulpn | grep -E ':(80|443|8080)\b'
   ```
   Healthy: `LISTEN 0 511 0.0.0.0:8080 ... users:(("app",pid=1234,fd=7))`. `127.0.0.1:8080` is loopback-only; `[::]:8080` is IPv6 (often dual-stack); no line means nothing is listening in this network namespace.
2. From the client, test the TCP handshake:
   ```sh
   nc -vz -w 3 203.0.113.10 8080
   curl -sS -v --connect-timeout 3 http://203.0.113.10:8080/ 2>&1 | head -5
   ```
   Immediate `Connection refused` (TCP RST) vs no response until timeout (DROP) vs `succeeded!` (port reachable; problem is above TCP). Test locally with `curl -v http://127.0.0.1:8080/` and `curl -v http://[::1]:8080/`.
3. On the server, read the firewall state without changing anything:
   ```sh
   sudo ufw status verbose 2>/dev/null
   sudo firewall-cmd --state 2>/dev/null && sudo firewall-cmd --list-all 2>/dev/null
   sudo nft list ruleset 2>/dev/null | head -60
   sudo iptables -S 2>/dev/null | head -40
   ```
   Decision: no listener -> app/bind address; listener on `127.0.0.1` -> bind fix or reverse proxy; listener on `0.0.0.0` but refused -> firewall REJECT or wrong namespace/container; timeout -> firewall DROP, cloud security group, or routing; works locally but not remotely -> bind address, host firewall, cloud SG, or NAT/port forwarding.

## Stop the bleeding

- **DANGER — SSH lockout**: never enable or tighten a firewall over SSH without an allow rule for your SSH port and a second open session or out-of-band console (provider VNC/serial). Do not run `ufw enable`, `ufw default deny incoming`, `ufw reset`, `iptables -F`, `iptables -P INPUT DROP`, `nft flush ruleset`, or `firewall-cmd --panic-on` until you have confirmed the SSH allow rule and a rollback path.
- **DANGER — back up rules before editing** (read-only exports):
  ```sh
  sudo iptables-save | sudo tee "/root/iptables-backup-$(date +%F).rules" >/dev/null
  sudo nft list ruleset | sudo tee "/root/nft-ruleset-backup-$(date +%F).nft" >/dev/null
  sudo ufw status verbose | sudo tee "/root/ufw-status-$(date +%F).txt" >/dev/null
  ```
- If you are already locked out, use the provider console and add an allow rule for SSH before anything else:
  ```sh
  sudo ufw allow 22/tcp                     # or your SSH port
  sudo iptables -I INPUT 1 -p tcp --dport 22 -j ACCEPT
  sudo nft insert rule inet filter input tcp dport 22 accept   # check table/chain names first
  ```
  As a last resort from the console, `sudo ufw disable` stops ufw without deleting its rules; re-enable only after fixing the allow rule.
- If an unwanted service is publicly exposed (database, cache, admin panel), stop it or bind it to loopback now (`ss -ltnp` gives the PID; `systemctl stop <service>` or change its config to `127.0.0.1` and restart). Do not assume ufw protects Docker-published ports (see below).
- Do not flush `DOCKER` or `DOCKER-FORWARD` chains by hand; Docker owns them.

## Root cause and investigation

### Is anything listening, and where?

```sh
ss -tulpn
sudo ss -ltnp 'sport = :8080'
ss -lunp                 # UDP listeners
ss -6 -ltnp              # IPv6 listeners
sudo lsof -nP -iTCP:8080 -sTCP:LISTEN
```
- `127.0.0.1:8080` / `[::1]:8080`: loopback only; remote clients and other hosts cannot connect. A reverse proxy on the same host can reach it.
- `0.0.0.0:8080`: all IPv4 interfaces. `[::]:8080`: all IPv6 interfaces; with `net.ipv6.bindv6only=0` (common default) it also accepts IPv4-mapped clients.
- `10.0.0.5:8080`: one interface only.
- `localhost` may resolve to `::1` first; if the app listens only on `127.0.0.1`, `curl http://localhost:8080/` can fail while `curl -4` works.
- No process column: run `ss` with `sudo`; `-p` hides other users' processes.
- Process running but no listener: check app logs (`journalctl -u myapp -n 50 --no-pager`) for `EADDRINUSE` (another process holds the port), permission errors on ports < 1024, or a crash on startup.
- Containers have their own network namespace; `ss` on the host does not show container-internal listeners. Use `docker ps --format 'table {{.Names}}\t{{.Ports}}'`, `docker exec mycontainer ss -ltnp`, or `sudo nsenter -t <pid> -n ss -ltnp`.
- Unix sockets (`ss -lx`) are not TCP; clients must use the socket path.

### Which firewall layer is active?

```sh
systemctl is-active ufw firewalld nftables 2>/dev/null
iptables --version       # shows (nf_tables) or (legacy)
sudo nft list tables
```
- **ufw** (Ubuntu/Debian): `sudo ufw status verbose` shows `Status: active`, default policies (`deny (incoming)`, `allow (outgoing)`), and rules; `sudo ufw status numbered` gives numbers for deletion. Rules live in `/etc/ufw/`; prefer `ufw` commands over editing those files. With `ufw logging on`, drops appear in `journalctl -k | grep UFW` or `/var/log/ufw.log`.
- **firewalld** (RHEL/Rocky/Fedora): zones assign interfaces/sources to rule sets. Inspect with `sudo firewall-cmd --get-active-zones`, `sudo firewall-cmd --list-all`, `sudo firewall-cmd --zone=public --list-all`, `sudo firewall-cmd --get-default-zone`. Runtime changes apply immediately and are lost on reload/reboot; `--permanent` changes are saved to `/etc/firewalld/zones/*.xml` but need `--reload` (or `--runtime-to-permanent` to save runtime state). Services map names to ports (`sudo firewall-cmd --info-service=https`).
- **nftables**: `sudo nft list ruleset`, `sudo nft -a list ruleset` (prints rule handles), `sudo nft list chain inet filter input`. Tables can be `inet` (IPv4+IPv6), `ip`, `ip6`, or `bridge`. A chain with `policy drop` drops anything not matched; rules are evaluated in order, first match wins. `nft list ruleset` also shows rules created by ufw, firewalld, and Docker because they all use nf_tables under the hood.
- **iptables**: `sudo iptables -S` (clean syntax), `sudo iptables -L -n -v --line-numbers` (counters, no DNS lookups), `sudo iptables -t nat -L -n -v` (DNAT/redirect), `sudo iptables -S INPUT`, `sudo iptables -S DOCKER-USER`. Check the backend: `iptables --version` ending in `(nf_tables)` means `iptables-nft`; rules added with `iptables-legacy` may be invisible to `iptables-nft` and `nft`, and vice versa (`sudo iptables-legacy -S`, `sudo iptables-nft -S`).
- **Docker**: publishing a port (`-p 8080:80`) creates DNAT in the nat table and accepts forwarded traffic in the FORWARD path, bypassing ufw INPUT rules. `sudo ufw deny 8080` does not block a Docker-published port. Check `docker ps --format 'table {{.Names}}\t{{.Ports}}'` (`0.0.0.0:8080->80/tcp` is public) and `sudo iptables -t nat -L DOCKER -n -v`.
- **Cloud/provider firewalls**: AWS security groups, GCP VPC firewall rules, Azure NSGs, Oracle security lists, and provider edge firewalls sit outside the host. If a SYN arrives on the host (`sudo tcpdump -i any -nn 'tcp port 8080'`) but the client times out, or the host never sees the packet, suspect the cloud SG/NACL or upstream routing.
- **REJECT vs DROP**: REJECT returns TCP RST (client sees `Connection refused`) or ICMP administratively prohibited (`No route to host`); DROP is silent (client times out). ufw `deny` drops; `ufw reject` sends rejects; nft `reject` vs `drop`; iptables `-j REJECT` vs `-j DROP`.

### Logging what the firewall drops

```sh
sudo journalctl -k -n 50 --no-pager | grep -iE 'UFW|DROP|REJECT'
sudo firewall-cmd --set-log-denied=all    # runtime; logs to journalctl -k
```
For nftables/iptables, add a rate-limited log rule immediately before the drop rule (do not log every packet on a busy host):
```sh
sudo iptables -I INPUT 1 -m limit --limit 5/min -j LOG --log-prefix "ipt-drop "
```
On a host with no rules yet, packet capture is often faster than editing the firewall: `sudo tcpdump -i any -nn -c 20 'tcp port 8080'` shows whether SYNs arrive and whether replies leave (see tcpdump page).

### Local failures with a listener present

- IPv4 vs IPv6 mismatch (`curl -4` / `curl -6`).
- SELinux/AppArmor denials: `sudo ausearch -m avc -ts recent` or `journalctl -k | grep -i denied`.
- Wrong network namespace (container, netns, VPN namespace).
- Port conflict: `ss -ltnp 'sport = :8080'` shows the current holder; stop it or change the port.
- Firewall on the client side (outbound rules) or a proxy intercepting the connection; test with `env -u https_proxy -u HTTPS_PROXY -u all_proxy -u ALL_PROXY`.

### Platform notes (macOS, Windows)

- macOS has no `ss`, `ufw`, or `firewalld`: use `sudo lsof -nP -iTCP:8080 -sTCP:LISTEN` or `netstat -anv -p tcp | grep LISTEN` for listeners; `nc -vz -w 3 host 8080` works; the application firewall is `/usr/libexec/ApplicationFirewall/socketfilterfw --getglobalstate` (app-based, not port-based), and `pfctl -s rules` (root) shows packet-filter rules.
- Windows: `netstat -ano | findstr :8080`, `Get-NetTCPConnection -LocalPort 8080 -State Listen`, and `Test-NetConnection example.com -Port 443` check listeners and reachability; `Get-NetFirewallProfile` and `Get-NetFirewallRule -Enabled True` inspect the firewall, and an elevated PowerShell `New-NetFirewallRule -DisplayName "Allow HTTPS" -Direction Inbound -Protocol TCP -LocalPort 443 -Action Allow` opens a port.

## Solutions

### Safe default

1. Fix the listener before touching the firewall:
   - If the app binds `127.0.0.1` and must be reachable externally, either put a reverse proxy on `127.0.0.1` and expose only 443, or change the app's bind address to `0.0.0.0` (or the specific private IP) and restart it.
   - Verify `ss -ltnp 'sport = :8080'` shows the expected address and process.
2. Open the port in the active firewall manager, preferring source restrictions and temporary rules for testing:
   - **ufw**:
     ```sh
     sudo ufw allow 443/tcp
     sudo ufw allow from 203.0.113.0/24 to any port 22 proto tcp
     sudo ufw limit 22/tcp
     sudo ufw status numbered
     ```
     Delete by rule text or number: `sudo ufw delete allow 443/tcp` or `sudo ufw delete <NUM>`; apply changes with `sudo ufw reload`.
   - **firewalld**:
     ```sh
     sudo firewall-cmd --add-port=8080/tcp --timeout=300   # runtime, auto-expires
     sudo firewall-cmd --permanent --add-service=https
     sudo firewall-cmd --permanent --add-port=8080/tcp
     sudo firewall-cmd --reload
     sudo firewall-cmd --list-all
     ```
     `--timeout` cannot be combined with `--permanent`. Use `sudo firewall-cmd --runtime-to-permanent` to persist current runtime rules.
   - **nftables**:
     ```sh
     sudo nft list chain inet filter input
     sudo nft insert rule inet filter input tcp dport 443 accept
     sudo nft -a list chain inet filter input
     ```
     `insert` puts the rule at the top; `add` appends it, which may place it after a `drop` rule where it never matches. Persist by editing `/etc/nftables.conf` (or the distro's ruleset file) and validating with `sudo nft -c -f /etc/nftables.conf`, then `sudo systemctl reload nftables`.
   - **iptables**:
     ```sh
     sudo iptables -S INPUT
     sudo iptables -I INPUT 1 -p tcp --dport 443 -j ACCEPT
     sudo iptables -L INPUT -n -v --line-numbers
     ```
     Insert at the top for testing; persist with `iptables-persistent` (`/etc/iptables/rules.v4`) on Debian/Ubuntu or your distro's service. Do not mix raw iptables with ufw/firewalld, which will overwrite or reorder rules on reload.
   - **Docker**: bind published ports to loopback when only a local proxy needs them (`-p 127.0.0.1:8080:80` or Compose `ports: ["127.0.0.1:8080:80"]`). For public container ports that must be filtered, use the `DOCKER-USER` chain with conntrack's original port (`-m conntrack --ctorigdstport 8080 --ctdir ORIGINAL -j DROP`) or a cloud security group; never set `"iptables": false` in `daemon.json` as a fix.
   - **Cloud SG**: allow ingress on the port from the intended CIDR only; check both directions if using stateless NACLs; verify from a host outside the VPC.
3. Test from the server (`curl -sS -o /dev/null -w '%{http_code}\n' http://127.0.0.1:8080/`) and from another machine (`nc -vz -w 3 203.0.113.10 8080`). If the remote test fails while localhost works, re-check bind address, host firewall, cloud SG, and NAT/firewall in front of the host.

### Alternatives and trade-offs

- Reverse proxy (nginx, Caddy, Traefik) on 443 forwarding to `127.0.0.1:8080`: one public port, TLS termination, fewer firewall rules; adds a hop and config to maintain.
- SSH tunnel or VPN instead of exposing admin/database ports: `ssh -N -L 8080:127.0.0.1:8080 user@host`; removes public exposure entirely, requires SSH access and is not suitable for public web traffic.
- firewalld rich rules for source-restricted access: `sudo firewall-cmd --permanent --add-rich-rule='rule family="ipv4" source address="203.0.113.0/24" port port="22" protocol="tcp" accept'` then `--reload`; more verbose than services/ports but precise.
- Native nftables ruleset vs ufw/firewalld: native gives sets, maps, counters, atomic reloads, and one syntax for IPv4+IPv6; you lose the distro manager's integration and must own persistence. Run only one manager that writes the input hook.
- `iptables -P INPUT DROP` vs an explicit drop at the end of INPUT: changing the policy is global and easy to lock out; prefer the manager's default-deny setting with an SSH allow rule.
- Cloud SG only (host firewall permissive) vs both: SG-only is simpler but has no defense in depth if the instance gets a public IP or the SG is edited by mistake; both is safer.
- `socat TCP-LISTEN:8080,fork TCP:127.0.0.1:80` for a quick forwarding test; test only, do not leave it running in production.

## Verify the fix

```sh
sudo ss -ltnp 'sport = :8080'
curl -sS -o /dev/null -w 'local=%{http_code}\n' http://127.0.0.1:8080/
nc -vz -w 3 203.0.113.10 8080
curl -sS -o /dev/null -w 'remote=%{http_code}\n' http://203.0.113.10:8080/
```
Passing: `ss` shows the expected bind address and process; local and remote requests return the expected status; `nc` prints `succeeded!`. Confirm the firewall rule is present and hit by traffic (`iptables -L INPUT -n -v` counters increase; `nft list chain ... counter`; `ufw status numbered`; `firewall-cmd --list-all`). Negative test: from a non-allowed source the port should refuse or time out. If the rule must persist, verify after a reboot during a maintenance window with console access.

## Rollback and aftercare

- ufw: `sudo ufw delete allow 8080/tcp` or `sudo ufw delete <NUM>`, then `sudo ufw reload`; restore `/etc/ufw` from backup if needed.
- firewalld: `sudo firewall-cmd --permanent --remove-port=8080/tcp && sudo firewall-cmd --reload` (and `--remove-service=...` for services); runtime-only rules can be removed with `sudo firewall-cmd --remove-port=8080/tcp`.
- nftables: delete the specific rule by handle (`sudo nft delete rule inet filter input handle <N>`); restore a saved ruleset with `sudo nft -f /root/nft-ruleset-backup-YYYY-MM-DD.nft`. Avoid `nft flush ruleset` on a live host (**DANGER**: removes all filtering and may drop your session); if a full restore is unavoidable, do it from the console.
- iptables: `sudo iptables -D INPUT <N>` (recheck line numbers after each delete), or restore `sudo iptables-restore < /root/iptables-backup-YYYY-MM-DD.rules`.
- Remove temporary `--timeout` rules and test comments; keep a short runbook of intentionally open ports (`ss -tulpn` + firewall list); monitor critical ports from outside; remove unused services and close admin/database ports to the public internet.

## Common mistakes

- Enabling ufw or changing default policy over SSH before allowing SSH, then losing the session.
- Assuming ufw blocks Docker-published ports; `-p 8080:80` bypasses INPUT.
- Adding `--permanent` in firewalld and forgetting `--reload`, or adding a runtime rule and expecting it to survive reboot.
- Appending an nftables `add rule` after a `drop` rule so it never matches.
- Running `iptables -F` without checking the default policy or saving rules first (DROP policy = immediate lockout).
- Testing only from the server itself and missing bind-address or cloud SG problems.
- Mixing ufw, firewalld, raw iptables, and nftables on the same host.
- Forgetting IPv6: `iptables` needs `ip6tables`, nftables `inet` covers both, firewalld/ufw handle both; check `ss -6 -ltnp` and the IPv6 rules.
- Leaving databases and admin panels bound to `0.0.0.0`.
- Running `nc -z` without `-w` and hanging on filtered ports.

## Official documentation

- [RFC Editor](https://www.rfc-editor.org/) — official protocol specifications and errata.
- [curl documentation](https://curl.se/docs/) — official curl options, errors and protocol behavior.
- [OpenSSL documentation](https://docs.openssl.org/) — official command and library reference for certificates and TLS.

## Related pages

- [Connection Timeouts, Retries, Load Balancers and Intermittent Failures](./connection-timeouts-retries-and-intermittent.md)
- [Routing, Ping, Traceroute and IPv6](./routing-ping-traceroute-and-ipv6.md)
- [Packet Capture with tcpdump](./packet-capture-tcpdump.md)
- [HTTP Debugging with curl](./http-debugging-with-curl.md)
- [Proxies and NO_PROXY](./proxies-and-no-proxy.md)
- [DNS Resolution and Caching](./dns-resolution-and-caching.md)
