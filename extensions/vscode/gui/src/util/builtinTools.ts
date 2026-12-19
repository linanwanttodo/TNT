import type { Tool } from "core";
import { BUILT_IN_GROUP_NAME } from "core/tools/builtIn";

/**
 * The built-in tools the VS Code engine exposes to the model. The names match
 * the CLI tool registry so tool policies chosen here map one-to-one onto the
 * engine's permission policies.
 */
const definitions: Array<{
  name: string;
  title: string;
  descriptionKey: string;
  readonly?: boolean;
  parameters?: {
    type: "object";
    required?: string[];
    properties: Record<
      string,
      { type: string; description: string; enum?: string[] }
    >;
  };
}> = [
  {
    name: "Read",
    title: "Read File",
    descriptionKey: "tools.desc.Read",
    readonly: true,
    parameters: {
      type: "object",
      required: ["filepath"],
      properties: {
        filepath: { type: "string", description: "Path of the file to read" },
        start_line: { type: "number", description: "First line (1-based)" },
        end_line: { type: "number", description: "Last line (inclusive)" },
      },
    },
  },
  {
    name: "Write",
    title: "Write File",
    descriptionKey: "tools.desc.Write",
    parameters: {
      type: "object",
      required: ["filepath", "contents"],
      properties: {
        filepath: { type: "string", description: "Path of the file to write" },
        contents: { type: "string", description: "File contents" },
      },
    },
  },
  {
    name: "Edit",
    title: "Edit File",
    descriptionKey: "tools.desc.Edit",
    parameters: {
      type: "object",
      required: ["filepath", "old_string", "new_string"],
      properties: {
        filepath: { type: "string", description: "Path of the file to edit" },
        old_string: { type: "string", description: "Text to replace" },
        new_string: { type: "string", description: "Replacement text" },
      },
    },
  },
  {
    name: "MultiEdit",
    title: "Multi Edit",
    descriptionKey: "tools.desc.MultiEdit",
    parameters: {
      type: "object",
      required: ["filepath", "edits"],
      properties: {
        filepath: { type: "string", description: "Path of the file to edit" },
        edits: { type: "string", description: "List of replacements" },
      },
    },
  },
  {
    name: "ApplyPatch",
    title: "Apply Patch",
    descriptionKey: "tools.desc.ApplyPatch",
    parameters: {
      type: "object",
      required: ["input"],
      properties: {
        input: { type: "string", description: "Unified diff patch" },
      },
    },
  },
  {
    name: "Glob",
    title: "Glob Files",
    descriptionKey: "tools.desc.Glob",
    readonly: true,
    parameters: {
      type: "object",
      required: ["pattern"],
      properties: {
        pattern: { type: "string", description: "Glob pattern" },
      },
    },
  },
  {
    name: "Search",
    title: "Search Code",
    descriptionKey: "tools.desc.Search",
    readonly: true,
    parameters: {
      type: "object",
      required: ["pattern"],
      properties: {
        pattern: { type: "string", description: "Search pattern" },
        path: { type: "string", description: "Directory or file to search" },
      },
    },
  },
  {
    name: "List",
    title: "List Files",
    descriptionKey: "tools.desc.List",
    readonly: true,
    parameters: {
      type: "object",
      properties: {
        path: { type: "string", description: "Directory to list" },
      },
    },
  },
  {
    name: "Delete",
    title: "Delete File",
    descriptionKey: "tools.desc.Delete",
    parameters: {
      type: "object",
      required: ["filepath"],
      properties: {
        filepath: { type: "string", description: "Path of the file to delete" },
      },
    },
  },
  {
    name: "Fetch",
    title: "Fetch URL",
    descriptionKey: "tools.desc.Fetch",
    readonly: true,
    parameters: {
      type: "object",
      required: ["url"],
      properties: {
        url: { type: "string", description: "URL to fetch" },
      },
    },
  },
  {
    name: "Bash",
    title: "Terminal",
    descriptionKey: "tools.desc.Bash",
    parameters: {
      type: "object",
      required: ["command"],
      properties: {
        command: { type: "string", description: "Command to run" },
      },
    },
  },
];

/** Code Mode pilot: shown in the catalog only when the setting is on. */
export const CODE_MODE_TOOL_DEFINITION = {
  name: "Code",
  title: "Code",
  descriptionKey: "tools.desc.Code",
  readonly: true,
  parameters: {
    type: "object" as const,
    required: ["script"],
    properties: {
      script: {
        type: "string",
        description: "Program composing read-only tools",
      },
    },
  },
};

export const ENGINE_BUILTIN_TOOLS: Tool[] = definitions.map((definition) => ({
  type: "function",
  displayTitle: definition.title,
  readonly: definition.readonly ?? false,
  group: BUILT_IN_GROUP_NAME,
  function: {
    name: definition.name,
    description: definition.descriptionKey,
    parameters: definition.parameters ?? {
      type: "object",
      properties: {},
    },
  },
  defaultToolPolicy: definition.readonly
    ? "allowedWithoutPermission"
    : "allowedWithPermission",
})) as unknown as Tool[];

export const CODE_MODE_TOOL: Tool = {
  type: "function",
  displayTitle: CODE_MODE_TOOL_DEFINITION.title,
  readonly: true,
  group: BUILT_IN_GROUP_NAME,
  function: {
    name: CODE_MODE_TOOL_DEFINITION.name,
    description: CODE_MODE_TOOL_DEFINITION.descriptionKey,
    parameters: CODE_MODE_TOOL_DEFINITION.parameters,
  },
  defaultToolPolicy: "allowedWithoutPermission",
} as unknown as Tool;
