# AHP DTO 字段表（自动抽取自 intellij.air.mobile.ahp.jar）

## ActionEnvelope

- `channel` : `String`
- `action` : `StateAction`
- `serverSeq` : `long`
- `origin` : `ActionOrigin`
- `rejectionReason` : `String`

## ActionOrigin

- `clientId` : `String`
- `clientSeq` : `long`

## ActionType

- `rawValue` : `String`

## AgentInfo

- `provider` : `String`
- `displayName` : `String`
- `description` : `String`
- `models` : `List<SessionModelInfo>`
- `protectedResources` : `List<ProtectedResourceMetadata>`
- `customizations` : `List<Customization>`
- `capabilities` : `AgentCapabilities`

## ChangesSummary

- `additions` : `Long`
- `deletions` : `Long`
- `files` : `Long`

## Changeset

- `label` : `String`
- `uriTemplate` : `String`
- `description` : `String`
- `changeKind` : `String`
- `capabilities` : `ChangesetCapabilities`

## ChangesetCapabilities

- `review` : `Map<String, JsonElement>`

## ChangesetClearedAction

- `type` : `String`

## ChangesetContentChangedAction

- `type` : `String`
- `files` : `List<ChangesetFile>`
- `operations` : `List<ChangesetOperation>`

## ChangesetFile

- `id` : `String`
- `edit` : `FileEdit`
- `reviewed` : `Boolean`
- `meta` : `Map<String, JsonElement>`

## ChangesetFileRemovedAction

- `type` : `String`
- `fileId` : `String`

## ChangesetFileSetAction

- `type` : `String`
- `file` : `ChangesetFile`

## ChangesetFilesReviewChangedAction

- `type` : `String`
- `files` : `List<String>`
- `reviewed` : `boolean`

## ChangesetOperation

- `id` : `String`
- `label` : `String`
- `description` : `String`
- `scopes` : `List<ChangesetOperationScope>`
- `confirmation` : `StringOrMarkdown`
- `icon` : `String`
- `group` : `String`
- `status` : `String`
- `error` : `ErrorInfo`

## ChangesetOperationFollowUp

- `content` : `ContentRef`
- `external` : `Boolean`

## ChangesetOperationRangeTarget

- `resource` : `String`
- `side` : `String`
- `range` : `TextRange`
- `kind` : `String`

## ChangesetOperationResourceTarget

- `resource` : `String`
- `side` : `String`
- `kind` : `String`

## ChangesetOperationScope

- `rawValue` : `String`

## ChangesetOperationStatus

- `rawValue` : `String`

## ChangesetOperationStatusChangedAction

- `type` : `String`
- `operationId` : `String`
- `status` : `String`
- `error` : `ErrorInfo`

## ChangesetOperationTarget

- `value` : `ChangesetOperationResourceTarget`

## ChangesetOperationsChangedAction

- `type` : `String`
- `operations` : `List<ChangesetOperation>`

## ChangesetState

- `status` : `String`
- `error` : `ErrorInfo`
- `files` : `List<ChangesetFile>`
- `operations` : `List<ChangesetOperation>`

## ChangesetStatus

- `rawValue` : `String`

## ChangesetStatusChangedAction

- `type` : `String`
- `status` : `String`
- `error` : `ErrorInfo`

## ChatActivityChangedAction

- `type` : `String`
- `activity` : `String`

## ChatBackgroundWorkRemovedAction

- `type` : `String`
- `id` : `String`

## ChatBackgroundWorkSetAction

- `type` : `String`
- `work` : `BackgroundWork`

## ChatCanvasesChangedAction

- `type` : `String`
- `canvases` : `List<CanvasReference>`

## ChatChangesetsChangedAction

- `type` : `String`
- `changesets` : `List<Changeset>`

## ChatDeltaAction

- `type` : `String`
- `turnId` : `String`
- `partId` : `String`
- `content` : `String`
- `meta` : `Map<String, JsonElement>`

## ChatDraftChangedAction

- `type` : `String`
- `draft` : `Message`

## ChatErrorAction

