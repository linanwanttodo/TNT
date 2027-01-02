# Linux Manual Index

Linux system administration and troubleshooting for servers, desktops, and development machines. Pages cover files, permissions, and ACLs; processes, signals, ports, and open-file limits; disk space, inodes, mounts, and fstab; memory, CPU, load, swap, and OOM kills; systemd services, journald, and log files; shell startup, PATH, environment, users, and sudo (including sudo-rs); packages, cron, and systemd timers; and basic networking (interfaces, routes, DNS, ports, firewalls).

Ubuntu/Debian commands are primary, with RHEL/Fedora, Arch, Alpine, and openSUSE differences where they matter, plus macOS/Windows notes where behavior differs materially.

## Pages

| Page | Title | Use when / symptoms |
| --- | --- | --- |
| [files-permissions-acl](./files-permissions-acl.md) | Files, Permissions, ACLs, and Ownership | `Permission denied`, `EACCES`, `Operation not permitted`, `chmod`/`chown`/`setfacl`/`getfacl`, `umask`, setuid/setgid/sticky bits, AppArmor/SELinux denials, `bad interpreter` and CRLF scripts, shared directories |
| [processes-signals-ports](./processes-signals-ports.md) | Processes, Signals, Jobs, and Open Ports | `Address already in use`, `Too many open files`/`EMFILE`, `ss`/`lsof`/`fuser`, kill/SIGTERM/SIGKILL, zombie and `D`-state processes, jobs, `nohup`, `ulimit -n`, `LimitNOFILE` |
| [disk-space-inodes-mounts](./disk-space-inodes-mounts.md) | Disk Space, Inodes, Mounts, and fstab | `No space left on device`, `Read-only file system`/`EROFS`, `EXT4-fs error`, `df` vs `du` mismatch, `lsof +L1`, inode exhaustion, inotify `ENOSPC`, mounts, `fstab`, `findmnt --verify`, `umount` busy |
| [memory-cpu-load-swap](./memory-cpu-load-swap.md) | Memory, CPU, Load Average, Swap, and OOM Kills | `Killed`/exit 137, `Out of memory: Killed process`, `systemd-oomd`, `oomctl`, high load with idle CPU, `D`-state I/O, swap, `free -h`, `vmstat`, PSI, cgroup `MemoryMax`/`OOMKilled` |
| [systemd-services-journal](./systemd-services-journal.md) | systemd Services, journald, and Log Locations | `systemctl status` failed units, `Unit could not be found`, `Start request repeated too quickly`, `status=203/EXEC`/`200/CHDIR`, `journalctl`, drop-ins, `daemon-reload`, journal disk usage, `/var/log` locations, logrotate |
| [shell-path-env-sudo](./shell-path-env-sudo.md) | Shell Startup, PATH, Environment, Users, and sudo | `command not found`, `sudo: foo: command not found`, bash/zsh rc file order, PATH and environment variables, `bad interpreter`, users/groups, `usermod -aG`, sudoers, `sudo-rs`, `visudo`, sudo lockout recovery |
| [packages-cron-timers](./packages-cron-timers.md) | Packages, cron, and systemd Timers | `Could not get lock /var/lib/dpkg/lock-frontend`, `dpkg was interrupted`, `Unable to locate package`, unmet dependencies, apt/dpkg/dnf/rpm/pacman/apk/zypper, cron jobs not running, `%` escaping, systemd timers and `OnCalendar` |
| [networking-basics](./networking-basics.md) | Networking Basics: Interfaces, Routes, DNS, Ports, and Firewalls | `Temporary failure in name resolution`, `Could not resolve host`, `Connection refused`, `Connection timed out`, `Network is unreachable`, `ip`/`ss`/`resolvectl`/`dig`/`curl`/`nc`, nmcli/netplan, ufw/firewalld/nftables |

## Symptoms and keywords

### Permission, ownership, and file access

