# Android 真机功能验证清单

> 适用版本：`com.barezen.tnt` `1.261220.1`（versionCode `29936300`，minSdk 32 / targetSdk 36）
> 验证环境：一台开启 USB 调试的 Android 真机、一台运行桌面端的大屏设备、可访问的 Go 服务端。
> 记录方式：每项按“操作 → 预期 → adb 验证”执行，在最后的记录表里勾选并填写实际结果。

## 0. 准备与安装

### 0.1 构建调试包

```bash
cd /home/lin/All_projects/Javaproject/TNT
./gradlew :app:androidApp:assembleDebug
```

产物：`app/androidApp/build/outputs/apk/debug/app-debug.apk`。

### 0.2 连接手机并确认设备

```bash
adb devices -l
# 首次连接需要在手机上确认“允许 USB 调试”弹窗
adb shell getprop ro.build.version.release
```

预期：设备状态为 `device`，系统版本 ≥ Android 12（minSdk 32）。

### 0.3 安装与启动

```bash
adb install -r app/androidApp/build/outputs/apk/debug/app-debug.apk
adb shell am start -n com.barezen.tnt/.MainActivity
adb shell pm list packages | grep com.barezen.tnt
```

如需从全新状态开始（会清空登录态、已配对主机、本地队列和全部权限）：

```bash
adb shell pm clear com.barezen.tnt
adb shell am start -n com.barezen.tnt/.MainActivity
```

### 0.4 日志采集（建议单独开一个终端全程运行）

```bash
# 清空旧日志
adb logcat -c
# 按时间抓取本应用、崩溃、语音识别、FCM 相关日志
adb logcat -v time | grep -E "com\.barezen\.link|AndroidRuntime|SpeechRecognizer|VoiceTranscriber|FirebaseMessaging|OkHttp" | tee /tmp/tnt-android.log
```

只抓本应用进程的日志：

```bash
adb logcat -v time --pid=$(adb shell pidof -s com.barezen.tnt)
```

查看崩溃日志：

```bash
adb logcat -b crash -d
```

### 0.5 服务端连通性

```bash
curl -sS https://tnt.linanwanttodo.dpdns.org:8443/health
# 预期：{"ok":true,"service":"tnt-server",...}
```

手机浏览器也能打开上述地址（应用已开启 `usesCleartextTraffic`，当前默认指向 `https://tnt.linanwanttodo.dpdns.org:8443`，AHP WebSocket 为 `ws://158.101.5.132:8787/ws`）。

---

## 1. 登录 / 注册

**目的**：确认真实账号体系可用、登录态持久化。

### 操作步骤

1. 启动应用，出现在登录引导页；右上角环境切换按钮当前可切换 Production / Staging / Pre-production 标签。
2. 点击“创建账号”，输入测试邮箱与密码（≥ 6 位），点击“创建账号”。
3. 退出登录（设置 → 退出登录），再用同一账号走“登录”。
4. 故意输入错误密码，确认登录页出现红色错误提示。
5. 登录成功后杀掉进程重开，确认仍是已登录状态。

### 预期

- 注册/登录成功直接进入主页，不再展示登录页。
- 错误密码提示认证失败，且不进入主页。
- 冷启动后登录态与 `link_prefs` 中的 token 保持一致。

### adb 验证

```bash
# 重启进程验证登录态持久化
adb shell am force-stop com.barezen.tnt
adb shell am start -n com.barezen.tnt/.MainActivity

# 确认 SharedPreferences 存在（debug 包可用 run-as；不要打印或外传 token）
adb shell run-as com.barezen.tnt ls shared_prefs
# 预期看到 link_prefs.xml
```

日志里应能看到对 `/api/auth/login` 或 `/api/auth/register` 的请求，无 401/网络异常。

---

## 2. 通知权限与通知设置

**目的**：确认 Android 13+ 通知运行时权限、通知渠道与偏好开关行为正确。

### 操作步骤

1. 首次进入应用，记录是否主动弹出通知权限请求；若未弹出，进入 设置（Settings）→ 通知（`settings_notifications`）。
2. 在通知页中确认顶部提示“通知已关闭”，点击“开启通知”。
3. 系统弹出 `POST_NOTIFICATIONS` 授权框，选择“允许”。
4. 返回通知页，确认四项通知偏好开关均可见且可切换：
   - 需要批准（`approval_needed`）
   - 需要输入（`input_required`）
   - 智能体完成（`agent_finished`）
   - 智能体失败（`agent_failed`）
5. 到系统设置 → 应用 → TNT → 通知，确认应用内渠道与系统渠道一致。
6. 再次从系统设置中关闭通知总开关，回到应用通知页，确认出现“通知已关闭”的提示。

