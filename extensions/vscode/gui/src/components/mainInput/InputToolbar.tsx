import {
  ArrowUpIcon,
  MicrophoneIcon,
  PaperClipIcon,
} from "@heroicons/react/24/outline";
import { InputModifiers } from "core";
import { memo, useCallback, useContext, useRef, useState } from "react";
import { IdeMessengerContext } from "../../context/IdeMessenger";
import { useVoiceInput, VOICE_MODELS } from "../../hooks/useVoiceInput";
import { useAppDispatch, useAppSelector } from "../../redux/hooks";
import { selectUseActiveFile } from "../../redux/selectors";
import { exitEdit } from "../../redux/thunks/edit";
import { getMetaKeyLabel, isMetaEquivalentKeyPressed } from "../../util";
import { ToolTip } from "../gui/Tooltip";
import ModelSelect from "../modelSelection/ModelSelect";
import { ModeSelect } from "../ModeSelect";
import { useFontSize } from "../ui/font";
import HoverItem from "./InputToolbar/HoverItem";
import { useMainEditor } from "./TipTapEditor";

export interface ToolbarOptions {
  hideUseCodebase?: boolean;
  hideImageUpload?: boolean;
  hideAddContext?: boolean;
  enterText?: string;
  hideSelectModel?: boolean;
}

interface InputToolbarProps {
  onEnter?: (modifiers: InputModifiers) => void;
  onAddContextItem?: () => void;
  onClick?: () => void;
  onImageFileSelected?: (file: File) => void;
  hidden?: boolean;
  activeKey: string | null;
  toolbarOptions?: ToolbarOptions;
  disabled?: boolean;
  isMainInput?: boolean;
  contextButton?: React.ReactNode;
}

function InputToolbar(props: InputToolbarProps) {
  const dispatch = useAppDispatch();
  const ideMessenger = useContext(IdeMessengerContext);
  const fileInputRef = useRef<HTMLInputElement | null>(null);
  const useActiveFile = useAppSelector(selectUseActiveFile);
  const isInEdit = useAppSelector((store) => store.session.isInEdit);
  const mode = useAppSelector((store) => store.session.mode);
  const codeToEdit = useAppSelector((store) => store.editModeState.codeToEdit);
  const isEnterDisabled =
    props.disabled || (isInEdit && codeToEdit.length === 0);

  const smallFont = useFontSize(-2);
  const tinyFont = useFontSize(-3);

  const { mainEditor } = useMainEditor();
  const [voiceModelId, setVoiceModelId] = useState(VOICE_MODELS[0].id);
  const voice = useVoiceInput({
    onTranscript: (text) => {
      if (!mainEditor) return;
      // Append the transcript at the caret.
      mainEditor
        .chain()
        .focus()
        .insertContentAt(mainEditor.state.selection.from, text)
        .run();
    },
    transcribe: async (wavBase64, sampleRate, locale) => {
      const result = await ideMessenger.request("voice/transcribe", {
        wavBase64,
        sampleRate,
        model: voiceModelId,
        locale,
      });
      if (result.status !== "success") {
        throw new Error("Transcription failed");
      }
      return result.content.text;
    },
  });

  return (
    <>
      <div
        onClick={props.onClick}
        className={`agent-composer-footer find-widget-skip flex select-none flex-row items-center justify-between ${props.hidden ? "pointer-events-none h-0 cursor-default opacity-0" : "pointer-events-auto cursor-text opacity-100"}`}
        style={{
          fontSize: smallFont,
        }}
      >
        <div className="agent-footer-left">
          {!isInEdit && (
            <ToolTip place="top" content="Select Mode">
              <HoverItem className="!p-0">
                <ModeSelect />
              </HoverItem>
            </ToolTip>
          )}
          <ToolTip place="top" content="Select Model">
            <HoverItem className="!p-0">
              <ModelSelect />
            </HoverItem>
          </ToolTip>
        </div>

        <div
          className="agent-footer-right text-description whitespace-nowrap"
          style={{
            fontSize: tinyFont,
          }}
        >
          {props.contextButton}
          {props.toolbarOptions?.hideImageUpload || (
            <>
              <input
                type="file"
                ref={fileInputRef}
                style={{ display: "none" }}
                accept=".jpg,.jpeg,.png,.gif,.svg,.webp"
                onChange={(e) => {
                  const files = e.target?.files ?? [];
                  for (const file of files) {
                    props.onImageFileSelected?.(file);
                  }
                  if (fileInputRef.current) {
                    fileInputRef.current.value = "";
                  }
                }}
              />
              <ToolTip place="top" content="Attach Image">
                <HoverItem
                  className="hidden items-center sm:flex"
                  onClick={() => fileInputRef.current?.click()}
                >
                  <PaperClipIcon className="h-3.5 w-3.5" />
                </HoverItem>
              </ToolTip>
            </>
          )}
          <ToolTip
            place="top"
            content={
              voice.recording
                ? "Stop recording"
                : voice.transcribing
                  ? "Transcribing…"
                  : "Voice input"
            }
          >
            <HoverItem
              className={`${voice.recording ? "text-vsc-errorForeground" : ""}`}
              onClick={(e) => {
                e.stopPropagation();
                void voice.toggle();
              }}
            >
              <MicrophoneIcon
                className={`h-3.5 w-3.5 ${voice.recording ? "animate-pulse" : ""} ${voice.transcribing ? "opacity-50" : ""}`}
              />
            </HoverItem>
          </ToolTip>
          {isInEdit && (
            <HoverItem
              className="hidden hover:underline sm:flex"
              onClick={async () => {
                void dispatch(exitEdit({}));
                ideMessenger.post("focusEditor", undefined);
              }}
            >
              <span>
                <i>Esc</i> to exit Edit
              </span>
            </HoverItem>
          )}
          <ToolTip
            place="top"
            content={`Send (${props.toolbarOptions?.enterText ?? "Enter"})`}
          >
            <button
              data-mode={mode}
              aria-label="Send"
              className="agent-send"
              data-testid="submit-input-button"
              onClick={async (e) => {
                if (props.onEnter) {
                  props.onEnter({
                    useCodebase: false,
                    noContext: useActiveFile
                      ? isMetaEquivalentKeyPressed(e as any) || e.altKey
                      : !(isMetaEquivalentKeyPressed(e as any) || e.altKey),
                  });
                }
              }}
              disabled={isEnterDisabled}
            >
              <ArrowUpIcon className="h-3.5 w-3.5" />
            </button>
          </ToolTip>
        </div>
      </div>
    </>
  );
}

function shallowToolbarOptionsEqual(a?: ToolbarOptions, b?: ToolbarOptions) {
  if (a === b) return true;
  if (!a || !b) return false;
  return (
    a.hideAddContext === b.hideAddContext &&
    a.hideImageUpload === b.hideImageUpload &&
    a.hideUseCodebase === b.hideUseCodebase &&
    a.hideSelectModel === b.hideSelectModel &&
    a.enterText === b.enterText
  );
}

export default memo(
  InputToolbar,
  (prev, next) =>
    prev.hidden === next.hidden &&
    prev.disabled === next.disabled &&
    prev.isMainInput === next.isMainInput &&
    prev.activeKey === next.activeKey &&
    prev.contextButton === next.contextButton &&
    shallowToolbarOptionsEqual(prev.toolbarOptions, next.toolbarOptions),
);