- Errors: `Permission denied`, `EACCES: permission denied, open '/path'`, `EPERM`, `Operation not permitted`, `bash: ./script.sh: Permission denied`, `bad interpreter: No such file or directory`, `cannot execute: required file not found`, `^M` in shebang
- Tools: `chmod`, `chown`, `chgrp`, `stat`, `namei -l`, `umask`, `umask -S`, `getfacl`, `setfacl`, `lsattr`, `chattr`, `getcap`, `setcap`, `aa-status`, `aa-complain`, `apparmor_parser`, `getenforce`, `ausearch`, `restorecon`, `dpkg -V`, `rpm -V`
- Concepts: octal modes 644/755/750/640/600/2775/1777, setuid, setgid, sticky bit, ACL mask, `#effective`, default ACL, directory `x` bit, path traversal, root squash, noexec, immutable file
- Chinese: 权限不足、拒绝访问、没有权限、修改权限、属主、所属组、用户组、ACL、umask、脚本无法执行、只读文件

### Processes, signals, jobs, ports, open files

- Errors: `Address already in use`, `bind: address already in use`, `EADDRINUSE`, `OSError: [Errno 98]`, `Too many open files`, `EMFILE`, `ENFILE`, `zombie`, `Killed` (see memory page), exit codes 137/143/130/139
- Tools: `ps`, `pgrep -af`, `pkill`, `kill`, `kill -l`, `jobs`, `bg`, `fg`, `disown`, `nohup`, `setsid`, `ss -ltnp`, `ss -lunp`, `ss -tan state established`, `lsof -nP -iTCP:PORT -sTCP:LISTEN`, `lsof -p`, `fuser -v PORT/tcp`, `ulimit -n`, `ulimit -Hn`, `prlimit`, `systemctl edit` with `LimitNOFILE=`, `/proc/<pid>/limits`, `/proc/<pid>/fd`
- Concepts: SIGTERM vs SIGKILL, SIGHUP, process group/PGID, `D` state, zombie reaping, TIME_WAIT, SO_REUSEADDR, SO_REUSEPORT, IPv4/IPv6 dual-stack `[::]`, systemd socket activation, Docker published ports
- Chinese: 端口被占用、端口冲突、进程杀不掉、强制结束、僵尸进程、打开文件数过多、句柄泄漏、后台运行、退出终端进程消失、进程组

### Disk, inodes, mounts, fstab

- Errors: `No space left on device`, `ENOSPC`, `Read-only file system`, `EROFS`, `EXT4-fs error`, `Remounting filesystem read-only`, `I/O error`, `target is busy`, `wrong fs type, bad option, bad superblock`, `cannot create temp file for here-document`, `ENOSPC: System limit for number of file watchers reached`
- Tools: `df -hT`, `df -i`, `du -xh --max-depth=1`, `du --inodes`, `findmnt`, `findmnt --verify`, `lsblk -f`, `blkid`, `mount -a`, `umount`, `lsof +L1`, `lsof +f -- /mnt`, `fuser -vm /mnt`, `journalctl --disk-usage`, `journalctl --rotate`, `journalctl --vacuum-size`, `logrotate -d`, `logrotate -f`, `tune2fs -l`, `tune2fs -m`, `smartctl -a`, `fsck`, `sysctl fs.inotify.max_user_watches`, `docker system df`, `snap list --all`
- Concepts: inode exhaustion, deleted-but-open file, reserved blocks, shadowed mount, tmpfs `/tmp`/`/run`/`/dev/shm`, `nofail`, `x-systemd.device-timeout`, `UUID=`, mount unit `mnt-data.mount`, emergency mode, online resize
- Chinese: 磁盘满了、空间不足、inode 耗尽、只读文件系统、挂载失败、卸载提示忙、fstab 写错、无法开机、日志占满磁盘、文件监视器上限、磁盘扩容

### Memory, CPU, load, swap, OOM

