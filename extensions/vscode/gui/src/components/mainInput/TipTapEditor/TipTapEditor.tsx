import { Editor, EditorContent, JSONContent } from "@tiptap/react";
import { ContextProviderDescription, InputModifiers } from "core";
import { modelSupportsImages } from "core/llm/autodetect";
import {
  memo,
  useCallback,
  useContext,
  useEffect,
  useRef,
  useState,
} from "react";
import { IdeMessengerContext } from "../../../context/IdeMessenger";
import useIsOSREnabled from "../../../hooks/useIsOSREnabled";
import useUpdatingRef from "../../../hooks/useUpdatingRef";
import { useAppDispatch, useAppSelector } from "../../../redux/hooks";
import { selectSelectedChatModel } from "../../../redux/slices/configSlice";
import InputToolbar, { ToolbarOptions } from "../InputToolbar";
import { useGhostSuggestion } from "../useGhostSuggestion";
import { useTranslation } from "../../../i18n";
import { ComboBoxItem } from "../types";
import { DragOverlay } from "./components/DragOverlay";
import { InputBoxDiv } from "./components/StyledComponents";
import { useMainEditor } from "./MainEditorProvider";
import "./TipTapEditor.css";
import { createEditorConfig, getPlaceholderText } from "./utils/editorConfig";
import { handleFileAttachment } from "./utils/fileAttachment";
import { insertInlineImage } from "./utils/selectionInserts";
import { useEditorEventHandlers } from "./utils/keyHandlers";

export interface TipTapEditorProps {
  availableContextProviders: ContextProviderDescription[];
  availableSlashCommands: ComboBoxItem[];
  isMainInput: boolean;
  onEnter: (
    editorState: JSONContent,
    modifiers: InputModifiers,
    editor: Editor,
  ) => void;
  editorState?: JSONContent;
  toolbarOptions?: ToolbarOptions;
  placeholder?: string;
  historyKey: string;

  // TODO: This isn't actually used anywhere in this component, but it appears
  // to be pulled into some of our TipTap extensions.
  inputId: string;
  composerEmpty?: boolean;
  contextButton?: React.ReactNode;
}

export const TIPPY_DIV_ID = "tippy-js-div";

