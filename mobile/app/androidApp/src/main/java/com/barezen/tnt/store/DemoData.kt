package com.barezen.tnt.store

// 演示/离线示例数据：内置智能体、项目、主机、PR 审查条目，以及用于展示界面的示例会话。

import com.barezen.tnt.model.AgentInfo
import com.barezen.tnt.model.AgentModel
import com.barezen.tnt.model.Attachment
import com.barezen.tnt.model.ChangedFile
import com.barezen.tnt.model.Chat
import com.barezen.tnt.model.CommitInfo
import com.barezen.tnt.model.DiffKind
import com.barezen.tnt.model.DiffLine
import com.barezen.tnt.model.DiscoveredHost
import com.barezen.tnt.model.InputKind
import com.barezen.tnt.model.InputQuestion
import com.barezen.tnt.model.InputRequest
import com.barezen.tnt.model.PartKind
import com.barezen.tnt.model.PlanEntry
import com.barezen.tnt.model.PlanStatus
import com.barezen.tnt.model.PairedHost
import com.barezen.tnt.model.ProjectInfo
import com.barezen.tnt.model.ReviewCheck
import com.barezen.tnt.model.ReviewItem
import com.barezen.tnt.model.ResponsePart
import com.barezen.tnt.model.Session
import com.barezen.tnt.model.SessionStatus
import com.barezen.tnt.model.ToolCall
import com.barezen.tnt.model.ToolContent
import com.barezen.tnt.model.ToolStatus
import com.barezen.tnt.model.Turn
import com.barezen.tnt.model.TurnState

/** 演示数据集合：应用在无网络或首次启动时使用的静态示例内容。 */
object DemoData {

    /** 内置智能体及其可选模型列表。 */
    val agents: List<AgentInfo> = listOf(
        AgentInfo(
            id = "claude-code",
            name = "Claude Code",
            icon = "agents_claude_code",
            description = "Anthropic's coding agent",
            provider = "anthropic",
            models = listOf(
                AgentModel("claude-opus-5-5", "Claude Opus 5.5", "Anthropic", "Most capable model for complex work", isDefault = true),
                AgentModel("claude-sonnet-5-5", "Claude Sonnet 5.5", "Anthropic", "Balanced speed and capability"),
                AgentModel("claude-haiku-5-5", "Claude Haiku 5.5", "Anthropic", "Fast and lightweight"),
            ),
            modes = listOf("Manual", "Auto", "Accept Edits", "Plan", "Bypass permissions"),
        ),
        AgentInfo(
            id = "codex",
            name = "Codex",
            icon = "agents_codex",
            description = "OpenAI's coding agent",
            provider = "openai",
            models = listOf(
                AgentModel("gpt-6-1-sol", "GPT-6.1 Sol", "OpenAI", "Default model", isDefault = true),
                AgentModel("gpt-6-1-codex", "GPT-6.1 Codex", "OpenAI", "Optimized for long coding sessions"),
                AgentModel("gpt-6-1-mini", "GPT-6.1 Mini", "OpenAI", "Fast responses for small changes"),
            ),
            modes = listOf("Default", "Auto", "Read Only", "Full Access"),
        ),
        AgentInfo(
            id = "gemini",
            name = "Gemini",
            icon = "agents_gemini",
            description = "Google's agent",
            provider = "google",
            models = listOf(
                AgentModel("gemini-4-pro", "Gemini 4 Pro", "Google", "Large context understanding", isDefault = true),
                AgentModel("gemini-4-flash", "Gemini 4 Flash", "Google", "Low latency"),
            ),
            modes = listOf("Default", "Auto Edit", "YOLO"),
        ),
        AgentInfo(
            id = "junie",
            name = "Junie",
            icon = "agents_junie",
            description = "JetBrains coding agent",
            provider = "jetbrains",
            models = listOf(
                AgentModel("junie-2-2", "Junie 2.2", "JetBrains", isDefault = true),
                AgentModel("junie-2-2-fast", "Junie 2.2 Fast", "JetBrains"),
            ),
            modes = listOf("Default", "Code Mode", "Ask Mode"),
        ),
        AgentInfo(
            id = "copilot",
            name = "GitHub Copilot",
            icon = "agents_github_copilot",
            description = "GitHub's coding agent",
            provider = "github",
            models = listOf(
                AgentModel("copilot-gpt-6-1", "GPT-6.1", "OpenAI", isDefault = true),
                AgentModel("copilot-claude-sonnet-5-5", "Claude Sonnet 5.5", "Anthropic"),
            ),
            modes = listOf("Default", "Agent", "Ask", "Edit"),
        ),
        AgentInfo(
            id = "opencode",
            name = "OpenCode",
            icon = "agents_opencode",
            description = "Open-source terminal agent",
            provider = "opencode",
            models = listOf(
                AgentModel("opencode-default", "OpenCode Default", "OpenCode", isDefault = true),
                AgentModel("opencode-fast", "OpenCode Fast", "OpenCode"),
            ),
            modes = listOf("Build", "Plan"),
            format = "omp",
        ),
        AgentInfo(
            id = "pi",
            name = "Pi.dev",
            icon = "agents_pi_dev",
            description = "Pi coding agent",
            provider = "pi",
            models = listOf(AgentModel("pi-2", "Pi 2", "Pi.dev", isDefault = true)),
            modes = listOf("Default"),
            format = "omp",
        ),
        AgentInfo(
            id = "antigravity",
            name = "Antigravity",
            icon = "agents_antigravity",
            description = "Google Antigravity agent",
            provider = "google",
            models = listOf(AgentModel("antigravity-gemini-4", "Gemini 4", "Google", isDefault = true)),
            modes = listOf("Default", "Plan"),
        ),
    )

