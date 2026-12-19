import { SlashCommandDescWithSource } from "core";
import type { CommandDescriptor } from "core/commands/registry/types";
import { describe, expect, it } from "vitest";
import {
  editorPlainText,
  filterSlashCommandItems,
  isImmediateSystemCommand,
  mergeSlashCommandItems,
  parseSystemCommandInput,
} from "./systemCommands";

const system = (
  name: string,
  extra: Partial<CommandDescriptor> = {},
): CommandDescriptor => ({
  name,
  descriptionKey: `cmd.${name}`,
  kind: "system",
  source: "builtin",
  ...extra,
});

const configCmd = (
  name: string,
  source: SlashCommandDescWithSource["source"] = "prompt-file-v2",
): SlashCommandDescWithSource => ({
  name,
  description: `${name} prompt`,
  prompt: `do ${name}`,
  source,
});

const translate = (key: string) => (key === "cmd.help" ? "Show help" : key);

describe("mergeSlashCommandItems", () => {
  it("puts system commands first and shadows same-named config prompts", () => {
    const items = mergeSlashCommandItems(
      [system("help"), system("clear", { immediate: true })],
      [configCmd("help"), configCmd("review")],
      translate,
    );
    expect(items.map((item) => item.title)).toEqual([
      "help",
      "clear",
      "review",
    ]);
    expect(items[0].systemCommand?.name).toBe("help");
    expect(items[0].description).toBe("Show help");
    expect(items[2].systemCommand).toBeUndefined();
  });

  it("writes the config source to slashCommandSource, the field edit mode reads", () => {
    const items = mergeSlashCommandItems(
      [],
      [configCmd("review", "invokable-rule")],
      translate,
    );
    expect(items[0].slashCommandSource).toBe("invokable-rule");
    expect((items[0] as any).source).toBeUndefined();
  });

  it("falls back to the literal description when the i18n key is unknown", () => {
    const items = mergeSlashCommandItems(
      [system("cost", { description: "Show cost" })],
      [],
      translate,
    );
    expect(items[0].description).toBe("Show cost");
  });

  it("keeps hidden system commands out of the dropdown", () => {
    const items = mergeSlashCommandItems(
      [system("help"), system("secret", { hidden: true })],
      [],
      translate,
    );
    expect(items.map((item) => item.title)).toEqual(["help"]);
  });

  it("de-duplicates config prompts claimed by a system alias", () => {
    const items = mergeSlashCommandItems(
      [system("title", { aliases: ["rename"] })],
      [configCmd("rename")],
      translate,
    );
    expect(items.map((item) => item.title)).toEqual(["title"]);
  });
});

describe("filterSlashCommandItems", () => {
  const items = mergeSlashCommandItems(
    [system("help"), system("title", { aliases: ["rename"] })],
    [configCmd("helper"), configCmd("review")],
    translate,
  );

  it("ranks name-prefix before substring matches", () => {
    expect(
      filterSlashCommandItems(items, "hel").map((item) => item.title),
    ).toEqual(["help", "helper"]);
    expect(
      filterSlashCommandItems(items, "elp").map((item) => item.title),
    ).toEqual(["help", "helper"]);
  });

  it("matches aliases", () => {
    expect(
      filterSlashCommandItems(items, "ren").map((item) => item.title),
    ).toEqual(["title"]);
  });

  it("returns everything for an empty query", () => {
    expect(filterSlashCommandItems(items, "")).toHaveLength(items.length);
  });
});

describe("isImmediateSystemCommand", () => {
  it("respects the descriptor flag", () => {
    expect(isImmediateSystemCommand(system("clear", { immediate: true }))).toBe(
      true,
    );
    expect(isImmediateSystemCommand(system("help", { immediate: false }))).toBe(
      false,
    );
  });

  it("runs no-argument commands on selection and inserts arg-taking ones", () => {
    expect(isImmediateSystemCommand(system("help"))).toBe(true);
    // /help takes an optional topic but still runs when picked.
    expect(
      isImmediateSystemCommand(system("help", { argsHint: "[command]" })),
    ).toBe(true);
    expect(isImmediateSystemCommand(system("init", { kind: "prompt" }))).toBe(
      true,
    );
    expect(isImmediateSystemCommand(system("title"))).toBe(false);
    expect(isImmediateSystemCommand(system("goal"))).toBe(false);
    expect(isImmediateSystemCommand(system("language"))).toBe(false);
    expect(
      isImmediateSystemCommand(system("custom", { argsHint: "<x>" })),
    ).toBe(false);
  });
});

describe("parseSystemCommandInput", () => {
  const descriptors = [
    system("help"),
    system("title", { aliases: ["rename"] }),
  ];

  it("parses name and quoted args", () => {
    expect(parseSystemCommandInput('/title "my session"', descriptors)).toEqual(
      {
        descriptor: descriptors[1],
        name: "title",
        args: ["my session"],
      },
    );
  });

  it("resolves aliases to the canonical name", () => {
    expect(parseSystemCommandInput("/rename new name", descriptors)?.name).toBe(
      "title",
    );
  });

  it("returns undefined for unknown slash names and ordinary text", () => {
    expect(parseSystemCommandInput("/usr/bin", descriptors)).toBeUndefined();
    expect(parseSystemCommandInput("hello /help", descriptors)).toBeUndefined();
    expect(parseSystemCommandInput("/", descriptors)).toBeUndefined();
  });

  it("does not execute path-shaped input like /title/foo", () => {
    expect(
      parseSystemCommandInput("/title/foo", descriptors),
    ).toBeUndefined();
    expect(parseSystemCommandInput("/help/foo", descriptors)).toBeUndefined();
    // Whitespace still separates a real argument that starts with /.
    expect(parseSystemCommandInput("/title /foo", descriptors)?.args).toEqual(
      ["/foo"],
    );
  });

  it("marks known builtins the host does not offer as unavailable", () => {
    const compact = parseSystemCommandInput("/compact", descriptors);
    expect(compact?.name).toBe("compact");
    expect(compact?.unavailable).toBe(true);
    const theme = parseSystemCommandInput("/theme", descriptors);
    expect(theme?.name).toBe("theme");
    expect(theme?.unavailable).toBe(true);
    // /rename resolves through the offered alias when present, and is
    // still recognised (for the host to execute/error) when it is not.
    expect(parseSystemCommandInput("/rename x", descriptors)?.unavailable).toBe(
      undefined,
    );
    const bare = parseSystemCommandInput("/rename x", [system("help")]);
    expect(bare?.name).toBe("rename");
    expect(bare?.unavailable).toBe(true);
  });
});

describe("editorPlainText", () => {
  it("returns text for plain paragraphs", () => {
    expect(
      editorPlainText({
        type: "doc",
        content: [
          { type: "paragraph", content: [{ type: "text", text: "/help" }] },
        ],
      }),
    ).toBe("/help");
  });

  it("returns undefined when a prompt block or mention is present", () => {
    expect(
      editorPlainText({
        type: "doc",
        content: [{ type: "prompt-block", attrs: { item: {} } }],
      }),
    ).toBeUndefined();
    expect(
      editorPlainText({
        type: "doc",
        content: [
          {
            type: "paragraph",
            content: [{ type: "mention", attrs: { id: "file" } }],
          },
        ],
      }),
    ).toBeUndefined();
  });
});
