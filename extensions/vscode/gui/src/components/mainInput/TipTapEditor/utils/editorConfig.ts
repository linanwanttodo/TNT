import { Editor, JSONContent } from "@tiptap/core";
import Document from "@tiptap/extension-document";
import History from "@tiptap/extension-history";
import Image from "@tiptap/extension-image";
import Paragraph from "@tiptap/extension-paragraph";
import Placeholder from "@tiptap/extension-placeholder";
import Text from "@tiptap/extension-text";
import { Plugin } from "@tiptap/pm/state";
import { Decoration, DecorationSet } from "@tiptap/pm/view";
import { useEditor } from "@tiptap/react";
import { InputModifiers } from "core";
import { translate } from "../../../../i18n";
import { modelSupportsImages } from "core/llm/autodetect";
import { useRef } from "react";
import { IIdeMessenger } from "../../../../context/IdeMessenger";
import { useSubmenuContextProviders } from "../../../../context/SubmenuContextProviders";
import { useInputHistory } from "../../../../hooks/useInputHistory";
import useUpdatingRef from "../../../../hooks/useUpdatingRef";
import { useAppSelector } from "../../../../redux/hooks";
import { selectUseActiveFile } from "../../../../redux/selectors";
import { selectSelectedChatModel } from "../../../../redux/slices/configSlice";
import { AppDispatch } from "../../../../redux/store";
import { exitEdit } from "../../../../redux/thunks/edit";
import { streamResponseThunk } from "../../../../redux/thunks/streamResponse";
import { getFontSize, isJetBrains } from "../../../../util";
import { uiSubmitWithCtrlEnter } from "../../../../util/settingsMirror";
import {
  Attachment,
  CodeBlock,
  CodeFence,
  Mention,
  PromptBlock,
  SlashCommand,
} from "../extensions";
import { TipTapEditorProps } from "../TipTapEditor";
import {
  getContextProviderDropdownOptions,
  getSlashCommandDropdownOptions,
} from "./getSuggestion";
import { handleFileAttachment } from "./fileAttachment";

export function getPlaceholderText(
  placeholder: TipTapEditorProps["placeholder"],
  historyLength: number,
) {
  if (placeholder) {
    return placeholder;
  }

  return historyLength > 0
    ? translate("chat.followUpPlaceholder")
    : translate("chat.placeholder");
}

/**
 * Checks if the editor content is valid for submission.
 * A valid submission can contain either text content or prompt/code blocks
 *
 * @param json The editor JSON content
 * @returns true if the content is valid for submission, false otherwise
 */
export function hasValidEditorContent(json: JSONContent): boolean {
  // Check for prompt or code blocks, or top-level image/attachment nodes
  const hasPromptOrCodeBlock = json.content?.some(
    (c) =>
      c.type === PromptBlock.name ||
      c.type === CodeBlock.name ||
      c.type === CodeFence.name ||
      c.type === "image" ||
      c.type === Attachment.name,
  );

  // Check for non-whitespace text content
  const hasNonWhitespaceText = json.content?.some((c) =>
    c.content?.some((child) => {
      if (child.type === "text" && child.text) {
        return child.text.trim().length > 0;
      }
      // Mentions, images and attachment chips are valid content on their own
      if (
        child.type === "mention" ||
        child.type === "image" ||
        child.type === Attachment.name
      ) {
        return true;
      }
      return false;
    }),
  );

  // Content is valid if it has either non-whitespace text or special blocks
  return hasNonWhitespaceText || hasPromptOrCodeBlock || false;
}

/**
 * This function is called only once, so we need to use refs to pass in the latest values
 */
