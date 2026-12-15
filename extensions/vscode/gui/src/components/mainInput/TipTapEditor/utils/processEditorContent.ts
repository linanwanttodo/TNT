import Image from "@tiptap/extension-image";
import { Paragraph } from "@tiptap/extension-paragraph";
import { Text } from "@tiptap/extension-text";
import { JSONContent } from "@tiptap/react";
import {
  ContextItemWithId,
  MessagePart,
  RangeInFile,
  TextMessagePart,
} from "core";
import { ctxItemToRifWithContents } from "core/commands/util";
import { getUriDescription } from "core/util/uri";
import { CodeBlock, Mention, PromptBlock } from "../extensions";
import { GetContextRequest } from "./types";

interface MentionAttrs {
  label: string;
  id: string;
  itemType?: string;
  query?: string;
}

function resolvePromptBlock(p: JSONContent): string | undefined {
  return p.attrs?.item.name;
}

function codeBlockToPart(
  p: JSONContent,
  selectedCode: RangeInFile[],
): MessagePart | undefined {
  if (!p.attrs?.item) {
    console.warn("codeBlock has no item attribute");
    return undefined;
  }

  const contextItem = p.attrs.item as ContextItemWithId;
  const rif = ctxItemToRifWithContents(contextItem, true);
  selectedCode.push(rif);

  if (contextItem.editing) {
    return undefined;
  }

  const { extension, relativePathOrBasename } = getUriDescription(
    rif.filepath,
    window.workspacePaths ?? [],
  );
  return {
    type: "text",
    text: `\n\`\`\`${extension} ${relativePathOrBasename} (${rif.range.start.line + 1}-${rif.range.end.line + 1})\n${contextItem.content}\n\`\`\`\n`,
  };
}

function resolveParagraph(
  p: JSONContent,
  contextRequests: GetContextRequest[],
  selectedCode: RangeInFile[],
): MessagePart[] {
  const parts: MessagePart[] = [];
  let text = "";
  const flushText = () => {
    if (text) {
      parts.push({ type: "text", text });
      text = "";
    }
  };

  for (const child of p.content || []) {
    switch (child.type) {
      case Text.name:
        text += child.text ?? "";
        break;
      case Mention.name: {
        const attrs = child.attrs as MentionAttrs;
        contextRequests.push({
          provider:
            attrs.itemType === "contextProvider" ? attrs.id : attrs.itemType!,
          query: attrs.query,
        });
        text += child.attrs?.renderInlineAs ?? child.attrs?.label ?? "";
        break;
      }
      case CodeBlock.name: {
        const part = codeBlockToPart(child, selectedCode);
        if (part) {
          flushText();
          parts.push(part);
        }
        break;
      }
      case Image.name:
        flushText();
        parts.push({
          type: "imageUrl",
          imageUrl: { url: child.attrs?.src },
        });
        break;
      default:
        console.warn("Unexpected child type", child.type);
    }
  }
  flushText();

  if (parts[0]?.type === "text") {
    parts[0].text = parts[0].text.trimStart();
  }
  return parts;
}

export function processEditorContent(editorState: JSONContent) {
  const contextRequests: GetContextRequest[] = [];
  const selectedCode: RangeInFile[] = [];
  let slashCommandName: string | undefined;

  const parts: MessagePart[] = [];
  for (const p of editorState?.content || []) {
    switch (p.type) {
      case PromptBlock.name:
        slashCommandName = resolvePromptBlock(p);
        break;
      case Paragraph.name: {
        const paragraphParts = resolveParagraph(
          p,
          contextRequests,
          selectedCode,
        );
        paragraphParts.forEach((part, index) => {
          const previous = parts[parts.length - 1];
          if (part.type === "text" && previous?.type === "text") {
            (previous as TextMessagePart).text +=
              (index === 0 ? "\n" : "") + part.text;
          } else {
            parts.push(part);
          }
        });
        break;
      }
      case CodeBlock.name: {
        const part = codeBlockToPart(p, selectedCode);
        if (part?.type === "text") {
          if (parts[parts.length - 1]?.type === "text") {
            (parts[parts.length - 1] as TextMessagePart).text +=
              "\n" + part.text;
          } else {
            parts.push(part);
          }
        }
        break;
      }
      case Image.name:
        parts.push({
          type: "imageUrl",
          imageUrl: { url: p.attrs?.src },
        });
        break;
      default: {
        console.warn("Unexpected content type", p.type);
      }
    }
  }

  return { parts, contextRequests, selectedCode, slashCommandName };
}