function TipTapEditorInner(props: TipTapEditorProps) {
  const dispatch = useAppDispatch();
  const mainEditorContext = useMainEditor();

  const ideMessenger = useContext(IdeMessengerContext);
  const isOSREnabled = useIsOSREnabled();

  const defaultModel = useAppSelector(selectSelectedChatModel);
  const isStreaming = useAppSelector((state) => state.session.isStreaming);
  const historyLength = useAppSelector((store) => store.session.history.length);
  const isInEdit = useAppSelector((store) => store.session.isInEdit);

  const { editor, onEnter } = createEditorConfig({
    props,
    ideMessenger,
    dispatch,
  });

  // Register the main editor with the provider
  useEffect(() => {
    if (props.isMainInput && editor) {
      mainEditorContext.setMainEditor(editor);
      mainEditorContext.setInputId(props.inputId);
      mainEditorContext.onEnterRef.current = onEnter;
    }
  }, [
    editor,
    props.isMainInput,
    props.inputId,
    mainEditorContext,
    onEnter,
    isStreaming,
  ]);

  const [shouldHideToolbar, setShouldHideToolbar] = useState(true);

  useEffect(() => {
    if (!editor) {
      return;
    }
    const placeholder = getPlaceholderText(props.placeholder, historyLength);
    const placeholderExt = editor.extensionManager.extensions.find(
      (e) => e.name === "placeholder",
    ) as any;
    if (placeholderExt) {
      placeholderExt.options["placeholder"] = placeholder;
      editor.view.dispatch(editor.state.tr);
    }
  }, [editor, props.placeholder, historyLength]);

  useEffect(() => {
    if (props.isMainInput) {
      editor?.commands.clearContent(true);
    }
  }, [editor, props.isMainInput]);

  useEffect(() => {
    if (isInEdit) {
      setShouldHideToolbar(false);
    }
  }, [isInEdit]);

  const editorFocusedRef = useUpdatingRef(editor?.isFocused, [editor]);

  useEffect(() => {
    if (props.isMainInput) {
      /**
       * I have a strong suspicion that many of the other focus
       * commands are redundant, especially the ones inside
       * useTimeout.
       */
      editor?.commands.focus();
    }
  }, [props.isMainInput, editor]);

  // Re-focus main input after done generating
  useEffect(() => {
    if (editor && !isStreaming && props.isMainInput && document.hasFocus()) {
      editor.commands.focus(undefined, { scrollIntoView: false });
    }
  }, [props.isMainInput, isStreaming, editor]);

  // Recovery mechanism: ensure historical inputs regain editability when streaming ends
  useEffect(() => {
    if (!isStreaming && !props.isMainInput && editor) {
      // Small delay to ensure editor state has settled after streaming transition
      const timeoutId = setTimeout(() => {
        if (editor && !editor.isDestroyed) {
          // Force re-enable the editor
          editor.setOptions({ editable: true });
          // Trigger view update to refresh editor state
          editor.view.dispatch(editor.state.tr);
        }
      }, 100);

      return () => clearTimeout(timeoutId);
    }
  }, [isStreaming, props.isMainInput]);

  const [showDragOverMsg, setShowDragOverMsg] = useState(false);

  const [activeKey, setActiveKey] = useState<string | null>(null);

  // Whether the input has grown past a single line. The bottom composer in the
  // editor panel stays a pill while it holds one line and only becomes a
  // rounded box once the text wraps (or the user presses Enter).
  const editorBoxRef = useRef<HTMLDivElement | null>(null);
  const [isMultiline, setIsMultiline] = useState(false);

  useEffect(() => {
    const box = editorBoxRef.current;
    if (!box) {
      return;
    }
    const measure = () => {
      const content = box.querySelector(".tiptap") as HTMLElement | null;
      if (!content) {
        return;
      }
      const style = window.getComputedStyle(content);
      const lineHeight = parseFloat(style.lineHeight) || 24;
      const padding =
        (parseFloat(style.paddingTop) || 0) +
        (parseFloat(style.paddingBottom) || 0);
      const lines = Math.round(
        Math.max(content.scrollHeight - padding, 0) / lineHeight,
      );
      setIsMultiline(lines > 1);
    };
    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(box);
    const content = box.querySelector(".tiptap");
    if (content) {
      observer.observe(content);
    }
    // The pill caps the editor height, so typing until text wraps may not
    // resize anything the observer watches; re-measure on each edit.
    editor?.on("update", measure);
    editor?.on("selectionUpdate", measure);
    return () => {
      observer.disconnect();
      editor?.off("update", measure);
      editor?.off("selectionUpdate", measure);
    };
  }, [editor]);

  const insertCharacterWithWhitespace = useCallback(
    (char: string) => {
      if (!editor) {
        return;
      }
      const text = editor.getText();
      if (!text.endsWith(char)) {
        if (text.length > 0 && !text.endsWith(" ")) {
          editor.commands.insertContent(` ${char}`);
        } else {
          editor.commands.insertContent(char);
        }
      }
    },
    [editor],
  );

  const { t } = useTranslation();
  const { suggestion: ghostSuggestion, handleGhostKeyDown } =
    useGhostSuggestion(editor, props.isMainInput);

  const { handleKeyUp, handleKeyDown } = useEditorEventHandlers({
    editor,
    isOSREnabled: isOSREnabled,
    editorFocusedRef,
    setActiveKey,
  });

  const blurTimeout = useRef<NodeJS.Timeout | null>(null);
  const cancelBlurTimeout = useCallback(() => {
    if (blurTimeout.current) {
      clearTimeout(blurTimeout.current);
      blurTimeout.current = null;
    }
  }, [blurTimeout]);

  const handleBlur = useCallback(
    (e: React.FocusEvent) => {
      if (isInEdit) {
        return;
      }
      // Check if the new focus target is within our InputBoxDiv
      const currentTarget = e.currentTarget;
      const relatedTarget = e.relatedTarget as Node | null;

      if (relatedTarget && currentTarget?.contains(relatedTarget)) {
        return;
      }
      // Otherwise give e.g. listboxes a chance to cancel the hiding
      blurTimeout.current = setTimeout(() => {
        setShouldHideToolbar(true);
      }, 100);
    },
    [isInEdit, blurTimeout],
  );

  const handleFocus = useCallback(() => {
    cancelBlurTimeout();
    setShouldHideToolbar(false);
  }, [cancelBlurTimeout]);

  return (
    <InputBoxDiv
      onFocus={handleFocus}
      onBlur={handleBlur}
      onKeyDown={(event) => {
        if (handleGhostKeyDown(event)) {
          return;
        }
        handleKeyDown(event);
      }}
      onKeyUp={handleKeyUp}
      className={`agent-composer ${
        !props.isMainInput && shouldHideToolbar
          ? "cursor-pointer"
          : "cursor-text"
      }`}
      data-empty={props.composerEmpty ? "true" : undefined}
      data-multiline={isMultiline ? "true" : undefined}
      onClick={() => {
        editor?.commands.focus();
      }}
      onDragOver={(event) => {
        event.preventDefault();
        setShowDragOverMsg(true);
      }}
      onDragLeave={(e) => {
        if (e.relatedTarget === null) {
          if (e.shiftKey) {
            setShowDragOverMsg(false);
          } else {
            setTimeout(() => setShowDragOverMsg(false), 2000);
          }
        }
      }}
      onDragEnter={() => {
        setShowDragOverMsg(true);
      }}
      onDrop={(event) => {
        setShowDragOverMsg(false);
        event.preventDefault();
        const files = Array.from(event.dataTransfer.files ?? []);
        if (files.length === 0 || !editor) {
          return;
        }
        const supportsImages = !!(
          defaultModel &&
          modelSupportsImages(
            defaultModel.provider,
            defaultModel.model,
            defaultModel.title,
            defaultModel.capabilities,
          )
        );
        for (const file of files) {
          void handleFileAttachment(
            ideMessenger,
            file,
            { modelSupportsImages: supportsImages },
            {
              insertImage: (dataUrl) => {
                insertInlineImage(editor, dataUrl);
              },
              insertAttachment: (attachment) => {
                editor.commands.insertContentAt(editor.state.selection.from, [
                  { type: "attachment", attrs: { attachment } },
                  { type: "text", text: " " },
                ]);
              },
            },
          );
        }
      }}
    >
      <div
        className="agent-composer-editor"
        ref={editorBoxRef}
        data-ghost={ghostSuggestion ? "true" : undefined}
      >
        {ghostSuggestion && (
          <div className="agent-ghost-suggestion" aria-hidden="true">
            <span className="agent-ghost-text">{ghostSuggestion}</span>
            <span className="agent-ghost-hint">{t("composer.ghostHint")}</span>
          </div>
        )}
        <EditorContent
          className={`scroll-container overflow-y-scroll ${props.isMainInput ? "max-h-[70vh]" : ""}`}
          spellCheck={false}
          editor={editor}
          onClick={(event) => {
            event.stopPropagation();
          }}
        />
        <InputToolbar
          isMainInput={props.isMainInput}
          composerEmpty={props.composerEmpty}
          contextButton={props.contextButton}
          toolbarOptions={props.toolbarOptions}
          activeKey={activeKey}
          hidden={shouldHideToolbar && !props.isMainInput}
          onAddContextItem={() => insertCharacterWithWhitespace("@")}
          onEnter={onEnter}
          onFileSelected={(file) => {
            if (!editor) {
              return;
            }
            const supportsImages = !!(
              defaultModel &&
              modelSupportsImages(
                defaultModel.provider,
                defaultModel.model,
                defaultModel.title,
                defaultModel.capabilities,
              )
            );
            void handleFileAttachment(
              ideMessenger,
              file,
              { modelSupportsImages: supportsImages },
              {
                insertImage: (dataUrl) => {
                  insertInlineImage(editor, dataUrl);
                },
                insertAttachment: (attachment) => {
                  editor.commands.insertContentAt(editor.state.selection.from, [
                    { type: "attachment", attrs: { attachment } },
                    { type: "text", text: " " },
                  ]);
                },
              },
            );
          }}
          disabled={isStreaming}
        />
      </div>

      {showDragOverMsg && (
        <DragOverlay show={showDragOverMsg} setShow={setShowDragOverMsg} />
      )}
      <div id={TIPPY_DIV_ID} className="fixed z-50" />
    </InputBoxDiv>
  );
}

function toolbarOptionsEqual(a?: ToolbarOptions, b?: ToolbarOptions) {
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

const MemoInner = memo(
  TipTapEditorInner,
  (prev, next) =>
    prev.isMainInput === next.isMainInput &&
    prev.placeholder === next.placeholder &&
    prev.historyKey === next.historyKey &&
    prev.inputId === next.inputId &&
    prev.composerEmpty === next.composerEmpty &&
    prev.contextButton === next.contextButton &&
    toolbarOptionsEqual(prev.toolbarOptions, next.toolbarOptions) &&
    (prev.availableContextProviders?.length || 0) ===
      (next.availableContextProviders?.length || 0) &&
    (prev.availableSlashCommands?.length || 0) ===
      (next.availableSlashCommands?.length || 0),
);

export function TipTapEditor(props: TipTapEditorProps) {
  return (
    <div className="relative w-full">
      <MemoInner {...props} />
    </div>
  );
}
