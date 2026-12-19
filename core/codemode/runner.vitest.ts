import { describe, expect, it } from "vitest";

import { runCodeScript } from "./runner";

const dispatch = async (tool: string, args: Record<string, unknown>) => {
  if (tool === "Search") return "a.ts\nb.ts\nc.ts";
  if (tool === "Read") return `content of ${String(args.filepath)} `.repeat(50);
  throw new Error(`unknown ${tool}`);
};
const tools = ["Search", "Read"];

describe("runCodeScript", () => {
  it("composes tools and returns only the synthesis", async () => {
    const result = await runCodeScript(
      `const files = (await tools.Search({pattern:"x"})).split("\\n");
       const hits = [];
       for (const f of files) { const c = await tools.Read({filepath:f}); if (c.includes("b.ts")) hits.push(f); }
       return hits;`,
      { tools, dispatch },
    );
    expect(result.value).toEqual(["b.ts"]);
    expect(result.metrics.calls).toBe(4);
    expect(result.metrics.filterRatio).toBeGreaterThan(10);
  });

  it("rejects escape attempts", async () => {
    await expect(
      runCodeScript(`return process.cwd();`, { tools, dispatch }),
    ).rejects.toThrow(/rejected/);
    await expect(
      runCodeScript(`return tools.Read.constructor;`, { tools, dispatch }),
    ).rejects.toThrow(/rejected/);
  });

  it("refuses direct agent() and non-allowlisted tools", async () => {
    const result = await runCodeScript(
      `let a; try { a = await agent("do something"); } catch (e) { a = e.message; }
       let b; try { b = await tools.Bash({command:"ls"}); } catch (e) { b = e.message; }
       return [String(a), String(b)];`,
      { tools, dispatch },
    );
    const [a, b] = result.value as string[];
    expect(a).toMatch(/not available|not a function|undefined/);
    expect(b).toMatch(/not a function|undefined/);
  });

  it("permission denial is catchable but retry storms are cut off", async () => {
    let attempts = 0;
    const denying = async () => {
      attempts++;
      const e = new Error("denied by policy");
      e.name = "PermissionDenied";
      throw e;
    };
    const result = await runCodeScript(
      `let last = "";
       for (let i = 0; i < 50; i++) { try { await tools.Read({filepath:"x"}); } catch (e) { last = e.message; } }
       return last;`,
      { tools, dispatch: denying, maxDenied: 3 },
    );
    expect(attempts).toBeLessThanOrEqual(5);
    expect(String(result.value)).toMatch(/cut off|denied/);
  });

  it("dead loop after await is terminated by the watchdog", async () => {
    await expect(
      runCodeScript(`await tools.Search({pattern:"x"}); while (true) {}`, {
        tools,
        dispatch,
        syncTimeoutMs: 800,
        wallTimeoutMs: 10_000,
      }),
    ).rejects.toThrow(/terminated|blocked/);
  }, 15_000);

  it("error envelope lists completed calls and logs", async () => {
    await expect(
      runCodeScript(
        `log("starting"); await tools.Search({pattern:"x"}); throw new Error("boom");`,
        { tools, dispatch },
      ),
    ).rejects.toThrow(/Completed calls:[\s\S]*Search ok[\s\S]*starting/);
  });

  it("call cap is enforced", async () => {
    const result = await runCodeScript(
      `let last=""; for (let i=0;i<20;i++){ try{ await tools.Read({filepath:"x"});}catch(e){last=e.message;} } return last;`,
      { tools, dispatch, maxCalls: 5 },
    );
    expect(result.metrics.calls).toBe(5);
    expect(String(result.value)).toMatch(/exceeded 5/);
  });
});