    /** 示例项目列表。 */
    val projects: List<ProjectInfo> = listOf(
        ProjectInfo("petclinic", "petclinic", "darthweirdo", "GitHub", "folder_filled", "Spring PetClinic sample", "main"),
        ProjectInfo("ultimate", "ultimate", "darthweirdo", "GitHub", "folder_filled", "Ultimate IDE samples", "main"),
        ProjectInfo("tnt-docs", "tnt-docs", "jetbrains", "GitHub", "folder_filled", "TNT documentation", "main"),
        ProjectInfo("tnt-mobile", "tnt-mobile", "jetbrains", "GitHub", "folder_filled", "TNT mobile client", "main"),
        ProjectInfo("idea-dotnet-docs", "idea-dotnet-docs", "jetbrains", "GitHub", "folder_filled", "TNT Host .NET docs", "main"),
    )

    /** 示例可发现主机列表。 */
    val discoveredHosts: List<DiscoveredHost> = listOf(
        DiscoveredHost(
            id = "host-intellij",
            ideName = "TNT Host",
            machineName = "MYCOMPUTER",
            projects = listOf("tnt-docs", "idea-dotnet-docs", "tnt-mobile"),
            online = true,
            icon = "desktop",
        ),
        DiscoveredHost(
            id = "host-pycharm",
            ideName = "PyCharm 2026.2",
            machineName = "MYCOMPUTER",
            projects = listOf("petclinic"),
            online = false,
            icon = "ide_logos_pycharm",
        ),
    )


    /** 示例已配对主机列表。 */
    val pairedHosts: List<PairedHost> = listOf(
        PairedHost(
            id = "host-linan-linux",
            name = "linan",
            ideName = "TNT Host",
            platform = "linux",
            machineName = "linan",
            projects = listOf("demo"),
            online = true,
            lastSeenAt = System.currentTimeMillis(),
            pairedAt = System.currentTimeMillis() - 5 * DAY,
            icon = "desktop",
        ),
        PairedHost(
            id = "host-macmini",
            name = "linan 的 Mac mini",
            ideName = "TNT Host",
            platform = "mac",
            machineName = "linan 的 Mac mini",
            projects = listOf("tnt-docs", "tnt-mobile"),
            online = true,
            lastSeenAt = System.currentTimeMillis() - 2 * HOUR,
            pairedAt = System.currentTimeMillis() - 12 * DAY,
            icon = "desktop",
        ),
        PairedHost(
            id = "host-windows",
            name = "DESKTOP-7F3K2",
            ideName = "TNT Host",
            platform = "windows",
            machineName = "DESKTOP-7F3K2",
            projects = listOf("petclinic"),
            online = false,
            lastSeenAt = System.currentTimeMillis() - 1 * HOUR,
            pairedAt = System.currentTimeMillis() - 3 * DAY,
            icon = "desktop",
        ),
    )

