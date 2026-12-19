import { Editor, ReactRenderer } from "@tiptap/react";
import {
  ContextProviderDescription,
  ContextSubmenuItem,
  ContextSubmenuItemWithProvider,
} from "core";
import { MutableRefObject } from "react";
import tippy from "tippy.js";
import { IIdeMessenger } from "../../../../context/IdeMessenger";
import { AppDispatch } from "../../../../redux/store";
import {
  filterSlashCommandItems,
  isImmediateSystemCommand,
} from "../../../../util/systemCommands";
import AtMentionDropdown from "../../AtMentionDropdown";
import { ComboBoxItem, ComboBoxItemType, ComboBoxSubAction } from "../../types";
import { TIPPY_DIV_ID } from "../TipTapEditor";
import { SlashCommand } from "../extensions";

function getSuggestion(
  items: (props: { query: string }) => Promise<ComboBoxItem[]>,
  enterSubmenu: (editor: Editor, providerId: string) => void = (editor) => {},
  onClose: () => void = () => {},
  onOpen: () => void = () => {},
) {
  return {
    items,
    allowSpaces: true,
    render: () => {
      let component: any;
      let popup: any;

      const onExit = () => {
        popup?.[0]?.destroy();
        component?.destroy();
        onClose();
      };

      return {
        onStart: (props: any) => {
          component = new ReactRenderer(AtMentionDropdown, {
            props: { ...props, enterSubmenu, onClose: onExit },
            editor: props.editor,
          });

          if (!props.clientRect) {
            console.log("no client rect");
            return;
          }

          const container = document.getElementById(TIPPY_DIV_ID);

          if (!container) {
            console.log("no container");
            return;
          }

          popup = tippy("body", {
            getReferenceClientRect: props.clientRect,
            appendTo: () => container,
            content: component.element,
            showOnCreate: true,
            interactive: true,
            trigger: "manual",
            placement: "bottom-start",
            maxWidth: `${window.innerWidth - 24}px`,
          });

          onOpen();
        },

        onUpdate(props: any) {
          component.updateProps({ ...props, enterSubmenu });

          if (!props.clientRect) {
            return;
          }

          popup[0].setProps({
            getReferenceClientRect: props.clientRect,
          });
        },

        onKeyDown(props: any) {
          if (props.event.key === "Escape") {
            popup[0].hide();

            return true;
          }

          return component.ref?.onKeyDown(props);
        },

        onExit,
      };
    },
  };
}

function getSubActionsForSubmenuItem(
  item: ContextSubmenuItem & { providerTitle: string },
  ideMessenger: IIdeMessenger,
): ComboBoxSubAction[] | undefined {
  if (item.providerTitle === "docs") {
    return [
      {
        label: "Open in new tab",
        icon: "trash",
        action: () => {
          ideMessenger.post("context/removeDocs", { startUrl: item.id });
        },
      },
    ];
  }

  return undefined;
}

export function getContextProviderDropdownOptions(
  availableContextProvidersRef: MutableRefObject<ContextProviderDescription[]>,
  getSubmenuContextItemsRef: MutableRefObject<
    (
      providerTitle: string | undefined,
      query: string,
    ) => ContextSubmenuItemWithProvider[]
  >,
  enterSubmenu: (editor: Editor, providerId: string) => void,
  onClose: () => void,
  onOpen: () => void,
  inSubmenu: MutableRefObject<string | undefined>,
  ideMessenger: IIdeMessenger,
) {
  const items = async ({ query }: { query: string }) => {
    if (inSubmenu.current) {
      const results = getSubmenuContextItemsRef.current(
        inSubmenu.current,
        query,
      );
      return results.map((result) => {
        return {
          ...result,
          label: result.title,
          type: inSubmenu.current as ComboBoxItemType,
          query: result.id,
          subActions: getSubActionsForSubmenuItem(result, ideMessenger),
        };
      });
    }

    const contextProviderMatches: ComboBoxItem[] =
      availableContextProvidersRef.current
        ?.filter(
          (provider) =>
            provider.title.toLowerCase().startsWith(query.toLowerCase()) ||
            provider.displayTitle.toLowerCase().startsWith(query.toLowerCase()),
        )
        .map((provider) => ({
          name: provider.displayTitle,
          description: provider.description,
          id: provider.title,
          title: provider.displayTitle,
          label: provider.displayTitle,
          renderInlineAs: provider.renderInlineAs,
          type: "contextProvider" as ComboBoxItemType,
          contextProvider: provider,
        }))
        .sort((c, _) => (c.id === "file" ? -1 : 1)) || [];

    if (contextProviderMatches.length) {
      contextProviderMatches.push({
        title: "Add more context providers",
        type: "action",
        action: () => {
          ideMessenger.post("openUrl", "");
        },
        description: "",
      });
      return contextProviderMatches;
    }

    // No provider matches -> search all providers
    const results = getSubmenuContextItemsRef.current(undefined, query);
    return results.map((result) => {
      return {
        ...result,
        label: result.title,
        type: result.providerTitle as ComboBoxItemType,
        query: result.id,
        icon: result.icon,
      };
    });
  };

  return getSuggestion(items, enterSubmenu, onClose, onOpen);
}

export function getSlashCommandDropdownOptions(
  availableSlashCommandsRef: MutableRefObject<ComboBoxItem[]>,
  onClose: () => void,
  onOpen: () => void,
  ideMessenger: IIdeMessenger,
  dispatch: AppDispatch,
  inputId: string,
  onExecuteSystemCommand?: (name: string) => void,
) {
  const items = async ({ query }: { query: string }) => {
    const options = [...availableSlashCommandsRef.current];

    const filteredCommands = filterSlashCommandItems(options, query);

    const commandItems = (filteredCommands || []).map((provider) => ({
      name: provider.title,
      description: provider.description,
      id: provider.title,
      title: provider.title,
      label: provider.title,
      type: (provider.type ?? SlashCommand.name) as ComboBoxItemType,
      content: provider.content,
      action: provider.action,
      slashCommandSource: provider.slashCommandSource,
      aliases: provider.aliases,
      systemCommand: provider.systemCommand,
    }));

    if (query.length === 0 && commandItems.length === 0) {
      commandItems.push({
        title: "Create a prompt",
        type: "action" as ComboBoxItemType,
        action: () =>
          ideMessenger.request("config/addLocalWorkspaceBlock", {
            blockType: "prompts",
          }),
        description: "",
        name: "",
        id: "",
        label: "",
        content: "",
        slashCommandSource: undefined,
        aliases: undefined,
        systemCommand: undefined,
      });
    }

    return commandItems;
  };

  const suggestion = getSuggestion(items, undefined, onClose, onOpen);
  return {
    ...suggestion,
    // A space ends the command name: once the user starts typing
    // arguments (`/title My Session`) the dropdown must close instead of
    // filtering on the whole line and swallowing Enter.
    allowSpaces: false,
    command: ({ editor, range, props }: any) => {
      const descriptor = props?.systemCommand;
      if (descriptor) {
        // System commands never become prompt blocks. Immediate ones run
        // now; ones that take an argument are left as `/name ` text for
        // the user to finish, and the send path executes them.
        editor.chain().focus().deleteRange(range).run();
        if (isImmediateSystemCommand(descriptor)) {
          onExecuteSystemCommand?.(descriptor.name);
        } else {
          editor.chain().focus().insertContent(`/${descriptor.name} `).run();
        }
        return;
      }
      editor.chain().focus().deleteRange(range).run();
      editor.commands.insertPrompt(props);
    },
  };
}
