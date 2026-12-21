import { useCallback, useContext, useEffect, useRef, useState } from "react";
import { IdeMessengerContext } from "../context/IdeMessenger";

import { FromCoreProtocol } from "core/protocol";
import { useAppDispatch, useAppSelector } from "../redux/hooks";
import {
  setConfigError,
  setConfigLoading,
  setConfigResult,
} from "../redux/slices/configSlice";
import { setLastNonEditSessionEmpty } from "../redux/slices/editState";
import { updateIndexingStatus } from "../redux/slices/indexingSlice";
import {
  initializeProfilePreferences,
  setProfiles,
  setSelectedProfile,
} from "../redux/slices/profilesSlice";
import { listKernels } from "../components/modelSelection/acpClient";
import {
  acpKernelStateChanged,
  addContextItemsAtIndex,
  engineEventReceived,
  isAgentPermissionMode,
  newSession,
  setContextPercentage,
  setHasReasoningEnabled,
  setIsSessionMetadataLoading,
  setKernels,
  setMode,
  setPermissionMode,
} from "../redux/slices/sessionSlice";
import { setTTSActive } from "../redux/slices/uiSlice";

import { modelSupportsReasoning } from "core/llm/autodetect";
import { cancelStream } from "../redux/thunks/cancelStream";
import { handleApplyStateUpdate } from "../redux/thunks/handleApplyStateUpdate";
import { loadSession, refreshSessionMetadata } from "../redux/thunks/session";
import { updateFileSymbolsFromHistory } from "../redux/thunks/updateFileSymbols";
import {
  setDocumentStylesFromLocalStorage,
  setDocumentStylesFromTheme,
} from "../styles/theme";
import { isJetBrains } from "../util";
import { setLocalStorage } from "../util/localStorage";
import { migrateLocalStorage } from "../util/migrateLocalStorage";
import {
  reportLocalStoragePrefs,
  setSettingsMirror,
} from "../util/settingsMirror";
import { setLanguage } from "../i18n";
import { useWebviewListener } from "./useWebviewListener";

