import { randomUUID } from "crypto";

import { markFileAsSeen } from "./fileState.js";
import { formatToolError } from "./toolOutput.js";
import { Tool } from "./types.js";
import {
  readWorkspaceTextFile,
  writeWorkspaceTextFile,
} from "./workspaceFiles.js";
import { TntError, TntErrorReason } from "../util/errors.js";

import { scheduleFileRefresh } from "../retrieval/writeRefresh.js";
import { snapshotBeforeWrite } from "../session/checkpoints.js";

type CellType = "code" | "markdown";
type EditMode = "replace" | "insert" | "delete";

interface NotebookCell {
  id?: string;
  cell_type?: string;
  source?: string | string[];
  metadata?: Record<string, unknown>;
  outputs?: unknown[];
  execution_count?: number | null;
  [key: string]: unknown;
}

interface Notebook {
  cells: NotebookCell[];
  [key: string]: unknown;
}

export interface NotebookEditArgs {
  filepath: string;
  edit_mode?: EditMode;
  cell_id?: string;
  cell_index?: number;
  new_source?: string;
  cell_type?: CellType;
}

/** Keep the shape the notebook already uses: a string or the line array. */
function sourceValue(text: string, like: unknown): string | string[] {
  if (!Array.isArray(like)) {
    return text;
  }
  const lines = text.split("\n");
  return lines
    .map((line, index) => (index === lines.length - 1 ? line : `${line}\n`))
    .filter((line, index) => index < lines.length - 1 || line !== "");
}

function locateCell(
  cells: NotebookCell[],
  args: NotebookEditArgs,
): { index: number; cell: NotebookCell } {
  if (typeof args.cell_id === "string" && args.cell_id !== "") {
    const index = cells.findIndex((cell) => cell.id === args.cell_id);
    if (index < 0) {
      throw new TntError(
        TntErrorReason.Unspecified,
        formatToolError({
          what: `No cell with id ${args.cell_id} in ${args.filepath}.`,
          why: "the cell id does not match any cell in the notebook",
          nextStep: `read ${args.filepath} to see the current cell ids, or pass cell_index (0-based) instead`,
        }),
      );
    }
    return { index, cell: cells[index] };
  }

  if (typeof args.cell_index === "number") {
    if (
      !Number.isInteger(args.cell_index) ||
      args.cell_index < 0 ||
      args.cell_index >= cells.length
    ) {
      throw new TntError(
        TntErrorReason.Unspecified,
        formatToolError({
          what: `Cell index ${args.cell_index} is out of range for ${args.filepath}.`,
          why: `the notebook has ${cells.length} cell${cells.length === 1 ? "" : "s"}, indexed from 0`,
          nextStep: `pass cell_index between 0 and ${Math.max(0, cells.length - 1)}`,
        }),
      );
    }
    return { index: args.cell_index, cell: cells[args.cell_index] };
  }

  throw new TntError(
    TntErrorReason.Unspecified,
    formatToolError({
      what: "NotebookEdit needs cell_id or cell_index for this edit.",
      why: "a replace or delete edit must name the cell to change",
      nextStep: "pass cell_id from the notebook or cell_index (0-based)",
    }),
  );
}

function assertCellType(value: unknown): CellType {
  if (value !== "code" && value !== "markdown") {
    throw new TntError(
      TntErrorReason.Unspecified,
      formatToolError({
        what: `Unsupported notebook cell type: ${String(value)}. Use code or markdown.`,
        why: "a notebook cell is either code or markdown",
        nextStep: 'pass cell_type as "code" or "markdown"',
      }),
    );
  }
  return value;
}

function newCell(
  args: NotebookEditArgs,
  text: string,
  notebookUsesIds: boolean,
): NotebookCell {
  const cellType = assertCellType(args.cell_type ?? "code");
  const cell: NotebookCell = {
    cell_type: cellType,
    metadata: {},
    source: text,
  };
  if (cellType === "code") {
    cell.execution_count = null;
    cell.outputs = [];
  }
  if (notebookUsesIds) {
    cell.id = randomUUID().slice(0, 8);
  }
  return cell;
}

/**
 * Edits a Jupyter notebook's cells without rewriting the notebook around them.
 * The file is read and written through the workspace helpers, so an editor that
 * owns the buffer (ACP) sees the same change a local file does.
 */