- `type` : `String`
- `turnId` : `String`
- `duration` : `long`
- `part` : `ErrorResponsePart`
- `meta` : `Map<String, JsonElement>`

## ChatInputAnswerChangedAction

- `type` : `String`
- `requestId` : `String`
- `questionId` : `String`
- `answer` : `ChatInputAnswer`

## ChatInputAnswerDraft

- `value` : `ChatInputAnswered`

## ChatInputAnswerSkipped

- `value` : `ChatInputSkipped`

## ChatInputAnswerValueBoolean

- `value` : `ChatInputBooleanAnswerValue`

## ChatInputAnswerValueKind

- `rawValue` : `String`

## ChatInputAnswerValueNumber

- `value` : `ChatInputNumberAnswerValue`

## ChatInputAnswerValueSelected

- `value` : `ChatInputSelectedAnswerValue`

## ChatInputAnswerValueSelectedMany

- `value` : `ChatInputSelectedManyAnswerValue`

## ChatInputAnswerValueText

- `value` : `ChatInputTextAnswerValue`

## ChatInputAnswerValueUnknown

- `raw` : `JsonObject`

## ChatInputAnswered

- `state` : `ChatInputAnswerState`
- `value` : `ChatInputAnswerValue`

## ChatInputBooleanAnswerValue

- `kind` : `String`
- `value` : `boolean`

## ChatInputBooleanQuestion

- `id` : `String`
- `title` : `String`
- `message` : `String`
- `required` : `Boolean`
- `kind` : `String`
- `defaultValue` : `Boolean`

## ChatInputCompletedAction

- `type` : `String`
- `requestId` : `String`
- `response` : `ChatInputResponseKind`
- `answers` : `Map<String, ChatInputAnswer>`

## ChatInputMultiSelectQuestion

- `id` : `String`
- `title` : `String`
- `message` : `String`
- `required` : `Boolean`
- `kind` : `String`
- `options` : `List<ChatInputOption>`
- `allowFreeformInput` : `Boolean`
- `min` : `Long`
- `max` : `Long`

## ChatInputNumberAnswerValue

- `kind` : `String`
- `value` : `double`

## ChatInputNumberQuestion

- `id` : `String`
- `title` : `String`
- `message` : `String`
- `required` : `Boolean`
- `kind` : `String`
- `min` : `Double`
- `max` : `Double`
- `defaultValue` : `Double`

## ChatInputOption

- `id` : `String`
- `label` : `String`
- `description` : `String`
- `recommended` : `Boolean`

## ChatInputQuestionBoolean

- `value` : `ChatInputBooleanQuestion`

## ChatInputQuestionKind

- `rawValue` : `String`

## ChatInputQuestionMultiSelect

- `value` : `ChatInputMultiSelectQuestion`

## ChatInputQuestionNumber

- `value` : `ChatInputNumberQuestion`

## ChatInputQuestionSingleSelect

- `value` : `ChatInputSingleSelectQuestion`

## ChatInputQuestionText

- `value` : `ChatInputTextQuestion`

## ChatInputQuestionUnknown

- `raw` : `JsonObject`

## ChatInputRequest

- `id` : `String`
- `message` : `String`
- `url` : `String`
- `questions` : `List<ChatInputQuestion>`
- `answers` : `Map<String, ChatInputAnswer>`

## ChatInputRequestedAction

- `type` : `String`
- `request` : `ChatInputRequest`

## ChatInputSelectedAnswerValue

- `kind` : `String`
- `value` : `String`
- `freeformValues` : `List<String>`

## ChatInputSelectedManyAnswerValue

- `kind` : `String`
- `value` : `List<String>`
- `freeformValues` : `List<String>`

## ChatInputSingleSelectQuestion

- `id` : `String`
- `title` : `String`
- `message` : `String`
- `required` : `Boolean`
- `kind` : `String`
- `options` : `List<ChatInputOption>`
- `allowFreeformInput` : `Boolean`

## ChatInputSkipped

- `state` : `ChatInputAnswerState`
- `freeformValues` : `List<String>`

