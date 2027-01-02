# SSH Manual Index

This domain covers SSH and remote access on Linux (with macOS and Windows notes where they differ): keys, passphrases, `ssh-agent`, `~/.ssh/config` patterns, connection debugging with `-vvv`, host keys and `known_hosts`, `sshd` server hardening, port forwarding and tunnels, `ProxyJump` and bastions, agent forwarding safety, keepalive and multiplexing, and file transfer with `scp`, `sftp`, and `rsync`. Start with the page matching your symptom, run its 30-second triage, then follow the safe default solution and verify.

## Pages

| Page | Title | Use when / symptoms |
| --- | --- | --- |
| [ssh-keys-and-agent](./ssh-keys-and-agent.md) | SSH Keys, Permissions, and ssh-agent | `Permission denied (publickey).`, `Too many authentication failures`, `WARNING: UNPROTECTED PRIVATE KEY FILE!`, `Permissions 0644 ... are too open`, `Authentication refused: bad ownership or modes`, passphrase prompts every login, `ssh-add: Could not open a connection to your authentication agent.`, creating or rotating keys, `ssh-copy-id` |
| [ssh-config-patterns](./ssh-config-patterns.md) | SSH Client Config Patterns, Keepalive, and Multiplexing | `~/.ssh/config` ignored or misordered, `Bad configuration option`, `ssh -G` shows wrong user/identity/proxy, `Host *` precedence, `Match`/`Include`, idle drops and `client_loop: send disconnect: Broken pipe`, `ControlPath too long`, `Control socket connect(...): No such file or directory`, `ControlSocket ... already exists`, `-O check/exit/forward`, `ServerAliveInterval`, `ControlMaster`, `ControlPersist` |
| [connection-debugging](./connection-debugging.md) | Debugging SSH Connections with -vvv | Any failed or hanging connection: `Connection refused`, `Connection timed out`, `kex_exchange_identification: Connection closed by remote host`, `Connection reset by peer`, `no matching key exchange method found`, `no matching host key type found. Their offer: ssh-rsa`, `Unable to negotiate`, `PTY allocation request failed`, `Timeout, server ... not responding.`, `BatchMode`, reading `-vvv` stages, keepalive vs `ConnectTimeout` |
| [host-keys-and-known-hosts](./host-keys-and-known-hosts.md) | Host Keys, known_hosts, and Changed-Key Warnings | `WARNING: REMOTE HOST IDENTIFICATION HAS CHANGED!`, `Host key verification failed.`, `Offending ED25519 key in ...known_hosts:N`, `The authenticity of host ... can't be established`, `No ... host key is known ... strict checking`, `ssh-keygen -F/-R/-H/-lf`, `ssh-keyscan`, hashed known_hosts, rebuilt servers, cloud IP reuse, `StrictHostKeyChecking`, `UpdateHostKeys`, `HostKeyAlias` |
| [sshd-server-hardening](./sshd-server-hardening.md) | sshd Server Configuration and Hardening | `PasswordAuthentication no` ignored, `PermitRootLogin no` not effective, drop-in precedence (`50-cloud-init.conf` vs `99-hardening.conf`), `sshd -T`/`sshd -t`, `sshd: no hostkeys available`, `Missing privilege separation directory: /run/sshd`, `Bad configuration option`, changing `Port` on Ubuntu 24.04 `ssh.socket`, `AllowUsers`, `PerSourcePenalties`, `fail2ban`, firewall, SELinux, lockout recovery, macOS/Windows server |
| [port-forwarding-and-tunnels](./port-forwarding-and-tunnels.md) | Port Forwarding, SOCKS, and Reverse Tunnels | `-L`/`-R`/`-D`, `channel 2: open failed: connect failed: Connection refused`, `channel 3: open failed: administratively prohibited: open failed`, `bind [127.0.0.1]:8080: Address already in use`, `Warning: remote port forwarding failed for listen port 9000`, `GatewayPorts`, `AllowTcpForwarding`, `PermitOpen`/`PermitListen`, SOCKS proxy, `Allocated port N for remote forward`, Unix socket forwarding, systemd/autossh persistent tunnels |
| [proxyjump-and-bastions](./proxyjump-and-bastions.md) | ProxyJump, Bastions, and Agent Forwarding Safety | `ssh -J`, `ProxyJump`, `ProxyCommand`, multi-hop bastion, `channel 0: open failed: administratively prohibited`, double password prompts, jump loops, `ssh -W`, `ForwardAgent yes` risk, `-A`, agent forwarding safety, `ssh-add -c`/`-t`, restricting bastion forwarding with `AllowTcpForwarding local` and `PermitOpen`, `from=`/`restrict` key options |
| [scp-sftp-rsync](./scp-sftp-rsync.md) | File Transfer with scp, sftp, and rsync | `scp: Connection closed`, `subsystem request failed on channel 0`, `bash: scp: command not found`, `scp: /path: Permission denied`, `scp: realpath ... No such file or directory`, `rsync: command not found`, `rsync error: ... (code 255)`, rsync trailing slash mistakes, `--delete` data loss, `--remove-source-files`, resume with `--partial --append-verify`, `sftp -b`, tar over SSH |