### 预期

- 授权后“通知已关闭”提示消失；重新关闭系统通知后提示重新出现。
- 系统通知列表中能看到 `Approvals`、`Input requested`、`Agent finished`、`Agent failed` 四个渠道，以及 `Push updates` 渠道（收到过推送或创建渠道后）。

### adb 验证

```bash
# 查看运行时权限是否已授予
adb shell dumpsys package com.barezen.tnt | grep -E "POST_NOTIFICATIONS|RECORD_AUDIO"

# 打开本应用的系统通知设置页
adb shell am start -a android.settings.APP_NOTIFICATION_SETTINGS \
  --es android.provider.extra.APP_PACKAGE com.barezen.tnt

# 撤销 / 重新授予通知权限，复测授权流程
adb shell pm revoke com.barezen.tnt android.permission.POST_NOTIFICATIONS
adb shell pm grant com.barezen.tnt android.permission.POST_NOTIFICATIONS

# 查看已注册的通知渠道
adb shell dumpsys notification --noredact | grep -E "approval_needed|input_required|agent_finished|agent_failed|push_updates"
```

---

## 3. 通知接收与点击跳转

**目的**：验证本地通知弹出、偏好开关生效、点击后直达对应会话。

### 操作步骤

1. 保持通知权限已授予，四项偏好全部打开。
2. 让智能体产生一次“需要批准”或“需要输入”的事件（新建任务并触发审批/输入请求），把应用切到后台。
3. 观察系统通知栏出现对应通知，标题/正文正确。
4. 点击通知，确认回到应用并打开对应会话。
5. 回到通知设置关掉某一类（例如“智能体完成”），重复触发该类型事件，确认不再弹出通知。
6. 如需验证通知深链本身，可直接用命令模拟点击：

```bash
# 把 <sessionId> 换成真实会话 ID
adb shell am start -n com.barezen.tnt/.MainActivity --es sessionId "<sessionId>"
```

### 预期

- 弹出通知的渠道、标题、正文与事件类型匹配。
- 点击通知后直接进入对应聊天，而不是停留在主页。
- 关闭某类偏好后该类通知不再出现，其他类型不受影响。

### adb 验证

```bash
# 查看当前显示中的通知（抓取 TNT 相关条目）
adb shell dumpsys notification --noredact | grep -i -A6 "barezen"
```

### FCM 推送说明

- 代码中已声明 `LinkMessagingService` 与 `push_updates` 渠道，但仓库未打包 `google-services.json`，**未配置 Firebase 时不会获得 FCM 令牌**，`PushRegistrar` 会静默降级。
- 真机推送验证前需先把 `google-services.json` 放到 `app/androidApp/` 并重新构建；随后登录应自动调用 `POST /api/devices/register` 登记设备。
- 若只想验证当前包：以本地通知 + 深链为准，并在日志中确认没有未捕获异常。

---

## 4. 语音录制与录音权限

**目的**：确认首次录音权限申请、实时转写、失败提示与草稿回填。

### 操作步骤

1. 进入任意会话聊天页，点击输入栏的麦克风“Record voice message”（或首页/项目页的语音按钮）。
2. 首次点击应弹出 `RECORD_AUDIO` 系统权限框。
   - 选择“允许”：进入录音态（VoiceBar 出现、停止/丢弃按钮可用），对着手机说话，输入框草稿实时出现转写文字。
   - 选择“拒绝”：弹出“Couldn't Record Audio”提示框，点击 OK 后草稿保持原样。
3. 允许后说一句话，点击停止，确认最终转写文本写回输入框；随后正常发送消息。
4. 取消录音（Discard recording），确认恢复录音前的草稿。
5. 若设备未安装语音识别服务，应看到明确错误提示而不是静默失败。

### 预期

- 权限弹窗只在未授权时出现一次；授权后再次录音不再申请。
- 录音期间实时显示部分结果，停止后 4 秒内落到最终文本。
- 拒绝权限不会崩溃，草稿不被破坏。

### adb 验证

```bash
# 重置录音权限，复测首次申请
adb shell pm revoke com.barezen.tnt android.permission.RECORD_AUDIO

# 查看语音识别相关日志
adb logcat -v time | grep -E "SpeechRecognizer|VoiceTranscriber|RECORD_AUDIO"
```

注意：语音输入基于系统 `SpeechRecognizer`，需要设备有可用的语音识别服务（如 Google 语音服务）；无麦克风或识别服务时无法验证转写结果。

---

## 5. 附件选择与上传

**目的**：确认系统选择器拉起、大小/MIME 校验、附件芯片展示与发送时上传。

### 操作步骤

