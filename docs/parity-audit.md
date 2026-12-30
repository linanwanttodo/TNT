# TNT mobile — parity audit against decompiled Air Mobile

Reference: jadx dump `cloud.jetbrains.air.mobile` **1.261220.1** (`/home/lin/桌面/air/phone-jadx/sources`) plus notes in
`/home/lin/桌面/air/notes` (`ui-map.txt`, `spec-*.md`, `logic-protocol.md`). Obfuscated R8 class names are kept for the
decompiled UI (`n6a`, `yw1`, `gga`, …) where the notes use them.

Target: `app/androidApp/src/main/java/com/barezen/link` (Kotlin/Compose, Go backend under `go/`).

Status legend: **implemented** (real code path, matches behaviour), **partial** (present but simplified / subset of states),
**missing** (no code), **intentionally different** (deliberate product/platform divergence: branding, single Go backend,
email/password auth instead of OAuth PKCE, Review/Data tabs instead of JetBrains Factory Inbox, no JetBrains cloud SDKs).

## 1. Screens, routes and UI components

| Decompiled source | Behaviour summary | Our file | Status | Gaps |
| --- | --- | --- | --- | --- |
| `MainActivity.java` | Launcher activity; Compose host; consumes `SESSION_ID` / `ijair:` intent extras and deep links | `MainActivity.kt`, `App.kt` | partial | Launcher only; no `SESSION_ID` notification/deep-link handling. |
| `AppLinkTrampolineActivity.java` | HTTPS `airm.labs.jb.gg/mobile_redir` trampoline into MainActivity | — | intentionally different | No public Air redirect domain; manifest only registers `com.barezen.tnt://oauth2redirect`. |
| `dj6`, `hb3.b/c/d` | Login welcome, subtitle, environment selector (non-prod), legal footer, Chrome-unavailable copy | `SettingsScreen.kt` `OnboardingScreen` | implemented | Email/password login/register instead of OAuth PKCE; legal links point at self-hosted terms/privacy. |
| `ad3.**`, `fv6.Q`, `jaa.a` | Home top bar (avatar, Cloud/Remote segmented switch, connection status chip+menu), offline banner, repo strip | `HomeScreen.kt` `HomeTopBar` | partial | Tabs are Review / Remote / Data; no connection-status chip/menu, repo strip or offline banner; Cloud tab shows demo reviews. |
| `ld3`, `cz9`, `qd3`, `kz9` | Cloud session/task list, filter row, task rows with status icon, diff stats, cost/time | `HomeScreen.kt` `cloudGroups`/`RemoteHome`, `Items.kt` `TaskRow`, `SearchScreen.kt` | partial | Task row and filters implemented, but Cloud home is replaced by demo Review list; sessions appear under Remote and Search. |
| `ld3.h` | Customize Session List sheet: filter, show, statuses, visible, group by (Date/Status/Unread/Project/None) | `Sheets.kt` `ListOptionsSheet` | implemented | All five group modes now present; options are in-memory only (not persisted). |
| `rc5.d`, `qc2`, `ka3`, `hc2`, `db3` | Remote tab IDE tree, discovered hosts, setup instructions, offline/expired states | `HomeScreen.kt` `RemoteHome`/`HostSelector`/`SetupStep` | partial | Host selector, paired/discovered cards, setup steps present; no IDE project tree, unregistered/offline-ide states. |
| `vb3.d`, `nq0`, `qc2` | Pairing code sheet with countdown and timed-out/rejected/try-again states | `Sheets.kt` `PairingSheet`, `LinkStore.kt` `startPairing` | partial | Code + countdown + scanner present; rejected/timeout surface as alert/snackbar with hardcoded copy instead of in-sheet states. |
| `hc5`, `fga`, `nq0`, `fy1` | Manage hosts, forget host, reset trusted devices, loading/format errors | `SettingsScreen.kt` `ManageHostsScreen` | implemented | Forget/reset confirmations present; no loading-error or newer-format states; hosts stored in SharedPreferences. |
| `ug9` | Settings: account, appearance, notifications, follow-up, collapse work, line numbers, soft wrap, feedback toggle, support links, internal section, app version | `SettingsScreen.kt` `SettingsScreen` | partial | Missing Support section (feedback/contact/privacy/terms) and Internal section. |
| `o9a`, `ug9.j` | Appearance System/Light/Dark picker applied immediately | `SettingsScreen.kt`, `ui/theme/Theme.kt` | implemented | — |
| `w75`, `ne7` | Notifications screen with OS-permission banner and four toggle rows | `SettingsScreen.kt` `NotificationSettingsScreen`, `NotifyManager.kt` | implemented | — |
| `yw1`, `mj1`, `nt4`, `uc2` | Chat/task composer: collapsible card, send/stop/queue button, attachments, voice, model chip | `ChatScreen.kt` `ChatComposer`, `ComposerParts.kt` | partial | Composer with attachments/voice/model/queue present; no queue/send-now long-press option menu; slash-command panel is an addition. |
| `yz4`, `fe`, `nt4` | Attachment validation: image MIME allowlist, 4 MiB cap, empty-file rejection, base64 budget | `protocol/AttachmentUploader.kt` | implemented | Image allowlist/4 MiB/empty checks added this pass; non-image cap 5 MiB; total base64 budget not enforced. |
| `n6a.d` | User bubble with long-press menu: Copy, Select Text, select-text mode | `ChatScreen.kt` `ChatTurn` | implemented | Copy + Select Text added this pass; no inline image gallery in user bubble. |
| `n6a.b/c` | Reasoning/thought row: collapsed Thinking/Thought header with expand | `ChatScreen.kt` `ReasoningRow` | implemented | — |
| `k7a` | Tool summary rows and tool detail view (copy invocation/arguments, exit code, output) | `ChatScreen.kt` `ToolCallRow`, `Sheets.kt` `ToolDetailSheet`, `ToolPresentation.kt` | implemented | — |
| `pga` | Turn work group: Work finished/Working header, collapse-when-finished setting, Show work | `ChatScreen.kt` `TurnWorkGroup` | implemented | Collapse setting + Show work + Working state added this pass; no duration label. |
| `nn7` | Plan card with per-step checkbox states | `ChatScreen.kt` `PlanCard` | implemented | — |
| `gga` | Turn changes card (file rows +added/-deleted, Show changes) | `ChatScreen.kt` `TurnChangesCard` | implemented | No 'Since last turn' subtitle/counting animation. |
| `wy7`, `tb3`, `ab3` | Approvals and input (elicitation) cards: questions, typed answers, validation, skip/send again, multi-step | `ChatScreen.kt` `PendingInputCard`, `ChatInputQuestions` | partial | Tool confirmation + single-select/text questions work; no multi-select, required/min/max validation, skip, multi-step, send-again. |
| `k7a.i/b/c/d/f` | Tool detail: invocation, args, exit code, output tail, empty/truncated notes | `Sheets.kt` `ToolDetailSheet` | implemented | — |
| `hm2.e/f`, `fv6.N`, `g95`, `id5`, `xy7` | Queue sheet: paused state, pause/clear actions, reorder, send now, edit/delete, hold row, confirm dialogs | `Sheets.kt` `QueueSheet`, `QueueMessageActionsSheet`, `LinkStore.kt` queue API | implemented | Full sheet + actions + confirmations present; queue persisted in snapshot but no offline resend worker. |
| `db3`, `fv6`, `b59`, `a59` | Session overview sheet: Outline/Changes/Commits tabs, empty states, prompt/step tree | `Sheets.kt` `TaskDetailsSheet` | partial | Tabs + empty states + plan list + diffs + commits present; Outline is plan entries rather than prompt/step collapse tree. |
| `b80`, `kc5`, `vl8`, `il3`, `oc3`, `c55` | Task details: overview, Outcome (PR/changed lines/branch), Technical details, meta, copyable rows | `Sheets.kt` `TaskDetailsSheet` | partial | Outcome section (PR status, changed lines) + copy session ID added this pass; no owner/sharing rows or embedded input card; result branch uses working dir. |
| `p96`, `fb3.i`, `fy1`, `ha2`, `xy7` | Task long-press menu: rename, mark read/unread, archive, share, delete; rename/delete dialogs | `Sheets.kt` `TaskMenuSheet`/`LinkDialogHost`, `LinkStore.kt` | partial | Rename, unread, archive, delete implemented; share action not functional. |
| `oc3.e/f/g/h`, `p95`, `pz4`, `k85` | Projects page, open-project page, project picker sheet, project composer and chips | `ProjectScreen.kt`, `Sheets.kt` `ProjectsSheet`, `HomeScreen.kt` | implemented | Projects sheet has no >15-item search; project task/files/commits tabs are a local addition. |
| `m0a`, `gp8` | Search hint and session/project list search | `SearchScreen.kt`, `HomeScreen.kt` `InlineSearchBar` | implemented | Client-side filtering only (no server search endpoint). |
| `fb3.g/c` | Browser-unavailable dialog (Chrome missing) with Cancel / Get Chrome | `Sheets.kt` `LinkDialogHost` (`BrowserUnavailable`) | implemented | — |
| `qo3`, `fdb`, `mc3`, `h31` | PR/commit/diff detail views, patch tree, commit range, CI checks | `Sheets.kt` `ReviewDetailSheet`, `TaskDetailsSheet`, `Fundamentals.kt` `LinkDiffView`, `DemoData.kt` | partial | Review tab + PR detail use static DemoData; no live VCS/PR client; no commit-range view. |
| `mb1`, `fdb`, `ar2` | Automations list, details, runs, triggers, outputs | — | missing | Go server exposes `/api/automations`; no mobile client/route/screen (strings exist). |
| `jr3`, `at3`, `ju2`, `p50`, `sr3`, `bl3`, `a50` | Factory Inbox: filters, item list/gallery, evidence diff/artifacts/discussion, answer/approve actions | `HomeScreen.kt` `ReviewHome` (partial substitute) | intentionally different | Replaced by Review tab; inbox model/routes/actions not ported. |
| `hu8`, `mc3`, `jf3` | Send feedback form, attachments/logs, legal consent, retry states | — | missing | Strings present; no feedback screen or upload client. |
| `contact_support` strings (`q50` area) | Contact support dialog with prefilled device info and browser hand-off | — | missing | No contact support entry. |
| `pc2`, `i50` | Organization picker and AI credit limits admin screens | — | intentionally not implemented | 非真实产品功能（反编译残留），不实现。 |
| `i50`, `uc2`, `fv6` | Task sharing / shared session footer and unavailable states | — | missing | `Session.shared` flag exists; no share UI or API. |
| `p96`, `oc0`, `mc3` | Cloud file viewer, image viewer, image markup editor | — | missing | No file/image viewer or markup editor. |
| `v93`, `ar2`, `ab3` | Kitchen sink, progress ring lab, frame-rate overlay (internal tools) | — | intentionally different | Internal QA screens not ported. |
| `screens/connectors/auth/*` | Connector OAuth activity + return callback (`repo-connections://callback`) | — | intentionally not implemented | 非真实产品功能（反编译残留），不实现。 |
| `pages/session/connection/*` | Session connection screen: attach, reconnect, stuck/swapped states, send-unavailable | `protocol/AhpLive.kt`, `store/LinkStore.kt` (`liveConnected`) | partial | Live WS connection + reconnect loop with `reconnect` replay; no connecting/reconnecting pill or stuck/swapped states. |
| `screens/session/ijair/a.java` | Image read from host with size/read errors | `protocol/AttachmentUploader.kt` | partial | Local content-URI read only; no host image fetch. |

