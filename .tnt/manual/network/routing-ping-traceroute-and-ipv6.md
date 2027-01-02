---
title: Routing, Ping, Traceroute and IPv6
domain: network
tags: [routing, ip-route, ping, traceroute, tracepath, mtr, mtu, pmtu, ipv6, dual-stack, happy-eyeballs, icmpv6, link-local]
symptoms:
  - "ping works but curl fails, or curl works but ping fails"
  - "large responses hang while small requests work (MTU blackhole)"
  - "tracepath/traceroute shows * * * after hop N"
  - "curl -4 works but default fails (broken IPv6 path)"
  - "RTNETLINK answers: Network is unreachable"
  - "Destination Host Unreachable / No route to host"
  - "fe80:: link-local address cannot be pinged without %interface"
  - "IPv6 works on one network only / server not reachable over IPv6"
risk: medium
---

# Routing, Ping, Traceroute and IPv6

## When to use

Use this page for path problems: hosts that are unreachable or intermittently unreachable, missing or wrong routes, multi-homed/source-address issues, path MTU blackholes, traceroute analysis, and IPv6 or dual-stack failures. It covers `ip`, `ping`, `tracepath`, `traceroute`, `mtr`, and the IPv6 essentials (addressing, link-local scope, Happy Eyeballs, ICMPv6, dual-stack listeners). It helps you decide whether the failure is local routing, a middle hop, MTU, a firewall dropping ICMP, or the IPv6 path.

## 30-second triage

1. Check local address and selected route:
   ```sh
   ip -br addr
   ip route get 203.0.113.10
   ip -6 route get 2001:db8::10
   ```
   Healthy: `via 10.0.0.1 dev eth0 src 10.0.0.5`; IPv6 shows `via ... dev ... src ...`. `RTNETLINK answers: Network is unreachable` means no route exists locally (interface down, no default gateway, or missing IPv6 config).
2. Test reachability at two layers:
   ```sh
   ping -c 3 -W 2 203.0.113.10
   curl -sS -v --connect-timeout 5 http://203.0.113.10:80/ 2>&1 | head -5
   ```
   A failing ping does not prove the service is down (ICMP is often filtered); a TCP check (`nc -vz -w 3 host 443` or curl) is authoritative for services. For IPv6: `ping -6 -c 3 2001:db8::10` and `curl -6 -v --connect-timeout 5`.
3. Check path and MTU:
   ```sh
   tracepath -n 203.0.113.10
   tracepath -6 -n 2001:db8::10
   ping -M do -s 1472 -c 2 203.0.113.10
   ```
   `ping -M do -s 1472` sends a 1500-byte IPv4 packet with Don't Fragment (1472 + 8 ICMP + 20 IP). Failure means the path MTU is below 1500. Decision: no route -> local config; first hop unreachable -> L2/gateway; path stops mid-way -> upstream routing/filtering; large packets fail only -> PMTU/ICMP blackhole; IPv4 works but IPv6 fails -> IPv6 path/firewall.

## Stop the bleeding

- **DANGER**: do not run `ip route flush`, `ip -6 route flush`, or change the default gateway on a remote host without console access and a saved copy of `ip route show` / `ip -6 route show`. You can cut off your own SSH session.
- Do not disable IPv6 globally (`net.ipv6.conf.all.disable_ipv6=1`) to fix one application. It breaks `::1`, IPv6-only services, and can mask a path problem. Diagnose with `curl -4` vs `curl -6`; fix the path or the service's listener instead.
- If an MTU blackhole is taking down traffic through a router/gateway, a temporary MSS clamp can restore TCP while you fix PMTU:
  ```sh
  sudo iptables -t mangle -A FORWARD -p tcp --syn -j TCPMSS --clamp-mss-to-pmtu
  ```
  (or the nftables equivalent in the forward chain). Back up rules first; this affects forwarded TCP only and is reversible by deleting the rule.