## ChatInputTextAnswerValue

- `kind` : `String`
- `value` : `String`

## ChatInputTextQuestion

- `id` : `String`
- `title` : `String`
- `message` : `String`
- `required` : `Boolean`
- `kind` : `String`
- `format` : `String`
- `min` : `Long`
- `max` : `Long`
- `defaultValue` : `String`

## ChatIsArchivedChangedAction

- `type` : `String`
- `isArchived` : `boolean`

## ChatIsReadChangedAction

- `type` : `String`
- `isRead` : `boolean`

## ChatMovableChangedAction

- `type` : `String`
- `movable` : `boolean`

## ChatMoveDestinationKind

- `rawValue` : `String`

## ChatMoveDestinationNewSession

- `value` : `ChatMoveToNewSessionDestination`

## ChatMoveDestinationSession

- `value` : `ChatMoveToSessionDestination`

## ChatMoveDestinationUnknown

- `raw` : `JsonObject`

## ChatMoveToNewSessionDestination

- `kind` : `String`

## ChatMoveToSessionDestination

- `kind` : `String`
- `session` : `String`
- `after` : `String`

## ChatOrigin

- `value` : `ChatOriginUser`
- `raw` : `JsonObject`

## ChatOriginFork

- `kind` : `String`
- `chat` : `String`
- `turnId` : `String`

## ChatOriginKind

- `rawValue` : `String`

## ChatOriginSideChat

- `kind` : `String`
- `chat` : `String`
- `turnId` : `String`
- `selection` : `SideChatSelection`

## ChatOriginTool

- `kind` : `String`
- `chat` : `String`
- `toolCallId` : `String`

## ChatOriginUser

- `kind` : `String`

## ChatPendingMessageRemovedAction

- `type` : `String`
- `kind` : `PendingMessageKind`
- `id` : `String`

## ChatPendingMessageSetAction

- `type` : `String`
- `kind` : `PendingMessageKind`
- `id` : `String`
- `message` : `Message`

## ChatQueuedMessagesReorderedAction

- `type` : `String`
- `order` : `List<String>`

## ChatReasoningAction

- `type` : `String`
- `turnId` : `String`
- `partId` : `String`
- `content` : `String`
- `meta` : `Map<String, JsonElement>`

## ChatResponsePartAction

- `type` : `String`
- `turnId` : `String`
- `part` : `ResponsePart`
- `meta` : `Map<String, JsonElement>`

## ChatSourceFork

- `value` : `ForkChatSource`

## ChatSourceKind

- `rawValue` : `String`

## ChatSourceSideChat

- `value` : `SideChatSource`

## ChatSourceUnknown

- `raw` : `JsonObject`

## ChatState

- `resource` : `String`
- `title` : `String`
- `status` : `int`
- `activity` : `String`
- `modifiedAt` : `String`
- `changes` : `ChangesSummary`
- `origin` : `ChatOrigin`
- `movable` : `Boolean`
- `interactivity` : `ChatInteractivity`
- `workingDirectories` : `List<String>`
- `changesets` : `List<Changeset>`
- `backgroundWork` : `List<BackgroundWork>`
- `canvases` : `List<CanvasReference>`
- `turns` : `List<Turn>`
- `turnsNextCursor` : `String`
- `activeTurn` : `ActiveTurn`
- `steeringMessage` : `PendingMessage`
- `queuedMessages` : `List<PendingMessage>`
- `draft` : `Message`
- `meta` : `Map<String, JsonElement>`

## ChatSummary

- `resource` : `String`
- `title` : `String`
- `status` : `int`
- `activity` : `String`
- `modifiedAt` : `String`
- `changes` : `ChangesSummary`
- `origin` : `ChatOrigin`
- `movable` : `Boolean`
- `interactivity` : `ChatInteractivity`
- `workingDirectories` : `List<String>`

## ChatToolCallAuthRequiredAction

- `turnId` : `String`
- `toolCallId` : `String`
- `meta` : `Map<String, JsonElement>`
- `type` : `String`
- `auth` : `McpAuthRequirement`