## 2. Services, activities and non-UI components

| Decompiled source | Behaviour summary | Our file | Status | Gaps |
| --- | --- | --- | --- | --- |
| `AirMobileApplication.java` | Application bootstrap: Koin modules, logging, crash scope, WorkManager init | `App.kt`, `MainActivity.kt` | partial | No Application subclass/DI container; store created in the composable. |
| `activity/AirFcmService.java` | Firebase messaging service: push wakeups -> notifications | `NotifyManager.kt` | partial | Local notification channels (approval, input, finished, failed) now fire from live AHP events with permission and per-kind preference checks; no FCM receive/registration. |
| `activity/BackgroundWorkService.java` | Foreground data-sync service while tasks/pairing run | — | missing | No foreground service or ongoing-task notification. |
| `activity/VoiceRecordingService.java` | Foreground microphone service for voice capture | `protocol/VoiceTranscriber.kt`, `VoiceBar.kt` | partial | SpeechRecognizer-based live transcription; no foreground audio recording/upload. |
| `clients/automations/a.java` | Automations backend + gateway HTTP clients (automations, runs, inbox, artifacts) | — | missing | Server has /api/automations; mobile client absent. |
| `components/terminal/GhosttyVt.java` | Ghostty terminal VT emulator (native lib `airterminal`) | — | missing | No terminal screen/emulator. |
| `logging/RedactedThrowable.java` | Throwable wrapper redacting secrets in log output | — | missing | No log redaction utility. |
| `messagequeue/OutgoingMessageWorker.java` | WorkManager CoroutineWorker retrying queued outgoing messages with backoff | `store/LinkStore.kt`, `store/LocalPersistence.kt` | partial | Queue is persisted and editable; no WorkManager worker, backoff, or offline dispatch. |
| `pages/session/connection/a.java`, `b.java`, `c.java` | Session connection controller and leg lifecycle | `protocol/AhpLive.kt`, `store/LinkStore.kt` | partial | Single WS client with reconnect; no multi-leg session controller. |
| `screens/connectors/auth/ConnectorAuthActivity.java` | Connector auth web flow launcher | — | intentionally not implemented | 非真实产品功能（反编译残留），不实现。 |
| `screens/connectors/auth/ConnectorReturnActivity.java` | Handles `repo-connections` OAuth callback URI | — | intentionally not implemented | 非真实产品功能（反编译残留），不实现。 |
| `screens/session/ijair/a.java` | Reads image attachments from host resource store | `protocol/AttachmentUploader.kt` | partial | Local picks only. |
| `services/ijair/a.java` | Session control actions (rename/archive/reopen/read-mark/draft/echo/connect-request) with typed timeouts | `protocol/AhpLive.kt`, `protocol/Clients.kt`, `store/LinkStore.kt` | partial | send/stop/confirm/completeInput/configure/rename/archive/resourceRead implemented over AHP; no timeout/outcome taxonomy. |
| `services/ijair/IjAirComparisonResources*.java` | Comparison resource grants and limits | — | missing | No comparison resource layer. |
| `store/ijair/tree/a.java`, `b.java`, `c.java` | Per-session draft store (IjAirDrafts) with restore markers | `store/LinkStore.kt`, `store/LocalPersistence.kt` | partial | Drafts persisted in one SharedPreferences snapshot; no per-session files or unconfirmed-origin markers. |
| `store/messagequeue/a.java` | Persistent outgoing message queue replay/validation (replay timeout) | `store/LinkStore.kt`, `store/LocalPersistence.kt` | partial | Snapshot queue survives restart and is editable/reorderable; no replay/ack worker. |
| `store/remote/RemoteFetchFailure.java` | Remote fetch failure wrapper | `store/LinkStore.kt` `refreshRemoteSessions`/`refreshHosts` | partial | Failures swallowed by `runCatching { }.getOrNull()`. |
| `R.java` | Generated resources incl. 200+ icon drawables, agent logos, strings | `app/androidApp/src/main/res/**` | implemented | Icon set + strings copied/renamed to `ij_link_*`. |