- Lowering a link MTU (`sudo ip link set dev eth0 mtu 1400`) is a runtime change and can affect all traffic; record the original MTU (`ip -d link show eth0`) before changing it, and fix tunnel MTU in the tunnel's config instead.
- Allow essential ICMP/ICMPv6 before chasing ghosts: ICMPv4 type 3 (including code 4 "fragmentation needed") and type 11; ICMPv6 types 1-4 (including type 2 Packet Too Big) and 133-136 (Router Solicitation/Advertisement, Neighbor Solicitation/Advertisement). Blocking these breaks PMTU and IPv6 neighbor discovery. Save the firewall ruleset before editing (see firewall page).

## Root cause and investigation

### Interfaces, addresses, routes, neighbors

```sh
ip -br link
ip -br addr
ip route show
ip route show table all
ip rule show
ip route get 203.0.113.10
ip neigh show
ip -6 addr show
ip -6 route show
ip -6 route get 2001:db8::10
ip -6 neigh show
```
- `ip -br link` shows `UP` and `LOWER_UP`; `NO-CARRIER` means no physical/Wi-Fi link. `ip route get <dest>` prints the chosen route, source IP, device, and table; `cache` at the end is normal.
- `ip neigh show` displays ARP entries (IPv4) or NDP entries (IPv6): `REACHABLE` is healthy; `STALE` is common and usually fine; `INCOMPLETE` or `FAILED` means L2 resolution failed (wrong VLAN, Wi-Fi issue, gateway down).
- Multiple default routes appear with different `metric` values; the lowest metric wins. A VPN or container bridge can install a competing default route.
- `ip route show table all` and `ip rule show` reveal policy routing (multiple routing tables, fwmark rules, VPN split tunnels). Test with `ip route get <dest>`; if the wrong table is selected, the route exists but is not used.
- Multi-homed hosts: `ip route get <peer>` shows the source IP that will be used. If replies leave via a different interface or source (asymmetric routing), stateful firewalls drop them; capture on both interfaces with tcpdump or test from the server back to the client.
- `Network is unreachable` = local kernel has no route. `No route to host` or `Destination Host Unreachable` = a router/ARP/NDP returned ICMP unreachable or the local neighbor is unresolved. `Connection refused` = TCP RST from the host (listener/firewall), not a routing failure.

### Ping, TCP checks, traceroute, mtr

```sh
ping -c 3 -W 2 203.0.113.10
ping -I eth0 -c 3 203.0.113.10
ping -M do -s 1472 -c 2 203.0.113.10
tracepath -n 203.0.113.10
tracepath -b -n 203.0.113.10
traceroute -n -T -p 443 -m 20 -w 2 203.0.113.10
mtr -rwzc 10 203.0.113.10
mtr -T -P 443 -rwzc 10 203.0.113.10
```
- `ping` results: `0% packet loss` is healthy; `100% packet loss` can mean ICMP is filtered, the host is down, or no route; `From ... Destination Host Unreachable` comes from a router or the local stack; `ping: local error: message too long, mtu=...` or `Frag needed and DF set` identifies an MTU limit.
- Use TCP probes when ICMP is filtered: `nc -vz -w 3 host 443`, `curl -v --connect-timeout 5 https://host/`, or `traceroute -T -p 443`. Default Linux `traceroute` sends UDP to high ports, which many networks filter; `-T` sends TCP SYN and often traverses better.
- `tracepath` needs no root, discovers PMTU, and prints `pmtu` per line; `tracepath -b` shows both names and IPs; `tracepath -6` for IPv6.
- Reading traceroute: `* * *` at a hop often means that router does not answer probes (rate limiting/filtering), not that packets are lost; if later hops appear, the path works. A path that stops at hop N and never reaches the destination suggests a blackhole, routing loop, or firewall dropping probes and traffic. Latency jumps at a hop locate the slow segment; run from both ends to see asymmetric paths. `mtr` combines ping and traceroute over time and is best for intermittent loss. macOS: `traceroute`, `traceroute6`, `ping -6`/`ping6`; Windows: `tracert`, `pathping`, `ping -6`, `Test-NetConnection host -Port 443`.
- MTU blackhole symptoms: TCP connects, small requests work, but TLS handshakes stall (large certificate chain), large POST/GET hangs, or SSH connects then freezes after the banner. `curl` may end with `(28) Operation timed out ... with 0 bytes received` or `(56) Recv failure: Connection reset by peer`. Confirm with `ping -M do -s 1472` (IPv4) and `tracepath`; compare `ping -M do -s 1400` (works) vs `-s 1472` (fails).
- Fixing PMTU: allow ICMPv4 type 3 code 4 and ICMPv6 type 2 end to end; fix tunnel MTU (WireGuard `MTU = 1400` or 1420 in config; OpenVPN `tun-mtu`); clamp MSS on routers/gateways for forwarded TCP; avoid lowering a physical interface MTU unless the link genuinely requires it.

