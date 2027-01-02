---
title: Packet Capture with tcpdump
domain: network
tags: [tcpdump, pcap, tshark, wireshark, syn, rst, retransmission, dns, tls, sslkeylogfile, packet-capture]
symptoms:
  - "need proof whether packets leave the client or reach the server"
  - "connection refused vs timeout: who sends the RST?"
  - "intermittent resets, retransmissions, or slow transfers"
  - "tcpdump: permission denied / no suitable device"
  - "TLS handshake fails or resets; need packet-level evidence"
  - "DNS query fails; need to see query and response"
  - "capture file too large / disk full during tcpdump"
risk: medium
---

# Packet Capture with tcpdump

## When to use

Use this page when you need packet-level proof: whether a SYN leaves the host, whether a reply arrives, who sends an RST, whether retransmissions or ICMP errors explain a hang, how TLS/DNS handshakes progress, or how a proxy/LB rewrites traffic. It covers `tcpdump` on Linux (and macOS notes), pcap files, BPF filters, offline analysis with `tshark`, and safe capture practice.

## 30-second triage

1. Confirm capture permission and interfaces:
   ```sh
   sudo tcpdump -D
   sudo timeout 10 tcpdump -i any -nn -c 5 'tcp port 443'
   ```
   `-D` lists interfaces (including `any`); the second command captures at most 5 packets and exits on its own. `permission denied` means run with `sudo` or grant capabilities; no packets means wrong interface/filter or no traffic.
2. Reproduce the failure while capturing the narrowest useful filter on the client, the server, or both:
   ```sh
   umask 077; mkdir -p /tmp/netcap
   sudo timeout 30 tcpdump -i any -nn -tttt -w /tmp/netcap/test.pcap \
     'host 203.0.113.10 and tcp port 8080'
   ```
   Run the failing command in another terminal, then read the capture with `tcpdump -nn -tttt -r /tmp/netcap/test.pcap`.
3. Decision: no SYN in capture -> local app/route/firewall or wrong interface; SYN repeats with no SYN-ACK -> dropped on the way (firewall DROP, cloud SG, routing, host down); immediate RST -> nothing listening or REJECT; SYN-ACK then RST -> server app/LB/middlebox; TLS ClientHello then RST/alert -> TLS/middlebox; retransmissions -> loss/MTU/congestion.

## Stop the bleeding

- **Privacy**: captures contain payloads, credentials, cookies, tokens, and internal hostnames. Use the narrowest filter and shortest window (`-c`, `timeout`), create the output directory with `umask 077`, and never attach raw pcap to tickets or commit it. Delete captures after extracting findings.
- **Disk**: never run unbounded `tcpdump -w` on a busy interface. Limit with `timeout`, `-c`, or a ring buffer (`-C 50 -W 10 -w /tmp/netcap/cap.pcap` = 10 files of 50 MB); check `df -h` before capturing.
- **Performance**: capture without a filter on a high-traffic server causes packet drops and high CPU, distorting the evidence. Filters run in the kernel (BPF); use them. Avoid `-A`/`-X` live on busy links; write to pcap and analyze offline.
- **Privileges**: run as root or grant `CAP_NET_RAW`; drop privileges when writing files with `-Z <user>` or capture via `sudo` and analyze with unprivileged `tcpdump -r`/Wireshark.
- Stop a running capture with `SIGINT` (`Ctrl-C` or `sudo pkill -INT tcpdump`) so the pcap is flushed cleanly; avoid `kill -9`, which can leave a truncated file. Delete partial files only after confirming they are not needed.
- No network configuration is changed by capturing; the risk is leaked data and filled disks.

## Root cause and investigation

### Capture options that matter

