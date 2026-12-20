import { describe, expect, it, vi } from "vitest";

const { lookupMock } = vi.hoisted(() => ({
  lookupMock: vi.fn(),
}));

vi.mock("dns/promises", () => ({ default: { lookup: lookupMock } }));

import { getUrlContextItems } from "../context/providers/URLContextProvider";
import { assertPublicHttpUrl, fetchPublicUrl } from "./publicHttpUrl";

describe("public URL guard", () => {
  it("rejects non-HTTP protocols and internal hosts", async () => {
    await expect(assertPublicHttpUrl("file:///etc/passwd")).rejects.toThrow(
      /non-HTTP/i,
    );
    await expect(assertPublicHttpUrl("http://127.0.0.1/x")).rejects.toThrow(
      /private or reserved/i,
    );
    await expect(assertPublicHttpUrl("http://localhost/x")).rejects.toThrow(
      /internal host/i,
    );
    await expect(
      assertPublicHttpUrl("http://169.254.169.254/latest/meta-data"),
    ).rejects.toThrow(/private or reserved/i);
    expect(lookupMock).not.toHaveBeenCalled();
  });

  it("rejects public names that resolve to a private address", async () => {
    lookupMock.mockResolvedValue([{ address: "10.0.0.5", family: 4 }]);
    await expect(assertPublicHttpUrl("http://example.test/x")).rejects.toThrow(
      /private or reserved address/i,
    );
  });

  it("revalidates redirect targets before following them", async () => {
    lookupMock.mockResolvedValue([{ address: "93.184.216.34", family: 4 }]);
    const fetchFn = vi.fn(async () => ({
      status: 302,
      headers: new Headers({ location: "http://127.0.0.1/admin" }),
      body: { cancel: vi.fn(async () => {}) },
      url: "http://example.test/start",
    }));
    await expect(
      fetchPublicUrl(
        "http://example.test/start",
        {},
        fetchFn as unknown as typeof fetch,
      ),
    ).rejects.toThrow(/private or reserved/i);
    expect(fetchFn).toHaveBeenCalledTimes(1);
  });

  it("guards URL context provider fetches", async () => {
    const fetchFn = vi.fn();
    await expect(
      getUrlContextItems("file:///etc/passwd", fetchFn as any),
    ).rejects.toThrow(/non-HTTP/i);
    expect(fetchFn).not.toHaveBeenCalled();
  });
});
