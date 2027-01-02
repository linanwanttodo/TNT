---
title: "Networking Basics: Interfaces, Routes, DNS, Ports, and Firewalls"
domain: linux
tags: [network, ip, dns, resolvectl, dig, curl, ss, ping, firewall, ufw, nftables, firewall-cmd, route, nmcli, netplan]
symptoms:
  - "Temporary failure in name resolution"
  - "Could not resolve host"
  - "Name or service not known"
  - "Connection refused"
  - "Connection timed out"
  - "Network is unreachable"
  - "No route to host"
  - "curl: (6) Could not resolve host"
  - "curl: (7) Failed to connect"
  - "Works by IP but not by hostname"
  - "Port open locally but unreachable remotely"
risk: medium
---

# Networking Basics: Interfaces, Routes, DNS, Ports, and Firewalls

## When to use

Use this page when a host cannot reach the network or internet, DNS resolution fails, a service is unreachable from another machine, or you need to inspect interfaces, routes, listening sockets, and firewall rules safely. It covers `ip`, `ss`, `resolvectl`/`dig`/`getent`, `curl`/`nc`, NetworkManager and netplan basics, ufw/firewalld/nftables checks, and the difference between refused, timed-out, and unreachable connections. Linux is primary; macOS/Windows differences are noted where they matter.

## 30-second triage

1. Check link, address, and route:
   ```sh
   ip -br link
   ip -br addr
   ip route
   ```
   Expected: the interface is `UP` with `<...UP,LOWER_UP>` in `ip link`, has an IPv4/IPv6 address, and `ip route` shows `default via <gateway> dev <iface>`. A `DOWN` interface, missing address, or missing default route explains almost every "Network is unreachable" error.

2. Separate IP connectivity from DNS:
   ```sh
   ping -c 3 1.1.1.1
   ping -c 3 example.com
   getent hosts example.com
   dig +short example.com
   ```
   Expected: `ping 1.1.1.1` succeeds (0% packet loss); `ping example.com` resolves and replies; `getent hosts` prints an address; `dig +short` prints an address. If the IP ping works but names fail, the problem is DNS. If ICMP is blocked, test TCP instead: `curl -v --max-time 5 https://1.1.1.1/`.

3. Inspect DNS configuration and which resolver is in charge:
   ```sh
   ls -l /etc/resolv.conf
   resolvectl status
   cat /etc/resolv.conf
   ```
   Expected: `resolvectl status` shows `Current DNS Server` and `DNS Servers` per link (when systemd-resolved manages DNS); `/etc/resolv.conf` either points to `127.0.0.53` (stub resolver) or lists real nameservers (NetworkManager "foreign" mode or manual file). Empty DNS servers or a dead nameserver IP cause "Temporary failure in name resolution".

4. For a service unreachable from elsewhere, check the listener and firewall on the server, then test from the client:
   ```sh
   # on the server
   sudo ss -ltnp 'sport = :8080'
   curl -v --max-time 5 http://127.0.0.1:8080/
   sudo ufw status verbose        # or: sudo firewall-cmd --list-all; sudo nft list ruleset
   # on the client
   nc -vz -w 5 <server-ip> 8080
   curl -v --max-time 5 http://<server-ip>:8080/
   ```
   Expected: `ss` shows `0.0.0.0:8080` or `[::]:8080` (not only `127.0.0.1:8080`), local `curl` returns a response, and firewall rules allow the port. From the client, `nc` reports `succeeded!` or `Connection refused`/`timed out`, which tells you which failure class you have.

5. Decision: no link/address/route -> interface section; IP works, names fail -> DNS; local works, remote fails -> bind address, firewall, or cloud security group; refused vs. timeout -> reachability section.

## Stop the bleeding

