import { describe, expect, it } from "vitest";

import { ansiToHtml, color256ToHex, stripAnsi } from "./ansi.js";

describe("ansiToHtml", () => {
  const truthTable: Array<[string, string, string]> = [
    [
      "escapes text that carries no escape sequence",
      'a<b>&"',
      "a&lt;b&gt;&amp;&quot;",
    ],
    ["drops a reset with nothing open", "\u001b[0mtext", "text"],
    ["drops an empty parameter SGR", "\u001b[mtext", "text"],
    [
      "renders the base foreground colours",
      "\u001b[31mred\u001b[0m",
      '<span style="color:#cd3131">red</span>',
    ],
    [
      "renders a bright foreground colour",
      "\u001b[91mhi\u001b[0m",
      '<span style="color:#f14c4c">hi</span>',
    ],
    [
      "renders a background colour",
      "\u001b[44mblue\u001b[0m",
      '<span style="background-color:#2472c8">blue</span>',
    ],
    [
      "renders a bright background colour",
      "\u001b[101mbg\u001b[0m",
      '<span style="background-color:#f14c4c">bg</span>',
    ],
    [
      "renders bold and closes it",
      "\u001b[1mbold\u001b[22mplain",
      '<span style="font-weight:600">bold</span>plain',
    ],
    [
      "renders dim",
      "\u001b[2mfaint\u001b[0m",
      '<span style="opacity:0.65">faint</span>',
    ],
    [
      "renders italic and underline",
      "\u001b[3;4mboth\u001b[0m",
      '<span style="font-style:italic;text-decoration:underline">both</span>',
    ],
    [
      "keeps declaration order for stacked styles",
      "\u001b[1;2;3;4mall\u001b[0m",
      '<span style="font-weight:600;opacity:0.65;font-style:italic;text-decoration:underline">all</span>',
    ],
    [
      "swaps the defaults for reverse video",
      "\u001b[7minv\u001b[27m",
      '<span style="color:var(--surface);background-color:var(--text)">inv</span>',
    ],
    [
      "swaps an explicit colour for reverse video",
      "\u001b[31;7minv\u001b[0m",
      '<span style="color:var(--surface);background-color:#cd3131">inv</span>',
    ],
    [
      "resolves a 256-colour cube entry",
      "\u001b[38;5;196mcube\u001b[0m",
      '<span style="color:#ff0000">cube</span>',
    ],
    [
      "resolves a 256-colour grey",
      "\u001b[48;5;255mgrey\u001b[0m",
      '<span style="background-color:#eeeeee">grey</span>',
    ],
    [
      "resolves true colour",
      "\u001b[38;2;1;2;3mrgb\u001b[0m",
      '<span style="color:rgb(1,2,3)">rgb</span>',
    ],
    [
      "clamps true colour components",
      "\u001b[38;2;300;-5;0mrgb\u001b[0m",
      '<span style="color:rgb(255,0,0)">rgb</span>',
    ],
    ["drops a cursor movement", "before\u001b[2Kafter", "beforeafter"],
    ["drops a private mode set", "\u001b[?25lhidden\u001b[?25h", "hidden"],
    ["drops a window title", "\u001b]0;title\u0007text", "text"],
    ["drops a carriage return", "one\rtwo", "onetwo"],
    ["keeps tabs and newlines", "a\tb\nc", "a\tb\nc"],
    [
      "renders an OSC 8 link",
      "\u001b]8;;https://example.com\u0007here\u001b]8;;\u0007",
      '<a href="https://example.com" rel="noreferrer noopener">here</a>',
    ],
    [
      "refuses a javascript OSC 8 link",
      "\u001b]8;;javascript:alert(1)\u0007x\u001b]8;;\u0007",
      "x",
    ],
    [
      "escapes text inside a styled span",
      "\u001b[32m<x>\u001b[0m",
      '<span style="color:#0dbc79">&lt;x&gt;</span>',
    ],
  ];

  for (const [name, input, expected] of truthTable) {
    it(name, () => {
      expect(ansiToHtml(input)).toBe(expected);
    });
  }

  it("returns an empty string for empty input", () => {
    expect(ansiToHtml("")).toBe("");
  });

  it("color256ToHex clamps out-of-range indexes", () => {
    expect(color256ToHex(-1)).toBe("#000000");
    expect(color256ToHex(300)).toBe("#ffffff");
  });
});

describe("stripAnsi", () => {
  it("removes colour and cursor sequences but keeps the text", () => {
    expect(stripAnsi("\u001b[31mred\u001b[0m \u001b[2Kdone")).toBe("red done");
  });
});
