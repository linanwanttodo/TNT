/* eslint-disable max-lines, complexity -- the whole provider wizard is one screen with one state machine */
import { loginOpenCodeConsole } from "core/auth/opencodeLogin.js";
import { t } from "core/i18n/index.js";
import { Box, Text, useApp } from "ink";
import React, { useEffect, useRef, useState } from "react";

import { startBrowserLogin } from "../config/openrouterLogin.js";
import {
  CUSTOM_PROTOCOL_ID,
  CUSTOM_WIRE_PROTOCOLS,
  fetchModelIds,
  getDefaultModel,
  hasApiPath,
  normalizeApiBase,
  probeApiBasePath,
  SETUP_PROTOCOL_CHOICES,
  type ProviderSetup,
} from "../config/providerSetup.js";
import { KeypressPriority } from "../ui/contexts/KeypressContext.js";
import { useKeypress, type Key } from "../ui/hooks/useKeypress.js";

/**
 * Onboarding renders before the theme provider exists, so it borrows the
 * default palette. The value is the default theme's accent; keeping a copy
 * here avoids a startup -> ui import cycle for one colour.
 */
const ACCENT = "#5ac8fa";

type Step = "protocol" | "wireProtocol" | "baseUrl" | "apiKey" | "model";

interface ProviderSetupScreenProps {
  /**
   * Writes the setup somewhere. Returning a promise keeps the box open until
   * the write finishes, so a failure (a bad key, an unwritable config) is
   * shown in place instead of closing the screen with no trace.
   */
  onComplete: (setup: ProviderSetup) => void | Promise<void>;
  onCancel: () => void;
  /**
   * True when this screen owns its Ink app (first-run onboarding). Embedded in
   * the main TUI it must unmount through navigation instead, so `exit()` -
   * which tears down whichever app is mounted - is skipped.
   */
  standalone?: boolean;
}

function isHttpUrl(value: string): boolean {
  try {
    const url = new URL(value);
    return url.protocol === "http:" || url.protocol === "https:";
  } catch {
    return false;
  }
}

