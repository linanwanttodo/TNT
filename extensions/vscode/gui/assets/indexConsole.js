import {
  r as p,
  v as P,
  j as e,
  F as E,
  a as A,
  b as G,
  c as U,
  d as D,
  e as z,
  R as H,
  f as J,
} from "./agent-pane.js";
const W = 32;
function _(t, r) {
  let s = t.results[t.results.length - 1];
  s == null || s.length == W ? t.results.push([r]) : s.push(r);
}
function K(t) {
  t.results;
  let r = t.results[t.results.length - 1],
    s;
  return (
    r == null || r.length == W
      ? (s = [...t.results])
      : ((s = t.results.slice(0, -1)), s.push([...r])),
    { ...t, results: s }
  );
}
function I(t, r) {
  const s = t.interactions,
    o = new Map();
  let a = t.order,
    c = !1;
  for (const n of r) {
    let l = o.get(n.interactionId);
    if (l === void 0) {
      const i = s.get(n.interactionId);
      (i
        ? (l = K(i))
        : ((l = { results: [] }),
          c
            ? a.push(n.interactionId)
            : ((a = [...a, n.interactionId]), (c = !0))),
        o.set(n.interactionId, l));
    }
    switch (n.kind) {
      case "startChat":
      case "startComplete":
      case "startFim":
        l.start = n;
        break;
      case "chunk":
      case "message":
        _(l, n);
        break;
      case "success":
      case "error":
      case "cancel":
        l.end = n;
        break;
    }
  }
  for (const n of s.keys()) o.has(n) || o.set(n, s.get(n));
  return { loading: !1, interactions: o, order: a };
}
function V(t, r) {
  const s = new Map(t.interactions);
  s.delete(r);
  const o = t.order.filter((a) => a !== r);
  return { loading: !1, interactions: s, order: o };
}
function q() {
  const [t, r] = p.useReducer(
    (s, o) => {
      switch (o.type) {
        case "init":
          return I(s, o.items);
        case "item":
          return I(s, [o.item]);
        case "remove":
          return V(s, o.interactionId);
        case "clear":
          return { loading: !1, interactions: new Map(), order: [] };
      }
    },
    { loading: !0, interactions: new Map(), order: [] },
  );
  return (
    p.useEffect(function () {
      const s = P(),
        o = (a) => {
          a.data.uuid === s && r(a.data);
        };
      return (
        window.addEventListener("message", o),
        vscode.postMessage({ type: "start", uuid: s }),
        () => {
          (vscode.postMessage({ type: "stop", uuid: s }),
            window.removeEventListener("message", o));
        }
      );
    }, []),
    t
  );
}
const M = {
  "claude-sonnet-4-6": {
    input: 3,
    output: 15,
    cacheWrite: 3.75,
    cacheRead: 0.3,
  },
  "claude-opus-4-6": { input: 5, output: 25, cacheWrite: 6.25, cacheRead: 0.5 },
  "claude-opus-4-5": { input: 5, output: 25, cacheWrite: 6.25, cacheRead: 0.5 },
  "claude-3-opus": { input: 15, output: 75, cacheWrite: 18.75, cacheRead: 1.5 },
  "claude-3-5-sonnet": {
    input: 3,
    output: 15,
    cacheWrite: 3.75,
    cacheRead: 0.3,
  },
  "claude-3-5-haiku": { input: 0.8, output: 4, cacheWrite: 1, cacheRead: 0.08 },
  "claude-3-haiku": {
    input: 0.25,
    output: 1.25,
    cacheWrite: 0.3,
    cacheRead: 0.03,
  },
};
function X(t) {
  const r = t.toLowerCase(),
    s = Object.keys(M).sort((o, a) => a.length - o.length);
  for (const o of s) if (r.startsWith(o)) return M[o];
  return null;
}
function Q(t, r) {
  const s = X(t);
  if (s === null) return null;
  const o = (r.promptTokens / 1e6) * s.input,
    a = (r.completionTokens / 1e6) * s.output,
    c = [];
  (r.promptTokens > 0 &&
    c.push(
      `Input: ${r.promptTokens.toLocaleString()} tokens × $${s.input}/MTok = $${o.toFixed(6)}`,
    ),
    r.completionTokens > 0 &&
      c.push(
        `Output: ${r.completionTokens.toLocaleString()} tokens × $${s.output}/MTok = $${a.toFixed(6)}`,
      ));
  let n = 0;
  if (r.promptTokensDetails) {
    const { cachedTokens: h, cacheWriteTokens: d } = r.promptTokensDetails;
    if (d && d > 0) {
      const u = (d / 1e6) * s.cacheWrite;
      ((n += u),
        c.push(
          `Cache Write: ${d.toLocaleString()} tokens × $${s.cacheWrite}/MTok = $${u.toFixed(6)}`,
        ));
    }
    if (h && h > 0) {
      const u = (h / 1e6) * s.cacheRead;
      ((n += u),
        c.push(
          `Cache Read: ${h.toLocaleString()} tokens × $${s.cacheRead}/MTok = $${u.toFixed(6)}`,
        ));
    }
  }
  const l = o + a + n;
  let i = `Model: ${t}
`;
  return (
    (i += c.join(`
`)),
    c.length > 1 &&
      (i += `
Total: $${l.toFixed(6)}`),
    { cost: l, breakdown: i }
  );
}
function Y(t, r) {
  const s = t.toLowerCase(),
    o = {
      "gpt-4o-mini": { input: 0.15, output: 0.6 },
      "gpt-4o": { input: 2.5, output: 10 },
      "gpt-4-turbo": { input: 10, output: 30 },
      "gpt-3.5-turbo-0125": { input: 0.5, output: 1.5 },
      "gpt-3.5-turbo-1106": { input: 1, output: 2 },
      "gpt-3.5-turbo": { input: 1.5, output: 2 },
      "gpt-4": { input: 30, output: 60 },
    },
    a = Object.keys(o).sort((u, x) => x.length - u.length);
  let c = null;
  for (const u of a)
    if (s.startsWith(u)) {
      c = o[u];
      break;
    }
  if (!c) return null;
  const n = (r.promptTokens / 1e6) * c.input,
    l = (r.completionTokens / 1e6) * c.output,
    i = [];
  (r.promptTokens > 0 &&
    i.push(
      `Input: ${r.promptTokens.toLocaleString()} tokens × $${c.input}/MTok = $${n.toFixed(6)}`,
    ),
    r.completionTokens > 0 &&
      i.push(
        `Output: ${r.completionTokens.toLocaleString()} tokens × $${c.output}/MTok = $${l.toFixed(6)}`,
      ));
  const h = n + l;
  let d = `Model: ${t}
`;
  return (
    (d += i.join(`
`)),
    i.length > 1 &&
      (d += `
Total: $${h.toFixed(6)}`),
    { cost: h, breakdown: d }
  );
}
function y(t, r, s) {
  switch (t.toLowerCase()) {
    case "anthropic":
      return Q(r, s);
    case "openai":
      return Y(r, s);
    default:
      return null;
  }
}
function B(t) {
  return p.useMemo(() => {
    var d, u, x, b, v;
    if (t.start == null) return { result: "", type: "" };
    const r = t.start.kind.slice(5);
    let s;
    switch ((d = t.end) == null ? void 0 : d.kind) {
      case "cancel":
        s = "Cancelled";
        break;
      case "error":
        s = "Error";
        break;
      case "success":
        s = "Success";
        break;
      case void 0:
        s = "";
    }
    let o, a, c, n, l, i;
    if (t.start != null && t.results.length > 0) {
      const f = t.results[0],
        g = f ? f[0] : void 0;
      a = g ? g.timestamp - t.start.timestamp : void 0;
    }
    if (t.end != null)
      ((o = t.end.timestamp - t.start.timestamp),
        (n = t.end.promptTokens),
        (l = t.end.generatedTokens),
        (i = t.end.thinkingTokens),
        a != null && (c = (l + i) / ((o - a) / 1e3)));
    else {
      const f = t.results[t.results.length - 1],
        g = f ? f[f.length - 1] : void 0;
      o = g ? g.timestamp - t.start.timestamp : void 0;
    }
    let h = null;
    return (
      (u = t.end) != null &&
        u.usage &&
        (x = t.start) != null &&
        x.provider &&
        (v = (b = t.start) == null ? void 0 : b.options) != null &&
        v.model &&
        (h = y(t.start.provider, t.start.options.model, t.end.usage)),
      {
        result: s,
        type: r,
        totalTime: o,
        toFirstToken: a,
        tokensPerSecond: c,
        promptTokens: n,
        generatedTokens: l,
        thinkingTokens: i,
        costBreakdown: h,
      }
    );
  }, [t]);
}
function Z({ item: t }) {
  switch (t.kind) {
    case "success":
      return e.jsx(e.Fragment, {});
    case "error":
      return e.jsxs("div", {
        children: [
          e.jsx("span", {
            className:
              "text-[color:var(--vscode-statusBarItem-errorForeground) m-0.5 inline-block rounded-sm bg-[color:var(--vscode-statusBarItem-errorBackground)] p-0.5",
            children: "Error",
          }),
          t.message,
        ],
      });
    case "cancel":
      return e.jsx("div", {
        children: e.jsx("span", {
          className:
            "text-[color:var(--vscode-statusBarItem-warningForeground) m-0.5 inline-block rounded-sm bg-[color:var(--vscode-statusBarItem-warningBackground)] p-0.5",
          children: "Cancelled",
        }),
      });
  }
}
function S(t) {
  return e.jsx("span", { className: "whitespace-pre-wrap", children: t });
}
function N(t) {
  return e.jsx("div", {
    children: e.jsx("span", {
      className:
        "bg-[color:var(--vscode-list-inactiveSelectionBackground)] text-xs",
      children: t,
    }),
  });
}
function $(t) {
  return typeof t.content == "string"
    ? S(t.content)
    : t.content.map((r) =>
        r.type == "text"
          ? S(r.text)
          : r.type == "imageUrl"
            ? e.jsxs("div", { children: ["Image: ", r.imageUrl.url] })
            : e.jsx("div", { children: "Attachment" }),
      );
}
function F(t, r) {
  switch (t.role) {
    case "assistant":
      return e.jsxs(e.Fragment, {
        children: [
          r ? N(t.role) : "",
          t.toolCalls
            ? t.toolCalls.map((s) =>
                e.jsxs(
                  "pre",
                  { children: ["Tool call: ", JSON.stringify(s, void 0, 2)] },
                  s.id,
                ),
              )
            : "",
          $(t),
        ],
      });
    case "thinking":
      return e.jsxs(e.Fragment, {
        children: [
          r ? N(t.role) : "",
          t.toolCalls
            ? t.toolCalls.map((s) =>
                e.jsxs("pre", {
                  children: ["Tool call: ", JSON.stringify(s, void 0, 2)],
                }),
              )
            : "",
          $(t),
          t.redactedThinking &&
            e.jsxs("pre", {
              children: ["Redacted Thinking: ", t.redactedThinking],
            }),
          t.signature &&
            e.jsxs("pre", { children: ["Signature: ", t.signature] }),
        ],
      });
    case "user":
      return e.jsxs(e.Fragment, { children: [r ? N(t.role) : "", $(t)] });
    case "system":
      return e.jsxs(e.Fragment, {
        children: [r ? N(t.role) : "", S(t.content)],
      });
    case "tool":
      return e.jsxs(e.Fragment, {
        children: [
          r ? N(t.role) : "",
          e.jsxs("pre", { children: ["Tool Call ID: ", t.toolCallId] }),
          S(t.content),
        ],
      });
  }
}
const ee = p.memo(function ({ message: r }) {
    return F(r, !0);
  }),
  te = p.memo(function ({ result: r, prevResult: s }) {
    switch (r.kind) {
      case "chunk":
        return e.jsx("span", { children: r.chunk });
      case "message":
        switch (r.message.role) {
          case "assistant":
          case "thinking":
            const o = !(
              (s == null ? void 0 : s.kind) === "message" &&
              s.message.role === r.message.role
            );
            return F(r.message, o);
          default:
            return e.jsx("div", {
              className:
                "border-[color:var(--vscode-panel-border) border-2 border-solid p-1",
              children: F(r.message, !0),
            });
        }
        break;
    }
  }),
  re = p.memo(function ({ group: r }) {
    return e.jsx(e.Fragment, {
      children: r.map((s, o) =>
        e.jsx(te, { result: s, prevResult: r[o - 1] }, `${s.timestamp}-${o}`),
      ),
    });
  });