## ChatToolCallAuthResolvedAction

- `turnId` : `String`
- `toolCallId` : `String`
- `meta` : `Map<String, JsonElement>`
- `type` : `String`

## ChatToolCallCompleteAction

- `turnId` : `String`
- `toolCallId` : `String`
- `meta` : `Map<String, JsonElement>`
- `type` : `String`
- `result` : `ToolCallResult`
- `requiresResultConfirmation` : `Boolean`

## ChatToolCallConfirmedAction

- `type` : `String`
- `turnId` : `String`
- `toolCallId` : `String`
- `approved` : `boolean`
- `confirmed` : `String`
- `editedToolInput` : `String`
- `reason` : `ToolCallCancellationReason`
- `userSuggestion` : `Message`
- `reasonMessage` : `StringOrMarkdown`
- `selectedOptionId` : `String`
- `meta` : `Map<String, JsonElement>`

## ChatToolCallContentChangedAction

- `turnId` : `String`
- `toolCallId` : `String`
- `meta` : `Map<String, JsonElement>`
- `type` : `String`
- `content` : `List<ToolResultContent>`

## ChatToolCallDeltaAction

- `turnId` : `String`
- `toolCallId` : `String`
- `meta` : `Map<String, JsonElement>`
- `type` : `String`
- `content` : `String`
- `invocationMessage` : `StringOrMarkdown`

## ChatToolCallReadyAction

- `turnId` : `String`
- `toolCallId` : `String`
- `meta` : `Map<String, JsonElement>`
- `type` : `String`
- `contributor` : `ToolCallContributor`
- `intention` : `String`
- `invocationMessage` : `StringOrMarkdown`
- `toolInput` : `ToolInput`
- `confirmationTitle` : `StringOrMarkdown`
- `riskAssessment` : `ToolCallRiskAssessment`
- `edits` : `FileEditCollection`
- `editable` : `Boolean`
- `confirmed` : `String`
- `options` : `List<ConfirmationOption>`

## ChatToolCallResultConfirmedAction

- `turnId` : `String`
- `toolCallId` : `String`
- `meta` : `Map<String, JsonElement>`
- `type` : `String`
- `approved` : `boolean`

## ChatToolCallStartAction

- `turnId` : `String`
- `toolCallId` : `String`
- `meta` : `Map<String, JsonElement>`
- `type` : `String`
- `toolName` : `String`
- `displayName` : `String`
- `intention` : `String`
- `contributor` : `ToolCallContributor`

## ChatTruncatedAction

- `type` : `String`
- `turnId` : `String`

## ChatTurnCancelledAction

- `type` : `String`
- `turnId` : `String`
- `duration` : `long`
- `meta` : `Map<String, JsonElement>`

## ChatTurnCompleteAction

- `type` : `String`
- `turnId` : `String`
- `duration` : `long`
- `meta` : `Map<String, JsonElement>`

## ChatTurnResumeAction

- `type` : `String`
- `turnId` : `String`

## ChatTurnStartedAction

- `type` : `String`
- `turnId` : `String`
- `startedAt` : `String`
- `message` : `Message`
- `queuedMessageId` : `String`
- `meta` : `Map<String, JsonElement>`

## ChatTurnsLoadedAction

- `type` : `String`
- `turns` : `List<Turn>`
- `turnsNextCursor` : `String`

## ChatUsageAction

- `type` : `String`
- `turnId` : `String`
- `usage` : `UsageInfo`
- `meta` : `Map<String, JsonElement>`

## ChatWorkingDirectoryRemovedAction

- `type` : `String`
- `directory` : `String`

## ChatWorkingDirectorySetAction

- `type` : `String`
- `directory` : `String`

## CreateSessionParams

- `channel` : `String`
- `meta` : `Map<String, JsonElement>`
- `provider` : `String`
- `workingDirectories` : `List<String>`
- `config` : `Map<String, JsonElement>`
- `activeClient` : `SessionActiveClient`
- `progressToken` : `String`

## DispatchActionParams

- `channel` : `String`
- `clientSeq` : `long`
- `action` : `StateAction`

