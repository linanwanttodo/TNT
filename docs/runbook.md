# TNT 运维手册

如何构建、运行、测试和部署 Android 应用与 Go 服务端。组件与协议视图见 `docs/architecture.md`；TLS 与 Cloudflare 配置见 `docs/https-deployment.md`；端到端加密细节见 `docs/e2ee.md`。

## 前置条件

| 工具 | 版本 / 说明 |
| --- | --- |
| Go | 1.26+（`go.mod` 要求 `go 1.26.0`） |
| JDK | 17，用于 Android Gradle 构建 |
| Android SDK | `local.properties` 中的 `sdk.dir`，`compileSdk 36` |
| Node | 24 + npm，用于 `go/webapp`（服务端落地页 + React 应用） |
| Docker | 可选，用于 `deploy/docker-compose.yml` |

所有 Gradle 命令在仓库根目录运行；Go 命令在 `go/` 下运行。Gradle 构建仅包含 `:app:androidApp`、`:app:shared` 与 `:core`。

## 代码约定

每个手写源码文件都带中文注释：Go、Kotlin、React TS/TSX/CSS、Shell 脚本与 Makefile 以中文文件头注释说明用途，非显然的函数、代码块或 CSS 区块补一行简洁中文注释。标识符、API 字段与协议/日志键保持英文。界面文案位于 `go/webapp/src/i18n/en.ts` 与 Android 的 `res/values/strings.xml`（Android 默认中文）。

## 构建并运行服务端

```bash
cd go
go build -o tnt-server ./cmd/server
./tnt-server -addr 127.0.0.1:8787
# 或
go run ./cmd/server -addr 127.0.0.1:8787
```

参数：只有 `-addr`（默认 `127.0.0.1:8787`）。

运行完整测试套件（Go 服务端、ACP、自动化、E2EE、hub、VCS）：

```bash
cd go && go test ./...
```

Docker（在 8787 端口提供明文 HTTP）：

```bash
docker compose -f deploy/docker-compose.yml up -d --build
```

存储后端：除非设置 `BAREZEN_DATABASE_URL`，否则使用 `BAREZEN_DATA_DIR`（默认 `data/`）下的 SQLite；设置后切换到 PostgreSQL 后端并在启动时自动执行迁移。`deploy/docker-compose.yml` 内置本地 PostgreSQL 服务：

```bash
docker compose -f deploy/docker-compose.yml up -d postgres
export BAREZEN_DATABASE_URL='postgres://barezen:barezen@127.0.0.1:5432/barezen?sslmode=disable'
cd go && BAREZEN_DATABASE_URL="$BAREZEN_DATABASE_URL" go test ./internal/store/...
```

附件存储：默认写入数据目录下的本地文件系统；配置 `BAREZEN_S3_ENDPOINT`、`BAREZEN_S3_BUCKET`、`BAREZEN_S3_KEY`、`BAREZEN_S3_SECRET`（可选 `BAREZEN_S3_REGION`，默认 `us-east-1`）后，附件改存 S3 兼容对象存储（path-style HTTP + Signature V4 签名，可直接对接 AWS S3、MinIO、OSS 等）；四项必填项任一缺失时记录告警并回退本地存储。多实例部署时所有实例须使用同一对象存储与同一组凭据。

重新构建服务端在 `/` 与 `/app/` 提供的 Web 资源：

```bash
cd go/webapp && npm ci && npm run build   # 写入 go/webapp/dist
```

### 快速冒烟测试

```bash
curl -sS http://127.0.0.1:8787/health
# {"ok":true,"service":"tnt-server","version":"0.1.0"}

curl -sS -X POST http://127.0.0.1:8787/api/auth/register \
  -H 'Content-Type: application/json' \
  -d '{"email":"me@example.com","password":"secret1","name":"Me"}'
```

可选的真实 ACP 智能体：设置 `BAREZEN_ACP_CMD` 为智能体命令（服务端通过 `sh -c` 在 `BAREZEN_WORKSPACE_DIR` 中拉起）。未设置时使用内置模拟智能体。`BAREZEN_ACP_AUTO_APPROVE=1` 自动批准 ACP 工具权限。

### 优雅关闭

