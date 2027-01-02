---
title: Ports, Networks, and Container DNS
domain: docker
tags: [docker, ports, networking, dns, bridge, compose-network, host-gateway, port-already-allocated, resolv-conf, subnet]
symptoms:
  - "Bind for 0.0.0.0:8080 failed: port is already allocated"
  - "failed to bind host port ... address already in use"
  - "Ports are not available: exposing port TCP 0.0.0.0:3000"
  - "Temporary failure in name resolution / Could not resolve host / Name or service not known"
  - "dial tcp: lookup ... on 127.0.0.53:53: server misbehaving"
  - "lookup db on 127.0.0.11:53: no such host"
  - "failed to create network ...: Pool overlaps with other one on this address space"
  - "connection refused / no route to host between containers"
  - "host.docker.internal does not resolve on Linux"
  - "container cannot reach the host or the internet"
risk: medium
---

# Ports, Networks, and Container DNS

## When to use

Use this page when publishing ports fails, a container cannot reach another container or
the host, service names do not resolve, outbound DNS fails inside containers, or Docker
networks collide with VPN/LAN subnets. It covers Docker's default bridge, user-defined
bridge networks, the embedded DNS server, Compose networking, and Linux firewall notes,
with macOS/Windows differences at the end.

## 30-second triage

1. Read the exact port error:
   ```sh
   docker ps --filter publish=8080 --format 'table {{.Names}}\t{{.Ports}}'
   sudo ss -ltnp 'sport = :8080'
   ```
   `port is already allocated` names a Docker container (or stale `docker-proxy`); `bind: address already in use` names a host process. Healthy: one listener you expect.
2. Check container DNS and network membership:
   ```sh
   docker exec <c> cat /etc/resolv.conf
   docker exec <c> getent hosts <service-or-host> || docker exec <c> nslookup <service-or-host>
   docker inspect --format '{{range $k,$v := .NetworkSettings.Networks}}{{$k}} {{end}}' <c>
   ```
   On a user-defined network `/etc/resolv.conf` shows `nameserver 127.0.0.11`; `getent hosts` prints an IP. Empty output or `no such host` points to DNS/network; an IP that does not connect points to port/service binding.
3. Decision: port conflict -> port section; name fails -> DNS/network section; IP works but name fails -> DNS; name works but connection refused -> app listening on `127.0.0.1` inside its container or wrong port; cannot reach host -> host-gateway; subnet overlap -> IPAM section.

## Stop the bleeding

- Free a port by stopping its owner, not by killing random processes or restarting the daemon:
  ```sh
  docker stop <owner-container>
  docker ps -a --filter status=created --format 'table {{.Names}}\t{{.Status}}\t{{.Ports}}'
  ```
  A container that failed to bind a port stays in `Created` state. Remove it (`docker rm <name>`) and recreate; do not `docker start` it and assume ports will be published.
- **Never** run `iptables -F`, `ufw reset`, or `systemctl restart docker` as a networking "reset": flushing firewall rules can cut off SSH and break all containers' NAT; restarting the daemon stops every container. Save diagnostics first:
  ```sh
  docker network inspect <network> > /tmp/network.json
  docker exec <c> cat /etc/resolv.conf > /tmp/resolv.conf
  ```
- If DNS broke after editing `/etc/docker/daemon.json`, restore the backup, validate, and restart (see [install-daemon-socket-permissions.md](./install-daemon-socket-permissions.md)). Do not hand-edit `/etc/resolv.conf` inside a container; it is regenerated on restart.
- If you published a database or admin port on `0.0.0.0`, restrict it now: rebind to `127.0.0.1` (`-p 127.0.0.1:5432:5432`) or remove the publish and use an internal network.

## Root cause and investigation

### Port publishing basics