- Errors: `Killed`, `Out of memory: Killed process`, `Memory cgroup out of memory`, `oom-kill`, `systemd-oomd` killed, `OOMKilled`, exit code 137, `Cannot allocate memory`, `fork: Cannot allocate memory`, `java.lang.OutOfMemoryError`, `JavaScript heap out of memory`
- Tools: `free -h`, `vmstat 1`, `top`, `ps -eo ... --sort=-rss`, `cat /proc/pressure/memory`, `cat /proc/pressure/cpu`, `cat /proc/pressure/io`, `cat /proc/loadavg`, `uptime`, `nproc`, `systemd-cgtop`, `systemctl show -p MemoryMax,MemoryHigh,MemoryCurrent`, `cat /sys/fs/cgroup/.../memory.events`, `journalctl -k`, `journalctl -u systemd-oomd`, `oomctl`, `swapon --show`, `zramctl`, `iostat -x`, `pidstat`, `nice`, `renice`, `ionice`, `systemd-run --scope -p MemoryMax=`
- Concepts: `available` vs `free`, buff/cache, swap `si`/`so`, `vm.swappiness`, `vm.overcommit_memory`, PSI `some`/`full`, load average includes `D` state, iowait, CPU steal `%st`, cgroup v2, `MemoryHigh`/`MemoryMax`, `OOMScoreAdjust`, `oom_score_adj`, zram, JVM heap vs kernel OOM
- Chinese: 内存不足、内存溢出、被系统杀掉、OOM、负载高、CPU 占满、卡死、swap 占用高、虚拟内存、内存限制、容器被杀、CPU 被限流

### systemd, journald, logs

- Errors: `Job for X.service failed because the control process exited with error code`, `Unit X.service could not be found`, `Failed to start X.service`, `Start request repeated too quickly`, `start-limit-hit`, `status=1/FAILURE`, `status=203/EXEC`, `status=200/CHDIR`, `status=217/USER`, `status=226/NAMESPACE`, `code=killed, status=9/KILL`, `No journal files were found`
- Tools: `systemctl status/start/stop/restart/enable/disable/mask/unmask/reset-failed/daemon-reload/cat/edit/revert/show/kill`, `systemctl --failed`, `systemctl list-timers`, `systemd-analyze verify/blame/critical-chain/calendar`, `journalctl -u/-b/-b -1/-p err/-k/-g/-xeu/-n/-f/--since/--list-boots/--disk-usage/--vacuum-size/--rotate/--verify/--header`, `logrotate -d/-f`, `rsyslogd -N1`
- Files: `/etc/systemd/system`, `/run/systemd/system`, `/usr/lib/systemd/system`, `*.service.d/override.conf`, `/etc/systemd/journald.conf`, `/etc/systemd/journald.conf.d/`, `/var/log/journal`, `/run/log/journal`, `/var/log/syslog`, `/var/log/auth.log`, `/var/log/kern.log`, `/var/log/messages`, `/var/log/secure`, `/var/log/audit/audit.log`, `/etc/logrotate.d/`
- Chinese: 服务起不来、服务失败、服务重启、开机自启、查看日志、日志太大、清理日志、systemd 单元、drop-in、日志路径、重启服务

### Shell, PATH, environment, users, sudo

- Errors: `command not found` (exit 127), `bash: foo: command not found`, `zsh: command not found: foo`, `sudo: foo: command not found`, `bad interpreter`, `No such file or directory` for an existing binary, `sudo: A terminal is required to authenticate`, `sudo: interactive authentication is required`, `sudo: I'm sorry ... I'm afraid I can't do that`, `user is not in the sudoers file`, `Sorry, user ... may not run`, `This account is currently not available`
- Tools: `type -a`, `command -v`, `which`, `hash -r`, `export`, `env`, `bash -lc`, `bash -ic`, `zsh -lc`, `bash --noprofile --norc`, `zsh -f`, `id`, `groups`, `getent passwd`, `getent group`, `useradd`, `adduser`, `usermod -aG`, `gpasswd -d`, `passwd`, `chage`, `chsh`, `su -`, `runuser`, `sudo -l`, `sudo -l -U`, `sudo -i`, `sudo -u`, `sudo -v`, `sudo -k`, `sudo -n`, `sudo -S`, `sudo --preserve-env`, `sudo env "PATH=$PATH"`, `visudo -c -f`, `visudo -f /etc/sudoers.d/...`, `update-alternatives --config sudo`
- Files/concepts: `~/.bashrc`, `~/.profile`, `~/.bash_profile`, `~/.zshrc`, `~/.zshenv`, `~/.zprofile`, `/etc/profile`, `/etc/profile.d/`, `/etc/environment`, `~/.config/environment.d/`, `~/.pam_environment` (deprecated), `/etc/sudoers`, `/etc/sudoers.d/`, `secure_path`, `env_reset`, `%sudo`, `%wheel`, `NOPASSWD`, `sudo-rs`, `visudo-rs`, login vs interactive vs non-interactive shell, group membership requires re-login
- Chinese: 命令找不到、环境变量不生效、PATH 配置、sudo 权限、sudoers 配置、免密 sudo、用户组不生效、切换用户、无法登录、脚本解释器错误、登录后环境不对