### IPv6 and dual-stack

```sh
ip -6 addr show scope global
ip -6 route show
ip -6 neigh show
dig AAAA example.com +short
getent ahosts example.com
ss -6 -ltnp
curl -6 -sS -o /dev/null -w 'v6 code=%{http_code} ip=%{remote_ip}\n' https://example.com/
curl -4 -sS -o /dev/null -w 'v4 code=%{http_code} ip=%{remote_ip}\n' https://example.com/
curl -sS -v -o /dev/null --max-time 10 https://example.com/ 2>&1 | grep -E 'Trying|Connected to'
```
- Address types: global unicast `2000::/3`, unique local `fc00::/7`, link-local `fe80::/10`, loopback `::1`. Link-local addresses need a zone/interface: `ping -6 -c 2 'fe80::1%eth0'` or `ping -6 -I eth0 fe80::1`; in URLs encode `%` as `%25` (`http://[fe80::1%25eth0]/`).
- No global IPv6 address or no default IPv6 route (`ip -6 route` empty) means the host cannot use IPv6 even if DNS publishes `AAAA` records. Check router advertisements (`rdisc6 eth0` if installed), network manager config, or cloud console (subnet IPv6 CIDR, route `::/0`, security group IPv6 ingress).
- Happy Eyeballs: when a name has both `A` and `AAAA`, curl starts IPv6 first and, after 200 ms without a connection, starts IPv4 in parallel (`--happy-eyeballs-timeout-ms`; curl 8.16+ also advances to the next address every 200 ms). The first connection that succeeds wins. A broken IPv6 path can therefore look like a 200 ms delay or an intermittent failure; some libraries/apps try only the first address returned and fail outright. Compare `curl -4` vs `curl -6`; `-v` shows `Trying [2001:...]:443` and fallback to IPv4.
- Server listeners: `ss -6 -ltnp` shows `[::]:443`; `0.0.0.0:443` is IPv4 only. `net.ipv6.bindv6only=0` lets an IPv6 wildcard socket accept IPv4-mapped clients on Linux, but nginx's `listen [::]:443` defaults to `ipv6only=on`, so configure both `listen 443 ssl;` and `listen [::]:443 ssl;` for dual-stack.
- Firewalls must allow IPv6 separately: ufw rules cover v4+v6; firewalld zones cover both; nftables `inet` tables cover both; iptables needs `ip6tables` (`sudo ip6tables -S`). Cloud security groups need an IPv6 rule (`::/0` or specific range). Missing IPv6 firewall rules give `Connection timed out` while IPv4 works.
- ICMPv6 is mandatory for IPv6 operation: types 1-4 (Destination Unreachable, Packet Too Big type 2, Time Exceeded, Parameter Problem) and 133-136 (RS/RA/NS/NA) must not be dropped; blocking Neighbor Solicitation/Advertisement breaks address resolution on the link, and blocking Packet Too Big breaks PMTU. Check `sudo ip6tables -S INPUT`, `sudo nft list chain ip6 filter input`, `sudo ufw status verbose`, and capture with `sudo tcpdump -i any -nn icmp6`.
- Failure signatures: `Network is unreachable` = no IPv6 route; `Connection timed out` = route exists but packets dropped (firewall/cloud SG/upstream); `Connection refused` = host reached, port closed; `curl -6` fails while `curl -4` works = broken IPv6 path, DNS `AAAA` pointing at a host without IPv6, or missing IPv6 listener/firewall rule.