function ParallelListeners() {
  const dispatch = useAppDispatch();
  const ideMessenger = useContext(IdeMessengerContext);
  const history = useAppSelector((store) => store.session.history);
  const isInEdit = useAppSelector((store) => store.session.isInEdit);
  const selectedProfileId = useAppSelector(
    (store) => store.profiles.selectedProfileId,
  );
  const reasoningSettings = useAppSelector(
    (store) => store.ui.reasoningSettings,
  );
  const chatContextLength = useAppSelector(
    (store) => store.config.config.selectedModelByRole.chat?.contextLength,
  );
  const chatContextLengthRef = useRef(chatContextLength);
  chatContextLengthRef.current = chatContextLength;
  const hasDoneInitialConfigLoad = useRef(false);

  // Load symbols for chat on any session change
  const sessionId = useAppSelector((state) => state.session.id);
  const lastSessionId = useAppSelector((store) => store.session.lastSessionId);
  const [initialSessionId] = useState(sessionId || lastSessionId);

  const handleConfigUpdate = useCallback(
    async (isInitial: boolean, result: FromCoreProtocol["configUpdate"][0]) => {
      const { result: configResult, profileId, profiles } = result;
      if (isInitial && hasDoneInitialConfigLoad.current) {
        return;
      }
      if (configResult.configLoadInterrupted || !configResult.config) {
        return;
      }
      hasDoneInitialConfigLoad.current = true;
      dispatch(setProfiles(profiles));
      dispatch(setSelectedProfile(profileId));
      dispatch(setConfigResult(configResult));

      const isNewProfileId = profileId && profileId !== selectedProfileId;

      if (isNewProfileId) {
        dispatch(
          initializeProfilePreferences({
            defaultSlashCommands: [],
            profileId,
          }),
        );
      }

      // Perform any actions needed with the config
      if (configResult.config?.ui?.fontSize) {
        setLocalStorage("fontSize", configResult.config.ui.fontSize);
        document.body.style.fontSize = `${configResult.config.ui.fontSize}px`;
      }

      const chatModel = configResult.config?.selectedModelByRole.chat;
      const supportsReasoning = modelSupportsReasoning(chatModel);
      const isReasoningDisabled =
        chatModel?.completionOptions?.reasoning === false;
      const wasReasoningPreviouslyEnabled = chatModel?.title
        ? reasoningSettings[chatModel.title] !== false
        : true;
      dispatch(
        setHasReasoningEnabled(
          supportsReasoning &&
            !isReasoningDisabled &&
            wasReasoningPreviouslyEnabled,
        ),
      );
    },
    [dispatch, hasDoneInitialConfigLoad, selectedProfileId, reasoningSettings],
  );

  // Load config from the IDE
  useEffect(() => {
    async function initialLoadConfig() {
      dispatch(setIsSessionMetadataLoading(true));
      dispatch(setConfigLoading(true));
      const result = await ideMessenger.request(
        "config/getSerializedProfileInfo",
        undefined,
      );
      if (result.status === "success") {
        await handleConfigUpdate(true, result.content);
      } else {
        // Surface the failure instead of leaving chat silently disabled while
        // the retry interval runs forever.
        dispatch(setConfigError([{ fatal: true, message: result.error }]));
        hasDoneInitialConfigLoad.current = true;
      }
      dispatch(setConfigLoading(false));
      if (initialSessionId) {
        await dispatch(
          loadSession({
            sessionId: initialSessionId,
            saveCurrentSession: false,
          }),
        );
      }
    }
    void initialLoadConfig();
    const interval = setInterval(() => {
      if (hasDoneInitialConfigLoad.current) {
        // Init to run on initial config load
        ideMessenger.post("docs/initStatuses", undefined);
        void dispatch(updateFileSymbolsFromHistory());
        void dispatch(refreshSessionMetadata({}));

        // This triggers sending pending status to the GUI for relevant docs indexes
        clearInterval(interval);
      } else {
        void initialLoadConfig();
      }
    }, 2_000);

    return () => clearInterval(interval);
  }, [hasDoneInitialConfigLoad, ideMessenger, initialSessionId]);

  useWebviewListener(
    "configUpdate",
    async (update) => {
      if (!update) {
        return;
      }
      await handleConfigUpdate(false, update);
    },
    [handleConfigUpdate],
  );

  useEffect(() => {
    if (sessionId) {
      void dispatch(updateFileSymbolsFromHistory());
    }
  }, [sessionId]);

  // ON LOAD
  useEffect(() => {
    // Override persisted state. No turn of ours is running yet, so this is
    // local cleanup, not a user stop waiting on the engine.
    void dispatch(cancelStream({ forceSettle: true }));

    const jetbrains = isJetBrains();
    setDocumentStylesFromLocalStorage(jetbrains);

    if (jetbrains) {
      // Save theme colors to local storage for immediate loading in JetBrains
      void ideMessenger
        .request("jetbrains/getColors", undefined)
        .then((result) => {
          if (result.status === "success") {
            setDocumentStylesFromTheme(result.content);
          }
        });

      // Tell JetBrains the webview is ready
      void ideMessenger
        .request("jetbrains/onLoad", undefined)
        .then((result) => {
          if (result.status === "error") {
            return;
          }

          const msg = result.content;
          (window as any).windowId = msg.windowId;
          (window as any).serverUrl = msg.serverUrl;
          (window as any).workspacePaths = msg.workspacePaths;
          (window as any).vscMachineId = msg.vscMachineId;
          (window as any).vscMediaUrl = msg.vscMediaUrl;
        });
    }
  }, []);

  useWebviewListener(
    "jetbrains/setColors",
    async (data) => {
      setDocumentStylesFromTheme(data);
    },
    [],
  );

  // IDE event listeners
  useWebviewListener(
    "getWebviewHistoryLength",
    async () => {
      return history.length;
    },
    [history],
  );

  useWebviewListener(
    "getCurrentSessionId",
    async () => {
      return sessionId;
    },
    [sessionId],
  );

  useWebviewListener("setInactive", async () => {
    // The host is telling the webview the turn is over; settle locally.
    void dispatch(cancelStream({ forceSettle: true }));
  });

  useWebviewListener("setTTSActive", async (status) => {
    dispatch(setTTSActive(status));
  });

  useWebviewListener("addContextItem", async (data) => {
    dispatch(
      addContextItemsAtIndex({
        index: data.historyIndex,
        contextItems: [data.item],
      }),
    );
  });

  useWebviewListener("indexing/statusUpdate", async (data) => {
    dispatch(updateIndexingStatus(data));
  });

  useWebviewListener("agent/event", async (event) => {
    dispatch(engineEventReceived(event));
    // A terminal event carrying the provider's usage meters the window
    // immediately; the persisted history read-back after the turn refines
    // it with the tail that followed the measured request.
    if (
      (event.type === "turn.completed" || event.type === "turn.interrupted") &&
      event.usage &&
      chatContextLengthRef.current
    ) {
      const used =
        (Number(event.usage.promptTokens) || 0) +
        (Number(event.usage.completionTokens) || 0);
      if (used > 0) {
        dispatch(
          setContextPercentage(
            Math.min(1, used / chatContextLengthRef.current),
          ),
        );
      }
    }
  });

  // ACP shell: external kernel pushed new config options / modes.
  useWebviewListener(
    "acp/kernelStateChanged",
    async (data) => {
      dispatch(acpKernelStateChanged(data));
    },
    [],
  );

  // Kernel list for the selector/composer icon. Failure just leaves the
  // native-only default; picking a kernel re-fetches and reports errors.
  useEffect(() => {
    listKernels(ideMessenger)
      .then(({ kernels }) => dispatch(setKernels(kernels)))
      .catch(() => undefined);
  }, [ideMessenger, dispatch]);

  useWebviewListener(
    "updateApplyState",
    async (state) => {
      void dispatch(handleApplyStateUpdate(state));
    },
    [],
  );

  useEffect(() => {
    if (!isInEdit) {
      dispatch(setLastNonEditSessionEmpty(history.length === 0));
    }
  }, [isInEdit, history]);

  useEffect(() => {
    migrateLocalStorage(dispatch);
  }, []);

  // Unified settings (S2): report legacy localStorage prefs once, then
  // seed the settings mirror; host pushes keep it current afterwards.
  useEffect(() => {
    void (async () => {
      await reportLocalStoragePrefs(async (report) => {
        const result = await ideMessenger.request(
          "settings/reportLocalStorage",
          report,
        );
        return result.status === "success" ? result.content : undefined;
      });
      const result = await ideMessenger.request("settings/get", undefined);
      if (result.status === "success") {
        setSettingsMirror(
          result.content.settings,
          [],
          result.content.sources,
          result.content.layers,
          result.content.errors ?? [],
        );
        // Default permission mode comes from unified settings (auto
        // unless configured); dontAsk is not a GUI-presented mode.
        const settings = result.content.settings as {
          defaultMode?: unknown;
          permissions?: { defaultMode?: unknown };
          language?: unknown;
        };
        const configured =
          settings.permissions?.defaultMode ?? settings.defaultMode;
        if (
          configured === "auto" ||
          configured === "default" ||
          configured === "acceptEdits" ||
          configured === "plan" ||
          configured === "bypassPermissions"
        ) {
          dispatch(setPermissionMode(configured));
        }
        const lang = settings.language;
        if (typeof lang === "string")
          setLanguage(lang.startsWith("zh") ? "zh" : "en");
        // permissions.defaultMode is the startup mode on every surface
        // (the CLI reads it the same way). Applied once, from the first
        // settings payload; later changes are defaults for the next
        // window, not a remote control for this session's mode.
        const permissions = result.content.settings.permissions as
          { defaultMode?: unknown } | undefined;
        const defaultMode =
          permissions?.defaultMode ?? result.content.settings.defaultMode;
        if (isAgentPermissionMode(defaultMode)) {
          dispatch(setPermissionMode(defaultMode));
        }
      }
    })();
  }, [ideMessenger, dispatch]);

  useWebviewListener("settings/changed", async (data) => {
    setSettingsMirror(
      data.settings,
      data.changedKeys,
      data.sources,
      data.layers,
      data.errors ?? [],
    );
    const lang = data.settings.language;
    if (typeof lang === "string")
      setLanguage(lang.startsWith("zh") ? "zh" : "en");
  });

  return <></>;
}

export default ParallelListeners;
