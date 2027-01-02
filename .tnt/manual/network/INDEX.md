# Network Manual Index

This domain covers networking and web debugging on Linux (with macOS/Windows
notes where they differ): DNS resolution and caching, curl and HTTP status/header
inspection, TLS handshakes and certificate errors, ports/listeners and host
firewalls (ufw, firewalld, nftables, iptables), routing/ping/traceroute and
IPv6, proxies and `NO_PROXY`, tcpdump packet capture, and the troubleshooting
playbooks for connection refused, timeouts, resets, load balancer errors,
rate limits, WebSocket/SSE streams, and intermittent failures. Start with the
page whose symptoms match, run its 30-second triage, and follow the linked
pages for the failing layer.

## Pages

| Page | Title | Use when / symptoms |
| --- | --- | --- |
| [dns-resolution-and-caching](./dns-resolution-and-caching.md) | DNS Resolution and Caching | `curl: (6) Could not resolve host`, `Temporary failure in name resolution`, `NXDOMAIN`/`SERVFAIL`, stale IP after a record change, split-horizon/VPN DNS, flushing `systemd-resolved`, `/etc/hosts`, `dig`, `resolvectl`, `getent` |
| [http-debugging-with-curl](./http-debugging-with-curl.md) | HTTP Debugging with curl | Reading status/headers/redirects, per-phase timing (DNS/connect/TLS/TTFB), `401/403/404/429/502/503/504`, `Retry-After` and rate-limit headers, `%{http_code}`, `%header{}`, HTTP/2/3, `curl` exit codes |
| [tls-certificate-errors](./tls-certificate-errors.md) | TLS and Certificate Errors | `curl: (60) SSL certificate problem: unable to get local issuer certificate`, `certificate has expired`, `self-signed certificate`, hostname mismatch, `(35) ... wrong version number`, `x509: certificate signed by unknown authority`, chain/intermediate, SNI, trust store, corporate TLS interception |
| [ports-listeners-and-firewalls](./ports-listeners-and-firewalls.md) | Ports, Listeners and Host Firewalls | `Connection refused`, `ss -tulpn`, bind address `127.0.0.1` vs `0.0.0.0`, `ufw`, `firewalld`, `nftables`, `iptables`, Docker published ports bypassing ufw, cloud security groups, SSH lockout recovery |
| [routing-ping-traceroute-and-ipv6](./routing-ping-traceroute-and-ipv6.md) | Routing, Ping, Traceroute and IPv6 | `Network is unreachable`, `No route to host`, `tracepath`/`traceroute`/`mtr`, MTU/PMTU blackholes (large requests hang), broken IPv6 path, Happy Eyeballs, ICMPv6/NDP rules, link-local `fe80::` addresses, dual-stack listeners |
| [proxies-and-no-proxy](./proxies-and-no-proxy.md) | Proxies and NO_PROXY | `Uses proxy env variable ...`, `407 Proxy Authentication Required`, `NO_PROXY` not honored, `http_proxy`/`https_proxy`/`ALL_PROXY`, per-tool proxy config (git, npm, pip, Go, Python, Node, Java, systemd, Docker), SOCKS, TLS interception behind a proxy |
| [packet-capture-tcpdump](./packet-capture-tcpdump.md) | Packet Capture with tcpdump | Proving whether SYN/SYN-ACK/RST leaves or arrives, who resets a connection, TLS handshake failures, DNS query/response capture, retransmissions/MTU evidence, BPF filters, `-w` pcap, `tshark` analysis, `SSLKEYLOGFILE` |
| [connection-timeouts-retries-and-intermittent](./connection-timeouts-retries-and-intermittent.md) | Connection Timeouts, Retries, Load Balancers and Intermittent Failures | `connection timed out`, `curl: (28)`, `(52) Empty reply`, `(56) Connection reset by peer`, 502/503/504, ALB/nginx/Cloudflare timeouts, retry/backoff/idempotency, 429 rate limits, WebSocket/SSE disconnects and buffering, intermittent failures |

## Symptoms and keywords

### DNS and name resolution

- `curl: (6) Could not resolve host`, `Temporary failure in name resolution`, `Name or service not known`, `getaddrinfo ENOTFOUND`, `NXDOMAIN`, `SERVFAIL`, `NODATA`, `DNSSEC bogus`
- stale DNS, old IP after change, TTL, negative cache, `resolvectl flush-caches`, `resolvectl statistics`, `show-cache`, `systemd-resolved`, `127.0.0.53`, `dnsmasq`, `nscd`
- `dig`, `dig +short`, `dig +trace`, `nslookup`, `host`, `getent hosts`, `getent ahosts`, `/etc/hosts`, `/etc/resolv.conf`, `nsswitch.conf`, search domain, split DNS, VPN DNS
- 中文：域名解析失败、无法解析主机、DNS 缓存、解析不到、域名不生效、改了 DNS 不生效、内网域名解析不了

### HTTP and curl