## Solutions

### Safe default

1. Fix local addressing/routing first:
   ```sh
   ip -br addr
   ip route get 203.0.113.10
   ```
   Bring up the interface with `sudo ip link set dev eth0 up` (runtime; persist via NetworkManager/netplan/systemd-networkd). For a temporary test route:
   ```sh
   sudo ip route add 203.0.113.0/24 via 10.0.0.1 dev eth0
   ip route get 203.0.113.10
   ```
   Record `ip route show` before adding; delete with `sudo ip route del 203.0.113.0/24 via 10.0.0.1 dev eth0`. Persist routes in the network manager (for example `nmcli con mod "<conn>" +ipv4.routes "203.0.113.0/24 10.0.0.1"`), not in ad-hoc scripts.
2. Fix ARP/NDP/gateway issues: verify VLAN/cabling/Wi-Fi, gateway IP, and `ip neigh show`; check the gateway with `ping -c 2 <gateway>`.
3. Fix PMTU:
   - Allow ICMPv4 type 3 code 4 and ICMPv6 type 2 on firewalls and cloud SGs.
   - Set tunnel MTU to the real path MTU (for example WireGuard `MTU = 1400`) and verify with `ping -M do -s 1372 -c 2 203.0.113.10` for IPv4 (MTU 1400 = 1372 + 28) and `ping -6 -s 1352 -c 2 2001:db8::10` for IPv6 (MTU 1400 = 1352 + 48).
   - On routers/gateways, clamp MSS for forwarded TCP: `sudo iptables -t mangle -A FORWARD -p tcp --syn -j TCPMSS --clamp-mss-to-pmtu` or nftables `tcp flags syn tcp option maxseg size set rt mtu` in the forward chain.
   - Test a large transfer: `curl -sS -o /dev/null --max-time 30 https://example.com/`.
4. Fix IPv6:
   - Give the host an IPv6 address and default route (network manager, router advertisements, or cloud console). Verify `ip -6 route get 2001:db8::10`.
   - Allow ICMPv6 types 1-4 and 133-136 in the firewall; allow the service port for IPv6 sources; verify `ss -6 -ltnp` and `curl -6`.
   - Make DNS consistent: publish `AAAA` only when the host actually serves IPv6; remove stale `AAAA` records if IPv6 is not available.
   - For dual-stack services, listen on both families (`0.0.0.0` + `[::]`, or nginx `listen 443 ssl; listen [::]:443 ssl;`) and test both `curl -4` and `curl -6`.
5. Verify with `mtr` from both directions, `tracepath` PMTU, large-packet `ping -M do`, and application-level `curl`/`nc`.

### Alternatives and trade-offs

- `mtr` vs `traceroute` vs `tracepath`: `mtr` is best for intermittent loss over time; `traceroute` supports TCP/UDP/ICMP probe modes for filtered networks; `tracepath` needs no root and reports PMTU. None proves application health; pair with `curl` and `tcpdump`.
- TCP traceroute (`-T -p 443`) vs UDP traceroute: TCP often passes where UDP is filtered; results can differ because policies treat protocols differently.
- Temporary IPv4 preference (`curl -4`, app-level preferIPv4 flags): useful to confirm a broken IPv6 path; hides the problem and breaks IPv6-only networks. Fix the IPv6 path instead.
- `sysctl net.ipv6.conf.all.disable_ipv6=1`: global, breaks `::1` and IPv6-only services, masks misconfiguration. Only for isolated labs; revert afterwards.
- Static routes vs dynamic routing (OSPF/BGP): static is fine for simple hosts; dynamic for networks. Avoid static defaults that conflict with DHCP or router advertisements.
- Policy routing (`ip rule`, multiple tables): needed for multi-homing, VPN split routing, and source-based routing; powerful but easy to misroute. Validate with `ip route get`.
- MSS clamping vs lowering MTU: clamping only affects forwarded TCP (good for routers, does not help local host traffic or UDP); lowering MTU affects all traffic and must match on tunnels/links.
- Pinging a public anycast address (`1.1.1.1`) tests general connectivity only; it does not prove the route to the actual service.