function k({ label: t, children: r }) {
  const [s, o] = p.useState(!1);
  return e.jsxs("div", {
    children: [
      e.jsxs("div", {
        className: "text-base",
        onClick: () => o(!s),
        children: [
          s
            ? e.jsx(E, { className: "h-[16px] w-[16px]" })
            : e.jsx(A, { className: "h-[16px] w-[16px]" }),
          " ",
          e.jsx("span", {
            className: "align-top text-sm font-bold",
            children: t,
          }),
        ],
      }),
      s && e.jsx("div", { children: r }),
    ],
  });
}
function se({ item: t }) {
  return e.jsx("div", {
    className:
      "border-0 border-b-2 border-solid border-[color:var(--vscode-panel-border)] p-1",
    children: (() => {
      switch (t.kind) {
        case "startChat":
          return e.jsxs(e.Fragment, {
            children: [
              e.jsx(k, {
                label: "Prompt",
                children: e.jsx("div", {
                  className: "p-1",
                  children: t.messages.map((r, s) =>
                    e.jsx(ee, { message: r }, s),
                  ),
                }),
              }),
              e.jsx(k, {
                label: "Options",
                children: e.jsx("pre", {
                  className: "m-0",
                  children: JSON.stringify(t.options, void 0, 2),
                }),
              }),
            ],
          });
        case "startComplete":
          return e.jsxs(e.Fragment, {
            children: [
              e.jsx(k, {
                label: "Prompt",
                children: e.jsx("pre", {
                  className: "m-0",
                  children: t.prompt,
                }),
              }),
              e.jsx(k, {
                label: "Options",
                children: e.jsx("pre", {
                  className: "m-0",
                  children: JSON.stringify(t.options, void 0, 2),
                }),
              }),
            ],
          });
        case "startFim":
          return e.jsxs(e.Fragment, {
            children: [
              e.jsx(k, {
                label: "Prefix",
                children: e.jsx("pre", {
                  className: "m-0",
                  children: t.prefix,
                }),
              }),
              e.jsx(k, {
                label: "Suffix",
                children: e.jsx("pre", {
                  className: "m-0",
                  children: t.suffix,
                }),
              }),
              e.jsx(k, {
                label: "Options",
                children: e.jsx("pre", {
                  className: "m-0",
                  children: JSON.stringify(t.options, void 0, 2),
                }),
              }),
            ],
          });
      }
    })(),
  });
}
function L({ interaction: t }) {
  if (t.end)
    switch (t.end.kind) {
      case "success":
        return e.jsx(D, {
          className:
            "relative top-[2px] -mt-[2px] h-[16px] w-[16px] pr-[2px] text-[color:var(--vscode-charts-green)]",
        });
      case "cancel":
        return e.jsx(U, {
          className:
            "relative top-[2px] -mt-[2px] h-[16px] w-[16px] pr-[2px] text-[color:var(--vscode-list-warningForeground)]",
        });
      case "error":
        return e.jsx(G, {
          className:
            "relative top-[2px] -mt-[2px] h-[16px] w-[16px] pr-[2px] text-[color:var(--vscode-list-errorForeground)]",
        });
    }
  else
    return e.jsx(z, {
      className: "relative top-[2px] -mt-[2px] h-[16px] w-[16px] pr-[2px]",
    });
}
function O(t) {
  return e.jsx("div", {
    className:
      "border-0 border-r-2 border-solid border-[color:var(--vscode-panel-border)] pl-2 pr-2 text-sm",
    children: t,
  });
}
function j({ label: t, value: r, format: s }) {
  return O(r != null ? `${t}: ${s ? s(r) : r}` : "");
}
function oe({ children: t }) {
  return O(t);
}
function R(t) {
  return (t / 1e3).toFixed(2) + "s";
}
function ne({ interaction: t }) {
  const r = p.useRef(null),
    s = p.useRef(null),
    o = B(t),
    [a, c] = p.useState(!0);
  function n() {
    const l = r.current;
    if (!l) return;
    c(l.scrollHeight - l.scrollTop - l.clientHeight < 5);
  }
  return (
    p.useEffect(() => {
      var i;
      if (t.end) return;
      const l = t.results[t.results.length - 1];
      if (l != s.current && ((s.current = l), a)) {
        const h = (i = r.current) == null ? void 0 : i.lastChild;
        h && h.scrollIntoView({ behavior: "auto", block: "end" });
      }
    }, [t, a]),
    e.jsxs("div", {
      className: "m-0 flex min-w-0 flex-1 shrink grow flex-col",
      children: [
        e.jsxs("div", {
          className: "shrink-0 text-base",
          children: [
            e.jsxs("div", {
              className:
                "columns-3 gap-0 border-0 border-b-2 border-solid border-[color:var(--vscode-panel-border)] p-0",
              children: [
                e.jsx(j, { label: "Type", value: o.type }),
                e.jsxs(oe, {
                  children: [
                    "Result: ",
                    e.jsx(L, { interaction: t }),
                    o.result,
                  ],
                }),
              ],
            }),
            e.jsxs("div", {
              className:
                "columns-3 gap-0 border-0 border-b-2 border-solid border-[color:var(--vscode-panel-border)] p-0",
              children: [
                e.jsx(j, { label: "Prompt Tokens", value: o.promptTokens }),
                e.jsx(j, {
                  label: "Generated Tokens",
                  value: o.generatedTokens,
                }),
                e.jsx(j, { label: "ThinkingTokens", value: o.thinkingTokens }),
              ],
            }),
            e.jsxs("div", {
              className:
                "columns-3 gap-0 border-0 border-b-2 border-solid border-[color:var(--vscode-panel-border)] p-0",
              children: [
                e.jsx(j, {
                  label: "Total Time",
                  value: o.totalTime,
                  format: R,
                }),
                e.jsx(j, {
                  label: "To First Token",
                  value: o.toFirstToken,
                  format: R,
                }),
                e.jsx(j, {
                  label: "Tokens/s",
                  value: o.tokensPerSecond,
                  format: (l) => l.toFixed(1),
                }),
              ],
            }),
          ],
        }),
        e.jsxs("div", {
          ref: r,
          className: "grow overflow-auto",
          onScroll: n,
          children: [
            t.start ? e.jsx(se, { item: t.start }) : "",
            e.jsx("div", {
              className: "whitespace-pre-wrap p-2",
              children: t.results.map((l, i) => e.jsx(re, { group: l }, i)),
            }),
            t.end ? e.jsx(Z, { item: t.end }) : "",
          ],
        }),
      ],
    })
  );
}
function ce(t) {
  const r = new Date(t),
    s = r.getHours().toString().padStart(2, "0"),
    o = r.getMinutes().toString().padStart(2, "0"),
    a = r.getSeconds(),
    c = r.getMilliseconds(),
    n = `${a}.${Math.floor(c / 100)}`;
  return `${s}:${o}:${n.padStart(4, "0")}`;
}
function ae({
  interactionId: t,
  interaction: r,
  onClickInteraction: s,
  selected: o,
}) {
  const a = B(r);
  return e.jsxs(
    "li",
    {
      className:
        "w-full cursor-pointer pb-[3px] pl-[4px] pr-[4px] pt-[3px] " +
        (o
          ? "bg-[color:var(--vscode-list-inactiveSelectionBackground)] text-[color:var(--vscode-list-inctiveSelectionForeground)] group-focus-within:bg-[color:var(--vscode-list-activeSelectionBackground)] group-focus-within:text-[color:var(--vscode-list-activeSelectionForeground)]"
          : "hover:bg-[color:var(--vscode-list-inactiveSelectionBackground)]"),
      onClick: () => s(t),
      children: [
        e.jsx(L, { interaction: r }),
        " ",
        e.jsx("span", {
          className: "inline-block w-[70px]",
          children: r.start ? ce(r.start.timestamp) : "",
        }),
        e.jsx("span", { className: "inline-block", children: a.type }),
      ],
    },
    t,
  );
}
function le({ llmLog: t, onClickInteraction: r }) {
  const s = p.useRef(null),
    [o, a] = p.useState(void 0),
    c = p.useRef(0);
  return (
    p.useEffect(() => {
      var n;
      if (t.order.length != c.current) {
        (a(t.order[t.order.length - 1]),
          r(t.order[t.order.length - 1]),
          (c.current = t.order.length));
        const l = (n = s.current) == null ? void 0 : n.lastChild;
        l && l.scrollIntoView({ behavior: "smooth", block: "end" });
      }
    }),
    e.jsx("ul", {
      tabIndex: 1,
      ref: s,
      className:
        "group m-0 w-[150px] flex-none list-none overflow-auto border-0 border-r-2 border-solid border-[color:var(--vscode-panel-border)] p-0",
      children: t.order.map((n) =>
        e.jsx(
          ae,
          {
            interactionId: n,
            interaction: t.interactions.get(n),
            onClickInteraction: (l) => {
              var i;
              ((i = s.current) == null || i.focus(), a(l), r(l));
            },
            selected: n == o,
          },
          n,
        ),
      ),
    })
  );
}
function de(t) {
  return p.useMemo(() => {
    var x, b, v, f, g;
    let r = 0,
      s = 0,
      o = 0,
      a = 0,
      c = 0,
      n = 0,
      l = 0,
      i = 0,
      h = 0,
      d = 0;
    const u = [];
    for (const m of t.interactions.values())
      if (m.end) {
        if (
          (n++,
          (r += m.end.promptTokens || 0),
          (s += m.end.generatedTokens || 0),
          (o += m.end.thinkingTokens || 0),
          m.end.usage)
        ) {
          const w = m.end.usage;
          if (
            ((a +=
              ((x = w.promptTokensDetails) == null ? void 0 : x.cachedTokens) ||
              0),
            (c +=
              ((b = w.promptTokensDetails) == null
                ? void 0
                : b.cacheWriteTokens) || 0),
            (v = m.start) != null &&
              v.provider &&
              (g = (f = m.start) == null ? void 0 : f.options) != null &&
              g.model)
          ) {
            const T = y(m.start.provider, m.start.options.model, w);
            T && ((d += T.cost), u.push(T));
          }
        }
        switch (m.end.kind) {
          case "success":
            l++;
            break;
          case "error":
            i++;
            break;
          case "cancel":
            h++;
            break;
        }
      }
    return {
      totalPromptTokens: r,
      totalGeneratedTokens: s,
      totalThinkingTokens: o,
      totalCachedTokens: a,
      totalCacheWriteTokens: c,
      totalInteractions: n,
      totalSuccessfulInteractions: l,
      totalErrorInteractions: i,
      totalCancelledInteractions: h,
      totalCost: d,
      costBreakdowns: u,
    };
  }, [t]);
}
const C = ({ label: t, value: r, color: s = "var(--vscode-foreground)" }) =>
    e.jsxs("div", {
      className:
        "flex flex-col items-center rounded-lg border border-[color:var(--vscode-panel-border)] bg-[color:var(--vscode-editor-background)] p-3",
      children: [
        e.jsx("div", {
          className: "text-sm text-[color:var(--vscode-descriptionForeground)]",
          children: t,
        }),
        e.jsx("div", {
          className: "text-lg font-semibold",
          style: { color: s },
          children: r.toLocaleString(),
        }),
      ],
    }),
  ie = ({ llmLog: t }) => {
    const r = p.useMemo(() => {
      let d = 0;
      const u = [];
      return (
        t.order.forEach((x, b) => {
          var f, g, m, w;
          const v = t.interactions.get(x);
          if (
            (f = v == null ? void 0 : v.end) != null &&
            f.usage &&
            (g = v.start) != null &&
            g.provider &&
            (w = (m = v.start) == null ? void 0 : m.options) != null &&
            w.model
          ) {
            const T = y(v.start.provider, v.start.options.model, v.end.usage);
            T && (d += T.cost);
          }
          u.push({ interaction: b + 1, cost: d });
        }),
        u
      );
    }, [t.order, t.interactions]);
    if (r.length === 0 || r[r.length - 1].cost === 0) return null;
    const s = Math.max(...r.map((d) => d.cost)),
      o = r.length,
      a = 400,
      c = 200,
      n = 40,
      l = (d) => ((d - 1) / (o - 1)) * (a - 2 * n) + n,
      i = (d) => c - n - (d / s) * (c - 2 * n),
      h = r
        .map(
          (d, u) => `${u === 0 ? "M" : "L"} ${l(d.interaction)} ${i(d.cost)}`,
        )
        .join(" ");
    return e.jsxs("div", {
      className:
        "mb-4 rounded-lg border border-[color:var(--vscode-panel-border)] bg-[color:var(--vscode-editor-background)] p-4",
      children: [
        e.jsx("h3", {
          className:
            "mb-3 text-sm font-semibold text-[color:var(--vscode-foreground)]",
          children: "Cumulative Cost Over Interactions",
        }),
        e.jsx("div", {
          className: "flex justify-center",
          children: e.jsxs("svg", {
            width: a,
            height: c,
            className: "overflow-visible",
            children: [
              e.jsx("defs", {
                children: e.jsx("pattern", {
                  id: "grid",
                  width: "20",
                  height: "20",
                  patternUnits: "userSpaceOnUse",
                  children: e.jsx("path", {
                    d: "M 20 0 L 0 0 0 20",
                    fill: "none",
                    stroke: "var(--vscode-panel-border)",
                    strokeWidth: "0.5",
                    opacity: "0.3",
                  }),
                }),
              }),
              e.jsx("rect", { width: a, height: c, fill: "url(#grid)" }),
              e.jsx("rect", {
                x: n,
                y: n,
                width: a - 2 * n,
                height: c - 2 * n,
                fill: "var(--vscode-editor-background)",
                stroke: "var(--vscode-panel-border)",
                strokeWidth: "1",
              }),
              e.jsx("path", {
                d: h,
                fill: "none",
                stroke: "var(--vscode-charts-green)",
                strokeWidth: "2",
                strokeLinecap: "round",
              }),
              r.map((d, u) =>
                e.jsx(
                  "circle",
                  {
                    cx: l(d.interaction),
                    cy: i(d.cost),
                    r: "3",
                    fill: "var(--vscode-charts-green)",
                    stroke: "var(--vscode-editor-background)",
                    strokeWidth: "1",
                  },
                  u,
                ),
              ),
              [0, 0.25, 0.5, 0.75, 1].map((d) => {
                const u = s * d,
                  x = i(u);
                return e.jsxs(
                  "g",
                  {
                    children: [
                      e.jsx("line", {
                        x1: n - 5,
                        y1: x,
                        x2: n,
                        y2: x,
                        stroke: "var(--vscode-foreground)",
                        strokeWidth: "1",
                      }),
                      e.jsxs("text", {
                        x: n - 8,
                        y: x + 4,
                        textAnchor: "end",
                        fontSize: "10",
                        fill: "var(--vscode-descriptionForeground)",
                        children: ["$", u.toFixed(4)],
                      }),
                    ],
                  },
                  d,
                );
              }),
              [0, 0.25, 0.5, 0.75, 1].map((d) => {
                const u = Math.round(1 + d * (o - 1)),
                  x = l(u);
                return e.jsxs(
                  "g",
                  {
                    children: [
                      e.jsx("line", {
                        x1: x,
                        y1: c - n,
                        x2: x,
                        y2: c - n + 5,
                        stroke: "var(--vscode-foreground)",
                        strokeWidth: "1",
                      }),
                      e.jsx("text", {
                        x,
                        y: c - n + 18,
                        textAnchor: "middle",
                        fontSize: "10",
                        fill: "var(--vscode-descriptionForeground)",
                        children: u,
                      }),
                    ],
                  },
                  d,
                );
              }),
              e.jsx("text", {
                x: a / 2,
                y: c - 5,
                textAnchor: "middle",
                fontSize: "12",
                fill: "var(--vscode-foreground)",
                children: "Interaction Number",
              }),
              e.jsx("text", {
                x: 15,
                y: c / 2,
                textAnchor: "middle",
                fontSize: "12",
                fill: "var(--vscode-foreground)",
                transform: `rotate(-90 15 ${c / 2})`,
                children: "Cumulative Cost ($)",
              }),
            ],
          }),
        }),
      ],
    });
  },
  ue = ({ llmLog: t }) => {
    const r = de(t),
      [s, o] = p.useState(!1);
    return e.jsxs("div", {
      className: "border-b border-[color:var(--vscode-panel-border)] p-4",
      children: [
        e.jsxs("div", {
          className: "mb-4 flex items-center justify-between",
          children: [
            e.jsx("h2", {
              className:
                "text-lg font-semibold text-[color:var(--vscode-foreground)]",
              children: "Total Usage Summary",
            }),
            e.jsxs("div", {
              className: "flex items-center gap-4",
              children: [
                r.totalCost > 0 &&
                  e.jsxs("button", {
                    onClick: () => o(!s),
                    className:
                      "cursor-pointer text-lg font-semibold text-[color:var(--vscode-charts-green)] hover:text-[color:var(--vscode-charts-blue)]",
                    children: ["$", r.totalCost.toFixed(6)],
                  }),
                e.jsxs("div", {
                  className:
                    "text-sm text-[color:var(--vscode-descriptionForeground)]",
                  children: [r.totalInteractions, " interactions"],
                }),
              ],
            }),
          ],
        }),
        s &&
          r.costBreakdowns.length > 0 &&
          e.jsxs("div", {
            className:
              "mb-4 max-h-32 overflow-y-auto rounded border border-[color:var(--vscode-panel-border)] bg-[color:var(--vscode-editor-background)] p-3",
            children: [
              e.jsx("h3", {
                className:
                  "mb-2 text-sm font-semibold text-[color:var(--vscode-foreground)]",
                children: "Cost Breakdown",
              }),
              e.jsx("div", {
                className: "space-y-2 text-xs",
                children: r.costBreakdowns.map((a, c) =>
                  e.jsx(
                    "div",
                    {
                      className:
                        "border-b border-[color:var(--vscode-panel-border)] pb-2 last:border-b-0",
                      children: e.jsx("pre", {
                        className:
                          "whitespace-pre-wrap text-[color:var(--vscode-descriptionForeground)]",
                        children: a.breakdown,
                      }),
                    },
                    c,
                  ),
                ),
              }),
            ],
          }),
        e.jsxs("div", {
          className: "mb-4 grid grid-cols-2 gap-3 md:grid-cols-4",
          children: [
            e.jsx(C, {
              label: "Input Tokens",
              value: r.totalPromptTokens,
              color: "var(--vscode-charts-blue)",
            }),
            e.jsx(C, {
              label: "Output Tokens",
              value: r.totalGeneratedTokens,
              color: "var(--vscode-charts-green)",
            }),
            e.jsx(C, {
              label: "Thinking Tokens",
              value: r.totalThinkingTokens,
              color: "var(--vscode-charts-purple)",
            }),
            e.jsx(C, {
              label: "Cache Read",
              value: r.totalCachedTokens,
              color: "var(--vscode-charts-orange)",
            }),
          ],
        }),
        r.totalCost > 0 &&
          e.jsxs(e.Fragment, {
            children: [
              e.jsx(ie, { llmLog: t }),
              e.jsx("div", {
                className: "mb-4",
                children: e.jsxs("div", {
                  className:
                    "flex flex-col items-center rounded-lg border border-[color:var(--vscode-panel-border)] bg-[color:var(--vscode-editor-background)] p-3",
                  children: [
                    e.jsx("div", {
                      className:
                        "text-sm text-[color:var(--vscode-descriptionForeground)]",
                      children: "Total Cost",
                    }),
                    e.jsxs("div", {
                      className:
                        "text-2xl font-bold text-[color:var(--vscode-charts-green)]",
                      children: ["$", r.totalCost.toFixed(6)],
                    }),
                    e.jsxs("div", {
                      className:
                        "text-xs text-[color:var(--vscode-descriptionForeground)]",
                      children: [r.costBreakdowns.length, " cost calculations"],
                    }),
                  ],
                }),
              }),
            ],
          }),
        r.totalCacheWriteTokens > 0 &&
          e.jsxs("div", {
            className: "mb-4 grid grid-cols-1 gap-3 md:grid-cols-2",
            children: [
              e.jsx(C, {
                label: "Cache Write",
                value: r.totalCacheWriteTokens,
                color: "var(--vscode-charts-red)",
              }),
              e.jsx("div", {
                className:
                  "flex items-center justify-center rounded-lg border border-[color:var(--vscode-panel-border)] bg-[color:var(--vscode-editor-background)] p-3",
                children: e.jsxs("div", {
                  className:
                    "text-sm text-[color:var(--vscode-descriptionForeground)]",
                  children: [
                    "Cache Hit Rate:",
                    " ",
                    r.totalPromptTokens > 0
                      ? (
                          (r.totalCachedTokens / r.totalPromptTokens) *
                          100
                        ).toFixed(1)
                      : "0",
                    "%",
                  ],
                }),
              }),
            ],
          }),
        e.jsxs("div", {
          className: "grid grid-cols-3 gap-3 text-sm",
          children: [
            e.jsxs("div", {
              className:
                "rounded border border-[color:var(--vscode-panel-border)] bg-[color:var(--vscode-editor-background)] p-2 text-center",
              children: [
                e.jsx("div", {
                  className: "text-[color:var(--vscode-charts-green)]",
                  children: r.totalSuccessfulInteractions,
                }),
                e.jsx("div", {
                  className: "text-[color:var(--vscode-descriptionForeground)]",
                  children: "Success",
                }),
              ],
            }),
            e.jsxs("div", {
              className:
                "rounded border border-[color:var(--vscode-panel-border)] bg-[color:var(--vscode-editor-background)] p-2 text-center",
              children: [
                e.jsx("div", {
                  className: "text-[color:var(--vscode-charts-red)]",
                  children: r.totalErrorInteractions,
                }),
                e.jsx("div", {
                  className: "text-[color:var(--vscode-descriptionForeground)]",
                  children: "Error",
                }),
              ],
            }),
            e.jsxs("div", {
              className:
                "rounded border border-[color:var(--vscode-panel-border)] bg-[color:var(--vscode-editor-background)] p-2 text-center",
              children: [
                e.jsx("div", {
                  className: "text-[color:var(--vscode-charts-yellow)]",
                  children: r.totalCancelledInteractions,
                }),
                e.jsx("div", {
                  className: "text-[color:var(--vscode-descriptionForeground)]",
                  children: "Cancelled",
                }),
              ],
            }),
          ],
        }),
      ],
    });
  };