- `-p 8080:80` publishes container port 80 on all host interfaces (IPv4 and IPv6). `-p 127.0.0.1:8080:80` binds only loopback. `-p 8080:80/udp` publishes UDP. `-p 8080` picks a random host port.
- `EXPOSE 80` in a Dockerfile is documentation; it does not publish anything. Compose `expose:` is internal-only; `ports:` publishes.
- Inspect mappings with `docker port <c>` and `docker ps --filter publish=8080`.
- Conflict wording tells you the owner:
  - `Bind for 0.0.0.0:8080 failed: port is already allocated` — another container or a Docker proxy owns it. Check `docker ps -a --filter publish=8080` (a stopped container does not hold the port; a running one does).
  - `failed to bind host port 0.0.0.0:8080/tcp: address already in use` or `listen tcp 0.0.0.0:8080: bind: address already in use` — a host process owns it. Find it: `sudo ss -ltnp 'sport = :8080'` or `sudo lsof -nP -iTCP:8080 -sTCP:LISTEN`.
  - `Ports are not available: exposing port TCP 0.0.0.0:3000 -> 0.0.0.0:0: ... address already in use` — Docker Desktop wording for the same conflict.
- IPv6 dual-stack conflicts: one container may hold `[::]:8080` while another wants `0.0.0.0:8080`; `ss -ltnp` shows both. Remap the host port or bind an explicit IP.
- Compose: `ports: ["8080:80"]`, `ports: ["127.0.0.1:${PORT:-8080}:80"]`. A failed compose service leaves a `Created` container visible in `docker compose ps -a`; remove it (`docker compose down` without `-v` or `docker rm`) before retrying.

### Container-to-container and service discovery

- Containers on the **default `bridge`** network get no automatic name resolution (legacy `--link` aside). Create a user-defined network and attach both:
  ```sh
  docker network create app-net
  docker network connect app-net web
  docker network connect app-net db
  docker exec web getent hosts db
  ```
- Compose creates a user-defined network `<project>_default` and registers service names and container aliases on it. Containers in different Compose projects cannot resolve each other unless they join a shared external network:
  ```yaml
  networks:
    shared:
      name: shared-net
      external: true
  ```
- `localhost` / `127.0.0.1` inside a container means the container itself, not the host and not another service. Use the service name (`db`, `redis`) or the host's LAN IP.
- Connection refused with a working name usually means the target app listens only on `127.0.0.1` inside its own container. Bind it to `0.0.0.0` inside the container (and keep host publishing restricted to `127.0.0.1`).
- Do not hardcode container IPs (`172.17.0.x`, `172.18.0.x`); they change when containers are recreated.

### DNS inside containers

- On user-defined networks, Docker runs an embedded DNS resolver at `127.0.0.11` inside the container's namespace. It answers container/service names from the network and forwards everything else to the host's configured upstreams.
- On the default bridge and with `--network host`, there is no `127.0.0.11`; `/etc/resolv.conf` uses the host nameservers directly. On host networking, DNS behaves like the host.
- Ubuntu/Debian hosts using systemd-resolved have `127.0.0.53` in `/etc/resolv.conf`. That loopback stub is unreachable from a container's network namespace; Docker usually substitutes upstream servers from `/run/systemd/resolve/resolv.conf`, but VPNs, dnsmasq, and custom configs break this. Symptoms:
  - `Temporary failure in name resolution`, `Could not resolve host: example.com`, `Name or service not known` inside the container.
  - `dial tcp: lookup registry-1.docker.io on 127.0.0.53:53: server misbehaving` on the host during `docker pull` (daemon-side DNS, not container DNS).
- `lookup db on 127.0.0.11:53: no such host` means the embedded resolver answered "not found": typo, target container stopped, containers on different networks, or the service was not created (profile disabled).
- `connect: connection refused` to `127.0.0.11:53` happens when the container has no Docker network (for example `--network none`) or is in host mode.
- Check effective DNS config and test directly:
  ```sh
  docker exec <c> cat /etc/resolv.conf
  docker exec <c> nslookup example.com 127.0.0.11
  docker exec <c> nslookup db 127.0.0.11
  docker run --rm --network app-net busybox nslookup db
  ```

### Reaching the host from a container

- Linux: `host.docker.internal` is not defined automatically. Add it at runtime:
  ```sh
  docker run --add-host=host.docker.internal:host-gateway ...
  ```
  In Compose:
  ```yaml
  extra_hosts:
    - "host.docker.internal:host-gateway"
  ```
  `host-gateway` resolves to the host's gateway IP as seen from the container (often `172.17.0.1` or the bridge gateway). The host service must listen on that interface (not only `127.0.0.1`) and the host firewall must allow it.
- Docker Desktop (macOS/Windows) provides `host.docker.internal` automatically.
- `--network host` (Linux) shares the host network namespace, so `127.0.0.1` works and `-p` is ignored (`WARNING: Published ports are discarded when using host network mode`). Docker Desktop supports host networking only as an opt-in feature; do not rely on it by default.