- Interface: `-i any` captures all interfaces on Linux (cooked capture, no link-layer headers, may show duplicates across bridge/veth); `-i eth0` gives real L2 headers (MAC, VLAN) with `-e`; `-i lo` for localhost traffic.
- Output: `-nn` disables DNS and service-name lookups (faster, no extra DNS noise), `-tttt` human-readable timestamps, `-c N` packet count, `-s 0` full payload (modern tcpdump already defaults to a large snaplen), `-e` link-layer addresses, `-Q in|out|inout` direction, `-l` line-buffered for piping, `-#`/`--number` packet numbers, `-w file.pcap` write raw, `-r file.pcap` read back, `-Z user` drop privileges, `-C <MB> -W <count>` ring files, `-G <seconds>` rotate by time.
- Reading: `tcpdump -nn -tttt -r file.pcap`; ASCII payload for plaintext HTTP with `tcpdump -nn -A -r file.pcap 'tcp port 80'`; hex+ASCII with `-X`; reset-only view with `tcpdump -nn -r file.pcap 'tcp[tcpflags] & tcp-rst != 0'`.
- Filters:
  - Host/port: `host 203.0.113.10`, `src host ...`, `dst host ...`, `port 443`, `tcp port 443`, `udp port 53`, `portrange 8000-8100`, `net 203.0.113.0/24`, `not port 22`, combined with `and`, `or`, `not` (escape parentheses in the shell).
  - TCP flags: `tcp[tcpflags] & (tcp-syn|tcp-ack) != 0` (SYN or SYN-ACK), `tcp[tcpflags] & tcp-syn != 0 and tcp[tcpflags] & tcp-ack == 0` (SYN only), `tcp[tcpflags] & tcp-rst != 0` (RST), `tcp[tcpflags] & tcp-fin != 0` (FIN).
  - Other: `icmp`, `icmp6`, `arp`, `ip6`, `greater 1400` (large packets, useful for MTU), `less 100`, `vlan 100 and tcp port 443` on trunks.
  - DNS: `udp port 53 or tcp port 53` (add `-vv` to see query names and answers).

### Recipes and how to read them

**Connection refused vs timeout vs reset** (capture on client and, if possible, server):
```sh
sudo timeout 20 tcpdump -i any -nn -tttt -w /tmp/netcap/connect.pcap \
  'host 203.0.113.10 and tcp port 8080'
tcpdump -nn -tttt -r /tmp/netcap/connect.pcap | head -40
```
- `Flags [S]` from client, then `Flags [S.]` from server, then `[.]` ACK: TCP works; the problem is above TCP (TLS/HTTP/app).
- `[S]` only, repeated with growing gaps (1, 2, 4, 8 s): SYN is being dropped (firewall DROP, cloud SG, routing blackhole, host offline).
- `[S]` then immediate `[R]` from server: nothing is listening on that port, or a firewall uses REJECT.
- `[S]`, `[S.]`, `[.]`, then `[R]` from server/middlebox: app crashed or closed, LB/proxy/IPS reset, or idle timeout.
- `[R]` from client after retransmits: client-side timeout/abort.
- TCP flags legend: `[S]` SYN, `[S.]` SYN-ACK, `[.]` ACK, `[P.]` PSH-ACK, `[F.]` FIN-ACK, `[R]` RST, `[R.]` RST-ACK.

**TLS handshake failures**:
```sh
sudo timeout 20 tcpdump -i any -nn -tttt -s 0 -w /tmp/netcap/tls.pcap \
  'host 203.0.113.10 and tcp port 443'
```
Look for ClientHello (first large client packet after ACK), ServerHello, Certificate, Finished, then Application Data. A ServerHello followed by an alert or RST, or a ClientHello followed by RST from a middlebox, narrows the cause. For alert details use `tshark` (TLS 1.2 alerts are visible; TLS 1.3 alerts are encrypted):
```sh
tshark -r /tmp/netcap/tls.pcap -Y 'tls.alert_message' \
  -T fields -e frame.time -e ip.src -e ip.dst -e tls.alert_message.desc
```
To decrypt TLS 1.3/1.2 with `tshark`, have the client write keys (`SSLKEYLOGFILE=/tmp/netcap/keys.log curl https://host/`) and run `tshark -r tls.pcap -o tls.keylog_file:/tmp/netcap/keys.log -Y 'http'`. The keylog file decrypts traffic: treat it as a secret and delete it after.

**Plain HTTP and proxy/LB header checks**:
```sh
sudo timeout 20 tcpdump -i any -nn -A 'tcp port 80'
```
Shows request/response headers on the wire; useful for verifying `Host`, `X-Forwarded-For`, or whether a proxy rewrites headers. Do not capture authenticated plaintext traffic on shared hosts; avoid printing cookies or `Authorization` values.