function pe() {
  const t = q(),
    [r, s] = p.useState(void 0),
    [o, a] = p.useState(!1),
    c = r ? t.interactions.get(r) : void 0;
  return t.loading
    ? e.jsx("div", { children: "Loading..." })
    : e.jsxs("div", {
        className: "flex h-full w-full",
        children: [
          e.jsx("div", {
            className: "flex h-full w-full flex-col",
            children: e.jsxs("div", {
              className: "flex min-h-0 flex-1 overflow-hidden",
              children: [
                e.jsx(le, {
                  llmLog: t,
                  onClickInteraction: (n) => {
                    s(n);
                  },
                }),
                c && e.jsx(ne, { interaction: c }, "{selectedId}"),
              ],
            }),
          }),
          o &&
            e.jsx("div", {
              className:
                "fixed inset-0 z-50 flex items-center justify-center bg-black bg-opacity-50",
              children: e.jsxs("div", {
                className:
                  "relative h-full w-full max-w-6xl overflow-hidden bg-[color:var(--vscode-panel-background)] shadow-2xl",
                children: [
                  e.jsx("button", {
                    onClick: () => a(!1),
                    className:
                      "absolute right-4 top-4 z-10 flex h-8 w-8 items-center justify-center rounded-full bg-[color:var(--vscode-button-background)] text-[color:var(--vscode-button-foreground)] transition-colors hover:bg-[color:var(--vscode-button-hoverBackground)]",
                    children: "×",
                  }),
                  e.jsx("div", {
                    className: "h-full overflow-y-auto p-6",
                    children: e.jsx(ue, { llmLog: t }),
                  }),
                ],
              }),
            }),
        ],
      });
}
(async () =>
  H.createRoot(document.getElementById("root")).render(
    e.jsx(J.StrictMode, { children: e.jsx(pe, {}) }),
  ))();
//# sourceMappingURL=indexConsole.js.map