    /** 示例 PR 审查条目与检查项。 */
    val reviewItems: List<ReviewItem> = listOf(
        ReviewItem(
            id = "pr-482",
            repo = "petclinic",
            number = 482,
            title = "Fix payment flow idempotency on retries",
            author = "darthweirdo",
            branch = "fix/payment-idempotency",
            baseBranch = "main",
            additions = 21,
            deletions = 1,
            filesChanged = 2,
            prStatus = "Open",
            ciStatus = "passing",
            checksPassed = 5,
            checksTotal = 5,
            updatedAt = System.currentTimeMillis() - 3 * HOUR,
            description = "Make charge requests idempotent when the gateway times out and the client retries.",
            checks = listOf(
                ReviewCheck("Build", "passed", "2m 14s"),
                ReviewCheck("Unit tests", "passed", "4m 02s"),
                ReviewCheck("Lint", "passed", "48s"),
                ReviewCheck("Security scan", "passed", "1m 20s"),
                ReviewCheck("Integration tests", "passed", "6m 31s"),
            ),
        ),
        ReviewItem(
            id = "pr-479",
            repo = "tnt-mobile",
            number = 479,
            title = "Build inbox filter chips",
            author = "jetbrains",
            branch = "feat/inbox-filter",
            baseBranch = "main",
            additions = 54,
            deletions = 9,
            filesChanged = 7,
            prStatus = "Open",
            ciStatus = "failing",
            checksPassed = 3,
            checksTotal = 4,
            updatedAt = System.currentTimeMillis() - 30 * MIN,
            description = "Add filter chips to the factory inbox and persist the selected filter across launches.",
            checks = listOf(
                ReviewCheck("Build", "passed", "2m 51s"),
                ReviewCheck("Unit tests", "passed", "5m 12s"),
                ReviewCheck("Lint", "passed", "40s"),
                ReviewCheck("UI tests", "failed", "3m 05s"),
            ),
        ),
        ReviewItem(
            id = "pr-471",
            repo = "tnt-docs",
            number = 471,
            title = "Update docs for remote control",
            author = "jetbrains",
            branch = "docs/remote-control",
            baseBranch = "main",
            additions = 17,
            deletions = 4,
            filesChanged = 3,
            prStatus = "Merged",
            ciStatus = "passing",
            checksPassed = 2,
            checksTotal = 2,
            updatedAt = System.currentTimeMillis() - 1 * DAY,
            description = "Document how to enable remote connections in the IDE and pair a phone.",
            checks = listOf(
                ReviewCheck("Docs build", "passed", "1m 06s"),
                ReviewCheck("TNT check", "passed", "22s"),
            ),
        ),
        ReviewItem(
            id = "pr-468",
            repo = "ultimate",
            number = 468,
            title = "Add OAuth refresh flow",
            author = "darthweirdo",
            branch = "feat/oauth-refresh",
            baseBranch = "main",
            additions = 22,
            deletions = 3,
            filesChanged = 4,
            prStatus = "Draft",
            ciStatus = "pending",
            checksPassed = 1,
            checksTotal = 3,
            updatedAt = System.currentTimeMillis() - 2 * HOUR,
            description = "Refresh expired access tokens automatically before each request.",
            checks = listOf(
                ReviewCheck("Build", "passed", "2m 30s"),
                ReviewCheck("Unit tests", "running", ""),
                ReviewCheck("Lint", "queued", ""),
            ),
        ),
        ReviewItem(
            id = "pr-461",
            repo = "petclinic",
            number = 461,
            title = "Refactor session store into repository",
            author = "darthweirdo",
            branch = "refactor/session-store",
            baseBranch = "main",
            additions = 4,
            deletions = 0,
            filesChanged = 1,
            prStatus = "Open",
            ciStatus = "passing",
            checksPassed = 3,
            checksTotal = 3,
            updatedAt = System.currentTimeMillis() - 5 * HOUR,
            description = "Extract session persistence behind a repository interface so tests can use a fake.",
            checks = listOf(
                ReviewCheck("Build", "passed", "2m 05s"),
                ReviewCheck("Unit tests", "passed", "3m 48s"),
                ReviewCheck("Lint", "passed", "39s"),
            ),
        ),
        ReviewItem(
            id = "pr-455",
            repo = "tnt-mobile",
            number = 455,
            title = "Add offline banner to home",
            author = "jetbrains",
            branch = "feat/offline-banner",
            baseBranch = "main",
            additions = 12,
            deletions = 3,
            filesChanged = 2,
            prStatus = "Open",
            ciStatus = "pending",
            checksPassed = 2,
            checksTotal = 4,
            updatedAt = System.currentTimeMillis() - 8 * HOUR,
            description = "Show a retry banner when the device loses connectivity.",
            checks = listOf(
                ReviewCheck("Build", "passed", "2m 40s"),
                ReviewCheck("Unit tests", "passed", "4m 15s"),
                ReviewCheck("UI tests", "queued", ""),
                ReviewCheck("Lint", "queued", ""),
            ),
        ),
        ReviewItem(
            id = "pr-449",
            repo = "ultimate",
            number = 449,
            title = "Bump Kotlin to 2.4.20",
            author = "darthweirdo",
            branch = "chore/kotlin-2.4.20",
            baseBranch = "main",
            additions = 2,
            deletions = 2,
            filesChanged = 2,
            prStatus = "Merged",
            ciStatus = "passing",
            checksPassed = 4,
            checksTotal = 4,
            updatedAt = System.currentTimeMillis() - 2 * DAY,
            description = "Upgrade the Kotlin toolchain and Compose compiler plugin.",
            checks = listOf(
                ReviewCheck("Build", "passed", "2m 20s"),
                ReviewCheck("Unit tests", "passed", "4m 30s"),
                ReviewCheck("Lint", "passed", "41s"),
                ReviewCheck("Publish check", "passed", "55s"),
            ),
        ),
        ReviewItem(
            id = "pr-443",
            repo = "tnt-docs",
            number = 443,
            title = "Add mobile setup screenshots",
            author = "jetbrains",
            branch = "docs/mobile-setup",
            baseBranch = "main",
            additions = 8,
            deletions = 0,
            filesChanged = 4,
            prStatus = "Merged",
            ciStatus = "passing",
            checksPassed = 1,
            checksTotal = 1,
            updatedAt = System.currentTimeMillis() - 3 * DAY,
            description = "Refresh the setup page with current phone screenshots.",
            checks = listOf(ReviewCheck("Docs build", "passed", "1m 12s")),
        ),
        ReviewItem(
            id = "pr-439",
            repo = "petclinic",
            number = 439,
            title = "Add validation to appointment form",
            author = "darthweirdo",
            branch = "feat/appointment-validation",
            baseBranch = "main",
            additions = 31,
            deletions = 7,
            filesChanged = 5,
            prStatus = "Open",
            ciStatus = "failing",
            checksPassed = 2,
            checksTotal = 5,
            updatedAt = System.currentTimeMillis() - 6 * HOUR,
            description = "Validate appointment dates on the client and return field-level errors.",
            checks = listOf(
                ReviewCheck("Build", "passed", "2m 12s"),
                ReviewCheck("Unit tests", "failed", "2m 45s"),
                ReviewCheck("Lint", "passed", "38s"),
                ReviewCheck("UI tests", "failed", "4m 02s"),
                ReviewCheck("Security scan", "passed", "1m 10s"),
            ),
        ),
        ReviewItem(
            id = "pr-431",
            repo = "tnt-mobile",
            number = 431,
            title = "Support multiple paired hosts",
            author = "jetbrains",
            branch = "feat/multi-host",
            baseBranch = "main",
            additions = 88,
            deletions = 12,
            filesChanged = 9,
            prStatus = "Open",
            ciStatus = "passing",
            checksPassed = 6,
            checksTotal = 6,
            updatedAt = System.currentTimeMillis() - 26 * HOUR,
            description = "Store several paired hosts, show them in the host picker and remember the last selection.",
            checks = listOf(
                ReviewCheck("Build", "passed", "2m 30s"),
                ReviewCheck("Unit tests", "passed", "5m 05s"),
                ReviewCheck("Lint", "passed", "42s"),
                ReviewCheck("UI tests", "passed", "4m 40s"),
                ReviewCheck("Security scan", "passed", "1m 02s"),
                ReviewCheck("Integration tests", "passed", "7m 18s"),
            ),
        ),
        ReviewItem(
            id = "pr-425",
            repo = "tnt-docs",
            number = 425,
            title = "Chinese translation for settings",
            author = "linan",
            branch = "docs/zh-settings",
            baseBranch = "main",
            additions = 26,
            deletions = 1,
            filesChanged = 2,
            prStatus = "Open",
            ciStatus = "pending",
            checksPassed = 0,
            checksTotal = 2,
            updatedAt = System.currentTimeMillis() - 12 * HOUR,
            description = "Add a Simplified Chinese translation of the settings guide.",
            checks = listOf(
                ReviewCheck("Docs build", "queued", ""),
                ReviewCheck("TNT check", "queued", ""),
            ),
        ),
        ReviewItem(
            id = "pr-418",
            repo = "ultimate",
            number = 418,
            title = "Remove deprecated Gradle plugins",
            author = "darthweirdo",
            branch = "chore/remove-deprecated-plugins",
            baseBranch = "main",
            additions = 0,
            deletions = 45,
            filesChanged = 3,
            prStatus = "Merged",
            ciStatus = "passing",
            checksPassed = 2,
            checksTotal = 2,
            updatedAt = System.currentTimeMillis() - 4 * DAY,
            description = "Drop the legacy plugin declarations after migrating to the version catalog.",
            checks = listOf(
                ReviewCheck("Build", "passed", "2m 18s"),
                ReviewCheck("Smoke tests", "passed", "3m 01s"),
            ),
        ),
    )