## FetchTurnsParams

- `channel` : `String`
- `meta` : `Map<String, JsonElement>`
- `cursor` : `String`

## InitializeParams

- `channel` : `String`
- `meta` : `Map<String, JsonElement>`
- `protocolVersions` : `List<String>`
- `clientId` : `String`
- `clientInfo` : `Implementation`
- `initialSubscriptions` : `List<String>`
- `locale` : `String`
- `capabilities` : `ClientCapabilities`

## ListSessionsParams

- `channel` : `String`
- `meta` : `Map<String, JsonElement>`
- `limit` : `Long`
- `cursor` : `String`

## ProjectInfo

- `uri` : `String`
- `displayName` : `String`

## SessionActiveClient

- `clientId` : `String`
- `displayName` : `String`
- `tools` : `List<ToolDefinition>`
- `customizations` : `List<ClientPluginCustomization>`

## SessionActiveClientRemovedAction

- `type` : `String`
- `clientId` : `String`

## SessionActiveClientSetAction

- `type` : `String`
- `activeClient` : `SessionActiveClient`

## SessionActivityChangedAction

- `type` : `String`
- `activity` : `String`

## SessionAddedParams

- `channel` : `String`
- `summary` : `SessionSummary`

## SessionChangesetsChangedAction

- `type` : `String`
- `changesets` : `List<Changeset>`

## SessionChatAddedAction

- `type` : `String`
- `summary` : `ChatSummary`

## SessionChatInputRequest

- `id` : `String`
- `chat` : `String`
- `kind` : `String`
- `request` : `ChatInputRequest`

## SessionChatRemovedAction

- `type` : `String`
- `chat` : `String`

## SessionChatSummary

- `resource` : `String`
- `title` : `String`
- `origin` : `ChatOrigin`
- `interactivity` : `ChatInteractivity`
- `status` : `SessionStatus`
- `changes` : `ChangesSummary`

## SessionChatUpdatedAction

- `type` : `String`
- `chat` : `String`
- `changes` : `PartialChatSummary`

## SessionChatsReorderedAction

- `type` : `String`
- `chats` : `List<String>`

## SessionConfigChangedAction

- `type` : `String`
- `config` : `Map<String, JsonElement>`
- `replace` : `Boolean`

## SessionConfigCompletionsParams

- `channel` : `String`
- `meta` : `Map<String, JsonElement>`
- `provider` : `String`
- `workingDirectory` : `String`
- `config` : `Map<String, JsonElement>`
- `property` : `String`
- `query` : `String`

## SessionConfigCompletionsResult

- `items` : `List<SessionConfigValueItem>`

## SessionConfigPropertySchema

- `type` : `String`
- `title` : `String`
- `description` : `String`
- `default` : `JsonElement`
- `enum` : `List<JsonElement>`
- `enumLabels` : `List<String>`
- `enumDescriptions` : `List<String>`
- `readOnly` : `Boolean`
- `items` : `ConfigPropertySchema`
- `minItems` : `Long`
- `maxItems` : `Long`
- `properties` : `Map<String, ConfigPropertySchema>`
- `required` : `List<String>`
- `additionalProperties` : `ConfigPropertySchema`
- `enumDynamic` : `Boolean`
- `sessionMutable` : `Boolean`

## SessionConfigSchema

- `type` : `String`
- `properties` : `Map<String, SessionConfigPropertySchema>`
- `required` : `List<String>`

## SessionConfigState

- `schema` : `SessionConfigSchema`
- `values` : `Map<String, JsonElement>`

## SessionConfigValueItem

- `value` : `String`
- `label` : `String`
- `description` : `String`

## SessionCreationFailedAction

- `type` : `String`
- `error` : `ErrorInfo`

## SessionCustomizationRemovedAction

- `type` : `String`
- `id` : `String`

## SessionCustomizationToggledAction

- `type` : `String`
- `id` : `String`
- `enablement` : `List<CustomizationEnablement>`

## SessionCustomizationUpdatedAction

- `type` : `String`
- `customization` : `Customization`

