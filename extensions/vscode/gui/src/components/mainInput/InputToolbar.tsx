import { PaperClipIcon, PlusIcon } from "@heroicons/react/24/outline";
import { InputModifiers } from "core";
import {
  memo,
  useCallback,
  useContext,
  useEffect,
  useRef,
  useState,
} from "react";
import { IdeMessengerContext } from "../../context/IdeMessenger";
import { useAppDispatch, useAppSelector } from "../../redux/hooks";
import { selectUseActiveFile } from "../../redux/selectors";
import { exitEdit } from "../../redux/thunks/edit";
import { useTranslation } from "../../i18n";
import { isMetaEquivalentKeyPressed } from "../../util";
import { CursorToolTip } from "../gui/CursorTooltip";
import ModelSelect from "../modelSelection/ModelSelect";
import { ModeSelect } from "../ModeSelect";
import { useFontSize } from "../ui/font";
import { ComposerActions } from "./ComposerActions";
import HoverItem from "./InputToolbar/HoverItem";
import { useMainEditor } from "./TipTapEditor";
import { ComposerPlusMenu } from "../agentPanel/ComposerPlusMenu";
import { isEditorAgentSurface } from "../../util/agentSurface";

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
  onFileSelected?: (file: File) => void;
  hidden?: boolean;
  activeKey: string | null;
  toolbarOptions?: ToolbarOptions;
  disabled?: boolean;
  isMainInput?: boolean;
  contextButton?: React.ReactNode;
  composerEmpty?: boolean;
}

function InputToolbar(props: InputToolbarProps) {
  const { t } = useTranslation();
  const dispatch = useAppDispatch();
  const ideMessenger = useContext(IdeMessengerContext);
  const fileInputRef = useRef<HTMLInputElement | null>(null);
  const useActiveFile = useAppSelector(selectUseActiveFile);
  const isInEdit = useAppSelector((store) => store.session.isInEdit);
  const mode = useAppSelector((store) => store.session.mode);
  const codeToEdit = useAppSelector((store) => store.editModeState.codeToEdit);
  const { mainEditor } = useMainEditor();
  const [editorEmpty, setEditorEmpty] = useState(true);
  const editorSurface = isEditorAgentSurface();
  const [plusOpen, setPlusOpen] = useState(false);
  const plusRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!plusOpen) {
      return;
    }
    const onPointerDown = (event: PointerEvent) => {
      if (!plusRef.current?.contains(event.target as Node)) {
        setPlusOpen(false);
      }
    };
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        setPlusOpen(false);
      }
    };
    document.addEventListener("pointerdown", onPointerDown);
    document.addEventListener("keydown", onKeyDown);
    return () => {
      document.removeEventListener("pointerdown", onPointerDown);
      document.removeEventListener("keydown", onKeyDown);
    };
  }, [plusOpen]);

  useEffect(() => {
    if (!mainEditor) {
      return;
    }
    const update = () => {
      const hasNode = JSON.stringify(mainEditor.getJSON()).includes(
        '"type":"image"',
      );
      setEditorEmpty(mainEditor.getText().trim().length === 0 && !hasNode);
    };
    update();
    mainEditor.on("update", update);
    return () => {
      mainEditor.off("update", update);
    };
  }, [mainEditor]);

  const isEnterDisabled =
    props.disabled ||
    (isInEdit && codeToEdit.length === 0) ||
    (!!props.isMainInput && editorEmpty);

  const smallFont = useFontSize(-2);
  const tinyFont = useFontSize(-3);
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
          {!isInEdit && props.isMainInput && editorSurface && (
            <div className="agent-plus-wrap" ref={plusRef}>
              <button
                type="button"
                className="agent-composer-add agent-plus-button"
                aria-label={t("composer.addContext")}
                aria-expanded={plusOpen}
                data-open={plusOpen}
                onClick={() => setPlusOpen((value) => !value)}
              >
                <PlusIcon className="h-3.5 w-3.5" />
              </button>
              {plusOpen && (
                <ComposerPlusMenu
                  onClose={() => setPlusOpen(false)}
                  onAttachFile={() => fileInputRef.current?.click()}
                />
              )}
            </div>
          )}
          {!isInEdit && props.isMainInput && !editorSurface && <ModeSelect />}
          {!props.isMainInput && (
            <button
              type="button"
              className="agent-composer-add"
              aria-label={t("composer.addContext")}
              onClick={() => props.onAddContextItem?.()}
            >
              <PlusIcon className="h-3.5 w-3.5" />
            </button>
          )}
          {!editorSurface && <ModelSelect />}
        </div>

        <div
          className="agent-footer-right text-description whitespace-nowrap"
          style={{
            fontSize: tinyFont,
          }}
        >
          {props.contextButton}
          {editorSurface && !isInEdit && <ModelSelect />}
          {props.toolbarOptions?.hideImageUpload || (
            <>
              <input
                type="file"
                ref={fileInputRef}
                style={{ display: "none" }}
                onChange={(e) => {
                  const files = e.target?.files ?? [];
                  for (const file of files) {
                    props.onFileSelected?.(file);
                  }
                  if (fileInputRef.current) {
                    fileInputRef.current.value = "";
                  }
                }}
              />
              {!editorSurface && (
                <CursorToolTip place="top" content={t("composer.attachFile")}>
                  <button
                    type="button"
                    className="agent-composer-attach"
                    aria-label={t("composer.attachFile")}
                    data-testid="composer-attach-file"
                    onClick={() => fileInputRef.current?.click()}
                  >
                    <PaperClipIcon className="h-3.5 w-3.5" />
                  </button>
                </CursorToolTip>
              )}
            </>
          )}
          {isInEdit && (
            <HoverItem
              className="hidden hover:underline sm:flex"
              onClick={async () => {
                void dispatch(exitEdit({}));
                ideMessenger.post("focusEditor", undefined);
              }}
            >
              <span>{t("composer.exitEdit")}</span>
            </HoverItem>
          )}
          <ComposerActions
            editor={mainEditor}
            editorEmpty={editorEmpty}
            isMainInput={props.isMainInput}
            isInEdit={isInEdit}
            disabled={props.disabled}
            mode={mode}
            sendDisabled={isEnterDisabled}
            sendTooltip={t("composer.send", {
              key: props.toolbarOptions?.enterText ?? "Enter",
            })}
            onSend={async (e) => {
              if (props.onEnter) {
                props.onEnter({
                  useCodebase: false,
                  noContext: useActiveFile
                    ? isMetaEquivalentKeyPressed(e as any) || e.altKey
                    : !(isMetaEquivalentKeyPressed(e as any) || e.altKey),
                });
              }
            }}
          />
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