    /** 示例 diff：支付服务的重试逻辑修改。 */
    private fun diffPaymentService(): List<DiffLine> = listOf(
        DiffLine(DiffKind.Hunk, "@@ -142,7 +142,19 @@ class PaymentService(", null, null),
        DiffLine(DiffKind.Context, "    fun charge(order: Order): ChargeResult {", 142, 142),
        DiffLine(DiffKind.Context, "        val key = idempotencyKey(order)", 143, 143),
        DiffLine(DiffKind.Removed, "        return gateway.charge(order, key)", 144, null),
        DiffLine(DiffKind.Added, "        return try {", null, 144),
        DiffLine(DiffKind.Added, "            gateway.charge(order, key)", null, 145),
        DiffLine(DiffKind.Added, "        } catch (timeout: GatewayTimeoutException) {", null, 146),
        DiffLine(DiffKind.Added, "            retryWithBackoff { gateway.charge(order, key) }", null, 147),
        DiffLine(DiffKind.Added, "        }", null, 148),
        DiffLine(DiffKind.Context, "    }", 145, 149),
        DiffLine(DiffKind.Context, "", 146, 150),
        DiffLine(DiffKind.Added, "    private fun retryWithBackoff(block: () -> ChargeResult): ChargeResult {", null, 151),
        DiffLine(DiffKind.Added, "        var attempt = 0", null, 152),
        DiffLine(DiffKind.Added, "        while (true) {", null, 153),
        DiffLine(DiffKind.Added, "            try {", null, 154),
        DiffLine(DiffKind.Added, "                return block()", null, 155),
        DiffLine(DiffKind.Added, "            } catch (timeout: GatewayTimeoutException) {", null, 156),
        DiffLine(DiffKind.Added, "                if (++attempt >= MAX_RETRIES) throw timeout", null, 157),
        DiffLine(DiffKind.Added, "                Thread.sleep(backoffMs(attempt))", null, 158),
        DiffLine(DiffKind.Added, "            }", null, 159),
        DiffLine(DiffKind.Added, "        }", null, 160),
        DiffLine(DiffKind.Added, "    }", null, 161),
        DiffLine(DiffKind.Context, "}", 147, 162),
    )

    /** 示例 diff：IMPORTANT.md 文档新增内容。 */
    private fun diffImportantMd(): List<DiffLine> = listOf(
        DiffLine(DiffKind.Hunk, "@@ -1,4 +1,21 @@", null, null),
        DiffLine(DiffKind.Context, "# pygcron", 1, 1),
        DiffLine(DiffKind.Context, "", 2, 2),
        DiffLine(DiffKind.Added, "A tiny cron-style scheduler for Python jobs.", null, 3),
        DiffLine(DiffKind.Added, "", null, 4),
        DiffLine(DiffKind.Added, "## Usage", null, 5),
        DiffLine(DiffKind.Added, "", null, 6),
        DiffLine(DiffKind.Added, "```python", null, 7),
        DiffLine(DiffKind.Added, "from pygcron import schedule", null, 8),
        DiffLine(DiffKind.Added, "", null, 9),
        DiffLine(DiffKind.Added, "@schedule(\"0 * * * *\")", null, 10),
        DiffLine(DiffKind.Added, "def hourly_report():", null, 11),
        DiffLine(DiffKind.Added, "    ...", null, 12),
        DiffLine(DiffKind.Added, "```", null, 13),
        DiffLine(DiffKind.Added, "", null, 14),
        DiffLine(DiffKind.Added, "## Running tests", null, 15),
        DiffLine(DiffKind.Added, "", null, 16),
        DiffLine(DiffKind.Added, "Run `pytest -q` from the repository root.", null, 17),
        DiffLine(DiffKind.Added, "", null, 18),
        DiffLine(DiffKind.Added, "Licensed under Apache-2.0.", null, 19),
        DiffLine(DiffKind.Context, "", 3, 20),
        DiffLine(DiffKind.Context, "See CONTRIBUTING.md for details.", 4, 21),
    )

    /** 示例 diff：支付服务重试测试。 */
    private fun diffPaymentTest(): List<DiffLine> = listOf(
        DiffLine(DiffKind.Hunk, "@@ -18,6 +18,17 @@ class PaymentServiceTest(", null, null),
        DiffLine(DiffKind.Context, "    @Test", 18, 18),
        DiffLine(DiffKind.Context, "    fun `retries timed out charge`() {", 19, 19),
        DiffLine(DiffKind.Added, "        val gateway = FlakyGateway(failures = 2)", null, 20),
        DiffLine(DiffKind.Added, "        val service = PaymentService(gateway)", null, 21),
        DiffLine(DiffKind.Added, "", null, 22),
        DiffLine(DiffKind.Added, "        val result = service.charge(order(amount = 1200))", null, 23),
        DiffLine(DiffKind.Added, "", null, 24),
        DiffLine(DiffKind.Added, "        assertEquals(ChargeResult.Ok, result)", null, 25),
        DiffLine(DiffKind.Added, "        assertEquals(3, gateway.attempts)", null, 26),
        DiffLine(DiffKind.Context, "    }", 20, 27),
        DiffLine(DiffKind.Context, "}", 21, 28),
    )