**DNS queries**:
```sh
sudo timeout 15 tcpdump -i any -nn -vv 'udp port 53 or tcp port 53'
```
While running `dig example.com`, look for the query and the response. No response means the resolver is unreachable/blocked; an `NXDOMAIN`/`SERVFAIL` response confirms an upstream answer. On systemd-resolved hosts, the local stub query goes over loopback (`-i lo`) and the upstream query leaves another interface.

**Intermittent resets, loss, and MTU**:
- Capture on both ends simultaneously, compare timestamps (ensure clocks are synced), and look for retransmissions, duplicate ACKs, zero window, RST.
- `tshark -r cap.pcap -Y 'tcp.analysis.retransmission' -T fields -e frame.number -e ip.src -e ip.dst -e tcp.seq -e tcp.len`
- `tshark -r cap.pcap -Y 'tcp.flags.reset == 1' -T fields -e frame.time -e ip.src -e tcp.srcport -e ip.dst -e tcp.dstport`
- MTU blackhole: capture `icmp or icmp6` with `-vv` while reproducing a large request; look for `ICMP ... fragmentation needed` (IPv4 type 3 code 4) or `Packet too big` (ICMPv6 type 2), or their absence; also capture `greater 1400` to see large packets leaving and no replies.
- Zero window (`win 0`) means the receiving application is not reading; small window plus retransmits suggests a slow receiver; repeated same-seq packets indicate loss or middlebox drops.

### Offline analysis with tshark/Wireshark

Install `tshark`/Wireshark when you need stateful analysis (not always present). Useful display filters:
```sh
tshark -r cap.pcap -Y 'http.response.code >= 400' \
  -T fields -e frame.time -e ip.src -e http.response.code -e http.request.uri
tshark -r cap.pcap -Y 'tls.handshake.extensions_server_name' \
  -T fields -e frame.time -e ip.src -e tls.handshake.extensions_server_name
tshark -r cap.pcap -Y 'dns.flags.rcode != 0' -T fields -e dns.qry.name -e dns.flags.rcode
```
Wireshark GUI adds Follow TCP Stream, Expert Information, and TLS decryption preferences. `ss -tinp 'dport = :443'` shows per-socket RTT/retransmit counters without capturing; `nstat -az TcpRetransSegs`, `ip -s link` show system-wide counters; cloud VPC flow logs and LB access logs help when host capture is not possible.

### Platform notes

- macOS ships `/usr/sbin/tcpdump`; run with `sudo`. Interface names are `en0`, `lo0`, etc. (`sudo tcpdump -D`); `-i any` support differs from Linux, so prefer the specific interface. `tshark` is available via Homebrew.
- Windows: use Wireshark with Npcap, or built-in `pktmon` in an elevated prompt (`pktmon start --capture`, reproduce, `pktmon stop`, convert with `pktmon etl2pcap`). `tcpdump` itself is not built in.

## Solutions

### Safe default

1. Define the question (for example: "does the server send RST or does a middlebox?") and pick the capture point(s) and filter that answer it.
2. Capture with limits to pcap:
   ```sh
   umask 077; mkdir -p /tmp/netcap
   sudo timeout 30 tcpdump -i any -nn -tttt -s 0 -w /tmp/netcap/cap.pcap \
     'host 203.0.113.10 and tcp port 8080'
   ```
   Reproduce in another terminal, then stop (or let `timeout` stop it).
3. Read the summary:
   ```sh
   tcpdump -nn -tttt -r /tmp/netcap/cap.pcap | head -60
   ```
   Follow the state sequence and find the first deviation (missing SYN-ACK, unexpected RST, repeated SYN/retransmission, ICMP unreachable/frag needed).
4. Go deeper only when needed: `tshark` filters for retransmissions, RST, TLS alerts, HTTP errors, DNS rcodes; `SSLKEYLOGFILE` for TLS decryption on test traffic.
5. Correlate timestamps with app logs (`journalctl -u myservice --since ...`), LB access logs (`X-Request-Id`, `CF-Ray`), and `ss`/conntrack output.
6. Fix the layer the capture proves (listener/firewall/MTU/TLS/LB) and re-capture to confirm the bad packet pattern is gone.

### Alternatives and trade-offs

