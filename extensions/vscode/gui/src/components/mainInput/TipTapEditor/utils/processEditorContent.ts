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
import { attachmentRefFromUri } from "../../../../util/attachments";
import {
  Attachment,
  CodeBlock,
  CodeFence,
  Mention,
  PromptBlock,
} from "../extensions";
import { codeFenceHeader } from "../extensions/CodeFence";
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

function codeFenceText(node: JSONContent): string {
  return (node.content ?? []).map((child) => child.text ?? "").join("");
}

function codeFenceToPart(
  node: JSONContent,
  selectedCode: RangeInFile[],
): MessagePart {
  const attrs = (node.attrs ?? {}) as {
    language?: string;
    filePath?: string;
    pathLabel?: string;
    startLine?: number;
    endLine?: number;
    startCharacter?: number;
    endCharacter?: number;
  };
  const content = codeFenceText(node);
  const startLine = attrs.startLine ?? 0;
  const endLine = attrs.endLine ?? 0;
  if (attrs.filePath) {
    selectedCode.push({
      filepath: attrs.filePath,
      range: {
        start: { line: startLine, character: attrs.startCharacter ?? 0 },
        end: { line: endLine, character: attrs.endCharacter ?? 0 },
      },
    });
  }
  const header = codeFenceHeader({
    language: attrs.language ?? "",
    pathLabel: attrs.pathLabel ?? "",
    startLine,
    endLine,
  });
  return {
    type: "text",
    text: `\n\`\`\`${header}\n${content}\n\`\`\`\n`,
  };
}

/**
 * Editor image node -> message part. A `tnt-attachment://<hash>` src (old
 * message whose editorState was externalized on save and not restored to a
 * data URL) becomes an attachment part; data/http URLs stay imageUrl parts
 * (core externalizes data URLs on save).
 */
function imageNodeToPart(src: unknown): MessagePart {
  if (typeof src === "string") {
    const attachment = attachmentRefFromUri(src);
    if (attachment) {
      return {
        type: "attachment",
        attachment,
      };
    }
  }
  return { type: "imageUrl", imageUrl: { url: src as string } };
}

function attachmentNodeToPart(attrs: any): MessagePart | undefined {
  const attachment = attrs?.attachment;
  if (!attachment || typeof attachment !== "object") {
    console.warn("attachment node has no attachment attribute");
    return undefined;
  }
  return {
    type: "attachment",
    attachment,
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
      case CodeFence.name: {
        flushText();
        parts.push(codeFenceToPart(child, selectedCode));
        break;
      }
      case Image.name:
        flushText();
        parts.push(imageNodeToPart(child.attrs?.src));
        break;
      case Attachment.name: {
        const part = attachmentNodeToPart(child.attrs);
        if (part) {
          flushText();
          parts.push(part);
        }
        break;
      }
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
      case CodeFence.name: {
        const part = codeFenceToPart(p, selectedCode);
        if (part.type === "text") {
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
        parts.push(imageNodeToPart(p.attrs?.src));
        break;
      case Attachment.name: {
        const part = attachmentNodeToPart(p.attrs);
        if (part) {
          parts.push(part);
        }
        break;
      }
      default: {
        console.warn("Unexpected content type", p.type);
      }
    }
  }

  return { parts, contextRequests, selectedCode, slashCommandName };
}