## Symptoms and keywords

### Error messages and warnings

- `Permission denied (publickey).` / `Permission denied (publickey,password).` / `Permission denied, please try again.` -> [ssh-keys-and-agent](./ssh-keys-and-agent.md), [connection-debugging](./connection-debugging.md)
- `Too many authentication failures` / `Received disconnect ...: 2: Too many authentication failures` -> [ssh-keys-and-agent](./ssh-keys-and-agent.md), [ssh-config-patterns](./ssh-config-patterns.md)
- `WARNING: UNPROTECTED PRIVATE KEY FILE!` / `Permissions 0644 ... are too open` / `Authentication refused: bad ownership or modes` -> [ssh-keys-and-agent](./ssh-keys-and-agent.md)
- `ssh-add: Could not open a connection to your authentication agent.` / `The agent has no identities.` / `agent refused operation` -> [ssh-keys-and-agent](./ssh-keys-and-agent.md)
- `Connection refused` / `Connection timed out` / `Operation timed out` / `No route to host` / `Could not resolve hostname` -> [connection-debugging](./connection-debugging.md)
- `kex_exchange_identification: Connection closed by remote host` / `ssh_exchange_identification: Connection closed by remote host` / `kex_exchange_identification: read: Connection reset by peer` -> [connection-debugging](./connection-debugging.md)
- `no matching key exchange method found` / `no matching host key type found. Their offer: ssh-rsa` / `no matching MAC found` / `no matching cipher found` / `Unable to negotiate with ... port 22` -> [connection-debugging](./connection-debugging.md)
- `client_loop: send disconnect: Broken pipe` / `Timeout, server ... not responding.` / `Connection reset by peer` -> [connection-debugging](./connection-debugging.md), [ssh-config-patterns](./ssh-config-patterns.md)
- `PTY allocation request failed on channel 0` / `shell request failed on channel 0` -> [connection-debugging](./connection-debugging.md)
- `WARNING: REMOTE HOST IDENTIFICATION HAS CHANGED!` / `Host key verification failed.` / `Offending ED25519 key in ...known_hosts:12` / `No ED25519 host key is known for ...` -> [host-keys-and-known-hosts](./host-keys-and-known-hosts.md)
- `The authenticity of host '...' can't be established` / `Are you sure you want to continue connecting (yes/no/[fingerprint])?` -> [host-keys-and-known-hosts](./host-keys-and-known-hosts.md)
- `ControlPath too long` / `unix_listener: ... too long for Unix domain socket` / `Control socket connect(...): No such file or directory` / `ControlSocket ... already exists, disabling multiplexing` / `No ControlPath specified for "-O" command` -> [ssh-config-patterns](./ssh-config-patterns.md)
- `Bad configuration option` / `Bad owner or permissions on ~/.ssh/config` -> [ssh-config-patterns](./ssh-config-patterns.md), [ssh-keys-and-agent](./ssh-keys-and-agent.md)
- `sshd: no hostkeys available -- exiting` / `Missing privilege separation directory: /run/sshd` / `Directive ... is not allowed within a Match block` -> [sshd-server-hardening](./sshd-server-hardening.md)
- `channel 2: open failed: connect failed: Connection refused` / `connect failed: Name or service not known` / `channel 3: open failed: administratively prohibited: open failed` -> [port-forwarding-and-tunnels](./port-forwarding-and-tunnels.md), [proxyjump-and-bastions](./proxyjump-and-bastions.md)
- `bind [127.0.0.1]:8080: Address already in use` / `Could not request local forwarding.` / `Warning: remote port forwarding failed for listen port ...` / `Allocated port ... for remote forward` -> [port-forwarding-and-tunnels](./port-forwarding-and-tunnels.md)
- `scp: Connection closed` / `subsystem request failed on channel 0` / `bash: scp: command not found` / `scp: realpath ... No such file or directory` / `scp: ... Permission denied` -> [scp-sftp-rsync](./scp-sftp-rsync.md)
- `rsync: command not found` / `rsync error: unexplained error (code 255)` / `code 23` / `code 24` / `chown failed` / `failed to set times` -> [scp-sftp-rsync](./scp-sftp-rsync.md)

### Tools and commands