## SessionCustomizationsChangedAction

- `type` : `String`
- `customizations` : `List<Customization>`

## SessionDefaultChatChangedAction

- `type` : `String`
- `defaultChat` : `String`

## SessionInputNeededRemovedAction

- `type` : `String`
- `id` : `String`

## SessionInputNeededSetAction

- `type` : `String`
- `request` : `SessionInputRequest`

## SessionInputRequestChatInput

- `value` : `SessionChatInputRequest`

## SessionInputRequestKind

- `rawValue` : `String`

## SessionInputRequestToolAuthentication

- `value` : `SessionToolAuthenticationRequest`

## SessionInputRequestToolClientExecution

- `value` : `SessionToolClientExecutionRequest`

## SessionInputRequestToolConfirmation

- `value` : `SessionToolConfirmationRequest`

## SessionInputRequestUnknown

- `raw` : `JsonObject`

## SessionIsArchivedChangedAction

- `type` : `String`
- `isArchived` : `boolean`

## SessionIsReadChangedAction

- `type` : `String`
- `isRead` : `boolean`

## SessionLifecycle

- `rawValue` : `String`

## SessionMcpServerBackgroundRequestedAction

- `type` : `String`
- `id` : `String`

## SessionMcpServerStartRequestedAction

- `type` : `String`
- `id` : `String`

## SessionMcpServerStateChangedAction

- `type` : `String`
- `id` : `String`
- `state` : `McpServerState`
- `channel` : `String`

## SessionMcpServerStopRequestedAction

- `type` : `String`
- `id` : `String`

## SessionMetaChangedAction

- `type` : `String`
- `meta` : `Map<String, JsonElement>`

## SessionModelInfo

- `id` : `String`
- `provider` : `String`
- `name` : `String`
- `maxContextWindow` : `Long`
- `maxOutputTokens` : `Long`
- `maxPromptTokens` : `Long`
- `supportsVision` : `Boolean`
- `policyState` : `PolicyState`
- `configSchema` : `ConfigSchema`
- `meta` : `Map<String, JsonElement>`

## SessionOriginAutomation

- `value` : `AutomationSessionOrigin`

## SessionOriginKind

- `rawValue` : `String`

## SessionOriginUnknown

- `raw` : `JsonObject`

## SessionReadyAction

- `type` : `String`

## SessionRemovedParams

- `channel` : `String`
- `session` : `String`

## SessionServerToolsChangedAction

- `type` : `String`
- `tools` : `List<ToolDefinition>`

## SessionState

- `provider` : `String`
- `title` : `String`
- `status` : `int`
- `activity` : `String`
- `origin` : `SessionOrigin`
- `project` : `ProjectInfo`
- `workingDirectories` : `List<String>`
- `annotations` : `AnnotationsSummary`
- `lifecycle` : `String`
- `creationError` : `ErrorInfo`
- `serverTools` : `List<ToolDefinition>`
- `activeClients` : `List<SessionActiveClient>`
- `chats` : `List<ChatSummary>`
- `defaultChat` : `String`
- `config` : `SessionConfigState`
- `customizations` : `List<Customization>`
- `changesets` : `List<Changeset>`
- `inputNeeded` : `List<SessionInputRequest>`
- `meta` : `Map<String, JsonElement>`

## SessionStatus

- `rawValue` : `int`

## SessionSummary

- `provider` : `String`
- `title` : `String`
- `status` : `int`
- `activity` : `String`
- `origin` : `SessionOrigin`
- `project` : `ProjectInfo`
- `workingDirectories` : `List<String>`
- `annotations` : `AnnotationsSummary`
- `resource` : `String`
- `createdAt` : `String`
- `modifiedAt` : `String`
- `changes` : `ChangesSummary`
- `meta` : `Map<String, JsonElement>`
- `chats` : `List<SessionChatSummary>`
- `defaultChat` : `String`

## SessionSummaryChangedParams

- `channel` : `String`
- `session` : `String`
- `changes` : `PartialSessionSummary`

## SessionTitleChangedAction