### Packages, cron, timers

- Errors: `E: Could not get lock /var/lib/dpkg/lock-frontend`, `Unable to acquire the dpkg frontend lock`, `dpkg was interrupted, you must manually run 'sudo dpkg --configure -a'`, `E: Unable to locate package`, `The following packages have unmet dependencies`, `Sub-process /usr/bin/dpkg returned an error code (1)`, `NO_PUBKEY`, `404 Not Found` on apt update, `cron job not running`, `command not found` in cron script, invalid `OnCalendar`, timer not firing
- Package tools: `apt`, `apt-get`, `apt-cache policy`, `apt-cache search`, `apt-mark hold/showhold`, `apt-get -s`, `apt-get -o DPkg::Lock::Timeout=120`, `dpkg -l`, `dpkg -L`, `dpkg -S`, `dpkg -V`, `dpkg --audit`, `dpkg --configure -a`, `apt --fix-broken install`, `apt-get check`, `dnf`, `dnf provides`, `dnf history`, `rpm -qf`, `rpm -qa`, `rpm --rebuilddb`, `dnf rpmdb --rebuilddb`, `pacman -Syu`, `pacman -Qo`, `pacman -Qkk`, `pacman-key`, `apk add`, `apk fix`, `apk info -W`, `zypper`
- Scheduling tools: `crontab -e/-l/-u/-r`, `journalctl -u cron`, `journalctl -u crond`, `systemctl list-timers`, `systemd-analyze calendar`, `systemd-analyze timespan`, `flock`, `at`, `atq`, `atrm`, `anacron`
- Package files: `/var/lib/dpkg/status`, `/var/lib/dpkg/lock-frontend`, `/var/lib/apt/lists/lock`, `/var/cache/apt/archives`, `/etc/apt/sources.list.d/*.sources`, `/etc/apt/keyrings/`, `/var/log/dpkg.log`, `/var/log/apt/history.log`, `/var/log/apt/term.log`, `/var/log/unattended-upgrades/`
- Cron/timer files and concepts: `/var/spool/cron/crontabs/`, `/etc/crontab`, `/etc/cron.d/`, `/etc/cron.daily/`, `/etc/systemd/system/*.timer`, `OnCalendar`, `Persistent=true`, `RandomizedDelaySec`, `Type=oneshot`, `%` escaping, `MAILTO`, cron minimal PATH, `CRON_TZ`, `loginctl enable-linger`
- Chinese: 安装失败、依赖冲突、apt 锁、dpkg 损坏、无法定位软件包、定时任务不执行、crontab 不生效、定时器不触发、开机任务、包管理器、系统更新

### Networking basics