- `tshark`/Wireshark GUI: best for deep protocol analysis and TLS decryption; requires installation and learning, and GUI captures still need privileges.
- Live `tcpdump -A`/`-X` vs `-w` pcap: live ASCII is quick for plaintext but drops packets under load and cannot be decrypted; pcap preserves everything but contains sensitive payloads.
- `ss -tinp`, `nstat`, `ip -s link`: per-socket and system TCP counters without capturing; less detail than a pcap, no payload.
- `curl --trace-ascii` / `GIT_CURL_VERBOSE`: application-level wire trace, no root needed; exposes headers and tokens.
- `conntrack -L`/`-S` (conntrack-tools): NAT/firewall state and table pressure; root only; complements capture.
- Cloud flow logs / LB access logs / CDN logs: usable when you cannot capture on the host; sampled, delayed, and without payload.
- Capturing on client vs server vs both: both ends settles "sent vs received" and middlebox interference; capturing on a busy host needs filters and size limits.
- `CAP_NET_RAW` on the `tcpdump` binary for non-root capture: convenient on dev machines; security trade-off because any user who can run it can sniff. Prefer `sudo` and `-Z` on shared hosts.

## Verify the fix

Re-run the same narrow capture while reproducing the operation:
```sh
sudo timeout 20 tcpdump -i any -nn -tttt -w /tmp/netcap/verify.pcap \
  'host 203.0.113.10 and tcp port 8080'
tcpdump -nn -tttt -r /tmp/netcap/verify.pcap | head -30
```
Passing: SYN -> SYN-ACK -> ACK, no unexpected RST; TLS reaches Application Data; HTTP request/response present; no repeated SYN retransmits; no ICMP fragmentation-needed; `tshark -r verify.pcap -Y 'tcp.analysis.retransmission || tcp.flags.reset == 1'` returns no unexpected rows. The application check succeeds (`curl -sS -o /dev/null -w '%{http_code} %{time_total}\n' URL`). Remove pcap and keylog files afterwards.

## Rollback and aftercare

- Stop captures (`Ctrl-C` or `sudo pkill -INT tcpdump`), delete pcap/keylog files (`rm -f /tmp/netcap/*`), and check `df -h` for space.
- If you granted `CAP_NET_RAW` to `tcpdump` for debugging, remove it (`sudo setcap -r /usr/bin/tcpdump`) and return to `sudo`; revert any sysctl tuning done during debugging.
- Record the packet timeline and conclusion (who sent RST, where SYN stopped, ICMP type/code, TLS alert) in incident notes; do not attach raw pcap to public tickets.
- Prevention: monitor interface errors and TCP retransmits, keep MTU consistent across tunnels, allow essential ICMP, and keep synthetic TCP/TLS/HTTP checks.

## Common mistakes

- Capturing with no filter on a busy interface, causing packet loss and high CPU; the capture then distorts the evidence.
- Omitting `-nn`, so tcpdump does DNS lookups during capture (extra traffic, slow output, hangs).
- Assuming no packets captured means no traffic: wrong interface, VLAN, or traffic inside a container network namespace (`nsenter` or capture on the veth).
- Expecting `-i any` to show MAC/VLAN headers; use `-i eth0 -e`.
- Treating an RST from a middlebox as an application reset.
- Sharing raw pcap or `-A` output without redacting cookies/tokens.
- Killing tcpdump with `SIGKILL` and losing buffered packets or truncating the pcap.
- Capturing only one side and guessing about loss or resets.
- Leaving `SSLKEYLOGFILE` or keylog files on disk; they decrypt TLS traffic.
- Expecting to read TLS 1.3 certificates/alerts without keys; only SNI and packet sizes are visible.

## Official documentation

- [RFC Editor](https://www.rfc-editor.org/) — official protocol specifications and errata.
- [curl documentation](https://curl.se/docs/) — official curl options, errors and protocol behavior.
- [OpenSSL documentation](https://docs.openssl.org/) — official command and library reference for certificates and TLS.

## Related pages

- [Connection Timeouts, Retries, Load Balancers and Intermittent Failures](./connection-timeouts-retries-and-intermittent.md)
- [Ports, Listeners and Host Firewalls](./ports-listeners-and-firewalls.md)
- [TLS and Certificate Errors](./tls-certificate-errors.md)
- [Routing, Ping, Traceroute and IPv6](./routing-ping-traceroute-and-ipv6.md)
- [DNS Resolution and Caching](./dns-resolution-and-caching.md)
- [HTTP Debugging with curl](./http-debugging-with-curl.md)