- `type` : `String`
- `title` : `String`

## SessionToolAuthenticationRequest

- `id` : `String`
- `chat` : `String`
- `kind` : `String`
- `turnId` : `String`
- `toolCall` : `ToolCallAuthRequiredState`

## SessionToolClientExecutionRequest

- `id` : `String`
- `chat` : `String`
- `kind` : `String`
- `turnId` : `String`
- `clientId` : `String`
- `toolCall` : `ToolCallRunningState`

## SessionToolConfirmationRequest

- `id` : `String`
- `chat` : `String`
- `kind` : `String`
- `turnId` : `String`
- `toolCall` : `ToolCallConfirmationState`

## SessionWorkingDirectoryRemovedAction

- `type` : `String`
- `directory` : `String`

## SessionWorkingDirectoryReplacedAction

- `type` : `String`
- `directory` : `String`
- `replacement` : `String`

## SessionWorkingDirectorySetAction

- `type` : `String`
- `directory` : `String`

## SubscribeParams

- `channel` : `String`
- `meta` : `Map<String, JsonElement>`
- `delivery` : `SubscriptionDeliveryOptions`
- `view` : `SubscribeView`

## ToolCallAuthRequiredState

- `toolCallId` : `String`
- `toolName` : `String`
- `displayName` : `String`
- `intention` : `String`
- `contributor` : `ToolCallContributor`
- `meta` : `Map<String, JsonElement>`
- `invocationMessage` : `StringOrMarkdown`
- `toolInput` : `ToolInput`
- `confirmed` : `String`
- `selectedOption` : `ConfirmationOption`
- `status` : `String`
- `auth` : `McpAuthRequirement`
- `content` : `List<ToolResultContent>`

## ToolCallCancelledState

- `toolCallId` : `String`
- `toolName` : `String`
- `displayName` : `String`
- `intention` : `String`
- `contributor` : `ToolCallContributor`
- `meta` : `Map<String, JsonElement>`
- `invocationMessage` : `StringOrMarkdown`
- `toolInput` : `ToolInput`
- `status` : `String`
- `reason` : `ToolCallCancellationReason`
- `reasonMessage` : `StringOrMarkdown`
- `userSuggestion` : `Message`
- `selectedOption` : `ConfirmationOption`

## ToolCallClientContributor

- `kind` : `String`
- `clientId` : `String`

## ToolCallCompletedState

- `toolCallId` : `String`
- `toolName` : `String`
- `displayName` : `String`
- `intention` : `String`
- `contributor` : `ToolCallContributor`
- `meta` : `Map<String, JsonElement>`
- `invocationMessage` : `StringOrMarkdown`
- `toolInput` : `ToolInput`
- `success` : `boolean`
- `pastTenseMessage` : `StringOrMarkdown`
- `content` : `List<ToolResultContent>`
- `structuredContent` : `Map<String, JsonElement>`
- `error` : `JsonElement`
- `confirmed` : `String`
- `selectedOption` : `ConfirmationOption`
- `status` : `String`

## ToolCallConfirmationReason

- `rawValue` : `String`

## ToolCallConfirmationStatePendingConfirmation

- `value` : `ToolCallPendingConfirmationState`

## ToolCallConfirmationStatePendingResultConfirmation

- `value` : `ToolCallPendingResultConfirmationState`

## ToolCallConfirmationStateUnknown

- `raw` : `JsonObject`

## ToolCallContributorClient

- `value` : `ToolCallClientContributor`

## ToolCallContributorKind

- `rawValue` : `String`

## ToolCallContributorMcp

- `value` : `ToolCallMcpContributor`

## ToolCallContributorUnknown

- `raw` : `JsonObject`

## ToolCallMcpContributor

- `kind` : `String`
- `customizationId` : `String`

## ToolCallPendingConfirmationState