## 3. Exception and failure classes (complete inventory)

Every exception/failure class under `cloud.jetbrains.air.mobile` (plus the `air.utils` and JetBrains SDK helpers referenced by it).

| Decompiled source | Behaviour summary | Our file | Status | Gaps |
| --- | --- | --- | --- | --- |
| `../../sdk/http/runtime/client/infrastructure/JcpClientDetailsException.java` | `JcpClientDetailsException` extends `JcpClientException` | — | intentionally different | JetBrains JCP SDK exception; our HTTP layer uses OkHttp. |
| `../../sdk/http/runtime/client/infrastructure/JcpClientException.java` | `JcpClientException` extends `RuntimeException` | — | intentionally different | JetBrains JCP SDK exception; our HTTP layer uses OkHttp. |
| `../utils/cache/CacheReadTooLarge.java` | `CacheReadTooLarge` extends `Exception` — Cache read exceeds limit | — | missing | No cache reader; prefs snapshot only. |
| `../utils/files/BoundedFileReadException.java` | `BoundedFileReadException` extends `Exception` | protocol/AttachmentUploader.kt | implemented | readCapped bounds attachment reads. |
| `../utils/noise/NoiseProtocolException.java` | `NoiseProtocolException` extends `IllegalArgumentException` | protocol/E2eeChannel.kt (E2eeException) | implemented | Noise XX handshake/transport and self-test implemented; not yet wired to the AHP socket. |
| `../utils/storage/codec/UndecodableDataException.java` | `UndecodableDataException` extends `RuntimeException` — stored bytes do not decode | store/LocalPersistence.kt | partial | Corrupt snapshot silently treated as miss. |
| `../utils/vcs/VcsProviderConnectionRequiredException.java` | `VcsProviderConnectionRequiredException` extends `RuntimeException` —  connection required | — | missing | No VCS provider connection. |
| `app/di/AppSessionContext$Unavailable.java` | `AppSessionContext$Unavailable` extends `Exception` | — | intentionally different | No Koin/session-context DI; state lives in LinkStore. |
| `auth/service/AuthenticationException.java` | `AuthenticationException` extends `Exception` | protocol/AuthClient.kt (AuthException) | partial | One generic AuthException; no login vs refresh vs register categorization. |
| `auth/service/PermanentAuthFailure.java` | `PermanentAuthFailure` extends `RuntimeException` | protocol/AuthClient.kt | partial | Permanent vs transient auth failure not distinguished. |
| `clients/acp/AcpConnectionClosedException.java` | `AcpConnectionClosedException` extends `TransportFailureException` — ACP connection closed | protocol/Clients.kt (JsonRpcPeer) | partial | Peer failAll exists; no typed ACP closed exception. |
| `clients/acp/AcpJsonRpcException.java` | `AcpJsonRpcException` extends `RuntimeException` — ACP JSON-RPC  | protocol/Clients.kt (RpcRemoteException) | partial | Code/data carried; no ACP-specific subtype. |
| `clients/acp/AcpMessageTooLargeException.java` | `AcpMessageTooLargeException` extends `IllegalArgumentException` | protocol/Clients.kt | missing | No 4 MiB ACP prompt/frame limit enforced. |
| `clients/acp/AcpRequestNotSentException.java` | `AcpRequestNotSentException` extends `RuntimeException` | protocol/Clients.kt | partial | Not-sent state not typed. |
| `clients/acp/PromptFilesUnavailableException.java` | `PromptFilesUnavailableException` extends `AcpJsonRpcException` | protocol/Clients.kt | partial | -32600 prompt-files message not mapped to a typed failure. |
| `clients/agentspawner/AgentSpawnerEmptyTaskException.java` | `AgentSpawnerEmptyTaskException` extends `RuntimeException` — agent-spawner createTask returned task  | store/LinkStore.kt createTask | partial | No agent-spawner client; local/demo session fallback. |
| `clients/agentspawner/AgentSpawnerHttpException.java` | `AgentSpawnerHttpException` extends `RuntimeException` — agent-spawner  | store/LinkStore.kt | partial | HTTP errors collapsed to runCatching/null. |
| `clients/agentspawner/TaskAttachmentUploadException.java` | `TaskAttachmentUploadException` extends `RuntimeException` — Task image upload failed | protocol/AttachmentUploader.kt (AttachmentException) | partial | Upload failure not separated from read/encode failure. |
| `clients/agentspawner/TaskDeletionChangedException.java` | `TaskDeletionChangedException` extends `IllegalStateException` | store/LinkStore.kt deleteSession | partial | Delete is local/REST; no changed-task conflict check. |
| `clients/ahp/AhpBoundedResponseUnavailableException.java` | `AhpBoundedResponseUnavailableException` extends `Exception` | protocol/AhpLive.kt | partial | No bounded-response cache. |
| `clients/ahp/AhpCapabilityOffException.java` | `AhpCapabilityOffException` extends `IllegalStateException` — This IDE does not support this:  | protocol/AhpLive.kt | missing | Capability negotiation not checked. |
| `clients/ahp/AhpChannelActionsUndecodableException.java` | `AhpChannelActionsUndecodableException` extends `RuntimeException` | protocol/AhpLive.kt | partial | Events decoded defensively with runCatching. |
| `clients/ahp/AhpChannelUndecodableException.java` | `AhpChannelUndecodableException` extends `RuntimeException` —  arrived in a form this app cannot read:  | protocol/AhpLive.kt | partial | Malformed frames ignored rather than typed. |
| `clients/ahp/AhpChannelUnservableException.java` | `AhpChannelUnservableException` extends `RuntimeException` | protocol/AhpLive.kt | missing | No channel-unservable handling. |
| `clients/ahp/AhpConnectionClosedException.java` | `AhpConnectionClosedException` extends `TransportFailureException` — AHP connection closed | protocol/AhpLive.kt connectionState | implemented | Socket close flips liveConnected. |
| `clients/ahp/AhpGrantTimeoutException.java` | `AhpGrantTimeoutException` extends `TransportFailureException` — The connection service did not answer within  | protocol/PairingClient.kt | partial | Connect-request grant has no timeout/failure taxonomy. |
| `clients/ahp/AhpProjectCatalogueMissingException.java` | `AhpProjectCatalogueMissingException` extends `AhpProjectCatalogueProtocolException` | protocol/AhpLive.kt | partial | Projects come from DemoData/remote sessions. |
| `clients/ahp/AhpProjectCatalogueProtocolException.java` | `AhpProjectCatalogueProtocolException` extends `IllegalArgumentException` | protocol/AhpLive.kt | partial | No project catalogue protocol decode. |
| `clients/ahp/AhpPromptTooLargeException.java` | `AhpPromptTooLargeException` extends `IllegalArgumentException` | store/LinkStore.kt sendChatMessage | missing | No prompt size validation. |
| `clients/ahp/AhpProtocolVersionRefusedException.java` | `AhpProtocolVersionRefusedException` extends `RuntimeException` — This app and this host share no protocol version:  | protocol/AhpLive.kt initialize | partial | Version sent as 1.0.0; refusal not surfaced. |
| `clients/ahp/AhpRequestNotSentException.java` | `AhpRequestNotSentException` extends `RuntimeException` — AHP  | protocol/Clients.kt | partial | Not-sent case not typed. |
| `clients/ahp/AhpRequestTimeoutException.java` | `AhpRequestTimeoutException` extends `TransportFailureException` | protocol/Clients.kt JsonRpcPeer.request | partial | Timeout collapses to null. |
| `clients/ahp/AhpResponseTooLargeException.java` | `AhpResponseTooLargeException` extends `Exception` | protocol/AhpLive.kt | missing | No 131072-byte frame guard. |
| `clients/ahp/AhpRpcException.java` | `AhpRpcException` extends `RuntimeException` — AHP JSON-RPC  | protocol/Clients.kt (RpcRemoteException) | implemented | JSON-RPC error code/message/data captured. |
| `clients/ahp/AhpSocketOpenTimeoutException.java` | `AhpSocketOpenTimeoutException` extends `TransportFailureException` | protocol/AhpLive.kt connect | partial | Open timeout left to OkHttp defaults. |
| `clients/aimanagement/AiCreditLimitNotUpdatedException.java` | `AiCreditLimitNotUpdatedException` extends `IllegalStateException` | — | intentionally not implemented | 非真实产品功能（反编译残留），不实现。 |
| `clients/aimanagement/AiManagementHttpException.java` | `AiManagementHttpException` extends `IllegalStateException` | — | intentionally not implemented | 非真实产品功能（反编译残留），不实现。 |
| `clients/airpair/AirPairException.java` | `AirPairException` extends `RuntimeException` — This version of the app no longer works with the service. Update the app to continue. | protocol/PairingClient.kt (PairingException) | implemented | REST failures throw PairingException with body text. |
| `clients/airpair/AirPairSocketAuthException.java` | `AirPairSocketAuthException` extends `RuntimeException` | — | missing | No host-events WebSocket auth. |
| `clients/airpair/AirPairSocketEvictedException.java` | `AirPairSocketEvictedException` extends `RuntimeException` | — | missing | No host-events WebSocket eviction handling. |
| `clients/airpair/AirPairUnreadableBodyException.java` | `AirPairUnreadableBodyException` extends `RuntimeException` | protocol/PairingClient.kt | partial | Unreadable JSON surfaces as generic failure. |
| `clients/airpair/UngrantableProtocolException.java` | `UngrantableProtocolException` extends `RuntimeException` — This host was granted  | protocol/PairingClient.kt | partial | Grant protocol not validated. |
| `clients/automations/AutomationsHttpException.java` | `AutomationsHttpException` extends `IllegalStateException` —  -> HTTP  | — | missing | Server /api/automations exists; no mobile client. |
| `clients/automations/FactoryArtifactDownloadTimedOut.java` | `FactoryArtifactDownloadTimedOut` extends `TransportFailureException` — Factory artifact download timed out | — | missing | No automations/artifact client. |
| `clients/common/NetworkUnavailableException.java` | `NetworkUnavailableException` extends `RuntimeException` — Network unavailable | protocol/PairingClient.kt, protocol/AuthClient.kt | partial | Network errors collapsed to runCatching failure. |
| `clients/common/NotAuthenticatedException.java` | `NotAuthenticatedException` extends `RuntimeException` — No access token available for  | protocol/AuthClient.kt | partial | Missing bearer token not typed; no token refresh. |
| `clients/common/ResponseBodyLimitException.java` | `ResponseBodyLimitException` extends `Exception` — HTTP response exceeds limit | — | missing | No response body size cap. |
| `clients/common/TokenWaitTimeoutException.java` | `TokenWaitTimeoutException` extends `TransportFailureException` | — | missing | No token-wait/refresh flow. |
| `clients/common/TransientHttpStatusException.java` | `TransientHttpStatusException` extends `TransportFailureException` —  failed: HTTP  | protocol/PairingClient.kt | partial | No retry classification for 5xx/429. |
| `clients/common/TransportFailureException.java` | `TransportFailureException` extends `RuntimeException` | protocol/PairingClient.kt (PairingException) | partial | One generic failure type. |
| `clients/e2ee/E2eeException.java` | `E2eeException` extends `RuntimeException` | protocol/E2eeChannel.kt (E2eeException) | implemented | Noise XX handshake, transport frames and self-test. |
| `clients/e2ee/E2eeHandshakeException.java` | `E2eeHandshakeException` extends `E2eeException` | protocol/E2eeChannel.kt (E2eeException) | implemented | Handshake failures surface as E2eeException. |
| `clients/e2ee/E2eeTransportException.java` | `E2eeTransportException` extends `E2eeException` | protocol/E2eeChannel.kt (E2eeException) | partial | Transport encryption/decryption implemented; not attached to the live AHP transport yet. |
| `clients/feedback/FeedbackRefusedException.java` | `FeedbackRefusedException` extends `RuntimeException` | — | missing | No feedback screen/upload client. |
| `clients/feedback/FormsFeedbackRateLimitedException.java` | `FormsFeedbackRateLimitedException` extends `FormsFeedbackRefusedException` | — | missing | No forms feedback client. |
| `clients/feedback/FormsFeedbackRefusedException.java` | `FormsFeedbackRefusedException` extends `RuntimeException` | — | missing | No forms feedback client. |
| `clients/feedback/UploadRefusedException.java` | `UploadRefusedException` extends `RuntimeException` | — | missing | No feedback upload client. |
| `clients/quota/NoAiAccessException.java` | `NoAiAccessException` extends `RuntimeException` | — | missing | No quota/usage API integration (Data tab is mock). |
| `clients/tube/TubeInflateException.java` | `TubeInflateException` extends `Exception` | — | missing | No tube/artifact inflate. |
| `clients/vcs/VcsCallException.java` | `VcsCallException` extends `IllegalStateException` | — | missing | No VCS/PR backend client (Review tab is DemoData). |
| `clients/vcs/VcsComparisonLfsUnavailable.java` | `VcsComparisonLfsUnavailable` extends `Exception` | — | missing | No VCS comparison client. |
| `clients/vcs/VcsComparisonReadException.java` | `VcsComparisonReadException` extends `Exception` | — | missing | No VCS comparison client. |
| `logging/RedactedThrowable.java` | `RedactedThrowable` extends `Throwable` | — | missing | No throwable redaction/scrubbing helper. |
| `pages/session/connection/AttachTimeoutException.java` | `AttachTimeoutException` extends `TransportFailureException` | protocol/AhpLive.kt, store/LinkStore.kt | partial | No attach timeout state. |
| `pages/session/connection/ConnectivityLostException.java` | `ConnectivityLostException` extends `TransportFailureException` | protocol/AhpLive.kt | partial | Connection state flag only. |
| `pages/session/connection/SessionSwappedException.java` | `SessionSwappedException` extends `TransportFailureException` | — | missing | No session-swap detection. |
| `pages/session/connection/StuckSessionException.java` | `StuckSessionException` extends `TransportFailureException` | — | missing | No stuck-session detection. |
| `pages/session/ijair/IjAirChatGoneException.java` | `IjAirChatGoneException` extends `RuntimeException` | store/LinkStore.kt | partial | Missing chat handled by null/empty UI. |
| `pages/session/ijair/IjAirNoChatException.java` | `IjAirNoChatException` extends `RuntimeException` | store/LinkStore.kt | partial | No typed no-chat failure. |
| `pages/session/ijair/IjAirProjectClosedException.java` | `IjAirProjectClosedException` extends `RuntimeException` — The session's project is no longer open in the IDE. | store/LinkStore.kt | partial | No typed project-closed state. |
| `pages/session/ijair/IjAirSessionGoneException.java` | `IjAirSessionGoneException` extends `RuntimeException` — This session is no longer on the computer. It was deleted, or its project was closed. | store/LinkStore.kt | partial | Session not found shows empty state only. |
| `pages/session/ijair/SessionNotConnectedException.java` | `SessionNotConnectedException` extends `IllegalStateException` — Session is not connected | store/LinkStore.kt | partial | Falls back to local demo flow when offline. |
| `screens/session/connection/SendUnavailableException.java` | `SendUnavailableException` extends `IllegalStateException` | ui/screens/ChatScreen.kt | partial | Composer disables send while running/empty; no typed failure. |
| `screens/session/ijair/IjAirImageNotRead.java` | `IjAirImageNotRead` extends `Exception` | protocol/AttachmentUploader.kt | partial | Image read failures become AttachmentException. |
| `screens/tasks/run/TaskAttachmentEncodingException.java` | `TaskAttachmentEncodingException` extends `IllegalArgumentException` | protocol/AttachmentUploader.kt | implemented | Base64 encode failures surface as AttachmentException. |
| `screens/tasks/run/TaskAttachmentReadException.java` | `TaskAttachmentReadException` extends `IllegalStateException` — Task attachment read failed | protocol/AttachmentUploader.kt | implemented | Open/read failures surface with message. |
| `services/AiPlatformAuthUnavailableException.java` | `AiPlatformAuthUnavailableException` extends `Exception` — The AI platform auth of the workspace is unavailable | — | missing | No AI platform auth flow. |
| `services/OrgCreditsTimeoutException.java` | `OrgCreditsTimeoutException` extends `Exception` | — | intentionally not implemented | 非真实产品功能（反编译残留），不实现。 |
| `services/ijair/IjAirActionRejectedException.java` | `IjAirActionRejectedException` extends `RuntimeException` | protocol/AhpLive.kt dispatchAction | partial | RPC errors propagate; no rejected-action taxonomy. |
| `services/ijair/IjAirArchiveTimeoutException.java` | `IjAirArchiveTimeoutException` extends `RuntimeException` | protocol/AhpLive.kt setArchived | partial | No confirmation timeout/rollback. |
| `services/ijair/IjAirComparisonResources$AllowFailed.java` | `IjAirComparisonResources$AllowFailed` extends `Exception` | — | missing | No comparison resource access layer. |
| `services/ijair/IjAirComparisonResources$InvalidResource.java` | `IjAirComparisonResources$InvalidResource` extends `Exception` | — | missing | No comparison resource access layer. |
| `services/ijair/IjAirComparisonResources$NotAllowed.java` | `IjAirComparisonResources$NotAllowed` extends `Exception` | — | missing | No comparison resource access layer. |
| `services/ijair/IjAirComparisonResources$ResourceLimit.java` | `IjAirComparisonResources$ResourceLimit` extends `Exception` | — | missing | No comparison resource access layer. |
| `services/ijair/IjAirConnectRequestDeclinedException.java` | `IjAirConnectRequestDeclinedException` extends `RuntimeException` — The connection request got no answer. | protocol/PairingClient.kt, store/LinkStore.kt | partial | Connect-request statuses parsed; declined copy not differentiated. |
| `services/ijair/IjAirConnectRequestSupersededException.java` | `IjAirConnectRequestSupersededException` extends `RuntimeException` | — | missing | No superseded connect-request handling. |
| `services/ijair/IjAirControlTimeoutException.java` | `IjAirControlTimeoutException` extends `RuntimeException` — The change was not confirmed within  | protocol/AhpLive.kt | partial | Control actions have no explicit timeout/confirm. |
| `services/ijair/IjAirDraftUnavailableException.java` | `IjAirDraftUnavailableException` extends `RuntimeException` — The agent was not ready for your message. It is still in the field, so send it again. | store/LocalPersistence.kt | partial | Drafts restored best-effort; no sent-field policy. |
| `services/ijair/IjAirEchoTimeoutException.java` | `IjAirEchoTimeoutException` extends `RuntimeException` — The host did not echo the message within  | — | missing | No echo confirmation of sent message. |
| `services/ijair/IjAirFirstTurnUnconfirmedException.java` | `IjAirFirstTurnUnconfirmedException` extends `RuntimeException` — The connection dropped before your message was confirmed. Send again to check, and it goes once. | — | missing | No first-turn confirmation tracking. |
| `services/ijair/IjAirIdeForgottenException.java` | `IjAirIdeForgottenException` extends `RuntimeException` | store/LinkStore.kt forgetHost | partial | Host removed locally; no IDE-forgotten state. |
| `services/ijair/IjAirLegDroppedException.java` | `IjAirLegDroppedException` extends `RuntimeException` — The connection dropped before the change was confirmed. Check the setting once it reconnects. | — | missing | No leg/connection confirmation. |
| `services/ijair/IjAirLegSupersededException.java` | `IjAirLegSupersededException` extends `RuntimeException` | — | missing | No leg supersede handling. |
| `services/ijair/IjAirLinkUnavailableException.java` | `IjAirLinkUnavailableException` extends `RuntimeException` | protocol/AhpLive.kt | partial | Live link state flag only. |
| `services/ijair/IjAirNotDeliveredException.java` | `IjAirNotDeliveredException` extends `RuntimeException` — It was not delivered. Try again. | store/LinkStore.kt sendChatMessage | partial | No delivery-confirmation tracking. |
| `services/ijair/IjAirOfferConnectionGoneException.java` | `IjAirOfferConnectionGoneException` extends `IllegalStateException` — the connection that offered the pin on  | — | missing | No pairing offer connection tracking. |
| `services/ijair/IjAirOutcomeUnknownException.java` | `IjAirOutcomeUnknownException` extends `RuntimeException` | — | missing | No unknown-outcome reconciliation. |
| `services/ijair/IjAirReadMarkTimeoutException.java` | `IjAirReadMarkTimeoutException` extends `RuntimeException` | store/LinkStore.kt toggleUnread | partial | Read/unread toggled optimistically, no echo. |
| `services/ijair/IjAirRenameTimeoutException.java` | `IjAirRenameTimeoutException` extends `RuntimeException` | protocol/AhpLive.kt rename | partial | Rename RPC has no timeout/rollback. |
| `services/ijair/IjAirReopenTimeoutException.java` | `IjAirReopenTimeoutException` extends `RuntimeException` | protocol/AhpLive.kt setArchived | partial | Archive/unarchive has no timeout/rollback. |
| `services/ijair/IjAirStartStoppedException.java` | `IjAirStartStoppedException` extends `CancellationException` | store/LinkStore.kt createTask | partial | Cancellation not surfaced distinctly. |
| `services/ijair/IjAirStrayCancellationException.java` | `IjAirStrayCancellationException` extends `RuntimeException` | protocol/AhpLive.kt cancel | partial | Stray cancellation not detected. |
| `services/ijair/IjAirUpdateRequiredException.java` | `IjAirUpdateRequiredException` extends `RuntimeException` | — | missing | No minimum-app-version enforcement. |
| `services/ijair/RefCountedLegs$CapacityExceeded.java` | `RefCountedLegs$CapacityExceeded` extends `IllegalStateException` | — | missing | No multi-leg ref-counting. |
| `services/repoconns/RepositoryReadUnavailable.java` | `RepositoryReadUnavailable` extends `IllegalStateException` | — | missing | No repo-connections client. |
| `services/vcs/ComparisonLimit.java` | `ComparisonLimit` extends `Exception` | — | missing | No VCS comparison limits. |
| `store/ijair/tree/IjAirChatInputDrafts$DraftLost.java` | `IjAirChatInputDrafts$DraftLost` extends `RuntimeException` — The draft session went away | store/LocalPersistence.kt | partial | Drafts in one snapshot; no lost-draft detection. |
| `store/ijair/tree/IjAirDraftFailedException.java` | `IjAirDraftFailedException` extends `RuntimeException` | store/LocalPersistence.kt | partial | Persistence errors swallowed by runCatching. |
| `store/ijair/tree/IjAirStartTimeoutException.java` | `IjAirStartTimeoutException` extends `Exception` — 1 second | — | missing | No 1s start timeout. |
| `store/messagequeue/QueuedMessageAttachException.java` | `QueuedMessageAttachException` extends `TransportFailureException` —  + str +  | store/LinkStore.kt queue | partial | Queue is in-memory + snapshot; no attach error. |
| `store/messagequeue/RefusedFollowUpCleanupException.java` | `RefusedFollowUpCleanupException` extends `Exception` — Could not remove the refused follow-up from the queue | store/LinkStore.kt removeQueued | partial | No refused-follow-up cleanup path. |
| `store/remote/RemoteFetchFailure.java` | `RemoteFetchFailure` extends `RuntimeException` — , str,  | store/LinkStore.kt refreshHosts/refreshRemoteSessions | partial | Failures silently ignored (getOrNull). |