服务端监听 `SIGTERM` 与 `SIGINT`：收到信号后拒绝新的 WebSocket 升级并停止 HTTP 监听，最多等待 25 秒让进行中的回合自然结束（超时则取消活跃回合并等待 2 秒收敛），随后关闭剩余客户端连接、Hub 与存储，输出 `graceful shutdown complete` 汇总日志后退出。`deploy/tnt-server.service` 使用 `KillSignal=SIGTERM` 与 `TimeoutStopSec=30`（大于服务自身 25 秒排空上限）。部署脚本与滚动重启无需额外处理，等待服务端自行排空即可；本地调试时 `Ctrl+C` 走同一流程。

### E2EE 强制加密

- 服务端：设置环境变量 `BAREZEN_REQUIRE_ENCRYPTION=1` 后，Hub 的 `/ws` 拒绝明文连接（必须完成 Noise XX 握手，帧以 Base64 封装），优先级高于 `e2ee.json` 的持久化开关；`POST /api/e2ee/settings`（`{"requireEncryption": true}`）可修改持久化开关，写入 `<数据目录>/e2ee.json`。
- 开启后仍可正常握手：`/api/e2ee/handshake` 可用于验证链路；客户端连接需使用支持 Noise XX 的传输层。完整的握手帧与密钥存储说明见 `docs/e2ee.md`。

## 桌面端（已移除）

Go 桌面宿主与 `go/webapp-react` 前端已删除，宿主侧的编辑器集成改由独立的 VS Code 插件承担（通过 ACP 连接服务端）。服务端接口不变，插件可继续使用 `/api/e2ee/settings`、`/api/agents`、`/api/usage` 等端点。

## Makefile 目标

所有目标在仓库根目录运行（`make <target>`）；可覆盖 `DIST_DIR`（默认 `dist/`）、`GO`、`GOFMT` 与 `GOFUMPT`。

| 目标 | 作用 |
| --- | --- |
| `fmt` | 格式化全部 Go 源码（`gofumpt`，不可用时回退 `gofmt`） |
| `fmt-check` | 若有 Go 文件未格式化则失败 |
| `build-server` | 构建 Go 服务端二进制到 `DIST_DIR/tnt-server` |
| `test-go` | 在 `go/` 下执行 `fmt-check` + `go vet ./...` + `go test ./...` |
| `test-android` | 执行 `./gradlew :app:androidApp:testDebugUnitTest` |
| `smoke` | 针对临时服务端运行 `scripts/smoke.sh` 端到端冒烟测试 |
| `all` | `fmt-check build-server test-go smoke` |

## 构建 Android 应用

```bash
./gradlew :app:androidApp:assembleDebug
adb install -r app/androidApp/build/outputs/apk/debug/app-debug.apk
```

其他常用任务：`./gradlew :app:androidApp:compileDebugKotlin` 用于快速类型检查，`./gradlew :core:build` 构建共享核心逻辑（目前为占位模块）。

应用内置的默认地址指向部署服务端：

- REST 基础地址：`https://tnt.linanwanttodo.dpdns.org:8443`（`AuthClient`、`PairingClient`）
- AHP WebSocket：`ws://158.101.5.132:8787/ws`（`LinkStore.DEFAULT_SERVER_URL`）

要指向其他主机，修改 `app/androidApp/src/main/java/com/barezen/link/protocol/AuthClient.kt`、`PairingClient.kt` 与 `store/LinkStore.kt` 中的常量。

## 部署服务端到 158.101.5.132

当前部署的服务端在 `https://tnt.linanwanttodo.dpdns.org:8443/health` 提供明文 HTTP。在本地构建静态 Linux 二进制，复制、安装并重启 systemd 单元：

```bash
cd go
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "-s -w" \
  -o /tmp/tnt-server ./cmd/server

scp /tmp/tnt-server <user>@158.101.5.132:/tmp/tnt-server
ssh <user>@158.101.5.132 '
  sudo install -m 755 /tmp/tnt-server /opt/tnt/tnt-server
  sudo systemctl restart tnt
  sleep 1
  curl -sSf http://127.0.0.1:8787/health
'
```

当落地页或服务端 React 应用（`go/webapp`）有变更时，同时复制服务端 Web 资源：

```bash
rsync -a --delete go/webapp/dist/ <user>@158.101.5.132:/tmp/webapp-dist/
ssh <user>@158.101.5.132 '
  sudo rsync -a --delete /tmp/webapp-dist/ /opt/tnt/webapp/dist/
  sudo systemctl restart tnt
'
```