- `toolCallId` : `String`
- `toolName` : `String`
- `displayName` : `String`
- `intention` : `String`
- `contributor` : `ToolCallContributor`
- `meta` : `Map<String, JsonElement>`
- `invocationMessage` : `StringOrMarkdown`
- `toolInput` : `ToolInput`
- `status` : `String`
- `confirmationTitle` : `StringOrMarkdown`
- `riskAssessment` : `ToolCallRiskAssessment`
- `edits` : `FileEditCollection`
- `editable` : `Boolean`
- `options` : `List<ConfirmationOption>`

## ToolCallPendingResultConfirmationState

- `toolCallId` : `String`
- `toolName` : `String`
- `displayName` : `String`
- `intention` : `String`
- `contributor` : `ToolCallContributor`
- `meta` : `Map<String, JsonElement>`
- `invocationMessage` : `StringOrMarkdown`
- `toolInput` : `ToolInput`
- `success` : `boolean`
- `pastTenseMessage` : `StringOrMarkdown`
- `content` : `List<ToolResultContent>`
- `structuredContent` : `Map<String, JsonElement>`
- `error` : `JsonElement`
- `confirmed` : `String`
- `selectedOption` : `ConfirmationOption`
- `status` : `String`

## ToolCallResponsePart

- `kind` : `String`
- `toolCall` : `ToolCallState`

## ToolCallResult

- `success` : `boolean`
- `pastTenseMessage` : `StringOrMarkdown`
- `content` : `List<ToolResultContent>`
- `structuredContent` : `Map<String, JsonElement>`
- `error` : `JsonElement`

## ToolCallRiskAssessmentComplete

- `value` : `ToolCallRiskAssessmentCompleteState`

## ToolCallRiskAssessmentCompleteState

- `kind` : `String`
- `status` : `String`
- `reason` : `StringOrMarkdown`
- `safety` : `double`

## ToolCallRiskAssessmentKind

- `rawValue` : `String`

## ToolCallRiskAssessmentLoading

- `value` : `ToolCallRiskAssessmentLoadingState`

## ToolCallRiskAssessmentLoadingState

- `kind` : `String`
- `status` : `String`

## ToolCallRiskAssessmentStatus

- `rawValue` : `String`

## ToolCallRiskAssessmentUnknown

- `raw` : `JsonObject`

## ToolCallRunningState

- `toolCallId` : `String`
- `toolName` : `String`
- `displayName` : `String`
- `intention` : `String`
- `contributor` : `ToolCallContributor`
- `meta` : `Map<String, JsonElement>`
- `invocationMessage` : `StringOrMarkdown`
- `toolInput` : `ToolInput`
- `confirmed` : `String`
- `selectedOption` : `ConfirmationOption`
- `status` : `String`
- `content` : `List<ToolResultContent>`

## ToolCallStateAuthRequired

- `value` : `ToolCallAuthRequiredState`

## ToolCallStateCancelled

- `value` : `ToolCallCancelledState`

## ToolCallStateCompleted

- `value` : `ToolCallCompletedState`

## ToolCallStatePendingConfirmation

- `value` : `ToolCallPendingConfirmationState`

## ToolCallStatePendingResultConfirmation

- `value` : `ToolCallPendingResultConfirmationState`

## ToolCallStateRunning

- `value` : `ToolCallRunningState`

## ToolCallStateStreaming

- `value` : `ToolCallStreamingState`

## ToolCallStateUnknown

- `raw` : `JsonObject`

## ToolCallStatus

- `rawValue` : `String`

## ToolCallStreamingState

- `toolCallId` : `String`
- `toolName` : `String`
- `displayName` : `String`
- `intention` : `String`
- `contributor` : `ToolCallContributor`
- `meta` : `Map<String, JsonElement>`
- `status` : `String`
- `partialInput` : `String`
- `invocationMessage` : `StringOrMarkdown`

## Turn

- `id` : `String`
- `startedAt` : `String`
- `duration` : `Long`
- `message` : `Message`
- `responseParts` : `List<ResponsePart>`
- `usage` : `UsageInfo`
- `state` : `TurnState`

## UsageInfo

- `inputTokens` : `Long`
- `outputTokens` : `Long`
- `model` : `String`
- `cacheReadTokens` : `Long`
- `meta` : `Map<String, JsonElement>`