- Never flush firewall rules on a remote host (`sudo iptables -F`, `sudo nft flush ruleset`, `sudo ufw reset`, `sudo ufw disable`) to "test" connectivity. **DANGER** You can expose services to the network or lock yourself out of SSH. Add a narrow allow rule instead, and keep a console/out-of-band session available.
- Before enabling a firewall over SSH, allow SSH first: `sudo ufw allow OpenSSH` (or `sudo ufw allow 22/tcp`), then `sudo ufw --dry-run enable` to preview, then `sudo ufw enable`. With firewalld, add the rule at runtime first (`sudo firewall-cmd --add-service=ssh`), open a second SSH session to confirm, then make it permanent.
- Do not restart `NetworkManager`, `systemd-networkd`, or networking over your only remote connection. If you must change remote network config with netplan, use `sudo netplan try` (it auto-reverts unless you confirm) and a backup of the YAML.
- DNS outage: test with a direct query (`dig +short @1.1.1.1 example.com`) and, if systemd-resolved is in use, set a temporary per-link server (`sudo resolvectl dns <iface> 1.1.1.1`) or edit the config managed by NetworkManager/netplan/resolved. Do not hand-edit `/etc/resolv.conf` if it is a symlink or marked as managed; the change is overwritten on reconnect.
- Save evidence before changing anything:
  ```sh
  { ip -br link; ip -br addr; ip route; resolvectl status; ss -tulpn; } > /tmp/net-snapshot.txt
  journalctl -u NetworkManager -b --no-pager > /tmp/nm.log 2>/dev/null
  ```
- Proxy environment variables can make a working network look broken; check `env | grep -i proxy` before debugging further.

## Root cause and investigation

### Link layer and addressing

- `ip -br link` shows admin/operational state: `UP` with `LOWER_UP` means carrier is present; `NO-CARRIER` means cable/Wi-Fi association missing; `DOWN` means administratively down. `ip -s link` adds RX/TX errors and drops.
- Bring an interface up temporarily: `sudo ip link set dev eth0 up`; check Wi-Fi with `nmcli radio wifi`, `nmcli device wifi list`, `rfkill list`, `nmcli device connect wlan0`. `ethtool eth0` shows `Link detected: yes` and speed/duplex; `dmesg | grep -iE 'eth|wlan|firmware'` shows driver/firmware errors.
- Addressing: `ip -br addr`; DHCP leases via `nmcli -f IP4 connection show "<name>"` or `networkctl status <iface>`; static config lives in NetworkManager (`/etc/NetworkManager/system-connections/*.nmconnection`, edited with `nmcli connection modify`), netplan (`/etc/netplan/*.yaml` on Ubuntu Server), or `/etc/network/interfaces` on older Debian. Temporary address: `sudo ip addr add 192.0.2.10/24 dev eth0` (lost on reboot/reconnect).
- Duplicate IP or ARP problems: `ip neigh` shows neighbour states (`REACHABLE`, `STALE`, `FAILED`, `INCOMPLETE`); `ip -s neigh` counters. In VMs/containers, confirm the virtual NIC is attached and the host bridge has the address.

### Routing

- `ip route` shows the routing table; a default route (`default via <gateway> dev <iface>`) is required for off-subnet traffic. Multiple default routes are allowed; lowest metric wins.
- Ask the kernel which route and source address it will use: `ip route get 8.8.8.8` prints something like `8.8.8.8 via 192.168.1.1 dev eth0 src 192.168.1.20 uid 1000`. If the interface is `tun0`, `docker0`, or a VPN, traffic is being routed there; check `ip rule` for policy routing and `ip -6 route` for IPv6.
- Test the gateway (`ping -c 2 <gateway>`), then a public IP (`ping -c 3 1.1.1.1`), then a name. `mtr -rwc 5 1.1.1.1` (if installed) or `traceroute` shows where packets stop. `ip neigh show <gateway>` should be `REACHABLE` or `STALE`.
- "Network is unreachable" means no route matches (missing default route or wrong subnet mask). "No route to host" usually means an ICMP host-unreachable came back (firewall REJECT or router problem). "Connection timed out" means packets were dropped or replies never arrived (firewall DROP, cloud security group, wrong IP, dead host).

### DNS resolution