- status codes: 101, 301/302/307/308, 400, 401, 403, 404, 405, 407, 408, 409, 413, 415, 422, 429, 499, 500, 502, 503, 504, 520-524
- `curl: (22)`, `curl: (47)`, redirect loop, `Location`, `-L`, `-I`, `-D -`, `-i`, `-v`, `--trace-ascii`, `--resolve`, `--connect-to`, `--fail-with-body`
- timing: `time_namelookup`, `time_connect`, `time_appconnect`, `time_pretransfer`, `time_starttransfer`, `time_total`, TTFB, `%{http_code}`, `%{remote_ip}`, `%header{}`, `%{errormsg}`, `%{exitcode}`
- `Retry-After`, `RateLimit-Limit`, `RateLimit-Remaining`, `RateLimit-Reset`, `X-RateLimit-Limit`, `X-RateLimit-Remaining`, `X-RateLimit-Reset`, 429 Too Many Requests, rate limit exceeded
- HTTP/2, HTTP/3, ALPN, `--http3`, compression, `--compressed`, cookies, bearer token, JSON API, `jq`
- 中文：接口返回 429、限流、重定向、响应头、状态码、请求超时、curl 报错、返回 502/503/504

### TLS and certificates

- `curl: (60)`, `SSL certificate problem: unable to get local issuer certificate`, `unable to get local issuer certificate (20)`, `certificate has expired (10)`, `self-signed certificate (18)`, `self-signed certificate in certificate chain`
- `no alternative certificate subject name matches target hostname`, hostname mismatch, `verify error:num=62`, SAN, CN ignored, SNI, `-servername`
- `curl: (35)`, `TLS connect error`, `wrong version number`, `handshake failure`, `tlsv1 alert protocol version`, `unknown ca`, `SSL_ERROR_SYSCALL`
- `x509: certificate signed by unknown authority`, `x509: certificate has expired`, `UNABLE_TO_VERIFY_LEAF_SIGNATURE`, `ERR_TLS_CERT_ALTNAME_INVALID`, `CERT_HAS_EXPIRED`, `SSLCertVerificationError`, `PKIX path building failed`
- `openssl s_client`, `-showcerts`, `-brief`, `-verify_hostname`, `-verify_return_error`, `-checkend`, `update-ca-certificates`, `update-ca-trust`, `SSL_CERT_FILE`, `CURL_CA_BUNDLE`, `REQUESTS_CA_BUNDLE`, `NODE_EXTRA_CA_CERTS`, certbot, Let's Encrypt, full chain, intermediate certificate, corporate proxy CA, TLS inspection, clock skew
- 中文：证书错误、证书过期、证书链不完整、自签名证书、域名不匹配、HTTPS 握手失败、SSL 证书验证失败、信任根证书

### Ports, listeners and firewalls

- `Connection refused`, `curl: (7) Failed to connect ... Could not connect to server`, `No route to host`, `ss -tulpn`, `ss -ltnp`, `lsof -iTCP -sTCP:LISTEN`, `nc -vz`, port not listening, bind 127.0.0.1 vs 0.0.0.0, `[::]`, `EADDRINUSE`, port already in use
- `ufw`, `ufw status verbose`, `ufw status numbered`, `ufw allow`, `ufw limit`, `ufw delete`, `ufw enable`, `ufw reset`, `firewalld`, `firewall-cmd`, `--permanent`, `--reload`, `--timeout`, `--list-all`, `--get-active-zones`, runtime vs permanent
- `nftables`, `nft list ruleset`, `nft -a list ruleset`, `nft add rule`, `nft insert rule`, `nft delete rule ... handle`, `nft flush ruleset`, `iptables`, `iptables -S`, `iptables -L -n -v`, `iptables -I INPUT`, `iptables-save`, `iptables-restore`, `ip6tables`, `iptables-nft` vs `iptables-legacy`
- Docker published port bypassing ufw, `DOCKER-USER`, `-p 127.0.0.1:8080:80`, cloud security group, AWS SG, GCP firewall, Azure NSG, NACL, SSH lockout, firewall lockout
- 中文：端口未监听、连接被拒绝、端口占用、防火墙拦截、ufw 不生效、防火墙把自己锁外面、放行端口、Docker 端口绕过防火墙

### Routing, ping, traceroute and IPv6

- `Network is unreachable`, `RTNETLINK answers: Network is unreachable`, `Destination Host Unreachable`, `No route to host`, default gateway, `ip route get`, `ip rule`, policy routing, asymmetric routing, `ip neigh`, ARP, NDP, `INCOMPLETE`
- `ping`, `ping -M do -s 1472`, `ping: local error: message too long`, `Frag needed and DF set`, MTU, PMTU, MTU blackhole, MSS clamping, `tracepath`, `tracepath -6`, `traceroute`, `traceroute -T -p 443`, `mtr`, `* * *` hops, packet loss
- IPv6, dual-stack, `curl -6`, `curl -4`, `Happy Eyeballs`, AAAA vs A, `getent ahosts`, link-local `fe80::`, `%eth0`, `::1`, `[::]:443`, `listen [::]:443`, `bindv6only`, ICMPv6, Neighbor Discovery, Packet Too Big, `net.ipv6.conf.all.disable_ipv6`, IPv6 firewall, `ip6tables`
- 中文：路由不通、网关错误、丢包、MTU 黑洞、大包不通、traceroute 全是星号、IPv6 不通、双栈、只有 IPv4 能访问、本地能通外网不通