export const notebookEditTool: Tool = {
  name: "NotebookEdit",
  displayName: "Notebook Edit",
  description: `Edit one cell of a Jupyter notebook (.ipynb). Choose replace (default), insert or delete; name the cell by its id or by its 0-based index. A code cell's stale outputs and execution_count are cleared when its source is replaced, and an inserted cell gets an id when the notebook uses them. The rest of the notebook is preserved as-is.`,
  parameters: {
    type: "object",
    required: ["filepath"],
    properties: {
      filepath: {
        type: "string",
        description: "The .ipynb file to edit",
      },
      edit_mode: {
        type: "string",
        description: "replace (default), insert or delete",
      },
      cell_id: {
        type: "string",
        description: "The id of the target cell",
      },
      cell_index: {
        type: "number",
        description: "The 0-based index of the target cell",
      },
      new_source: {
        type: "string",
        description: "The new cell source for replace or insert",
      },
      cell_type: {
        type: "string",
        description: "code or markdown; defaults to the target cell's type",
      },
    },
  },
  readonly: false,
  isBuiltIn: true,
  interruptible: "never",
  preprocess: async (args) => ({
    args,
    preview: [
      {
        type: "text",
        content: `Will ${args?.edit_mode ?? "replace"} a cell in ${String(
          args?.filepath ?? "the notebook",
        )}`,
      },
    ],
  }),
  run: async (args: NotebookEditArgs): Promise<string> => {
    const mode: EditMode = args.edit_mode ?? "replace";
    if (!["replace", "insert", "delete"].includes(mode)) {
      throw new TntError(
        TntErrorReason.Unspecified,
        formatToolError({
          what: `Unknown notebook edit mode: ${String(args.edit_mode)}.`,
          why: "edit_mode selects one of three operations",
          nextStep: 'pass edit_mode as "replace", "insert" or "delete"',
        }),
      );
    }
    if (mode !== "delete" && typeof args.new_source !== "string") {
      throw new TntError(
        TntErrorReason.Unspecified,
        formatToolError({
          what: `${mode} needs new_source.`,
          why: "the new cell text is missing",
          nextStep: "pass new_source as a string with the cell text",
        }),
      );
    }

    const file = await readWorkspaceTextFile(args.filepath);
    let notebook: Notebook;
    try {
      notebook = JSON.parse(file.content) as Notebook;
    } catch {
      throw new TntError(
        TntErrorReason.Unspecified,
        formatToolError({
          what: `${args.filepath} is not a JSON notebook.`,
          why: "NotebookEdit reads and writes the JSON body of an .ipynb file",
          nextStep:
            "check the path with Glob; for a non-notebook file use Read or Edit",
        }),
      );
    }
    if (!Array.isArray(notebook.cells)) {
      throw new TntError(
        TntErrorReason.Unspecified,
        formatToolError({
          what: `${args.filepath} has no cells array.`,
          why: "a notebook must hold a cells array to edit",
          nextStep:
            "check that the file is a valid .ipynb notebook, or edit it as text with Read and Edit",
        }),
      );
    }

    const notebookUsesIds = notebook.cells.some(
      (cell) => typeof cell.id === "string",
    );
    let summary: string;

    if (mode === "insert") {
      const text = args.new_source as string;
      const cell = newCell(args, text, notebookUsesIds);
      let at = notebook.cells.length;
      if (typeof args.cell_index === "number") {
        if (
          !Number.isInteger(args.cell_index) ||
          args.cell_index < 0 ||
          args.cell_index > notebook.cells.length
        ) {
          throw new TntError(
            TntErrorReason.Unspecified,
            formatToolError({
              what: `Insert index ${args.cell_index} is out of range for ${args.filepath}.`,
              why: `an insert may land from 0 through ${notebook.cells.length}, after the last cell`,
              nextStep: `pass cell_index between 0 and ${notebook.cells.length}`,
            }),
          );
        }
        at = args.cell_index;
      } else if (typeof args.cell_id === "string" && args.cell_id !== "") {
        at = locateCell(notebook.cells, args).index + 1;
      }
      notebook.cells.splice(at, 0, cell);
      summary = `Inserted a ${cell.cell_type} cell at index ${at} in ${args.filepath}.`;
    } else {
      const { index, cell } = locateCell(notebook.cells, args);
      if (mode === "delete") {
        notebook.cells.splice(index, 1);
        summary = `Deleted cell ${index} from ${args.filepath}.`;
      } else {
        const text = args.new_source as string;
        const cellType = assertCellType(
          args.cell_type ?? cell.cell_type ?? "code",
        );
        cell.source = sourceValue(text, cell.source);
        cell.cell_type = cellType;
        if (cellType === "code") {
          cell.execution_count = null;
          cell.outputs = [];
        } else {
          delete cell.outputs;
          delete cell.execution_count;
        }
        summary = `Replaced cell ${index} (${cellType}) in ${args.filepath}.`;
      }
    }

    snapshotBeforeWrite(args.filepath);
    const written = await writeWorkspaceTextFile(
      args.filepath,
      `${JSON.stringify(notebook, null, 2)}\n`,
    );
    markFileAsSeen(written.realPath);
    scheduleFileRefresh(written.realPath);
    return summary;
  },
};
