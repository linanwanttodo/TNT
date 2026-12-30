package com.barezen.tnt.protocol

// 错误分类：与 Air 手机端反编译出的 89 个 *Exception 类型一一对应。
// 每个枚举项保留 wire 名（去 Exception 后缀）与默认用户提示，用于把网络/协议失败翻译成可读文案。
// 参考来源：~/桌面/air/phone-jadx/sources/cloud/jetbrains/air/mobile/**/*Exception*.java

/** 错误类型枚举：wire 名为 Air 原始类名去掉 Exception 后缀。 */
enum class TntError(val wire: String, val message: String, val retryable: Boolean) {
    ACP_CONNECTION_CLOSED("AcpConnectionClosed", "ACP Connection Closed", true),
    ACP_JSON_RPC("AcpJsonRpc", "ACP Json RPC", false),
    ACP_MESSAGE_TOO_LARGE("AcpMessageTooLarge", "ACP Message Too Large", false),
    ACP_REQUEST_NOT_SENT("AcpRequestNotSent", "ACP Request Not Sent", false),
    AGENT_SPAWNER_EMPTY_TASK("AgentSpawnerEmptyTask", "Agent Spawner Empty Task", false),
    AGENT_SPAWNER_HTTP("AgentSpawnerHttp", "Agent Spawner HTTP", false),
    AHP_BOUNDED_RESPONSE_UNAVAILABLE("AhpBoundedResponseUnavailable", "AHP Bounded Response Unavailable", true),
    AHP_CAPABILITY_OFF("AhpCapabilityOff", "AHP Capability Off", false),
    AHP_CHANNEL_ACTIONS_UNDECODABLE("AhpChannelActionsUndecodable", "AHP Channel Actions Undecodable", false),
    AHP_CHANNEL_UNDECODABLE("AhpChannelUndecodable", "AHP Channel Undecodable", false),
    AHP_CHANNEL_UNSERVABLE("AhpChannelUnservable", "AHP Channel Unservable", false),
    AHP_CONNECTION_CLOSED("AhpConnectionClosed", "AHP Connection Closed", true),
    AHP_GRANT_TIMEOUT("AhpGrantTimeout", "AHP Grant Timeout", true),
    AHP_PROJECT_CATALOGUE_MISSING("AhpProjectCatalogueMissing", "AHP Project Catalogue Missing", false),
    AHP_PROJECT_CATALOGUE_PROTOCOL("AhpProjectCatalogueProtocol", "AHP Project Catalogue Protocol", false),
    AHP_PROMPT_TOO_LARGE("AhpPromptTooLarge", "AHP Prompt Too Large", false),
    AHP_PROTOCOL_VERSION_REFUSED("AhpProtocolVersionRefused", "AHP Protocol Version Refused", false),
    AHP_REQUEST_NOT_SENT("AhpRequestNotSent", "AHP Request Not Sent", false),
    AHP_REQUEST_TIMEOUT("AhpRequestTimeout", "AHP Request Timeout", true),
    AHP_RESPONSE_TOO_LARGE("AhpResponseTooLarge", "AHP Response Too Large", false),
    AHP_RPC("AhpRpc", "AHP RPC", false),
    AHP_SOCKET_OPEN_TIMEOUT("AhpSocketOpenTimeout", "AHP Socket Open Timeout", true),
    AI_CREDIT_LIMIT_NOT_UPDATED("AiCreditLimitNotUpdated", "AI Credit Limit Not Updated", false),
    AI_MANAGEMENT_HTTP("AiManagementHttp", "AI Management HTTP", false),
    AI_PLATFORM_AUTH_UNAVAILABLE("AiPlatformAuthUnavailable", "AI Platform Auth Unavailable", true),
    AIR_PAIR("AirPair", "Air Pair", false),
    AIR_PAIR_SOCKET_AUTH("AirPairSocketAuth", "Air Pair Socket Auth", true),
    AIR_PAIR_SOCKET_EVICTED("AirPairSocketEvicted", "Air Pair Socket Evicted", true),
    AIR_PAIR_UNREADABLE_BODY("AirPairUnreadableBody", "Air Pair Unreadable Body", false),
    ATTACH_TIMEOUT("AttachTimeout", "Attach Timeout", true),
    AUTHENTICATION("Authentication", "Authentication", false),
    AUTOMATIONS_HTTP("AutomationsHttp", "Automations HTTP", false),
    CONNECTIVITY_LOST("ConnectivityLost", "Connectivity Lost", true),
    E2EE("E2ee", "E2EE", false),
    E2EE_HANDSHAKE("E2eeHandshake", "E2EE Handshake", false),
    E2EE_TRANSPORT("E2eeTransport", "E2EE Transport", true),
    FEEDBACK_REFUSED("FeedbackRefused", "Feedback Refused", false),
    FORMS_FEEDBACK_RATE_LIMITED("FormsFeedbackRateLimited", "Forms Feedback Rate Limited", false),
    FORMS_FEEDBACK_REFUSED("FormsFeedbackRefused", "Forms Feedback Refused", false),
    IJ_AIR_ACTION_REJECTED("IjAirActionRejected", "Ij Air Action Rejected", false),
    IJ_AIR_ARCHIVE_TIMEOUT("IjAirArchiveTimeout", "Ij Air Archive Timeout", true),
    IJ_AIR_CHAT_GONE("IjAirChatGone", "Ij Air Chat Gone", false),
    IJ_AIR_CONNECT_REQUEST_DECLINED("IjAirConnectRequestDeclined", "Ij Air Connect Request Declined", false),
    IJ_AIR_CONNECT_REQUEST_SUPERSEDED("IjAirConnectRequestSuperseded", "Ij Air Connect Request Superseded", false),
    IJ_AIR_CONTROL_TIMEOUT("IjAirControlTimeout", "Ij Air Control Timeout", true),
    IJ_AIR_DRAFT_FAILED("IjAirDraftFailed", "Ij Air Draft Failed", false),
    IJ_AIR_DRAFT_UNAVAILABLE("IjAirDraftUnavailable", "Ij Air Draft Unavailable", true),
    IJ_AIR_ECHO_TIMEOUT("IjAirEchoTimeout", "Ij Air Echo Timeout", true),
    IJ_AIR_FIRST_TURN_UNCONFIRMED("IjAirFirstTurnUnconfirmed", "Ij Air First Turn Unconfirmed", false),
    IJ_AIR_IDE_FORGOTTEN("IjAirIdeForgotten", "Ij Air Ide Forgotten", false),
    IJ_AIR_LEG_DROPPED("IjAirLegDropped", "Ij Air Leg Dropped", false),
    IJ_AIR_LEG_SUPERSEDED("IjAirLegSuperseded", "Ij Air Leg Superseded", false),
    IJ_AIR_LINK_UNAVAILABLE("IjAirLinkUnavailable", "Ij Air Link Unavailable", true),
    IJ_AIR_NO_CHAT("IjAirNoChat", "Ij Air No Chat", false),
    IJ_AIR_NOT_DELIVERED("IjAirNotDelivered", "Ij Air Not Delivered", true),
    IJ_AIR_OFFER_CONNECTION_GONE("IjAirOfferConnectionGone", "Ij Air Offer Connection Gone", false),
    IJ_AIR_OUTCOME_UNKNOWN("IjAirOutcomeUnknown", "Ij Air Outcome Unknown", false),
    IJ_AIR_PROJECT_CLOSED("IjAirProjectClosed", "Ij Air Project Closed", true),
    IJ_AIR_READ_MARK_TIMEOUT("IjAirReadMarkTimeout", "Ij Air Read Mark Timeout", true),
    IJ_AIR_RENAME_TIMEOUT("IjAirRenameTimeout", "Ij Air Rename Timeout", true),
    IJ_AIR_REOPEN_TIMEOUT("IjAirReopenTimeout", "Ij Air Reopen Timeout", true),
    IJ_AIR_SESSION_GONE("IjAirSessionGone", "Ij Air Session Gone", false),
    IJ_AIR_START_STOPPED("IjAirStartStopped", "Ij Air Start Stopped", false),
    IJ_AIR_START_TIMEOUT("IjAirStartTimeout", "Ij Air Start Timeout", true),
    IJ_AIR_STRAY_CANCELLATION("IjAirStrayCancellation", "Ij Air Stray Cancellation", false),
    IJ_AIR_UPDATE_REQUIRED("IjAirUpdateRequired", "Ij Air Update Required", false),
    NETWORK_UNAVAILABLE("NetworkUnavailable", "Network Unavailable", true),
    NO_AI_ACCESS("NoAiAccess", "No AI Access", false),
    NOT_AUTHENTICATED("NotAuthenticated", "Not Authenticated", false),
    ORG_CREDITS_TIMEOUT("OrgCreditsTimeout", "Org Credits Timeout", true),
    PROMPT_FILES_UNAVAILABLE("PromptFilesUnavailable", "Prompt Files Unavailable", true),
    QUEUED_MESSAGE_ATTACH("QueuedMessageAttach", "Queued Message Attach", false),
    REFUSED_FOLLOW_UP_CLEANUP("RefusedFollowUpCleanup", "Refused Follow Up Cleanup", false),
    RESPONSE_BODY_LIMIT("ResponseBodyLimit", "Response Body Limit", false),
    SEND_UNAVAILABLE("SendUnavailable", "Send Unavailable", true),
    SESSION_NOT_CONNECTED("SessionNotConnected", "Session Not Connected", false),
    SESSION_SWAPPED("SessionSwapped", "Session Swapped", false),
    STUCK_SESSION("StuckSession", "Stuck Session", false),
    TASK_ATTACHMENT_ENCODING("TaskAttachmentEncoding", "Task Attachment Encoding", false),
    TASK_ATTACHMENT_READ("TaskAttachmentRead", "Task Attachment Read", false),
    TASK_ATTACHMENT_UPLOAD("TaskAttachmentUpload", "Task Attachment Upload", false),
    TASK_DELETION_CHANGED("TaskDeletionChanged", "Task Deletion Changed", false),
    TOKEN_WAIT_TIMEOUT("TokenWaitTimeout", "Token Wait Timeout", true),
    TRANSIENT_HTTP_STATUS("TransientHttpStatus", "Transient HTTP Status", true),
    TRANSPORT_FAILURE("TransportFailure", "Transport Failure", true),
    TUBE_INFLATE("TubeInflate", "Tube Inflate", false),
    UNGRANTABLE_PROTOCOL("UngrantableProtocol", "Ungrantable Protocol", false),
    UPLOAD_REFUSED("UploadRefused", "Upload Refused", false),
    VCS_CALL("VcsCall", "VCS Call", false),
    VCS_COMPARISON_READ("VcsComparisonRead", "VCS Comparison Read", false);
}