- `ssh-keygen`, `ssh-copy-id`, `ssh-agent`, `ssh-add`, `authorized_keys`, `IdentityFile`, `IdentitiesOnly`, passphrase, key rotation, `ed25519`, `rsa`, `ed25519-sk` -> [ssh-keys-and-agent](./ssh-keys-and-agent.md)
- `ssh -G`, `ssh -F`, `Host`, `HostName`, `Match`, `Include`, `ProxyJump`, `ProxyCommand`, `ControlMaster`, `ControlPath`, `ControlPersist`, `ssh -O check|exit|forward|cancel|stop`, `-M -S`, `ServerAliveInterval`, `ServerAliveCountMax`, `TCPKeepAlive`, `ConnectTimeout`, `AddKeysToAgent`, `UseKeychain` -> [ssh-config-patterns](./ssh-config-patterns.md)
- `ssh -v`, `ssh -vv`, `ssh -vvv`, `-E log_file`, `-o BatchMode=yes`, `nc -vz`, `getent hosts`, `tcpdump`, `strace`, `ss -tlnp`, `journalctl -u ssh`, `journalctl -u sshd`, `/var/log/auth.log`, `/var/log/secure` -> [connection-debugging](./connection-debugging.md)
- `known_hosts`, `ssh_known_hosts`, `ssh-keygen -F`, `ssh-keygen -R`, `ssh-keygen -H`, `ssh-keygen -lf`, `ssh-keygen -lv`, `ssh-keyscan`, `HashKnownHosts`, `StrictHostKeyChecking`, `accept-new`, `UpdateHostKeys`, `HostKeyAlias`, `VisualHostKey`, `CheckHostIP`, `@cert-authority`, `@revoked`, `VerifyHostKeyDNS` -> [host-keys-and-known-hosts](./host-keys-and-known-hosts.md)
- `sshd_config`, `sshd_config.d`, `sshd -t`, `sshd -T`, `sshd -T -C`, `sshd -G`, `sshd -d`, `systemctl reload ssh`, `systemctl reload sshd`, `ssh.socket`, `PermitRootLogin`, `PasswordAuthentication`, `KbdInteractiveAuthentication`, `PubkeyAuthentication`, `AllowUsers`, `AllowGroups`, `MaxAuthTries`, `LoginGraceTime`, `ClientAliveInterval`, `ClientAliveCountMax`, `PerSourcePenalties`, `PerSourcePenaltyExemptList`, `PermitOpen`, `PermitListen`, `AllowTcpForwarding`, `GatewayPorts`, `MaxStartups`, `MaxSessions`, `LogLevel VERBOSE`, `fail2ban`, `ufw`, `firewall-cmd`, `semanage port`, `restorecon` -> [sshd-server-hardening](./sshd-server-hardening.md)
- `ssh -L`, `ssh -R`, `ssh -D`, `ssh -N`, `ssh -fN`, `ssh -g`, `ssh -W`, `LocalForward`, `RemoteForward`, `DynamicForward`, `SessionType none`, `ExitOnForwardFailure`, `StreamLocalBindUnlink`, `GatewayPorts clientspecified`, `PermitOpen`, `restrict,port-forwarding`, `autossh`, systemd user service, SOCKS5, `curl --socks5-hostname`, `sshuttle`, `Allocated port` -> [port-forwarding-and-tunnels](./port-forwarding-and-tunnels.md)
- `ssh -J`, `ProxyJump`, `ProxyJump none`, `ProxyCommand`, `ProxyCommand ssh -W %h:%p`, `ProxyUseFdpass`, `ssh -W`, `ForwardAgent`, `ssh -A`, `ssh -a`, `ssh-add -c`, `ssh-add -t`, `ssh-add -x`, `from=`, `restrict`, `permitopen`, `AllowTcpForwarding local`, `PermitTTY no` -> [proxyjump-and-bastions](./proxyjump-and-bastions.md)
- `scp`, `scp -r`, `scp -O`, `scp -P`, `scp -p`, `scp -C`, `scp -l`, `scp -3`, `scp -R`, `sftp`, `sftp -b -`, `sftp -r`, `sftp -a`, `sftp reget`, `rsync`, `rsync -avh`, `rsync -avhn`, `--itemize-changes`, `--delete`, `--dry-run`, `--max-delete`, `--backup-dir`, `--partial`, `--append-verify`, `--exclude`, `--rsync-path`, `--secluded-args`, `tar` over SSH -> [scp-sftp-rsync](./scp-sftp-rsync.md)

### Tasks and questions