## 4. Highest-value gaps implemented (cumulative)

1. **User message actions** (`ChatScreen.kt`) — long-press bubble menu with Copy / Select Text and selectable text, matching `n6a.d`.
2. **Turn work collapse + Show work** (`ChatScreen.kt`) — respects `collapse_work_when_finished`, shows Working/Work finished and the `Show work` affordance, matching `pga`.
3. **Task details Outcome + copy session ID** (`Sheets.kt`) — Pull request status, Changed lines, Result branch, copyable Session ID with copied snackbar, matching `b80`/`oc3`/`c55`.
4. **Attachment validation parity** (`protocol/AttachmentUploader.kt`) — image MIME allowlist (png/jpeg/gif/webp), 4 MiB image cap with localized error, empty-file rejection, matching `yz4`/`fe`.
5. **Session list Group by Unread / None** (`model/Models.kt`, `ui/Sheets.kt`, `ui/screens/HomeScreen.kt`) — adds the missing Unread grouping mode (previously mapped to None) and the None option, matching `ld3.h`.
6. **Full AHP event set + action dispatch** (`protocol/AhpLive.kt`, `store/LinkStore.kt`) — `responsePart`, `reasoning`, `toolCallAuthRequired/Resolved`, `chat/usage`, `inputRequested/Completed`, `session/inputNeededSet/Removed`, `titleChanged`, `isArchivedChanged`, plus `stopTurn`/`cancel`/`confirm`/`completeInput`/`configure`/`rename`/`setArchived`/`resourceRead`.
7. **Real pairing REST flow** (`protocol/PairingClient.kt`, `store/LinkStore.kt`) — pairing code issue/poll, device registration, machine list, connect requests, persisted paired hosts.
8. **Auth + local persistence** (`protocol/AuthClient.kt`, `store/LocalPersistence.kt`) — real login/register/me, token storage, SharedPreferences snapshot of sessions, drafts, queue and settings.
9. **Attachment upload + speech transcription** (`protocol/AttachmentUploader.kt`, `protocol/VoiceTranscriber.kt`) — content-URI base64 upload and SpeechRecognizer partial/final text.
10. **Local notifications** (`NotifyManager.kt`) — approval, input-required, agent-finished and agent-failed channels gated by permission and preferences.
11. **E2EE Noise XX layer** (`protocol/E2eeChannel.kt`, Go `internal/e2ee`) — handshake, transport cipher, pairing key exchange and self-test; pending wiring into the AHP socket.
12. **Telemetry** (`protocol/TelemetryClient.kt`, `TelemetryClient.report`) — opt-in whitelisted counters of agent/model/token usage, backed by `/api/telemetry/batch`.

## 5. Remaining highest-value gaps

- E2EE transport wiring: feed `E2eeChannel` frames through the live AHP WebSocket after pairing key exchange.
- Cloud home session list is replaced by the demo Review list; session listing only on Remote/Search.
- Automations screen/client (server `/api/automations` ready).
- Live VCS/PR/commit data instead of `DemoData` (server `/api/vcs/*` and `/api/review/prs` exist).
- Feedback, contact support, and Settings Support/Internal sections.
- Elicitation multi-select/required/skip validation and multi-step forms.
- Offline queue dispatch (WorkManager/foreground worker), FCM receive and notification tap -> session deep link.
- terminal; factory inbox; file/image viewer; log redaction.