### Subnet conflicts and firewall

- Error `failed to create network ...: Pool overlaps with other one on this address space` or `failed to allocate IP address` means a new network's subnet overlaps an existing Docker network, a VPN route, or LAN. Inspect:
  ```sh
  docker network ls
  docker network inspect <net> --format '{{(index .IPAM.Config 0).Subnet}}'
  ip -4 route
  ```
- Move new Docker networks to a private pool in `/etc/docker/daemon.json`, validate, restart, then recreate affected networks:
  ```json
  {
    "default-address-pools": [
      { "base": "10.200.0.0/16", "size": 24 }
    ]
  }
  ```
  `default-address-pools` applies to newly created user-defined networks, not existing ones or the default `bridge` (172.17.0.0/16, set by `--bip`). Pick a range that does not overlap corporate VPN or LAN subnets. Compose can also pin a subnet explicitly under `networks.<name>.ipam.config`.
- Outbound traffic from containers depends on IP forwarding and Docker's NAT rules. Check `sysctl net.ipv4.ip_forward` (expected `1`), `sudo iptables -t nat -L POSTROUTING -n -v | head`, and the `DOCKER-USER` chain. UFW's default `DEFAULT_FORWARD_POLICY="DROP"` can break container forwarding; published ports bypass UFW INPUT rules through Docker's DNAT chain, which is why binding `127.0.0.1` matters. Fix forwarding with an explicit `DOCKER-USER` rule or UFW policy change rather than disabling Docker's iptables management (`"iptables": false` breaks isolation and port publishing).
- On rootless Docker, `-p` binds through rootlesskit/slirp4netns; ports below 1024 need `net.ipv4.ip_unprivileged_port_start` lowered, and client source IPs are not preserved by default.

## Solutions

### Safe default

1. **Resolve a port conflict without collateral damage.** Identify the owner, then either stop the unneeded container/process or remap the host port:
   ```sh
   docker ps --filter publish=8080 --format 'table {{.Names}}\t{{.Ports}}'
   sudo ss -ltnp 'sport = :8080'
   docker rm <created-leftover>                    # container left in Created state
   docker run -d --name web -p 127.0.0.1:8081:80 nginx:stable
   ```
   Update Compose mappings (`.env`-driven ports such as `${WEB_PORT:-8081}:80`), then `docker compose up -d`.

2. **Use service names on a shared user-defined network.** In Compose, connect services to the same network and reference `db:5432` instead of `localhost` or an IP. Add a healthcheck with `depends_on: condition: service_healthy` so clients do not race the database (see [compose-workflows.md](./compose-workflows.md)).

3. **Fix container DNS at the daemon level, then recreate containers.** Point Docker at DNS servers reachable from containers (your internal resolver, then a public fallback):
   ```sh
   sudo cp /etc/docker/daemon.json /etc/docker/daemon.json.bak
   sudo tee /etc/docker/daemon.json >/dev/null <<'EOF'
   {
     "dns": ["10.0.0.53", "1.1.1.1"],
     "dns-opts": ["timeout:2", "attempts:2"]
   }
   EOF
   sudo dockerd --validate --config-file=/etc/docker/daemon.json
   sudo systemctl restart docker
   docker run --rm alpine cat /etc/resolv.conf
   ```
   Existing containers keep their old `/etc/resolv.conf`; recreate them (`docker compose up -d --force-recreate`). Compose services can override DNS with `dns: ["10.0.0.53"]`. Never set `127.0.0.11` or `127.0.0.53` in `daemon.json`; both are loopback addresses inside the container. On systemd-resolved hosts, an alternative is to list real upstream DNS in the daemon config rather than relying on the 127.0.0.53 stub.

4. **Reach the host safely.** Prefer a shared Docker network or the host's LAN IP over exposing services on all interfaces. When a container must call a host service, add `host.docker.internal:host-gateway` (Linux) and bind the host service to the bridge gateway or `0.0.0.0` behind a firewall.

5. **Resolve subnet overlap.** Choose a non-overlapping `default-address-pools` range, validate and restart the daemon, remove unused old networks (`docker network prune` only after checking custom networks), and recreate the Compose project.

### Alternatives and trade-offs

