# 端到端加密（E2EE）与强制加密

本文档说明 TNT 服务端 `/ws`（AHP WebSocket）上的 Noise XX 端到端加密：
握手帧格式、Base64 传输封装、主机密钥存储方式，以及如何通过配置强制拒绝明文连接。

协议实现位于 `go/internal/e2ee`，服务端接入位于 `go/internal/hub/e2ee.go`，
桌面端 Noise 传输与“强制加密”设置见 `go/cmd/desktop/e2ee.go`。

## 1. 协议与握手流程

- 协议名：`Noise_XX_25519_ChaChaPoly_SHA256`
- 密码套件：X25519 + ChaCha20-Poly1305 + SHA-256
- Noise XX 消息模式（`->` 发起方/客户端，`<-` 响应方/主机）：

```text
-> e                     32 字节临时公钥
<- e, ee, s, es          32 字节临时公钥 + 48 字节加密静态公钥（32 字节公钥 + 16 字节认证标签）
-> s, se                 48 字节加密静态公钥（32 字节公钥 + 16 字节认证标签）
```

主机在第二条消息中返回自己的静态公钥（加密传输），客户端完成握手后通过
`RemoteStatic()` 得到主机公钥，并与配对接口返回的 `hostPublicKey` / `e2ee.hostPublicKey`
比对，从而校验主机身份。

### 1.1 握手帧在 WebSocket 上的格式

WebSocket 的每一帧都是**文本帧**，内容为一条握手消息的 **标准 Base64**（`StdEncoding`）编码，
不带 URL 安全字符，也不带额外换行。服务端解码时同时兼容无 `=` 填充的 `RawStdEncoding`。

`internal/e2ee` 内部期望的握手帧带有 2 字节大端长度前缀（消息长度 1..4096 字节）；
WebSocket 适配层（`wsHandshakeStream`）负责在两者之间转换：

| 方向 | 握手消息 | 原始字节数 | WebSocket 文本帧（Base64 后） |
| --- | --- | --- | --- |
| 客户端 → 主机 | `e` | 32 | 44 个字符 |
| 主机 → 客户端 | `e, ee, s, es` | 96 | 128 个字符 |
| 客户端 → 主机 | `s, se` | 48 | 64 个字符 |

也就是说，线上每条握手帧只包含消息本体（不含 2 字节长度头），长度由 WebSocket 消息边界和
Base64 解码后的字节数确定。

### 1.2 首帧识别与握手超时

`Hub.acceptWS` 会先预读第一条 WebSocket 帧：

- 若该帧是合法 Base64 且解码后恰好为 32 字节，则视为 Noise XX 第一条握手消息 `e`，
  主机使用自己的静态密钥作为响应方执行 `e2ee.Respond`。
- 否则按明文 AHP JSON 帧处理；若此时开启了强制加密则直接拒绝。

握手阶段读取超时为 10 秒（`e2eeHandshakeTimeout`），超时或格式错误会关闭连接。
握手成功后，同一连接上的所有后续帧都进入加密传输模式。

## 2. 加密传输与 Base64 封装

握手完成后双方各自派生两个方向的 ChaCha20-Poly1305 密钥与独立 nonce 计数器
（发起方发送用 `k1`、接收用 `k2`；响应方相反）：

- 每条 AHP 明文 JSON 使用当前发送 nonce 加密，得到一个密文（明文 + 16 字节认证标签）；
- 密文整体做标准 Base64 编码，作为一条 **WebSocket 文本帧** 发送；
- 每条 WebSocket 帧对应一个独立消息，**没有** 2 字节或 4 字节长度前缀，帧边界即消息边界；
- nonce 为 12 字节：前 4 字节为 0，后 8 字节为小端编码的 64 位计数器，从 0 开始；
- 传输层使用空关联数据（AAD 为空）；认证失败时服务端关闭连接并记录日志。