- "Set up passwordless SSH login" / "create a new SSH key" / "copy my public key to a server" / "stop passphrase prompts" -> [ssh-keys-and-agent](./ssh-keys-and-agent.md)
- "My SSH config is not applied" / "how do Host and Match precedence work" / "share one SSH connection" / "stop SSH disconnecting when idle" -> [ssh-config-patterns](./ssh-config-patterns.md)
- "Why can't I connect to this server" / "how do I read ssh -vvv output" / "SSH connection hangs" / "SSH drops after a few minutes" -> [connection-debugging](./connection-debugging.md)
- "Server host key changed after rebuild" / "verify a server fingerprint" / "clean up known_hosts" / "CI host key verification" -> [host-keys-and-known-hosts](./host-keys-and-known-hosts.md)
- "Harden a new server" / "disable password login" / "disable root SSH login" / "change the SSH port" / "locked myself out of SSH" / "sshd config ignored" -> [sshd-server-hardening](./sshd-server-hardening.md)
- "Access a remote database through SSH" / "expose my local dev server" / "SOCKS proxy over SSH" / "reverse SSH tunnel" / "keep a tunnel running" -> [port-forwarding-and-tunnels](./port-forwarding-and-tunnels.md)
- "Connect through a bastion or jump host" / "multi-hop SSH" / "is agent forwarding safe" / "ForwardAgent vs ProxyJump" -> [proxyjump-and-bastions](./proxyjump-and-bastions.md)
- "Copy files to a server" / "sync a directory" / "resume a large transfer" / "rsync deleted files" / "scp fails with Connection closed" -> [scp-sftp-rsync](./scp-sftp-rsync.md)

### Synonyms and related terms

- jump host, jump box, bastion host, gateway host, landing host, relay host, hardened host, DMZ host, multi-hop SSH, transitive SSH, `-J`, `-W`, `nc %h %p`
- agent forwarding, key forwarding, SSH agent hijacking, forwarded socket, `SSH_AUTH_SOCK`, agent socket, `~/.ssh/agent`, `/tmp/ssh-*`, `ssh-askpass`, destination constraints, agent lifetime, agent lock
- public key authentication, private key permissions, key passphrase, keychain, `known_hosts`, host fingerprint, host key rotation, MITM, man-in-the-middle, TOFU, trust on first use
- keepalive, heartbeat, idle timeout, dead connection, NAT timeout, session timeout, multiplexing, connection sharing, control socket, mux master
- local port forwarding, remote port forwarding, reverse tunnel, SSH tunnel, dynamic forwarding, SOCKS4, SOCKS5, DNS leak, Unix socket forwarding, streamlocal, bind address, loopback, wildcard bind
- sftp subsystem, `internal-sftp`, `sftp-server`, legacy SCP protocol, rsync mirror, dry run, checksum, partial transfer, trailing slash, bandwidth limit, compression
- server hardening, sshd drop-in, first-match-wins, first-obtained-value, socket activation, cloud-init, rescue mode, console access, SELinux port context, brute-force protection, rate limiting

### Chinese terms users may type (中文关键词)

- 免密登录、公钥登录、公钥认证、私钥权限、密钥对、生成密钥、复制公钥、ssh-copy-id、密码短语、ssh-agent、ssh-add、密钥代理、权限被拒绝、认证失败、尝试次数过多
- 连接被拒绝、连接超时、无法连接、连接断开、连接重置、空闲断开、保持连接、心跳、保活、ServerAliveInterval、ClientAliveInterval、多路复用、连接复用、ControlMaster、ControlPath
- 配置文件、~/.ssh/config、Host 匹配、HostName、Match、Include、优先级、配置不生效、ssh -G、调试、ssh -vvv、详细日志
- 主机密钥、主机指纹、指纹校验、known_hosts、密钥变更、主机密钥已更改、中间人攻击、首次连接确认、StrictHostKeyChecking、ssh-keygen -R、ssh-keyscan、哈希主机名
- sshd 配置、服务器加固、sshd_config、sshd_config.d、禁用密码登录、禁止 root 登录、修改 SSH 端口、ssh.socket、sshd -t、sshd -T、锁定、无法登录、救援模式、防火墙、ufw、firewalld、fail2ban、SELinux、PerSourcePenalties
- 端口转发、本地转发、远程转发、反向隧道、动态转发、SOCKS 代理、隧道、内网穿透、跳板机、堡垒机、代理转发、密钥转发、ProxyJump、ProxyCommand、ssh -J、ssh -L、ssh -R、ssh -D、GatewayPorts、AllowTcpForwarding、连接失败、端口占用、Address already in use
- 文件传输、上传文件、下载文件、同步目录、scp、sftp、rsync、断点续传、增量同步、排除文件、删除文件、误删、备份、校验和、权限保留、tar 管道、macOS、Windows