export const ProviderSetupScreen: React.FC<ProviderSetupScreenProps> = ({
  onComplete,
  onCancel,
  standalone = true,
}) => {
  const { exit } = useApp();
  const [step, setStep] = useState<Step>("protocol");
  // No preselection: the protocol is a decision the user must make.
  const [protocolIndex, setProtocolIndex] = useState<number | null>(null);
  const [protocol, setProtocol] = useState(SETUP_PROTOCOL_CHOICES[0]);
  // The custom endpoint asks one more question than a vendor row: which wire
  // protocol the gateway speaks. Its own cursor is kept apart from the vendor
  // list so going back does not carry a half-made choice across.
  const [wireIndex, setWireIndex] = useState<number | null>(null);
  const wireIndexRef = useRef<number | null>(null);
  const [customEndpoint, setCustomEndpoint] = useState(false);
  const [probing, setProbing] = useState(false);
  // Defaults are placeholders, not buffer contents: typing must replace them
  // rather than append to a URL the user did not ask for.
  const [baseUrl, setBaseUrl] = useState("");
  const [apiKey, setApiKey] = useState("");
  const [, setModel] = useState("");
  const [availableModels, setAvailableModels] = useState<string[]>([]);
  const [modelIndex, setModelIndex] = useState(0);
  const [loadingModels, setLoadingModels] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | undefined>();
  const [browserLogin, setBrowserLogin] = useState<{
    pending: boolean;
    url?: string;
    error?: string;
  }>({ pending: false });
  const [deviceLogin, setDeviceLogin] = useState<{
    pending: boolean;
    userCode?: string;
    url?: string;
    error?: string;
  }>({ pending: false });
  const deviceAbort = useRef<AbortController | null>(null);
  useEffect(
    () => () => {
      deviceAbort.current?.abort();
    },
    [],
  );
  // Ink can deliver a typed run as several data events before React commits a
  // state update. The ref accumulates across those events; state is only for
  // painting. Without it, a slow runner keeps only the last chunk.
  const fieldsRef = useRef({ baseUrl: "", apiKey: "", model: "" });
  // The digit that picked a protocol, kept synchronously: a terminal burst
  // can deliver "5" and its confirming Enter as two adjacent key events, and
  // the second must see the choice the first made without a render between.
  const protocolIndexRef = useRef<number | null>(null);

  useEffect(() => {
    if (step !== "model" || !baseUrl) return;
    // A free tier lists its models without a key; every other vendor needs
    // one before the listing can authenticate.
    if (!apiKey && !protocol.freeTier) return;
    if (!protocol.modelsPath) return;
    const controller = new AbortController();
    const load = async () => {
      setLoadingModels(true);
      try {
        const ids = await fetchModelIds({
          apiBase: baseUrl,
          apiKey,
          modelsPath: protocol.modelsPath,
          signal: controller.signal,
        });
        if (ids.length === 0) return;
        setAvailableModels(ids);
        setModelIndex(0);
      } catch {
        // Model entry remains available for providers that omit /models.
      } finally {
        setLoadingModels(false);
      }
    };
    void load();
    return () => controller.abort();
  }, [step, apiKey, baseUrl, protocol.id]);

  const finish = (setup: ProviderSetup) => {
    setSaving(true);
    setError(undefined);
    void (async () => {
      try {
        await onComplete(setup);
        if (standalone) exit();
      } catch (saveError) {
        setError(
          t("setup.saveFailed", {
            reason:
              saveError instanceof Error
                ? saveError.message
                : String(saveError),
          }),
        );
      } finally {
        setSaving(false);
      }
    })();
  };

  const cancel = () => {
    deviceAbort.current?.abort();
    onCancel();
    if (standalone) exit();
  };

  /**
   * The browser sign-in for a vendor whose key comes from a login. The URL is
   * printed as well as opened, so a machine without a browser still gets it.
   * A second Enter while the first login is still waiting must not open a
   * second callback server and a second browser tab.
   */
  const browserLoginPending = useRef(false);
  const beginBrowserLogin = async () => {
    if (browserLoginPending.current) return;
    browserLoginPending.current = true;
    setBrowserLogin({ pending: true });
    try {
      const result = await startBrowserLogin();
      setBrowserLogin({ pending: false, url: result.url, error: result.error });
      if (result.key) {
        setValueFor("apiKey", result.key);
        setError(undefined);
        setStep("model");
      }
    } catch (error) {
      setBrowserLogin({
        pending: false,
        error: error instanceof Error ? error.message : String(error),
      });
    } finally {
      browserLoginPending.current = false;
    }
  };

  /**
   * OpenCode signs in through the OAuth device flow: the browser shows a short
   * code, the terminal polls until it is approved and stores the session. The
   * access token becomes the key this setup writes for the Go endpoint.
   */
  const beginOpenCodeLogin = async () => {
    if (deviceLogin.pending) return;
    deviceAbort.current?.abort();
    const controller = new AbortController();
    deviceAbort.current = controller;
    setDeviceLogin({ pending: true });
    try {
      const session = await loginOpenCodeConsole({
        signal: controller.signal,
        onDeviceCode: (info) =>
          setDeviceLogin({
            pending: true,
            userCode: info.userCode,
            url: info.verificationUrl,
          }),
      });
      setDeviceLogin({ pending: false });
      setValueFor("apiKey", session.accessToken);
      setError(undefined);
      setStep("model");
    } catch (error) {
      setDeviceLogin({
        pending: false,
        error: error instanceof Error ? error.message : String(error),
      });
    } finally {
      deviceAbort.current = null;
    }
  };

  const isField = (current: Step): current is "baseUrl" | "apiKey" | "model" =>
    current !== "protocol";

  const valueFor = (current: Step): string =>
    isField(current) ? fieldsRef.current[current] : "";

  const setValueFor = (current: Step, value: string) => {
    if (isField(current)) {
      fieldsRef.current = { ...fieldsRef.current, [current]: value };
    }
    if (current === "baseUrl") setBaseUrl(value);
    else if (current === "apiKey") setApiKey(value);
    else if (current === "model") setModel(value);
    setError(undefined);
  };

  /**
   * The ref and the state are written together: arrows used to update only the
   * highlighted row, so Enter read the ref still holding null and rejected a
   * choice the reader had visibly made.
   */
  const chooseProtocol = (index: number) => {
    protocolIndexRef.current = index;
    setProtocolIndex(index);
    setError(undefined);
  };

  /**
   * The fetched ids narrowed by what has been typed. Typing is the search:
   * the list below the field follows the query, and arrows move within the
   * matches rather than the full catalogue.
   */
  const matchModels = (query: string): string[] => {
    const needle = query.trim().toLowerCase();
    if (!needle) return availableModels;
    return availableModels.filter((id) => id.toLowerCase().includes(needle));
  };

  const submit = (current: Step, value = valueFor(current)) => {
    if (current === "baseUrl") {
      const raw = value.trim() || protocol.defaultApiBase;
      // A gateway is often typed without its scheme ("gateway.example.com"),
      // which the URL parser would read as a path rather than a host.
      const withScheme =
        raw && !/^https?:\/\//i.test(raw) ? `https://${raw}` : raw;
      const normalized = normalizeApiBase(protocol.id, withScheme);
      if (!isHttpUrl(normalized)) {
        setError(t("setup.invalidBaseUrl"));
        return;
      }
      setValueFor("baseUrl", normalized);
      setValueFor("model", "");
      setError(undefined);
      if (hasApiPath(normalized)) {
        setStep(protocol.freeTier ? "model" : "apiKey");
        return;
      }
      // Bare host: ask the endpoint whether it serves under /v1 or from the
      // root before asking for the key.
      setProbing(true);
      void probeApiBasePath(normalized, protocol.modelsPath ?? "/models").then(
        (resolved) => {
          setProbing(false);
          setValueFor("baseUrl", resolved);
          setStep(protocol.freeTier ? "model" : "apiKey");
        },
      );
      return;
    }

    if (current === "apiKey") {
      const trimmed = value.trim();
      if (!trimmed) {
        if (protocol.login === "openrouter") {
          void beginBrowserLogin();
          return;
        }
        if (protocol.login === "opencode") {
          void beginOpenCodeLogin();
          return;
        }
        setError(t("setup.apiKeyRequired"));
        return;
      }
      setValueFor("apiKey", trimmed);
      setError(undefined);
      setStep("model");
      return;
    }

    if (current === "model") {
      const typed = value.trim();
      const matches = matchModels(typed);
      // A partial query plus an arrow key picks the highlighted match; an
      // exact id, or a name the provider did not list, is taken verbatim.
      const highlighted =
        typed && !availableModels.includes(typed) && matches.length > 0
          ? matches[Math.min(modelIndex, matches.length - 1)]
          : typed;
      const selected =
        highlighted ||
        typed ||
        getDefaultModel(protocol.id, valueFor("baseUrl"));
      if (!selected) {
        setError(t("setup.modelRequired"));
        return;
      }
      finish({
        protocol: protocol.id,
        apiBase: valueFor("baseUrl"),
        apiKey: valueFor("apiKey"),
        model: selected,
      });
    }
  };

  // The wizard reads keys through the app's own parser, not ink's: the two
  // disagree once a terminal negotiates the Kitty keyboard protocol or
  // modifyOtherKeys, and a screen that cannot see Escape or Enter strands the
  // user inside it - which is exactly what happened on the API-key step. A
  // critical priority also keeps the key from reaching anything underneath.
  //
  // A bare linefeed arrives as ctrl+j from this parser. Terminals that send
  // Enter as "\n" are real (the reference flow treated one as Enter), so the
  // chord counts as Enter here too - a wizard has no other use for it.
  const isEnter = (key: Key): boolean =>
    key.name === "enter" || (key.ctrl && key.name === "j");

  const chooseWireProtocol = (index: number) => {
    wireIndexRef.current = index;
    setWireIndex(index);
    setError(undefined);
  };

  const handleProtocolKey = (key: Key): boolean => {
    if (key.insertable && /^[1-9]$/.test(key.sequence)) {
      const index = Number.parseInt(key.sequence, 10) - 1;
      if (index < SETUP_PROTOCOL_CHOICES.length) {
        chooseProtocol(index);
      }
      return true;
    }
    if (key.name === "up") {
      const current = protocolIndexRef.current;
      chooseProtocol(
        current === null
          ? SETUP_PROTOCOL_CHOICES.length - 1
          : Math.max(0, current - 1),
      );
      return true;
    }
    if (key.name === "down") {
      const current = protocolIndexRef.current;
      chooseProtocol(
        current === null
          ? 0
          : Math.min(SETUP_PROTOCOL_CHOICES.length - 1, current + 1),
      );
      return true;
    }
    if (isEnter(key)) {
      const chosen = protocolIndexRef.current ?? protocolIndex;
      if (chosen === null) {
        setError(t("setup.protocolRequired"));
        return true;
      }
      const selected = SETUP_PROTOCOL_CHOICES[chosen]!;
      if (selected.id === CUSTOM_PROTOCOL_ID) {
        // Nothing about a custom gateway is known yet, so the wire protocol
        // is asked first and the URL field starts empty.
        setCustomEndpoint(true);
        setError(undefined);
        setStep("wireProtocol");
        return true;
      }
      setCustomEndpoint(false);
      setProtocol(selected);
      // The URL is a fixed value for a vendor preset, so it starts filled
      // in rather than as a grey hint the reader has to recognise.
      // Pressing Enter accepts it; editing it still points the setup at a
      // gateway.
      setValueFor("baseUrl", selected.defaultApiBase);
      setValueFor("model", "");
      setError(undefined);
      setStep("baseUrl");
    }
    return true;
  };

  const handleWireProtocolKey = (key: Key): boolean => {
    if (key.insertable && /^[1-9]$/.test(key.sequence)) {
      const index = Number.parseInt(key.sequence, 10) - 1;
      if (index < CUSTOM_WIRE_PROTOCOLS.length) chooseWireProtocol(index);
      return true;
    }
    if (key.name === "up") {
      const current = wireIndexRef.current;
      chooseWireProtocol(
        current === null
          ? CUSTOM_WIRE_PROTOCOLS.length - 1
          : Math.max(0, current - 1),
      );
      return true;
    }
    if (key.name === "down") {
      const current = wireIndexRef.current;
      chooseWireProtocol(
        current === null
          ? 0
          : Math.min(CUSTOM_WIRE_PROTOCOLS.length - 1, current + 1),
      );
      return true;
    }
    if (isEnter(key)) {
      const chosen = wireIndexRef.current ?? wireIndex;
      if (chosen === null) {
        setError(t("setup.protocolRequired"));
        return true;
      }
      const selected = CUSTOM_WIRE_PROTOCOLS[chosen]!;
      setProtocol(selected);
      setValueFor("baseUrl", "");
      setValueFor("model", "");
      setError(undefined);
      setStep("baseUrl");
    }
    return true;
  };

  useKeypress(
    (key: Key): boolean => {
      // While the write is in flight the setup is decided; a second Enter or
      // an Escape here would race the save it is waiting on.
      if (saving) return true;

      // Escape cancels from every step; it is never text.
      if (key.name === "escape") {
        cancel();
        return true;
      }

      if (step === "protocol") {
        return handleProtocolKey(key);
      }

      // Probing the bare host takes a moment; the next keystroke belongs to
      // the API-key step and must not land in the URL field meanwhile.
      if (probing) return true;

      if (step === "wireProtocol") {
        return handleWireProtocolKey(key);
      }

      const matches = step === "model" ? matchModels(valueFor("model")) : [];
      if (step === "model" && matches.length > 0) {
        if (key.name === "up") {
          setModelIndex((index) =>
            index <= 0 ? matches.length - 1 : index - 1,
          );
          return true;
        }
        if (key.name === "down") {
          setModelIndex((index) => (index + 1) % matches.length);
          return true;
        }
        if (
          isEnter(key) &&
          !valueFor("model").trim() &&
          availableModels.length > 0
        ) {
          submit("model", matches[modelIndex % matches.length]);
          return true;
        }
      }

      if (key.ctrl && key.name === "u") {
        setValueFor(step, "");
        if (step === "model") setModelIndex(0);
        return true;
      }

      if (key.name === "backspace" || key.name === "delete") {
        setValueFor(step, valueFor(step).slice(0, -1));
        if (step === "model") setModelIndex(0);
        return true;
      }

      if (isEnter(key)) {
        submit(step);
        return true;
      }

      // Everything insertable - one character or a whole pasted run - joins
      // the field. Control and alt chords never do.
      if (
        key.insertable &&
        key.sequence.length > 0 &&
        !key.ctrl &&
        !key.alt &&
        !key.cmd
      ) {
        setValueFor(step, valueFor(step) + key.sequence);
        if (step === "model") setModelIndex(0);
      }
      return true;
    },
    { isActive: true, priority: KeypressPriority.Critical },
  );

  const description = (() => {
    switch (step) {
      case "wireProtocol":
        return t("setup.wireProtocolPrompt");
      case "baseUrl":
        return t("setup.baseUrlPrompt");
      case "apiKey":
        return protocol.login === "opencode"
          ? t("setup.opencodeApiKeyPrompt")
          : t("setup.apiKeyPrompt");
      case "model":
        return t("setup.modelPrompt");
      default:
        return t("setup.selectProtocol");
    }
  })();

  const label = (() => {
    switch (step) {
      case "wireProtocol":
        return t("setup.protocol");
      case "baseUrl":
        return t("setup.baseUrl");
      case "apiKey":
        return t("setup.apiKey");
      case "model":
        return t("setup.model");
      default:
        return t("setup.protocol");
    }
  })();

  const currentValue = valueFor(step);
  const matches = step === "model" ? matchModels(currentValue) : [];
  const shownValue =
    step === "apiKey" ? "*".repeat(currentValue.length) : currentValue;
  const placeholder =
    step === "baseUrl"
      ? customEndpoint
        ? "https://your-gateway.example.com/v1"
        : protocol.defaultApiBase || protocol.exampleApiBase
      : step === "model"
        ? getDefaultModel(protocol.id, baseUrl) ||
          protocol.defaultModel ||
          protocol.exampleModel
        : undefined;

  return (
    <Box
      borderStyle="round"
      borderColor="gray"
      flexDirection="column"
      padding={1}
      width="100%"
    >
      <Text bold>{t("setup.title")}</Text>
      <Box marginTop={1}>
        <Text>{description}</Text>
      </Box>

      {step === "protocol" ? (
        <Box marginTop={1} flexDirection="column">
          {SETUP_PROTOCOL_CHOICES.map((option, index) => {
            const selected = index === protocolIndex;
            const custom = option.id === CUSTOM_PROTOCOL_ID;
            return (
              <Text key={option.id} color={selected ? ACCENT : "white"}>
                {selected ? "❯ " : "  "}
                {`${index + 1}) `}
                {custom ? t("setup.customProvider") : option.label}
                {custom ? (
                  <Text color="gray">{`  ${t("setup.customProviderHint")}`}</Text>
                ) : option.defaultApiBase ? (
                  <Text color="gray">{`  ${option.defaultApiBase}`}</Text>
                ) : option.exampleApiBase ? (
                  <Text color="gray">{`  e.g. ${option.exampleApiBase}`}</Text>
                ) : null}
              </Text>
            );
          })}
        </Box>
      ) : step === "wireProtocol" ? (
        <Box marginTop={1} flexDirection="column">
          {CUSTOM_WIRE_PROTOCOLS.map((option, index) => {
            const selected = index === wireIndex;
            return (
              <Text key={option.id} color={selected ? ACCENT : "white"}>
                {selected ? "❯ " : "  "}
                {`${index + 1}) `}
                {option.label}
              </Text>
            );
          })}
        </Box>
      ) : (
        <Box marginTop={1} flexDirection="column">
          <Text color="gray">{label}</Text>
          <Box
            borderStyle="round"
            borderColor={ACCENT}
            paddingX={1}
            marginTop={0}
          >
            {currentValue ? (
              <Text>
                {shownValue}
                <Text color={ACCENT}>▋</Text>
              </Text>
            ) : (
              <Text>
                <Text color="gray">{placeholder ?? ""}</Text>
                <Text color={ACCENT}>▋</Text>
              </Text>
            )}
          </Box>
        </Box>
      )}

      {step === "model" && (loadingModels || availableModels.length > 0) ? (
        <Box marginTop={1} flexDirection="column">
          <Text color="gray">
            {loadingModels
              ? t("setup.loadingModels")
              : matches.length === availableModels.length
                ? t("setup.modelsFound", { count: availableModels.length })
                : t("setup.modelsMatched", {
                    count: matches.length,
                    total: availableModels.length,
                  })}
          </Text>
          {matches.slice(0, 8).map((id, index) => (
            <Text key={id} color={index === modelIndex ? ACCENT : "gray"}>
              {index === modelIndex ? "❯ " : "  "}
              {id}
            </Text>
          ))}
          {availableModels.length > 0 && matches.length === 0 ? (
            <Text color={ACCENT}>{t("setup.noMatchingModels")}</Text>
          ) : null}
          {matches.length > 8 ? (
            <Text color="gray">{t("setup.modelsMore")}</Text>
          ) : null}
        </Box>
      ) : null}

      {saving ? (
        <Box marginTop={1}>
          <Text color="gray">{t("setup.saving")}</Text>
        </Box>
      ) : null}

      {browserLogin.pending ? (
        <Box marginTop={1} flexDirection="column">
          <Text color="gray">{t("setup.browserLoginWaiting")}</Text>
        </Box>
      ) : browserLogin.url ? (
        <Box marginTop={1} flexDirection="column">
          <Text color="gray">{t("setup.browserLoginUrl")}</Text>
          <Text>{browserLogin.url}</Text>
        </Box>
      ) : null}

      {browserLogin.error ? (
        <Box marginTop={1}>
          <Text color="red">{browserLogin.error}</Text>
        </Box>
      ) : null}

      {deviceLogin.pending || deviceLogin.userCode ? (
        <Box marginTop={1} flexDirection="column">
          {deviceLogin.userCode ? (
            <>
              <Text color="gray">{t("setup.deviceLoginCode")}</Text>
              <Text bold>{deviceLogin.userCode}</Text>
              <Text color="gray">{t("setup.deviceLoginUrl")}</Text>
              <Text>{deviceLogin.url}</Text>
            </>
          ) : (
            <Text color="gray">{t("setup.deviceLoginWaiting")}</Text>
          )}
        </Box>
      ) : null}

      {deviceLogin.error ? (
        <Box marginTop={1}>
          <Text color="red">{deviceLogin.error}</Text>
        </Box>
      ) : null}

      {error && (
        <Box marginTop={1}>
          <Text color="red">{error}</Text>
        </Box>
      )}

      <Box marginTop={1}>
        <Text color="gray">
          {saving
            ? t("setup.saving")
            : step === "protocol"
              ? t("setup.protocolInstructions")
              : step === "model"
                ? t("setup.modelInstructions")
                : t("setup.confirm")}
        </Text>
      </Box>
    </Box>
  );
};