- Errors: `Temporary failure in name resolution`, `Could not resolve host`, `Name or service not known`, `No address associated with hostname`, `Connection refused`, `Connection timed out`, `Network is unreachable`, `No route to host`, `Connection reset by peer`, `curl: (6) Could not resolve host`, `curl: (7) Failed to connect`, `curl: (28) Operation timed out`, `curl: (52) Empty reply from server`, `curl: (56) Recv failure`, `curl: (60) SSL certificate problem`, `ping: connect: Network is unreachable`
- Interface, DNS, and port tools: `ip -br link`, `ip -br addr`, `ip route`, `ip route get`, `ip neigh`, `ip -6 route`, `ss -ltnp`, `ss -lunp`, `ss -tan state established`, `ss -s`, `lsof -i`, `curl -v`, `curl --resolve`, `curl --noproxy`, `curl -4`, `curl -6`, `nc -vz -w 5`, `nc -lvnp`, `ping -c 3`, `ping -M do -s 1472`, `mtr -rwc 5`, `traceroute`, `dig`, `dig +short`, `dig @server`, `resolvectl status`, `resolvectl query`, `resolvectl flush-caches`, `resolvectl dns`, `resolvectl revert`, `getent hosts`, `getent ahosts`
- Manager and firewall tools: `nmcli device status`, `nmcli connection show --active`, `nmcli connection modify`, `networkctl status`, `netplan try`, `netplan apply`, `ufw status verbose`, `ufw status numbered`, `ufw allow`, `ufw --dry-run enable`, `ufw delete`, `ufw reset`, `firewall-cmd --list-all`, `firewall-cmd --permanent --add-port`, `firewall-cmd --reload`, `nft list ruleset`, `iptables -L -n -v`, `ethtool`, `rfkill list`, `timedatectl`
- Files/concepts: `/etc/resolv.conf`, stub `127.0.0.53`, `/etc/hosts`, `/etc/nsswitch.conf`, `/etc/systemd/resolved.conf`, `/etc/systemd/resolved.conf.d/`, `/etc/netplan/*.yaml`, `/etc/NetworkManager/system-connections/`, loopback vs `0.0.0.0` vs `[::]`, TIME_WAIT, Docker published ports bypass ufw, cloud security group, proxy environment variables (`HTTP_PROXY`, `HTTPS_PROXY`, `NO_PROXY`), MTU/PMTU, split DNS
- Chinese: 无法上网、断网、DNS 解析失败、域名无法解析、连接被拒绝、连接超时、端口不通、防火墙拦截、网卡没 IP、没有默认路由、能 ping 通但访问不了、端口只监听本地

### High-frequency error quick map

| Error / symptom | First check | Page |
| --- | --- | --- |
| `Permission denied` | `id`, `namei -l /path`, `stat`, `getfacl`, `findmnt -T /path` | [files-permissions-acl](./files-permissions-acl.md) |
| `command not found` | `type -a foo`, `command -v foo`, `echo "$PATH"`; for sudo check `secure_path` | [shell-path-env-sudo](./shell-path-env-sudo.md) |
| `No space left on device` | `df -hT /path`, `df -i /path`, `sudo lsof +L1` | [disk-space-inodes-mounts](./disk-space-inodes-mounts.md) |
| `Too many open files` | `grep 'Max open files' /proc/<pid>/limits`, `ls /proc/<pid>/fd \| wc -l` | [processes-signals-ports](./processes-signals-ports.md) |
| `Killed` / exit 137 / OOM | `journalctl -k -b \| grep -i 'killed process'`, `journalctl -u systemd-oomd`, `free -h` | [memory-cpu-load-swap](./memory-cpu-load-swap.md) |
| `Address already in use` | `sudo ss -ltnp 'sport = :PORT'`, `sudo lsof -nP -iTCP:PORT -sTCP:LISTEN` | [processes-signals-ports](./processes-signals-ports.md) |
| `Read-only file system` | `findmnt -no OPTIONS -T /path`, `sudo journalctl -k -b \| grep -iE 'ext4\|remount'` | [disk-space-inodes-mounts](./disk-space-inodes-mounts.md) |
| `Unit X.service could not be found` / `Failed to start` | `systemctl cat X`, `journalctl -xeu X`, `systemd-analyze verify` | [systemd-services-journal](./systemd-services-journal.md) |
| `E: Could not get lock /var/lib/dpkg/lock-frontend` | `pgrep -af 'apt\|dpkg\|unattended'`; wait or use `DPkg::Lock::Timeout=120` | [packages-cron-timers](./packages-cron-timers.md) |
| `Temporary failure in name resolution` | `resolvectl status`, `getent hosts example.com`, `dig @1.1.1.1 example.com`, `ls -l /etc/resolv.conf` | [networking-basics](./networking-basics.md) |
| `Connection refused` vs `Connection timed out` | server `sudo ss -ltnp`, client `nc -vz -w 5 host port`, firewall rules | [networking-basics](./networking-basics.md) |
| `cron job not running` / timer not firing | `journalctl -u cron \| grep CRON`, `crontab -l`, `systemctl list-timers --all` | [packages-cron-timers](./packages-cron-timers.md) |