服务端在主机上的目录布局（与 `docs/https-deployment.md` 一致）：

| 路径 | 用途 |
| --- | --- |
| `/opt/tnt/tnt-server` | 服务端二进制 |
| `/opt/tnt/webapp/dist/` | 落地页 + `/app/` 资源 |
| `/var/lib/tnt/data/` | `BAREZEN_DATA_DIR`（`users.json`、`sessions.json`、`pairing.json`、遥测、`e2ee.json`、`attachments/`） |
| `/etc/tnt/tnt.env` | root 所有的环境变量文件（`BAREZEN_ADMIN_TOKEN`、可选 `BAREZEN_REQUIRE_ENCRYPTION`、`BAREZEN_S3_*`） |
| `/etc/systemd/system/tnt.service` | systemd 单元（见 `docs/https-deployment.md`，`KillSignal=SIGTERM`、`TimeoutStopSec=30`） |

如果主机走 `docs/https-deployment.md` 中的 TLS/Cloudflare 方案，在证书环境变量处停下并改为绑定 `0.0.0.0:443`；那里的单元文件已包含 `CAP_NET_BIND_SERVICE` 能力。

部署后从外部验证：

```bash
curl -sS https://tnt.linanwanttodo.dpdns.org:8443/health
curl -sS https://tnt.linanwanttodo.dpdns.org:8443/api/version
```

日志：`ssh <user>@158.101.5.132 'sudo journalctl -u tnt -n 100 --no-pager'`。

## 测试账号

部署的服务端上存在一个测试账号（也列在 `docs/telemetry-and-admin.md` 中）：

- 邮箱：`test@barezen.link`
- 密码：`BareZen-Test-2026`

```bash
TOKEN=$(curl -sS -X POST https://tnt.linanwanttodo.dpdns.org:8443/api/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"email":"test@barezen.link","password":"BareZen-Test-2026"}' |
  python3 -c 'import sys,json; print(json.load(sys.stdin)["token"])')

curl -sS https://tnt.linanwanttodo.dpdns.org:8443/api/me    -H "Authorization: Bearer $TOKEN"
curl -sS https://tnt.linanwanttodo.dpdns.org:8443/api/usage -H "Authorization: Bearer $TOKEN"
```

在全新的数据目录上可能需要用 `POST /api/auth/register` 重新创建测试账号。

## 管理员令牌与控制台

管理控制台位于 `/admin`（`https://tnt.linanwanttodo.dpdns.org:8443/admin`）。管理 API 请求使用 `Authorization: Bearer <BAREZEN_ADMIN_TOKEN>`。

- 环境变量未设置时默认：`admin-test-token`（仅开发用）。
- 生产环境：在服务端的 `/etc/tnt/tnt.env` 中设置 `BAREZEN_ADMIN_TOKEN` 并重启单元。

```bash
ADMIN_TOKEN='admin-test-token'   # 或 BAREZEN_ADMIN_TOKEN 的值

# 控制台登录接口
curl -sS -X POST http://127.0.0.1:8787/api/admin/login \
  -H 'Content-Type: application/json' \
  -d "{\"token\":\"$ADMIN_TOKEN\"}"

# 用户、遥测汇总、版本、推送设备
curl -sS http://127.0.0.1:8787/api/admin/users \
  -H "Authorization: Bearer $ADMIN_TOKEN"
curl -sS http://127.0.0.1:8787/api/admin/telemetry/summary \
  -H "Authorization: Bearer $ADMIN_TOKEN"
curl -sS http://127.0.0.1:8787/api/admin/version \
  -H "Authorization: Bearer $ADMIN_TOKEN"
curl -sS http://127.0.0.1:8787/api/admin/push/devices \
  -H "Authorization: Bearer $ADMIN_TOKEN"
```

遥测开关：`POST /api/admin/telemetry/toggle` 携带 `{"enabled": false}` 关闭遥测摄入（在数据目录写入 `telemetry-off`）；`{"enabled": true}` 删除该文件。

## 常用环境变量