/** 错误分类与文案解析工具。 */
object TntErrors {
    /** 按 wire 名查找错误类型，未命中时返回 null。 */
    fun byWire(wire: String): TntError? = TntError.values().firstOrNull { it.wire == wire }

    /** 把 HTTP 状态码、JSON-RPC 错误码与异常文本映射到最近的 TntError。 */
    fun classify(httpStatus: Int?, rpcCode: Int?, message: String?): TntError {
        val text = message.orEmpty()
        // JSON-RPC 错误码优先：AHP 自定义码与协议标准码分别映射。
        when (rpcCode) {
            -32005 -> return TntError.AHP_PROTOCOL_VERSION_REFUSED
            -32009 -> return TntError.AHP_CAPABILITY_OFF
            -32004 -> return TntError.IJ_AIR_CONTROL_TIMEOUT
            -32601 -> return TntError.ACP_JSON_RPC
            -32600 -> return TntError.ACP_JSON_RPC
        }
        // 文本关键字匹配常见失败原因。
        if (text.contains("timeout", true)) return TntError.AHP_REQUEST_TIMEOUT
        if (text.contains("too large", true)) return TntError.AHP_RESPONSE_TOO_LARGE
        if (text.contains("prompt", true) && text.contains("large", true)) return TntError.AHP_PROMPT_TOO_LARGE
        if (text.contains("connection", true)) return TntError.AHP_CONNECTION_CLOSED
        if (text.contains("unauthor", true) || text.contains("401", true)) return TntError.NOT_AUTHENTICATED
        if (text.contains("network", true) || text.contains("unreachable", true)) return TntError.NETWORK_UNAVAILABLE
        // HTTP 状态码兜底映射。
        when (httpStatus) {
            401, 403 -> return TntError.NOT_AUTHENTICATED
            408, 504 -> return TntError.AHP_REQUEST_TIMEOUT
            413 -> return TntError.RESPONSE_BODY_LIMIT
            429 -> return TntError.TRANSIENT_HTTP_STATUS
            in 500..599 -> return TntError.TRANSIENT_HTTP_STATUS
        }
        return TntError.TRANSPORT_FAILURE
    }
}