- `getent hosts <name>` uses the same NSS path as most applications (`/etc/nsswitch.conf`: `hosts: files mdns4_minimal [NOTFOUND=return] dns`), so it checks `/etc/hosts` then DNS. `dig` queries DNS directly, bypassing `/etc/hosts` and NSS. When they disagree, `/etc/hosts` or NSS is the difference.
- `/etc/hosts` format: `192.0.2.10 app.example.com app`; `127.0.0.1 localhost`; `::1 localhost ip6-localhost ip6-loopback`. Test with `getent hosts app` and `getent ahosts app`.
- systemd-resolved: stub listener `127.0.0.53` (from `/etc/resolv.conf` -> `/run/systemd/resolve/stub-resolv.conf`); `resolvectl status` shows per-link DNS servers, DNS domains, DNSSEC/DoT, and `resolv.conf mode` (`stub`, `foreign`, `static`). `resolvectl query example.com` shows the answer, server used, and authentication. Per-link routing domains starting with `~` (for example `~corp.example.com`) send only matching queries to that link's DNS; VPN split DNS relies on this.
- Check resolver reachability: `dig +short @1.1.1.1 example.com` (bypasses local config); if that works but `getent hosts` fails, the local resolver configuration is wrong. `resolvectl flush-caches` clears cached negative/positive answers; `systemctl status systemd-resolved` and `journalctl -u systemd-resolved -b` show resolver errors. If `resolv.conf` points to `127.0.0.53` while `systemd-resolved` is stopped, every lookup fails with "Temporary failure in name resolution".
- Error meanings: "Temporary failure in name resolution" (EAI_AGAIN) means no DNS server answered or timed out; "Name or service not known" / "Could not resolve host" (EAI_NONAME / curl exit 6) means NXDOMAIN or no matching record; "No address associated with hostname" means only the wrong address family exists (for example an AAAA-only record with IPv4-only client).
- NetworkManager-managed DNS: `nmcli connection show "<name>" | grep -i dns`; `nmcli connection modify "<name>" ipv4.dns "1.1.1.1 8.8.8.8" ipv4.ignore-auto-dns yes` (and `ipv6.dns` if needed), then `nmcli connection up "<name>"`. With netplan, add `nameservers: addresses: [1.1.1.1, 8.8.8.8]` under the interface and `sudo netplan try`.
- systemd-resolved config: `/etc/systemd/resolved.conf` and `/etc/systemd/resolved.conf.d/*.conf` with `[Resolve]` `DNS=`, `FallbackDNS=`, `DNSOverTLS=`, `DNSSEC=`; then `sudo systemctl restart systemd-resolved`.

### Ports, listeners, and bind addresses

- `sudo ss -ltnp` shows TCP listeners and owning processes; `sudo ss -lunp` adds UDP; `sudo ss -ltnp 'sport = :8080'` filters by port. Bind addresses matter:
  - `127.0.0.1:8080` / `[::1]:8080`: loopback only, unreachable from other machines. Change the app config to bind `0.0.0.0` or `::` (or a specific LAN IP).
  - `0.0.0.0:8080` (shown as `*:8080` in some tools): all IPv4 interfaces.
  - `[::]:8080`: all IPv6 interfaces; with `net.ipv6.bindv6only=0` (default) it may also accept IPv4-mapped connections.
- `curl -v http://127.0.0.1:8080/` tests the app locally; `curl -v http://<server-ip>:8080/` tests the LAN interface on the same host. If loopback works but the LAN IP fails, it is a bind-address or host-firewall problem.
- Docker and containers: published ports (`docker run -p 8080:80`) are handled by Docker's NAT rules and **bypass ufw** by default. `docker ps --format '{{.Names}}\t{{.Ports}}'` and `docker port <name>` show mappings; bind to loopback (`-p 127.0.0.1:8080:8080`) and reverse-proxy if the service should not be public. Cloud hosts also have security groups/network ACLs outside the VM.

### Connection failure classes and curl exit codes

| Symptom | Meaning | Next check |
| --- | --- | --- |
| `Connection refused` / `curl: (7) Failed to connect ... Could not connect to server` | TCP RST: nothing listening on that IP:port, or firewall REJECT | `sudo ss -ltnp 'sport = :PORT'`; bind address; IPv4 vs IPv6 (`curl -4`/`-6`); `localhost` may resolve to `::1` while the server listens only on `127.0.0.1` |
| `Connection timed out` / `curl: (28) Operation timed out` | Packets dropped: firewall DROP, security group, routing, wrong host, overloaded service | `nc -vz -w 5 host port`, `mtr`, firewall/security group rules |
| `Network is unreachable` | No route in the local routing table | `ip route`, default gateway, interface up |
| `No route to host` | ICMP host-unreachable from a router/firewall REJECT | gateway reachability, firewall rules |
| `Connection reset by peer` / `curl: (56) Recv failure` | Peer or middlebox sent RST mid-connection | app crash, TLS/protocol mismatch, proxy/firewall |
| `curl: (52) Empty reply from server` | TCP connected but no HTTP response | wrong port/protocol (HTTPS to HTTP port), app error |
| `curl: (6) Could not resolve host` | DNS failure | DNS section |
| `curl: (60) SSL certificate problem` | TLS trust/expiry/hostname mismatch | `openssl s_client -connect host:443 -servername host`, system clock (`timedatectl`) |