- **Reverse proxy on 80/443** — run one Caddy/nginx/Traefik container publishing only 80/443 and route by hostname to internal service names. Frees host ports and centralizes TLS; adds one moving part and config to maintain.
- **Bind only loopback + SSH tunnel** — `-p 127.0.0.1:5432:5432` plus `ssh -L 5432:127.0.0.1:5432 host` for admin access. Lowest exposure, requires SSH for remote access.
- **macvlan / ipvlan** — gives containers LAN IPs directly. Useful for legacy devices that need a real LAN address; many Wi-Fi drivers reject macvlan promiscuous mode, and container-to-host communication needs a host macvlan interface.
- **Host networking** — simplest for high-throughput Linux services; loses port isolation and `-p`, breaks `127.0.0.11` service discovery, and is not portable to Docker Desktop by default.
- **Docker Desktop (macOS/Windows)** — the daemon runs in a VM. `localhost:<port>` from the host reaches published ports; `host.docker.internal` is built in; `--network host` differs from Linux. Port conflicts still report `address already in use`, but `ss` on the host may show Docker's VM proxy rather than the container process. `lsof -nP -iTCP:8080 -sTCP:LISTEN` and Docker Desktop's port list help identify the owner. VPN clients can intercept DNS or routes; test with `docker run --rm alpine nslookup example.com`.

## Verify the fix

```sh
docker port <c>
curl -fsS http://127.0.0.1:8081/ | head -5
docker exec <c> getent hosts db
docker exec <c> nslookup example.com
docker exec <c> sh -c 'nc -zv db 5432 || wget -qO- http://db:5432/'
docker network inspect app-net --format '{{range .Containers}}{{.Name}} {{end}}'
docker run --rm --add-host=host.docker.internal:host-gateway alpine getent hosts host.docker.internal
```

Passing: `docker port` shows the intended binding, `curl` from the host returns the app
response, `getent hosts db` returns an IP on the shared network, external DNS resolves,
the target port accepts connections, and `host.docker.internal` resolves when configured.
For DNS, confirm `/etc/resolv.conf` inside a freshly created container contains the
expected upstream servers (or `127.0.0.11` on a user-defined network).

## Rollback and aftercare

- **Port mapping:** revert the Compose file or `docker run` flags and recreate; `docker compose up -d --force-recreate`.
- **daemon.json DNS/address pools:** restore `/etc/docker/daemon.json.bak`, validate, restart the daemon, and recreate containers/networks. Removing `default-address-pools` does not migrate existing networks.
- **Custom networks:** `docker network rm <net>` only works when no container is attached; disconnect or remove containers first.
- **Aftercare:** avoid `0.0.0.0` publishing for databases; use `.env` for host ports; document port assignments per project; add healthchecks and retry logic to services; monitor certificate/route changes from VPN clients; keep DNS resolvers in configuration management.

## Common mistakes

- Restarting Docker or flushing iptables to fix one port conflict.
- Running `docker start` on a `Created` container left by a failed port bind instead of removing and recreating it.
- Using `localhost` inside an app container to reach the database or host.
- Hardcoding container IPs or relying on default bridge name resolution.
- Setting `"dns": ["127.0.0.11"]` in `daemon.json` or editing `/etc/resolv.conf` inside a running container.
- Forgetting to recreate containers after changing daemon DNS settings.
- Assuming `EXPOSE` publishes a port, or that `ports` and `expose` are interchangeable.
- Publishing databases/admin panels on all interfaces and relying on UFW to block them.
- Picking a `default-address-pools` range that overlaps the corporate VPN.

## Official documentation

- [Docker Docs](https://docs.docker.com/) — official engine, CLI, networking, storage and security guides.
- [Docker Compose Docs](https://docs.docker.com/compose/) — Compose file reference and lifecycle commands.
- [Docker Engine security](https://docs.docker.com/engine/security/) — daemon, socket and host hardening guidance.

## Related pages

- [Install, Daemon, Socket Permissions, and Security Basics](./install-daemon-socket-permissions.md)
- [Containers: Logs, Exec, Stats, Exits, and Resource Limits](./containers-logs-exec-stats-exits.md)
- [Compose Workflows and Troubleshooting](./compose-workflows.md)
- [Volumes, Bind Mounts, and Ownership](./volumes-bind-mounts-ownership.md)