### Proxies and NO_PROXY

- `http_proxy`, `https_proxy`, `all_proxy`, `no_proxy`, `HTTP_PROXY`, `HTTPS_PROXY`, `ALL_PROXY`, `NO_PROXY`, `--proxy`, `--noproxy`, `--proxy-user`, `-x`, `socks5h://`, `socks5://`, `CONNECT`, `Uses proxy env variable`
- `407 Proxy Authentication Required`, `Proxy-Authenticate`, `CONNECT tunnel failed, response 407`, proxy credentials, `.netrc`, `npm config proxy`, `git config http.proxy`, `Acquire::http::Proxy`, `JAVA_TOOL_OPTIONS`, `http.nonProxyHosts`, `NODE_USE_ENV_PROXY`, `EnvHttpProxyAgent`, systemd `Environment=`, `docker info` proxy
- corporate proxy, TLS interception, proxy CA, certificate error behind proxy, PAC file, transparent proxy, internal host going through proxy
- 中文：代理配置、NO_PROXY 不生效、407 代理认证、内网走代理、代理证书错误、公司代理、抓包代理、环境变量代理

### Packet capture

- `tcpdump`, `tcpdump -i any`, `-nn`, `-w`, `-r`, `-c`, `-s 0`, `-C`, `-W`, `-A`, `-X`, `-e`, `-tttt`, `-Q`, `-Z`, `tcpdump -D`, `permission denied`, `CAP_NET_RAW`, `pcap`
- BPF filters: `host`, `port`, `tcp port 443`, `udp port 53`, `icmp`, `icmp6`, `tcp[tcpflags] & tcp-rst != 0`, `tcp[tcpflags] & (tcp-syn|tcp-ack) != 0`, `greater 1400`
- `[S]`, `[S.]`, `[.]`, `[R]`, `[F.]`, SYN/SYN-ACK/RST, retransmission, duplicate ACK, zero window, who sends RST, TLS alert, `tshark`, Wireshark, `SSLKEYLOGFILE`, `tcp.analysis.retransmission`, `tls.alert_message`, `pktmon`
- 中文：抓包、tcpdump 用法、连接被重置是谁发的 RST、SYN 重传、丢包分析、TLS 握手抓包、DNS 抓包、pcap 分析

### Timeouts, retries, load balancers, streaming and intermittent failures

- `connection timed out`, `Operation timed out after N milliseconds`, `curl: (28)`, `Empty reply from server` `(52)`, `Recv failure: Connection reset by peer` `(56)`, `Connection reset by peer`, keepalive race, idle timeout
- 502 Bad Gateway, 503 Service Unavailable, 504 Gateway Timeout, upstream timed out, no healthy upstream, ALB idle timeout 60s, NLB 350s, nginx `proxy_read_timeout` 60s, `proxy_connect_timeout`, `keepalive_timeout`, Cloudflare 520/521/522/523/524, `X-Request-Id`, `CF-Ray`, `Via`, `X-Forwarded-For`
- retries, `--retry`, `--retry-delay`, `--retry-max-time`, `--retry-connrefused`, `--retry-all-errors`, exponential backoff, jitter, retry storm, idempotency key, duplicate POST, circuit breaker
- rate limit, 429, `Retry-After`, `limit_req`, `limit_req_status 429`, 403 secondary rate limit, quota, throttle
- WebSocket, `101 Switching Protocols`, `Upgrade: websocket`, `Sec-WebSocket-Key`, `ws://`, `wss://`, WebSocket closes after 60 seconds, `proxy_http_version 1.1`, ping/pong; SSE, Server-Sent Events, `text/event-stream`, `Last-Event-ID`, `X-Accel-Buffering`, `proxy_buffering off`, events arrive in bursts, stream cuts off, `curl -N`
- intermittent failures, flaky, one bad backend, works sometimes, IPv6 fallback, conntrack table full, ephemeral port exhaustion, TIME_WAIT, listen backlog, OOM kill, MTU blackhole, DNS round-robin
- 中文：连接超时、连接被重置、空响应、重试、退避、幂等、限流 429、负载均衡 502/504、网关超时、健康检查失败、WebSocket 断线、SSE 不实时/缓冲、流式输出卡住、偶发失败、间歇性报错

### Diagnostic commands quick lookup

- `dig`, `getent`, `resolvectl`, `curl`, `openssl s_client`, `openssl x509`, `ss`, `lsof`, `nc`, `ip`, `ping`, `tracepath`, `traceroute`, `mtr`, `tcpdump`, `tshark`, `ufw`, `firewall-cmd`, `nft`, `iptables`, `iptables-save`, `ip6tables`, `journalctl -k`, `dmesg`, `nstat`, `conntrack`, `systemctl show`, `curl -w`