### 服务端

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| `BAREZEN_DATA_DIR` | `data`（相对 cwd） | 持久化 JSON/JSONL、`e2ee.json`、附件与工作区 |
| `BAREZEN_WORKSPACE_DIR` | `<数据目录>/workspace` | AHP 资源根目录与 ACP 智能体 cwd |
| `BAREZEN_REQUIRE_AUTH` | 未设置 | 生产环境设为 `1` 以拒绝匿名 `/ws` |
| `BAREZEN_REQUIRE_ENCRYPTION` | 未设置 | 设为真值时强制 `/ws` 使用 Noise XX 加密，拒绝明文连接 |
| `BAREZEN_ADMIN_TOKEN` | `admin-test-token` | 管理控制台/API 的 Bearer 令牌 |
| `BAREZEN_TLS_CERT` / `BAREZEN_TLS_KEY` | 未设置 | 两者都设置时启用 HTTPS/WSS |
| `BAREZEN_S3_ENDPOINT` / `BAREZEN_S3_BUCKET` / `BAREZEN_S3_KEY` / `BAREZEN_S3_SECRET` | 未设置 | S3 兼容附件存储（Signature V4）；未完整配置时回退本地文件系统 |
| `BAREZEN_S3_REGION` | `us-east-1` | S3 签名区域 |
| `BAREZEN_ACP_CMD` | 未设置 | ACP 智能体命令；未设置时运行模拟智能体 |
| `BAREZEN_ACP_AUTO_APPROVE` | 关闭 | 自动批准 ACP 工具权限 |
| `BAREZEN_REVIEW_PRS` / `BAREZEN_PRS` | 未设置 | `/api/review/prs` 的 JSON PR 列表 |

## 故障排查

- **重启后所有用户被登出**：访问令牌仅保存在内存；客户端需重新登录。账号本身持久化在 `users.json`。
- **`/ws` 返回 401**：令牌无效/过期，或 `BAREZEN_REQUIRE_AUTH=1` 时未携带令牌。先调用 `/api/auth/login` 或 `/api/auth/refresh`，再通过 `?token=` 或 `Authorization: Bearer` 传入。
- **`/ws` 连接被以 encryption required 拒绝**：已开启强制加密（`BAREZEN_REQUIRE_ENCRYPTION` 或主机 `requireEncryption` 设置），客户端必须完成 Noise XX 握手后再发送 AHP 帧；或关闭该开关。可用 `GET /api/e2ee/handshake` 验证加密链路。
- **遥测返回 `{"ok":false,"disabled":true}`**：数据目录存在 `telemetry-off`；在管理控制台重新开启或删除该标记。
- **ACP 回合失败**：确认 `BAREZEN_ACP_CMD` 在服务端环境中可执行且 `BAREZEN_WORKSPACE_DIR` 存在；智能体日志见 `journalctl -u tnt`。
- **附件上传/下载异常**：检查 `BAREZEN_DATA_DIR/attachments` 权限；若已配置 `BAREZEN_S3_*`，确认 endpoint、bucket 与凭据正确且网络可达（多实例需共享同一 bucket）。
- **服务停止很慢**：服务端会在 `TimeoutStopSec` 内等待进行中的回合完成；若需更快退出可降低超时或先停止/取消活跃回合（取消后服务端会立即排空）。
- **Android 无法连接服务端**：确认手机能打开 `https://tnt.linanwanttodo.dpdns.org:8443/health`；清单中设置了 `android:usesCleartextTraffic="true"`。


## 线上 HTTPS 部署（2026-12-28）

- 域名 `tnt.linanwanttodo.dpdns.org`（A 记录 → 158.101.5.132，仅 DNS 不经 Cloudflare 代理）。
- nginx 反代 `http://127.0.0.1:8787`（WebSocket 已带 Upgrade 头），80 端口 301 跳 HTTPS。
- 服务器 443 被 x-ui 占用，因此 nginx HTTPS 监听 **8443**；证书由 certbot 签发在
  `/etc/letsencrypt/live/tnt.linanwanttodo.dpdns.org/`，续期由 certbot 定时任务负责。
- 最终访问地址：`https://tnt.linanwanttodo.dpdns.org:8443`（手机端 `DEFAULT_SERVER_URL`
  为 `wss://tnt.linanwanttodo.dpdns.org:8443/ws`）。
- 服务端已启用 `BAREZEN_REQUIRE_AUTH=1` 与随机 `BAREZEN_ADMIN_TOKEN`（存于服务器
  `/opt/tnt/admin-token.txt`）。