注意：`internal/e2ee` 的 `Conn.WriteMessage` / `ReadMessage` 使用 4 字节大端长度前缀，
那是用于 `/api/e2ee/handshake` 演示及内存管道的帧格式；WebSocket 适配层直接调用
`Encrypt` / `Decrypt`，不会在 Base64 载荷里再嵌套长度头。

## 3. 主机密钥与设置存储

Hub 的 E2EE 状态保存在数据目录下的 `e2ee.json`（默认 `data/e2ee.json`，
可通过 `BAREZEN_DATA_DIR` 修改）：

```json
{
  "privateKey": "<32 字节 X25519 私钥的标准 Base64>",
  "requireEncryption": false
}
```

- `privateKey`：主机 Noise 静态私钥（32 字节标量）的标准 Base64；公钥由私钥派生，
  不单独落盘，供配对接口与 `E2EEInfo.hostPublicKey` 返回。
- `privateKey` 也可用于与配对服务共享同一主机身份（`Hub.SetHostKey`）。
- `requireEncryption`：每台机器持久化的“强制加密”设置，新机器默认 `false`。
- 文件权限为 `0600`，写入时先写 `e2ee.json.tmp` 再原子重命名覆盖。
- 启动时若文件缺失、私钥损坏或长度不是 32 字节，会记录日志并生成新的主机密钥。
- 该序列化/反序列化逻辑见 `go/internal/hub/e2ee.go` 的 `loadE2EEState` 与 `saveE2EELocked`。

## 4. 强制拒绝明文连接

服务端通过以下两种方式决定是否拒绝明文 WebSocket 连接，任一开启即生效：

1. **每台机器的持久化设置**：`Hub.SetRequireEncryption(true)`，写入 `e2ee.json`；
   桌面端通过设置接口修改（`go/cmd/desktop/e2ee.go`）。
2. **部署环境变量 `BAREZEN_REQUIRE_ENCRYPTION`**：
   - 为空、`0`、`false`、`no`、`off`（不区分大小写，忽略首尾空白）时不启用；
   - 其他任意值（例如 `1`、`true`、`yes`、`on`）都启用强制加密。
   - 环境变量优先级高于持久化设置，不会被 `SetRequireEncryption(false)` 关闭，
     也不会写入 `e2ee.json`；移除环境变量后恢复为持久化设置。
   - 解析逻辑见 `requireEncryptionFromEnv`（`go/internal/hub/e2ee.go`）。

强制加密生效时：

- 首帧不是 32 字节 Noise 握手消息的明文连接会被直接拒绝；
- 服务端记录 `ws: 拒绝连接: e2ee: encryption required`，并以 WebSocket 关闭码
  `1008`（Policy Violation，原因 `e2ee required`）关闭连接；
- 正确的 Noise XX 握手与 Base64 密文帧不受影响，仍可正常建连与收发。

`Hub.RequireEncryption()` 与 `Hub.E2EEStatus()` 均返回“持久化开关 OR 环境变量”的生效值。

> 说明：E2EE 保护的是客户端与主机之间的 AHP 载荷，主机本身仍能看到解密后的内容；
> 生产部署仍建议同时启用 TLS（`BAREZEN_TLS_CERT` / `BAREZEN_TLS_KEY`，
> 见 `docs/https-deployment.md`）与 `BAREZEN_REQUIRE_AUTH`。

## 5. 测试

集成测试位于 `go/internal/hub/e2ee_test.go`，覆盖：

- Noise XX 握手、主机公钥校验与连续加密帧收发；
- 主机密钥与强制加密设置的持久化（含 `e2ee.json` 的 `0600` 权限）；
- 强制加密拒绝明文连接、但允许加密握手与 ping；
- `BAREZEN_REQUIRE_ENCRYPTION` 的真值解析、拒绝明文、不可被运行时关闭且不写入 `e2ee.json`；
- `e2ee.json` 中私钥的 Base64/32 字节格式与公钥重建一致性。

运行方式：

```bash
cd go
go test ./internal/hub -run 'E2EE|RequireEncryption' -count=1
go test ./internal/e2ee ./internal/hub -count=1
```