## Verify the fix

```sh
ip route get 203.0.113.10
ip -6 route get 2001:db8::10
ping -c 3 -W 2 203.0.113.10
ping -M do -s 1472 -c 2 203.0.113.10
tracepath -n 203.0.113.10
mtr -rwzc 20 203.0.113.10
curl -sS -o /dev/null -w 'code=%{http_code} ip=%{remote_ip} conn=%{time_connect} total=%{time_total}\n' https://example.com/
curl -4 -sS -o /dev/null -w 'v4=%{http_code}\n' https://example.com/
curl -6 -sS -o /dev/null -w 'v6=%{http_code}\n' https://example.com/
```
Passing: routes show the expected gateway, device, and source; large Don't-Fragment pings succeed; `tracepath` reports `pmtu` at or above the expected value and reaches the destination; `mtr` shows no sustained loss; curl returns the expected status over the intended address family; a large request/response completes.

## Rollback and aftercare

- Delete temporary routes with `sudo ip route del <prefix> via <gateway> dev <iface>`; restore persistent config from backup (netplan YAML, `nmcli con up`, systemd-networkd files).
- Restore firewall rules from the saved backup (see firewall page); revert temporary MSS clamp or interface MTU changes (`sudo ip link set dev eth0 mtu <original>`; restore tunnel config).
- If IPv6 was disabled, re-enable it (`sudo sysctl -w net.ipv6.conf.all.disable_ipv6=0`, remove any `/etc/sysctl.d/` drop-in, run `sudo sysctl --system`) and re-test both families.
- Keep dated backups of routes/MTU/firewall state; monitor from multiple vantage points (IPv4 and IPv6, TCP checks rather than ICMP-only), and record tunnel/path MTUs in the runbook.

## Common mistakes

- Flushing routes or changing the default gateway over SSH and losing access.
- Disabling IPv6 globally because one app failed on an IPv6 path.
- Blocking all ICMP/ICMPv6, breaking PMTU (large packets hang) and IPv6 neighbor discovery.
- Treating `* * *` in traceroute as proof of loss at that hop; check later hops and `mtr`.
- Treating a failed ping as proof a service is down (ICMP is often filtered).
- Testing MTU with plain `ping` (fragmentation allowed) instead of `-M do` on IPv4 or large `-s` sizes.
- Fixing MTU on only one end of a tunnel.
- Ignoring source-address/asymmetric-routing problems on multi-homed hosts.
- Assuming `localhost` is only `127.0.0.1`; it may try `::1` first.
- Adding a static route that conflicts with DHCP/router advertisements.

## Official documentation

- [RFC Editor](https://www.rfc-editor.org/) — official protocol specifications and errata.
- [curl documentation](https://curl.se/docs/) — official curl options, errors and protocol behavior.
- [OpenSSL documentation](https://docs.openssl.org/) — official command and library reference for certificates and TLS.

## Related pages

- [DNS Resolution and Caching](./dns-resolution-and-caching.md)
- [Ports, Listeners and Host Firewalls](./ports-listeners-and-firewalls.md)
- [Packet Capture with tcpdump](./packet-capture-tcpdump.md)
- [Connection Timeouts, Retries, Load Balancers and Intermittent Failures](./connection-timeouts-retries-and-intermittent.md)
- [TLS and Certificate Errors](./tls-certificate-errors.md)
