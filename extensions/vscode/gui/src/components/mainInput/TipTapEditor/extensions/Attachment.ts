import { mergeAttributes, Node } from "@tiptap/core";
import {
  AttachmentRef,
  attachmentPlaceholderLabel,
} from "../../../../util/attachments";

/**
 * Inline chip representing a file/image attachment reference (path or store
 * ref). The editorState only persists the AttachmentRef (no file contents /
 * base64); processEditorContent turns the node into an attachment message
 * part on send.
 */
export const Attachment = Node.create({
  name: "attachment",

  group: "inline",

  inline: true,

  selectable: true,

  atom: true,

  addAttributes() {
    return {
      attachment: {
        default: null,
        parseHTML: (element) => {
          const raw = element.getAttribute("data-attachment");
          if (!raw) {
            return null;
          }
          try {
            return JSON.parse(raw) as AttachmentRef;
          } catch {
            return null;
          }
        },
        renderHTML: (attributes) => {
          if (!attributes.attachment) {
            return {};
          }
          return {
            "data-attachment": JSON.stringify(attributes.attachment),
          };
        },
      },
    };
  },

  parseHTML() {
    return [{ tag: `span[data-type="${this.name}"]` }];
  },

  renderHTML({ node, HTMLAttributes }) {
    const attachment = node.attrs.attachment as AttachmentRef | null;
    const label = attachment
      ? attachmentPlaceholderLabel(attachment)
      : "[Attachment]";
    return [
      "span",
      mergeAttributes(
        { "data-type": this.name, class: "attachment-chip" },
        HTMLAttributes,
      ),
      label,
    ];
  },
});