1. 在聊天输入栏点击“+”（添加附件），弹出图片来源面板，选择“Photos / Files / Camera”。
2. 选择一张相册图片，返回后输入栏上方出现附件芯片（文件名/缩略图）。
3. 再次添加一个普通文件（例如 `.txt` 或 `.pdf`），确认两个附件都显示。
4. 点击附件芯片上的删除按钮，确认只移除对应附件。
5. 发送一条带附件的消息，确认消息气泡显示附件，且服务端收到 `sendMessage` 的 attachments 数据。
6. 打开系统选择器后直接返回（不选文件），确认加载状态复位、草稿不变。
7. 校验限制：准备超限文件后选择，确认被拒绝并出现提示：
   - 图片最大 4 MiB
   - 其他文件最大 5 MiB
   - 空文件被拒绝
   - 非白名单图片 MIME 被拒绝

准备超限文件的 adb 命令：

```bash
# 生成一个 6 MB 的测试文件并推到手机的 Download 目录
dd if=/dev/zero of=/tmp/big-test.bin bs=1M count=6
adb push /tmp/big-test.bin /sdcard/Download/big-test.bin
# 再在 Files 选择器里选择 big-test.bin，应提示超出大小上限
```

### 预期

- 附件以内容 URI 读取，展示名称与所选文件一致。
- 超限/空文件/非法图片会在选中后立即提示，不会加入待发送列表。
- 发送时附件随消息编码（Base64）上传；服务端日志与桌面端能看到附件名称。

### adb 验证

```bash
# 查看选择器与附件读取相关异常
adb logcat -v time | grep -E "ActivityNotFound|SecurityException|Attachment"
```

若同时运行桌面端，可切到对应会话确认附件已到达；服务端侧检查对应 `chat` 请求日志中的 attachments 字段。

---

## 6. 扫码配对（桌面端二维码）

**目的**：验证从手机发起配对、与桌面端二维码/配对码比对、电脑端批准、配对持久化。

> 现状说明：手机端配对弹层显示的是取景框动画与配对码（`ij_link_pairing_description`：确认设备显示相同的配对码，并在电脑上批准），当前代码没有相机扫码解析依赖。实际配对链路为：手机向 `/link-pair/v0/pairing` 申请 5 分钟有效的配对码 → 桌面端二维码/配对码与之比对 → 在电脑上批准 → 手机轮询到 `paired` 后完成绑定。

### 操作步骤

1. 在手机主页点击顶部主机入口（未配对时显示“添加主机”），或在 设置 → 管理主机 → 添加主机。
2. 弹出“配对码”弹层：先显示加载态，随后出现取景框、大号配对码、复制按钮、倒计时与进度条。
3. 在电脑上打开桌面端，展示配对二维码/配对码；核对手机上的配对码与电脑端展示的配对码一致。
4. 在电脑端点击批准（等价于 `POST /link-pair/v0/pairing/claim`）。
5. 手机端在 5 分钟内轮询到结果，弹层切换为“配对成功 · 此手机已与 <主机名> 配对”，点击完成。
6. 逐个验证异常分支：
   - 不批准等到倒计时归零 → 显示“配对码已过期”，可点击重试。
   - 电脑端拒绝 → 显示“配对被拒绝”。
   - 中途关闭弹层 → 取消轮询，不残留配对状态。
7. 回到 管理主机：确认新主机在列表中；点击“忘记”或“重置配对”验证解绑。

### 预期

- 配对前必须两端配对码一致；5 分钟过期后不可完成。
- 配对成功后主机列表持久化，杀掉进程重开仍在。
- 忘记主机/重置配对后主机列表按预期清空。

### adb 验证

```bash
# 确认已配对主机已持久化
adb shell run-as com.barezen.tnt grep paired_hosts shared_prefs/link_prefs.xml

# 从服务端侧辅助确认配对状态（<code> 换为手机显示的配对码）
curl -sS "https://tnt.linanwanttodo.dpdns.org:8443/link-pair/v0/pairing?code=<code>"
curl -sS https://tnt.linanwanttodo.dpdns.org:8443/link-pair/v0/machines
```

---

## 7. E2EE 开关 / 端到端加密

**目的**：验证 E2EE 握手自检与当前手机端的实际能力边界。

> 现状说明：手机端 **没有** E2EE 开关（Settings 中无对应项）；`protocol/E2eeChannel.kt` 实现了与 Go `internal/e2ee` 一致的 Noise XX 握手与自检，但尚未接入 AHP WebSocket 传输（见 `docs/reverse-checklist.md` 第二节）。可操作的 E2EE 开关/按钮位于桌面与 Web 端：设置 → 集成 → E2EE 握手（`/api/e2ee/handshake`）。

### 操作步骤