export function createEditorConfig(options: {
  props: TipTapEditorProps;
  ideMessenger: IIdeMessenger;
  dispatch: AppDispatch;
}) {
  const { props, ideMessenger, dispatch } = options;

  const { getSubmenuContextItems } = useSubmenuContextProviders();
  const defaultModel = useAppSelector(selectSelectedChatModel);
  const isStreaming = useAppSelector((state) => state.session.isStreaming);
  const useActiveFile = useAppSelector(selectUseActiveFile);
  const historyLength = useAppSelector((store) => store.session.history.length);
  const codeToEdit = useAppSelector((store) => store.editModeState.codeToEdit);
  const isInEdit = useAppSelector((store) => store.session.isInEdit);
  const isInEditRef = useUpdatingRef(isInEdit);

  const inSubmenuRef = useRef<string | undefined>(undefined);
  const inDropdownRef = useRef(false);
  const defaultModelRef = useUpdatingRef(defaultModel);
  const isStreamingRef = useUpdatingRef(isStreaming);
  const getSubmenuContextItemsRef = useUpdatingRef(getSubmenuContextItems);
  const availableContextProvidersRef = useUpdatingRef(
    props.availableContextProviders,
  );
  const historyLengthRef = useUpdatingRef(historyLength);
  const availableSlashCommandsRef = useUpdatingRef(
    props.availableSlashCommands,
  );
  const { prevRef, nextRef, addRef } = useInputHistory(props.historyKey);

  const enterSubmenu = async (editor: Editor, providerId: string) => {
    const contents = editor.getText();
    const indexOfAt = contents.lastIndexOf("@");
    if (indexOfAt === -1) {
      return;
    }

    // Find the position of the last @ character
    // We do this because editor.getText() isn't a correct representation including node views
    let startPos = editor.state.selection.anchor;
    while (
      startPos > 0 &&
      editor.state.doc.textBetween(startPos, startPos + 1) !== "@"
    ) {
      startPos--;
    }
    startPos++;

    editor.commands.deleteRange({
      from: startPos,
      to: editor.state.selection.anchor,
    });
    inSubmenuRef.current = providerId;

    // to trigger refresh of suggestions
    editor.commands.insertContent(":");
    editor.commands.deleteRange({
      from: editor.state.selection.anchor - 1,
      to: editor.state.selection.anchor,
    });
  };

  const onClose = () => {
    inSubmenuRef.current = undefined;
    inDropdownRef.current = false;
  };

  const onOpen = () => {
    inDropdownRef.current = true;
  };

  const editor: Editor | null = useEditor({
    extensions: [
      Document,
      History,
      Image.extend({
        addProseMirrorPlugins() {
          const pastePlugin = new Plugin({
            props: {
              handleDOMEvents: {
                paste(view, event) {
                  const model = defaultModelRef.current;
                  const items = event.clipboardData?.items;
                  if (!items) return;
                  const supportsImages = !!(
                    model &&
                    modelSupportsImages(
                      model.provider,
                      model.model,
                      model.title,
                      model.capabilities,
                    )
                  );
                  for (const item of items) {
                    if (item.kind !== "file") continue;
                    const file = item.getAsFile();
                    if (!file) continue;
                    void handleFileAttachment(
                      ideMessenger,
                      file,
                      { modelSupportsImages: supportsImages },
                      {
                        insertImage: (dataUrl) => {
                          const node = view.state.schema.nodes.image.create({
                            src: dataUrl,
                          });
                          view.dispatch(
                            view.state.tr.insert(
                              view.state.selection.from,
                              node,
                            ),
                          );
                        },
                        insertAttachment: (attachment) => {
                          const { schema } = view.state;
                          const node = schema.nodes.attachment.create({
                            attachment,
                          });
                          const tr = view.state.tr.insert(
                            view.state.selection.from,
                            node,
                          );
                          view.dispatch(tr);
                        },
                      },
                    );
                  }
                },
              },
            },
          });

          const selectionPlugin = new Plugin({
            props: {
              decorations(state) {
                const { selection, doc } = state;
                const decorations: Decoration[] = [];

                if (selection.empty) {
                  return DecorationSet.empty;
                }

                // create custom highlighting for image when selected
                doc.nodesBetween(selection.from, selection.to, (node, pos) => {
                  if (node.type.name === "image") {
                    decorations.push(
                      Decoration.node(pos, pos + node.nodeSize, {
                        class: "selected-image",
                      }),
                    );
                  }
                });

                return DecorationSet.create(doc, decorations);
              },
            },
          });

          return [pastePlugin, selectionPlugin];
        },
      }).configure({
        inline: true,
        HTMLAttributes: {
          class: "agent-inline-image",
        },
      }),
      Placeholder.configure({
        placeholder: getPlaceholderText(
          props.placeholder,
          historyLengthRef.current,
        ),
      }),
      Paragraph.extend({
        addKeyboardShortcuts() {
          return {
            Enter: () => {
              if (inDropdownRef.current) {
                return false;
              }

              // Unified settings mirror (audit #20), read at keypress
              // time so toggling the switch applies immediately.
              const submitWithCtrlEnter = uiSubmitWithCtrlEnter();
              if (submitWithCtrlEnter) {
                return this.editor.commands.first(({ commands }) => [
                  () => commands.newlineInCode(),
                  () => commands.createParagraphNear(),
                  () => commands.liftEmptyBlock(),
                  () => commands.splitBlock(),
                ]);
              }

              onEnter({
                useCodebase: false,
                noContext: !useActiveFile,
              });
              return true;
            },

            "Mod-Enter": () => {
              onEnter({
                useCodebase: false,
                noContext: !!useActiveFile,
              });

              return true;
            },
            "Alt-Enter": () => {
              onEnter({
                useCodebase: false,
                noContext: !!useActiveFile,
              });

              return true;
            },
            "Mod-Backspace": () => {
              // If you press cmd+backspace wanting to cancel,
              // but are inside of a text box, it shouldn't
              // delete the text
              if (isStreamingRef.current) {
                return true;
              }
              return false;
            },
            "Shift-Enter": () =>
              this.editor.commands.first(({ commands }) => [
                () => commands.newlineInCode(),
                () => commands.createParagraphNear(),
                () => commands.liftEmptyBlock(),
                () => commands.splitBlock(),
              ]),

            "Mod-a": () => {
              // override cmd/ctrl+a to include all text and images selection
              this.editor.commands.setTextSelection({
                from: 0,
                to: this.editor.state.doc.content.size,
              });
              return true;
            },

            ArrowUp: () => {
              if (this.editor.state.selection.anchor > 1) {
                return false;
              }

              const previousInput = prevRef.current(
                this.editor.state.toJSON().doc,
              );
              if (previousInput) {
                this.editor.commands.setContent(previousInput);
                setTimeout(() => {
                  this.editor.commands.blur();
                  this.editor.commands.focus("start");
                }, 0);
                return true;
              }
              return false;
            },
            Escape: () => {
              if (inDropdownRef.current) {
                return false;
              }
              // In JetBrains, this is how we close the sidebar when the input box is focused
              if (isJetBrains()) {
                ideMessenger.post("closeSidebar", undefined);
                return true;
              }

              if (isInEditRef.current) {
                void dispatch(
                  exitEdit({
                    openNewSession: false,
                  }),
                );
              }
              ideMessenger.post("focusEditor", undefined);

              return true;
            },
            ArrowDown: () => {
              if (
                this.editor.state.selection.anchor <
                this.editor.state.doc.content.size - 1
              ) {
                return false;
              }
              const nextInput = nextRef.current();
              if (nextInput) {
                this.editor.commands.setContent(nextInput);
                setTimeout(() => {
                  this.editor.commands.blur();
                  this.editor.commands.focus("end");
                }, 0);
                return true;
              }
              return false;
            },
          };
        },
      }).configure({
        HTMLAttributes: {
          class: "my-1",
        },
      }),
      Text,
      Mention.configure({
        suggestion: getContextProviderDropdownOptions(
          availableContextProvidersRef,
          getSubmenuContextItemsRef,
          enterSubmenu,
          onClose,
          onOpen,
          inSubmenuRef,
          ideMessenger,
        ),
      }),
      SlashCommand.configure({
        suggestion: getSlashCommandDropdownOptions(
          availableSlashCommandsRef,
          onClose,
          onOpen,
          ideMessenger,
          dispatch,
          props.inputId,
          (name) => {
            // Immediate system commands go through the normal send path
            // as synthetic input, so message/sessionOp/prompt results
            // are handled in exactly one place. While a turn streams,
            // only /clear (new session) is allowed through.
            if (isStreamingRef.current && name !== "clear") {
              return;
            }
            void dispatch(
              streamResponseThunk({
                editorState: {
                  type: "doc",
                  content: [
                    {
                      type: "paragraph",
                      content: [{ type: "text", text: `/${name}` }],
                    },
                  ],
                },
                modifiers: { useCodebase: false, noContext: true },
              }),
            );
          },
        ),
      }),
      PromptBlock,
      CodeBlock,
      CodeFence,
      Attachment,
    ],
    editorProps: {
      attributes: {
        "data-testid": props.isMainInput
          ? "editor-input-main"
          : `editor-input-${props.inputId}`,
        class: "ProseMirror outline-none overflow-hidden",
        style: `font-size: ${getFontSize()}px;`,
      },
    },
    content: props.editorState,
    editable: !isStreaming || props.isMainInput,
  });

  const onEnter = (modifiers: InputModifiers) => {
    if (!editor) {
      return;
    }
    if (isStreamingRef.current || (codeToEdit.length === 0 && isInEdit)) {
      return;
    }

    const json = editor.getJSON();

    // Don't do anything if input box doesn't have valid content
    if (!hasValidEditorContent(json)) {
      return;
    }

    if (props.isMainInput) {
      addRef.current(json);
    }

    props.onEnter(json, modifiers, editor);
  };

  return { editor, onEnter };
}