- Test a port without extra tools: `nc -vz -w 5 <host> <port>` (OpenBSD netcat) or `timeout 5 bash -c '</dev/tcp/<host>/<port>' && echo open` (bash built-in; prints `Connection refused` on a closed port). To check a listener locally, `nc -lvnp 9000` (run in a second terminal; stop with Ctrl-C) and connect from the client.
- `ss -tan state established '( sport = :8080 )'` shows active connections; `ss -s` prints summary counts.
- Proxy settings: `env | grep -iE '^(http|https|all|no)_proxy='`; `curl -v` prints `Uses proxy env variable https_proxy` when a proxy is active. Bypass for a test with `curl --noproxy '*' -v http://host/`; set `NO_PROXY` for internal hosts. Package managers (apt, pip, npm) have their own proxy config files.

### Firewalls and network managers

- **ufw (Ubuntu/Debian):** `sudo ufw status verbose`, `sudo ufw status numbered`, rules like `sudo ufw allow 22/tcp`, `sudo ufw allow from 10.0.0.0/8 to any port 5432 proto tcp`, delete by number (`sudo ufw delete <n>`). Default policy is deny incoming, allow outgoing. `sudo ufw --dry-run enable` previews changes without applying. `sudo ufw reset` disables and removes all rules (**DANGER** on remote hosts).
- **firewalld (RHEL/Fedora):** `sudo firewall-cmd --state`, `sudo firewall-cmd --list-all`, `sudo firewall-cmd --get-active-zones`. Runtime changes vanish on reload/reboot unless made with `--permanent` and applied with `--reload`; add both: `sudo firewall-cmd --permanent --add-port=8080/tcp && sudo firewall-cmd --reload`. Services: `--add-service=https`.
- **nftables:** `sudo nft list ruleset`; `sudo nft -a list table inet filter`. Edit the ruleset in `/etc/nftables.conf` (or distribution files) and apply with `sudo nft -f /etc/nftables.conf`; avoid ad-hoc `flush ruleset` on live systems.
- **iptables (nft backend):** `sudo iptables -L -n -v --line-numbers`, `sudo iptables -t nat -L -n -v` (Docker rules appear here). Modern distributions use `iptables-nft`; prefer nftables/firewalld/ufw for new rules.
- **NetworkManager:** `nmcli general status`, `nmcli device status`, `nmcli connection show --active`, `nmcli connection up "<name>"`, `nmcli connection down "<name>"`. Logs: `journalctl -u NetworkManager -b`.
- **systemd-networkd + netplan (Ubuntu Server):** `networkctl list`, `networkctl status <iface>`; netplan YAML in `/etc/netplan/`; `sudo netplan try` applies with automatic rollback after the timeout (default 120s unless `--timeout` is given) if you do not confirm; `sudo netplan apply` applies immediately; `netplan get` prints the merged config.
- **MTU and PMTU:** if small requests work but large transfers hang (VPN/PPPoE/tunnels), check `ip link show | grep mtu` and test with `ping -M do -s 1472 -c 1 <host>` (IPv4, 1500-byte MTU) or `ping -6 -M do -s 1452 -c 1 <host>`. Lower the interface MTU (for example `nmcli connection modify "<name>" ipv4.mtu 1400`) if a tunnel requires it.

## Solutions

### Safe default

1. **Restore basic connectivity** by bringing the link up and renewing the lease:
   ```sh
   sudo ip link set dev eth0 up
   nmcli device connect eth0            # or: nmcli connection up "<name>"
   ip -br addr; ip route
   ```
   For Wi-Fi: `nmcli radio wifi on`, `nmcli device wifi list`, `nmcli device wifi connect "<ssid>" password "<pass>"` (avoid leaving the password in shell history; use `--ask`). On systemd-networkd servers: `networkctl up <iface>` / `networkctl renew <iface>`.

2. **Fix DNS** by editing the configuration owned by your network manager, not `/etc/resolv.conf` directly:
   ```sh
   # NetworkManager
   sudo nmcli connection modify "<name>" ipv4.dns "1.1.1.1 8.8.8.8" ipv4.ignore-auto-dns yes
   sudo nmcli connection up "<name>"
   # or temporary, systemd-resolved per-link:
   sudo resolvectl dns <iface> 1.1.1.1 8.8.8.8
   sudo resolvectl flush-caches
   getent hosts example.com && dig +short example.com
   ```
   For a permanent systemd-resolved setting, create `/etc/systemd/resolved.conf.d/dns.conf` with `[Resolve]` and `DNS=1.1.1.1 8.8.8.8`, then `sudo systemctl restart systemd-resolved`. For netplan, add `nameservers:` to the interface and `sudo netplan try`. Check `/etc/hosts` for stale entries.