1. **桌面/Web 端**：打开 设置 → 集成 → “E2EE 握手”，点击测试；预期显示“成功 · Noise · N 条消息 · N 字节”。
2. 直接在服务端/桌面宿主验证自测接口：

```bash
curl -sS https://tnt.linanwanttodo.dpdns.org:8443/api/e2ee/handshake
# 若桌面宿主在 8788 端口：
curl -sS http://127.0.0.1:8788/api/e2ee/handshake
# 预期返回 protocol=Noise_XX_25519_ChaChaPoly_SHA256、echo 与 handshake 统计
```

3. **手机端**：打开 设置，确认当前没有“E2EE / 端到端加密”开关；在 设置 → 通知/集成区域也不应出现可误导用户的加密开关。
4. 运行 Android 侧 E2EE 自检单测，确认协议层实现仍通过：

```bash
./gradlew :app:androidApp:testDebugUnitTest
```

5. 记录结论：E2EE 开关项在手机端为“不适用（暂无 UI 开关）”，待 `E2eeChannel` 接入 AHP 传输并增加设置项后再验收。

### 预期

- 桌面/Web 端 E2EE 握手成功且协议名为 `Noise_XX_25519_ChaChaPoly_SHA256`。
- 手机端不出现虚假的 E2EE 开启状态；文档明确记录“未接入传输”的现状。

---

## 8. 离线队列与自动补发

**目的**：验证断网后消息入队、本地持久化、网络恢复后由 WorkManager 自动补发。

### 操作步骤

1. 登录并建立一个能收到回复的会话，确认当前在线可正常收发消息。
2. 开启飞行模式（或关闭 Wi-Fi + 移动数据），让应用检测到连接断开。
3. 在聊天输入栏输入一条消息并发送。
4. 预期：消息进入会话的待发送队列，出现提示“Message queued — will send when reconnected”，输入框清空；本地快照写入 `queued`/`queuedMessages`。
5. 杀掉并重开应用（仍保持离线），确认待发送消息仍在队列中（本地快照恢复）。
6. 关闭飞行模式，等待网络恢复；WorkManager 的 `QueueFlushWorker`（唯一任务名 `link-queue-flush`，网络恢复约束）在后台通过 AHP 补发队列消息。
7. 重新打开应用，确认待发送队列被清空，消息已出现在会话中并收到回复。
8. 追加验证：飞行模式下连续排队多条消息，恢复网络后确认按队列顺序逐条发送；若补发过程中再次断网，确认 Worker 按退避策略重试且不重复发送已成功的消息。

### adb 验证

```bash
# 切换飞行模式
adb shell cmd connectivity airplane-mode enable
adb shell cmd connectivity airplane-mode disable

# 查看本地快照中是否保留了待发送队列（debug 包）
adb shell run-as com.barezen.tnt grep -o "queued" shared_prefs/link_prefs.xml | head

# 查看 WorkManager 任务是否已登记/执行
adb shell dumpsys jobscheduler | grep -i -A8 "com.barezen.tnt"

# 抓取补发相关日志
adb logcat -v time | grep -E "QueueFlushWorker|WorkManager|AhpLive|sendMessage"
```

### 预期

- 离线发送不丢失，提示文案明确告知已入队。
- 本地重启后队列仍在。
- 网络恢复后消息只补发一次，队列清空，无重复消息。

---

## 9. 验收记录表

| 编号 | 检查项 | 结果（通过/失败/不适用） | 备注（机型、系统版本、现象、日志片段） |
| --- | --- | --- | --- |
| 1 | 构建、安装、启动 | | |
| 2 | 注册 / 登录 / 错误密码 / 登录态持久化 | | |
| 3 | 通知权限申请与四类通知偏好开关 | | |
| 4 | 通知渠道、通知弹出、点击跳转会话 | | |
| 5 | FCM 推送（有 `google-services.json` 时） | | 未配置时记“不适用” |
| 6 | 语音权限首次申请、实时转写、拒绝分支 | | |
| 7 | 附件选择（图片/文件）、删除、超限/空文件校验 | | |
| 8 | 附件随消息上传，桌面端/服务端可见 | | |
| 9 | 配对码生成、与桌面二维码比对、电脑端批准 | | |
| 10 | 配对过期/拒绝/取消分支 | | |
| 11 | 已配对主机持久化与忘记/重置 | | |
| 12 | E2EE 握手（桌面/Web 端，手机端当前无开关） | | |
| 13 | 离线发送入队、重启保留、恢复网络自动补发 | | |

**最终结论**：____ 通过 / ____ 失败 / ____ 不适用。
**验证人**：____　**日期**：____　**APK**：`app-debug.apk`（`1.261220.1`）　**日志文件**：`/tmp/tnt-android.log`