    /** 生成带完整对话、变更和提交记录的示例会话列表。 */
    fun seedSessions(now: Long): List<Session> {
        // 准备三份示例 diff。
        val paymentDiff = diffPaymentService()
        val importantDiff = diffImportantMd()
        val testDiff = diffPaymentTest()

        // 构建支付修复会话的完整对话轮次（推理、工具调用、回复和变更）。
        val paymentTurn = Turn(
            id = "turn-payment-1",
            userMessage = "Check the payment flow bug and fix the retry handling",
            startedAt = now - 4 * DAY - 12 * MIN,
            durationMs = 38_000,
            state = TurnState.Completed,
            parts = listOf(
                ResponsePart.Reasoning(
                    id = "p-pay-r1",
                    content = "The user reports a failure in the payment flow. Let me inspect the recent commits and the payment handler first.",
                ),
                ResponsePart.Tool(
                    id = "p-pay-t1",
                    toolCall = ToolCall(
                        id = "tool-pay-1",
                        toolName = "terminal",
                        displayName = "Terminal",
                        invocationMessage = "git -C /workspaces/petclinic log --oneline -5",
                        status = ToolStatus.Completed,
                        success = true,
                        intention = "Inspect recent payment changes",
                        content = listOf(
                            ToolContent(
                                kind = "terminal",
                                text = "3f2a1c9 Retry failed payments on timeout\n9b1c0e2 Add invoice validation\n4a7d5be Update payment gateway client\n",
                            ),
                        ),
                    ),
                ),
                ResponsePart.Markdown(
                    id = "p-pay-m1",
                    content = "I'll look at the payment handler first. The file `PaymentService.kt` handles retries and reads the idempotency key before calling the gateway. See [IMPORTANT.md](/workspaces/petclinic/IMPORTANT.md) for details.\n\n- Added a bounded retry loop with exponential backoff\n- Reuses the existing idempotency key so a retry never double-charges\n- Added a regression test for two consecutive gateway timeouts\n\n```kotlin\nprivate fun backoffMs(attempt: Int): Long =\n    minOf(1_000L shl attempt, 30_000L)\n```",
                ),
                ResponsePart.Changes(
                    id = "p-pay-c1",
                    files = listOf(
                        ChangedFile("IMPORTANT.md", 17, 0, "added", importantDiff),
                        ChangedFile("src/test/kotlin/com/example/payment/PaymentServiceTest.kt", 9, 0, "modified", testDiff),
                        ChangedFile("src/main/kotlin/com/example/payment/PaymentService.kt", 12, 1, "modified", paymentDiff),
                    ),
                ),
            ),
        )

        // 将轮次包装成聊天并构建对应的会话。
        val paymentChat = Chat(
            id = "chat-payment-1",
            title = "Fix payment flow bug",
            turns = listOf(paymentTurn),
            subagents = listOf(
                com.barezen.tnt.model.Subagent(
                    id = "sub-payment-1",
                    title = "Investigate retry test",
                    description = "Runs the failing retry test and reports the cause",
                    status = "completed",
                    turns = listOf(
                        Turn(
                            id = "sub-payment-turn-1",
                            userMessage = "Run the failing retry test and summarize why it fails.",
                            startedAt = now - 20 * MIN,
                            state = TurnState.Completed,
                            parts = listOf(
                                com.barezen.tnt.model.ResponsePart.Reasoning("sub-r1", "先检查重试循环里计数器的重置逻辑。", true),
                                com.barezen.tnt.model.ResponsePart.Tool(
                                    "sub-tool-1",
                                    ToolCall(
                                        id = "sub-tool-1",
                                        toolName = "execute",
                                        displayName = "Ran ./gradlew :core:test",
                                        invocationMessage = "./gradlew :core:test",
                                        status = ToolStatus.Completed,
                                    ),
                                ),
                                com.barezen.tnt.model.ResponsePart.Markdown("sub-m1", "重试循环没有在每次新尝试时重置计数器，因此连续超时后不会重新发起请求。"),
                            ),
                        ),
                    ),
                ),
            ),
        )

        val paymentSession = Session(
            id = "s-petclinic-payment",
            title = "Fix payment flow bug",
            repo = "petclinic",
            repoOwner = "darthweirdo",
            projectId = "petclinic",
            status = SessionStatus.Done,
            unread = true,
            createdAt = now - 4 * DAY - 2 * HOUR,
            updatedAt = now - 4 * DAY + 20 * MIN,
            agentId = "claude-code",
            modelId = "claude-opus-5-5",
            effort = "High",
            added = 21,
            removed = 1,
            workingDir = "/workspaces/petclinic",
            chats = listOf(paymentChat),
            activeChatId = paymentChat.id,
            changes = listOf(
                ChangedFile("src/main/kotlin/com/example/payment/PaymentService.kt", 12, 1, "modified", paymentDiff),
                ChangedFile("IMPORTANT.md", 17, 0, "added", importantDiff),
                ChangedFile("src/test/kotlin/com/example/payment/PaymentServiceTest.kt", 9, 0, "modified", testDiff),
            ),
            commits = listOf(
                CommitInfo(
                    "3f2a1c9eb1d2",
                    "Retry failed payments on timeout",
                    "TNT Agent",
                    now - 4 * DAY + 15 * MIN,
                    21,
                    1,
                    listOf("PaymentService.kt", "PaymentServiceTest.kt", "IMPORTANT.md"),
                ),
            ),
            plan = listOf(
                PlanEntry("Inspect the payment flow and recent commits", PlanStatus.Completed),
                PlanEntry("Add bounded retry with backoff", PlanStatus.Completed),
                PlanEntry("Add regression tests for gateway timeouts", PlanStatus.Completed),
            ),
            outcome = "Fixed payment retries",
            durationMs = 38_000,
            toolCallCount = 4,
            directory = "/workspaces/petclinic",
        )

        // 示例问题输入请求。
        val storeQuestion = InputRequest(
            id = "input-store-1",
            kind = InputKind.ChatInput,
            title = "Choose a migration strategy",
            message = "The session store has two cache layers. Choose how legacy sessions should be migrated.",
            questions = listOf(
                InputQuestion(
                    id = "q-migration",
                    message = "Should legacy sessions be migrated on read or in a background job?",
                    kind = "select",
                    options = listOf("Migrate on read", "Background job"),
                    required = true,
                ),
            ),
        )

        val storeTurn = Turn(
            id = "turn-store-1",
            userMessage = "Refactor session store so legacy caches are dropped",
            startedAt = now - 5 * DAY + 2 * HOUR,
            state = TurnState.Streaming,
            parts = listOf(
                ResponsePart.Reasoning(
                    id = "p-store-r1",
                    content = "The session store keeps legacy sessions in an in-memory index. I need to decide how to migrate them before removing the cache layer.",
                ),
                ResponsePart.Tool(
                    id = "p-store-t1",
                    toolCall = ToolCall(
                        id = "tool-store-1",
                        toolName = "read_file",
                        displayName = "Read file",
                        invocationMessage = "read src/main/kotlin/session/SessionStore.kt",
                        status = ToolStatus.Completed,
                        success = true,
                        content = listOf(
                            ToolContent(
                                kind = "code",
                                language = "kotlin",
                                text = "class SessionStore(private val cache: LegacySessionCache) {\n    fun load(id: SessionId): Session? = cache[id] ?: db.load(id)\n}",
                            ),
                        ),
                    ),
                ),
                ResponsePart.Ask(id = "p-store-ask", request = storeQuestion),
            ),
        )

        // 包含问题输入请求的示例聊天。
        val storeChat = Chat(
            id = "chat-store-1",
            title = "Refactor session store",
            turns = listOf(storeTurn),
            pendingInput = storeQuestion,
        )

        // 问题输入示例会话。
        val storeSession = Session(
            id = "s-petclinic-store",
            title = "Refactor session store",
            repo = "petclinic",
            repoOwner = "darthweirdo",
            projectId = "petclinic",
            status = SessionStatus.WaitingForInput,
            unread = true,
            createdAt = now - 5 * DAY + 3 * HOUR,
            updatedAt = now - 5 * DAY + 1 * HOUR,
            agentId = "codex",
            modelId = "gpt-6-1-sol",
            effort = "High",
            added = 0,
            removed = 0,
            workingDir = "/workspaces/petclinic",
            chats = listOf(storeChat),
            activeChatId = storeChat.id,
            plan = listOf(
                PlanEntry("Inspect SessionStore and LegacySessionCache", PlanStatus.Completed),
                PlanEntry("Choose a migration strategy", PlanStatus.InProgress),
                PlanEntry("Remove the legacy cache layer", PlanStatus.Pending),
            ),
            durationMs = 12_000,
            toolCallCount = 2,
            directory = "/workspaces/petclinic",
        )

        // 示例审批输入请求。
        val oauthApproval = InputRequest(
            id = "input-oauth-1",
            kind = InputKind.ToolConfirmation,
            title = "Make edits?",
            message = "src/main/kotlin/auth/TokenStore.kt",
            toolCallId = "tool-oauth-1",
            options = listOf(
                com.barezen.tnt.model.ConfirmationOption("allow_once", "Allow once", "allow"),
                com.barezen.tnt.model.ConfirmationOption("allow_always", "Always allow", "allow"),
                com.barezen.tnt.model.ConfirmationOption("deny", "Deny", "deny"),
            ),
        )

        // 包含审批请求的示例对话轮次。
        val oauthTurn = Turn(
            id = "turn-oauth-1",
            userMessage = "Add OAuth refresh flow to the login screen",
            startedAt = now - 2 * HOUR,
            state = TurnState.Streaming,
            parts = listOf(
                ResponsePart.Reasoning(
                    id = "p-oauth-r1",
                    content = "Checking how the token refresh is wired in the auth service and where the login screen consumes the token.",
                ),
                ResponsePart.Tool(
                    id = "p-oauth-t1",
                    toolCall = ToolCall(
                        id = "tool-oauth-1",
                        toolName = "edit_file",
                        displayName = "Edit file",
                        invocationMessage = "edit src/main/kotlin/auth/TokenStore.kt",
                        status = ToolStatus.PendingConfirmation,
                        intention = "Wire refresh into the login state machine",
                        confirmed = false,
                        input = "class TokenStore { suspend fun refresh(): Token }",
                        edits = listOf(
                            ChangedFile(
                                "src/main/kotlin/auth/TokenStore.kt",
                                16,
                                2,
                                "modified",
                                listOf(
                                    DiffLine(DiffKind.Hunk, "@@ -40,6 +40,20 @@ class TokenStore(", null, null),
                                    DiffLine(DiffKind.Context, "    suspend fun refresh(): Token {", 40, 40),
                                    DiffLine(DiffKind.Added, "        val refreshed = auth.refresh(access, refreshToken)", null, 41),
                                    DiffLine(DiffKind.Added, "        store.save(refreshed)", null, 42),
                                    DiffLine(DiffKind.Context, "        return refreshed", 41, 43),
                                    DiffLine(DiffKind.Context, "    }", 42, 44),
                                ),
                            ),
                        ),
                    ),
                ),
                ResponsePart.Markdown(
                    id = "p-oauth-m1",
                    content = "I'll trace the refresh path in `TokenStore.kt`, then wire it into the login state machine. Approve the edit to continue.",
                ),
            ),
        )

        // 审批示例会话。
        val oauthSession = Session(
            id = "s-ultimate-oauth",
            title = "Add OAuth refresh flow",
            repo = "ultimate",
            repoOwner = "darthweirdo",
            projectId = "ultimate",
            status = SessionStatus.NeedsApproval,
            unread = false,
            createdAt = now - 3 * HOUR,
            updatedAt = now - 2 * HOUR,
            agentId = "codex",
            modelId = "gpt-6-1-sol",
            effort = "Medium",
            added = 22,
            removed = 3,
            workingDir = "/workspaces/ultimate",
            chats = listOf(Chat("chat-oauth-1", "Add OAuth refresh flow", listOf(oauthTurn), pendingInput = oauthApproval)),
            activeChatId = "chat-oauth-1",
            plan = listOf(
                PlanEntry("Trace token refresh flow", PlanStatus.Completed),
                PlanEntry("Wire refresh into login state machine", PlanStatus.InProgress),
                PlanEntry("Add tests", PlanStatus.Pending),
            ),
            durationMs = null,
            toolCallCount = 3,
            directory = "/workspaces/ultimate",
        )

        // 文档更新示例的对话轮次。
        val docsTurn = Turn(
            id = "turn-docs-1",
            userMessage = "Update the remote control docs",
            startedAt = now - 1 * DAY,
            durationMs = 9_500,
            state = TurnState.Error,
            parts = listOf(
                ResponsePart.Reasoning(id = "p-docs-r1", content = "Find the remote control setup guide and update the steps for TNT."),
                ResponsePart.Error(
                    id = "p-docs-e1",
                    message = "The agent process exited unexpectedly (exit code 1).",
                    resumable = true,
                ),
            ),
        )

        // 文档更新示例会话。
        val docsSession = Session(
            id = "s-tnt-docs-remote",
            title = "Update docs for remote control",
            repo = "tnt-docs",
            repoOwner = "jetbrains",
            projectId = "tnt-docs",
            status = SessionStatus.Failed,
            unread = false,
            createdAt = now - 1 * DAY - 1 * HOUR,
            updatedAt = now - 1 * DAY,
            agentId = "gemini",
            modelId = "gemini-4-pro",
            effort = "High",
            added = 0,
            removed = 0,
            workingDir = "/workspaces/tnt-docs",
            chats = listOf(Chat("chat-docs-1", "Update docs for remote control", listOf(docsTurn))),
            activeChatId = "chat-docs-1",
            durationMs = 9_500,
            toolCallCount = 1,
            directory = "/workspaces/tnt-docs",
        )

        // 收件箱筛选示例的对话轮次。
        val inboxTurn = Turn(
            id = "turn-inbox-1",
            userMessage = "Build the inbox filter sheet",
            startedAt = now - 30 * MIN,
            state = TurnState.Streaming,
            parts = listOf(
                ResponsePart.Plan(
                    id = "p-inbox-plan",
                    entries = listOf(
                        PlanEntry("Read the existing inbox screen", PlanStatus.Completed),
                        PlanEntry("Add filter chips for type and project", PlanStatus.InProgress),
                        PlanEntry("Persist the selected filter", PlanStatus.Pending),
                    ),
                ),
                ResponsePart.Markdown(
                    id = "p-inbox-m1",
                    content = "The inbox already groups items by project. I'll add a filter sheet with **All / Questions / Reviews / Work** and persist the selection.",
                ),
                ResponsePart.Tool(
                    id = "p-inbox-t1",
                    toolCall = ToolCall(
                        id = "tool-inbox-1",
                        toolName = "edit_file",
                        displayName = "Edit file",
                        invocationMessage = "edit app/src/main/java/InboxFilter.kt",
                        status = ToolStatus.Running,
                        content = listOf(ToolContent(kind = "code", language = "kotlin", text = "val filters = listOf(ALL, QUESTIONS, REVIEWS, WORK)")),
                    ),
                ),
            ),
        )

        // 收件箱筛选示例会话。
        val inboxSession = Session(
            id = "s-tnt-mobile-inbox",
            title = "Build inbox filter",
            repo = "tnt-mobile",
            repoOwner = "jetbrains",
            projectId = "tnt-mobile",
            status = SessionStatus.Running,
            unread = true,
            createdAt = now - 1 * HOUR,
            updatedAt = now - 30 * MIN,
            agentId = "claude-code",
            modelId = "claude-opus-5-5",
            effort = "High",
            added = 54,
            removed = 9,
            workingDir = "/workspaces/tnt-mobile",
            chats = listOf(Chat("chat-inbox-1", "Build inbox filter", listOf(inboxTurn))),
            activeChatId = "chat-inbox-1",
            plan = listOf(
                PlanEntry("Read the existing inbox screen", PlanStatus.Completed),
                PlanEntry("Add filter chips for type and project", PlanStatus.InProgress),
                PlanEntry("Persist the selected filter", PlanStatus.Pending),
            ),
            toolCallCount = 2,
            directory = "/workspaces/tnt-mobile",
        )

        // 已归档示例会话。
        val archiveSession = Session(
            id = "s-petclinic-archive",
            title = "Clean up Docker compose",
            repo = "petclinic",
            repoOwner = "darthweirdo",
            projectId = "petclinic",
            status = SessionStatus.Done,
            archived = true,
            unread = false,
            createdAt = now - 7 * DAY,
            updatedAt = now - 7 * DAY + 1 * HOUR,
            agentId = "junie",
            modelId = "junie-2-2",
            effort = "Low",
            added = 6,
            removed = 14,
            workingDir = "/workspaces/petclinic",
            chats = listOf(
                Chat(
                    "chat-archive-1",
                    "Clean up Docker compose",
                    listOf(
                        Turn(
                            id = "turn-archive-1",
                            userMessage = "Clean up the docker compose file and remove unused services",
                            startedAt = now - 7 * DAY,
                            durationMs = 22_000,
                            state = TurnState.Completed,
                            parts = listOf(
                                ResponsePart.Markdown(
                                    id = "p-archive-m1",
                                    content = "Removed the unused `adminer` and `mailhog` services from `docker-compose.yml` and kept the database healthcheck.",
                                ),
                            ),
                        ),
                    ),
                ),
            ),
            activeChatId = "chat-archive-1",
            durationMs = 22_000,
            toolCallCount = 2,
            directory = "/workspaces/petclinic",
        )

        // 远程会话示例的对话轮次。
        val remoteTurn = Turn(
            id = "turn-remote-1",
            userMessage = "Improve the remote pairing instructions",
            startedAt = now - 2 * DAY,
            durationMs = 31_000,
            state = TurnState.Completed,
            parts = listOf(
                ResponsePart.Tool(
                    id = "p-remote-t1",
                    toolCall = ToolCall(
                        id = "tool-remote-1",
                        toolName = "read_file",
                        displayName = "Read file",
                        invocationMessage = "read src/remote/PairingInstructions.kt",
                        status = ToolStatus.Completed,
                        success = true,
                        content = listOf(ToolContent(kind = "code", language = "kotlin", text = "fun pairingInstructions(): List<String> = listOf(...)")),
                    ),
                ),
                ResponsePart.Markdown(
                    id = "p-remote-m1",
                    content = "Updated the pairing guide to mention **Allow remote connections** in the IDE settings and to show discovered hosts before pairing.",
                ),
            ),
        )

        // 远程会话示例。
        val remoteSession = Session(
            id = "s-remote-pairing",
            title = "Improve remote pairing",
            repo = "tnt-mobile",
            repoOwner = "jetbrains",
            projectId = "tnt-mobile",
            status = SessionStatus.Done,
            unread = false,
            createdAt = now - 2 * DAY - 1 * HOUR,
            updatedAt = now - 2 * DAY,
            agentId = "claude-code",
            modelId = "claude-sonnet-5-5",
            effort = "Medium",
            added = 14,
            removed = 6,
            origin = "remote",
            workingDir = "/Users/me/Projects/tnt-mobile",
            chats = listOf(Chat("chat-remote-1", "Improve remote pairing", listOf(remoteTurn))),
            activeChatId = "chat-remote-1",
            durationMs = 31_000,
            toolCallCount = 1,
            directory = "/Users/me/Projects/tnt-mobile",
        )


        // 远程演示会话 A–E。
        val remoteDemoA = Session(
            id = "s-remote-demo-a",
            title = "Java EE 课程设计提交历史与版本标签",
            repo = "demo",
            repoOwner = "linan",
            projectId = "demo",
            status = SessionStatus.Idle,
            unread = false,
            createdAt = now - 2 * DAY,
            updatedAt = now - 2 * DAY,
            agentId = "claude-code",
            modelId = "claude-opus-5-5",
            effort = "High",
            origin = "remote",
            workingDir = "/home/lin/projects/demo",
            chats = listOf(Chat("chat-remote-demo-a", "Java EE 课程设计提交历史与版本标签")),
            activeChatId = "chat-remote-demo-a",
            directory = "/home/lin/projects/demo",
            cost = 17.16,
        )
        val remoteDemoB = Session(
            id = "s-remote-demo-b",
            title = "Greet the user",
            repo = "demo",
            repoOwner = "linan",
            projectId = "demo",
            status = SessionStatus.Idle,
            unread = false,
            createdAt = now - 60 * DAY,
            updatedAt = now - 60 * DAY,
            agentId = "codex",
            modelId = "gpt-6-1-sol",
            effort = "Medium",
            origin = "remote",
            workingDir = "/home/lin/projects/demo",
            chats = listOf(Chat("chat-remote-demo-b", "Greet the user")),
            activeChatId = "chat-remote-demo-b",
            directory = "/home/lin/projects/demo",
        )
        val remoteDemoC = Session(
            id = "s-remote-demo-c",
            title = "hi",
            repo = "demo",
            repoOwner = "linan",
            projectId = "demo",
            status = SessionStatus.Idle,
            unread = false,
            createdAt = now - 61 * DAY,
            updatedAt = now - 61 * DAY,
            agentId = "codex",
            modelId = "gpt-6-1-sol",
            effort = "Medium",
            origin = "remote",
            workingDir = "/home/lin/projects/demo",
            chats = listOf(Chat("chat-remote-demo-c", "hi")),
            activeChatId = "chat-remote-demo-c",
            directory = "/home/lin/projects/demo",
        )

        val remoteDemoD = Session(
            id = "s-remote-demo-d",
            title = "Fix loan overdue calculation",
            repo = "demo",
            repoOwner = "linan",
            projectId = "demo",
            status = SessionStatus.Running,
            unread = true,
            createdAt = now - 1 * HOUR,
            updatedAt = now - 20 * MIN,
            agentId = "claude-code",
            modelId = "claude-opus-5-5",
            effort = "High",
            origin = "remote",
            workingDir = "/home/lin/projects/demo",
            chats = listOf(Chat("chat-remote-demo-d", "Fix loan overdue calculation")),
            activeChatId = "chat-remote-demo-d",
            directory = "/home/lin/projects/demo",
            cost = 3.42,
        )
        val remoteDemoE = Session(
            id = "s-remote-demo-e",
            title = "Write unit tests for attendance module",
            repo = "demo",
            repoOwner = "linan",
            projectId = "demo",
            status = SessionStatus.WaitingForInput,
            unread = true,
            createdAt = now - 4 * HOUR,
            updatedAt = now - 40 * MIN,
            agentId = "claude-code",
            modelId = "claude-sonnet-5-5",
            effort = "Medium",
            origin = "remote",
            workingDir = "/home/lin/projects/demo",
            chats = listOf(Chat("chat-remote-demo-e", "Write unit tests for attendance module")),
            activeChatId = "chat-remote-demo-e",
            directory = "/home/lin/projects/demo",
            cost = 1.08,
        )

        return listOf(
            remoteDemoA,
            remoteDemoB,
            remoteDemoC,
            remoteDemoD,
            remoteDemoE,
            paymentSession,
            storeSession,
            oauthSession,
            inboxSession,
            docsSession,
            archiveSession,
            remoteSession,
        )
    }

    // 辅助扩展函数（当前直接返回原对象/副本）。
    private fun Session.workingDirFallback(): Session = this
    /** 辅助扩展函数：返回原会话副本。 */
    private fun Session.copyWorkingDir(): Session = copy()

    const val DAY = 24L * 60 * 60 * 1000
    const val HOUR = 60L * 60 * 1000
    const val MIN = 60L * 1000

    /** 演示用的文件内容，供聊天里点击文件链接时预览。 */
    fun fileContent(path: String): String? {
        val name = path.substringAfterLast('/')
        return when (name) {
            "IMPORTANT.md" -> "# IMPORTANT\n\nThis repository contains the payment service.\n\n## Rules\n\n- Retries must reuse the same idempotency key.\n- Never retry a request without a bounded backoff.\n"
            "PaymentService.kt" -> "class PaymentService {\n    fun charge(order: Order) {\n        // 读取幂等键并在重试时复用\n    }\n}\n"
            else -> null
        }
    }
}