3. **Make a service reachable** by binding it correctly and opening only the needed port:
   ```sh
   sudo ss -ltnp 'sport = :8080'        # confirm bind address; fix app config to 0.0.0.0/:: if needed
   sudo systemctl restart myapp.service
   sudo ufw allow from 10.0.0.0/8 to any port 8080 proto tcp   # ufw example
   sudo ufw status numbered
   ```
   For firewalld: `sudo firewall-cmd --permanent --add-port=8080/tcp && sudo firewall-cmd --reload`. For nftables, add the rule to the ruleset file and reload with `nft -f`. Also check the cloud security group and Docker port publishing.

4. **Prevent SSH lockout when enabling a firewall**:
   ```sh
   sudo ufw allow OpenSSH
   sudo ufw --dry-run enable
   sudo ufw enable
   ```
   Open a second SSH session to confirm before closing the first. For firewalld: `sudo firewall-cmd --add-service=ssh` (runtime), verify a new session, then `sudo firewall-cmd --permanent --add-service=ssh && sudo firewall-cmd --reload`.

5. **Change remote network config safely**: back up the config (`sudo cp -a /etc/netplan/50-cloud-init.yaml /root/netplan.bak`), edit, then `sudo netplan try --timeout 60`; confirm when the new session works, or let it roll back. For NetworkManager, keep an existing working connection profile so you can `nmcli connection up "<old>"` from the console.

### Alternatives and trade-offs

- **DNS managers.** NetworkManager can write `/etc/resolv.conf` directly ("foreign" mode) or hand DNS to systemd-resolved; servers may use systemd-resolved with a static `/etc/resolv.conf` or netplan. Pick one source of truth; mixing manual edits with a manager causes flapping DNS. DoT (`DNSOverTLS=yes`) and DNSSEC add privacy/integrity but can fail behind captive portals or broken resolvers.
- **`dig` vs `resolvectl query` vs `getent`.** `dig` tests DNS protocol directly (bypasses NSS/hosts); `resolvectl query` tests systemd-resolved including its routing domains; `getent` tests what applications actually see. Use all three to localize a failure.
- **Firewall tooling.** ufw is simple and Ubuntu-centric; firewalld is standard on RHEL/Fedora with zones and runtime/permanent split; native nftables is the most flexible and the underlying backend for both on modern systems; iptables-nft remains for legacy rules and Docker. Docker's published ports bypass ufw/firewalld unless you bind to loopback or use a Docker-aware firewall integration; cloud security groups are a separate layer that must also allow the port.
- **Static IP vs. DHCP reservation.** DHCP reservations keep one source of truth on the DHCP server; static configuration on the host is needed for servers without DHCP or for isolated networks. Document which addresses are static to avoid conflicts.
- **`curl --resolve` and `-4`/`-6`.** `curl --resolve example.com:443:203.0.113.10 https://example.com/` tests a specific IP while keeping SNI/Host correct, isolating DNS from connectivity. `curl -4`/`-6` forces an address family when `localhost` resolves to `::1` but the service listens on `127.0.0.1`.
- **`mtr` vs. `traceroute` vs. `ping`.** ICMP is often filtered, so a failed ping does not prove a host is down; test the actual TCP port. `mtr -rwc 5 host` combines ping and traceroute and is usually more informative than one-shot `traceroute`.
- **`nmcli` vs. netplan vs. systemd-networkd.** Desktop/laptop Wi-Fi and dynamic configs are easiest with NetworkManager; Ubuntu Server uses netplan on top of networkd or NetworkManager. Do not edit generated backend files when the YAML/nmcli profile is the source of truth.
- **macOS/Windows differences.** macOS uses `ifconfig`, `netstat -rn`, `scutil --dns`, `dig`, and `networksetup`; `ss` and `ip` are absent. Windows uses `ipconfig /all`, `route print`, `Resolve-DnsName`, `Test-NetConnection -Port`, and `Get-NetFirewallRule`; WSL follows Linux commands inside the distro but shares the Windows network stack.

## Verify the fix

```sh
ip -br addr && ip route
ping -c 3 <gateway> && ping -c 3 1.1.1.1
getent hosts example.com && resolvectl query example.com
curl -sS -o /dev/null -w '%{http_code} %{time_total}\n' https://example.com
sudo ss -ltnp 'sport = :8080'
curl -v --max-time 5 http://127.0.0.1:8080/
# from another host:
nc -vz -w 5 <server-ip> 8080
curl -v --max-time 5 http://<server-ip>:8080/
```

Passing means the interface is `UP` with the expected address, a default route exists, gateway and public-IP pings succeed, `getent`/`resolvectl` return the expected address, `curl` returns an HTTP status (for example `200`) without proxy interference, `ss` shows the listener on `0.0.0.0`/`::` (or the intended specific IP), and from the client `nc` prints `succeeded!` and `curl` receives the response.

Firewall checks (`sudo ufw status verbose`, `sudo firewall-cmd --list-all`, `sudo nft list ruleset`) show only the intended rules, and after a reboot/reconnect the configuration persists (permanent firewalld rules, saved nmcli connection, netplan applied).

## Rollback and aftercare

- **ufw:** list with `sudo ufw status numbered`, delete a rule with `sudo ufw delete <number>`. `sudo ufw reset` removes all rules and disables the firewall (**DANGER** on remote hosts; re-enable with SSH allowed first). Back up `/etc/ufw/` before bulk changes.
- **firewalld:** runtime-only changes revert on `--reload`/reboot; remove permanent rules with `sudo firewall-cmd --permanent --remove-port=8080/tcp && sudo firewall-cmd --reload`; restore `/etc/firewalld/` from backup if needed.
- **netplan:** `netplan try` rolls back automatically if you do not confirm; restore the backed-up YAML and run `sudo netplan apply`. On a remote host with broken networking, use the provider console.
- **NetworkManager:** revert modified fields (`nmcli connection modify "<name>" ipv4.dns "" ipv4.ignore-auto-dns no`), or restore the previous profile values; `nmcli connection up "<name>"` reapplies. Deleting a bad profile: `nmcli connection delete "<name>"`.
- **systemd-resolved:** `sudo resolvectl revert <iface>` reverts per-link runtime DNS/domain settings; remove drop-ins under `/etc/systemd/resolved.conf.d/` and `sudo systemctl restart systemd-resolved`; restore `/etc/resolv.conf` from backup if you edited it manually.
- **`/etc/hosts`:** restore from backup; remove temporary test entries.
- Aftercare: document which component owns DNS and interface config on each host; keep out-of-band console access; monitor listeners with `ss -ltnp` (avoid accidental `0.0.0.0` binds); review firewall rules after every change; test from a second host, not just loopback.

## Common mistakes

- Editing `/etc/resolv.conf` when it is a symlink or managed by NetworkManager/systemd-resolved/netplan; the change is overwritten on reconnect or reboot.
- Concluding a host is down because `ping` fails when ICMP is filtered; test the actual TCP port with `nc`/`curl`.
- Testing only from the same host (loopback) and assuming remote access works; `127.0.0.1` listeners are not reachable externally.
- Enabling ufw over SSH without allowing SSH first, or flushing firewall rules on a remote machine.
- Forgetting `--permanent` in firewalld (rules lost on reload) or adding only `--permanent` without `--reload` (not active yet).
- Assuming Docker-published ports are protected by ufw; they bypass it by default.
- Confusing "Connection refused" (RST: no listener or REJECT) with "Connection timed out" (DROP/routing), which leads to the wrong fix.
- Ignoring proxy environment variables (`HTTP_PROXY`, `HTTPS_PROXY`, `ALL_PROXY`, lowercase variants) and `NO_PROXY`.
- Overlooking IPv6: `localhost` may resolve to `::1` while the server listens on `127.0.0.1` only; check `ss -ltnp` for `[::]` listeners and test with `curl -4`/`-6`.
- Restarting NetworkManager or networkd over the only remote session instead of using `netplan try` or a console.

## Official documentation

- [Linux man-pages](https://www.kernel.org/doc/man-pages/) — official manual pages for system calls, files and tools.
- [Linux kernel documentation](https://docs.kernel.org/) — kernel, cgroup, memory and filesystem reference.
- [systemd documentation](https://systemd.io/) — official systemd units, journal and service documentation.

## Related pages

- [Processes, Signals, Jobs, and Open Ports](./processes-signals-ports.md)
- [systemd Services, journald, and Log Locations](./systemd-services-journal.md)
- [Shell Startup, PATH, Environment, Users, and sudo](./shell-path-env-sudo.md)
- [Packages, cron, and systemd Timers](./packages-cron-timers.md)
