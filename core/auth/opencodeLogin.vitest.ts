import fs from "node:fs";
import os from "node:os";
import path from "node:path";

import { describe, expect, test, vi } from "vitest";

import {
  clearOpenCodeLogin,
  completeOpenCodeDeviceSignIn,
  loadOpenCodeLogin,
  requestOpenCodeDeviceCode,
  resolveVerificationUrl,
  saveOpenCodeLogin,
} from "./opencodeLogin";

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), { status });
}

describe("OpenCode device sign-in", () => {
  test("resolves the relative verification path against the public origin", () => {
    expect(
      resolveVerificationUrl(
        "https://opencode.ai/console",
        "/console/device?user_code=ABCD",
      ),
    ).toBe("https://opencode.ai/console/device?user_code=ABCD");
  });

  test("requests a device code with the CLI client id", async () => {
    const fetchMock = vi.fn(async () =>
      jsonResponse({
        device_code: "dev",
        user_code: "ABCD-EFGH",
        verification_uri: "/console/device",
        verification_uri_complete:
          "/console/device?user_code=ABCD-EFGH&client_id=opencode-cli",
        expires_in: 600,
        interval: 5,
      }),
    );
    const device = await requestOpenCodeDeviceCode(
      "https://opencode.ai/console",
      fetchMock as unknown as typeof fetch,
    );
    expect(device.deviceCode).toBe("dev");
    expect(device.userCode).toBe("ABCD-EFGH");
    expect(device.intervalMs).toBe(5000);
    expect(device.verificationUrl).toContain("opencode.ai/console/device");
    const [, init] = fetchMock.mock.calls[0] as unknown as [
      string,
      RequestInit,
    ];
    expect(JSON.parse(String(init.body))).toMatchObject({
      client_id: "opencode-cli",
    });
  });

  test("polls through authorization_pending and returns the tokens", async () => {
    let calls = 0;
    const fetchMock = vi.fn(async (url: string) => {
      if (url.endsWith("/auth/device/token")) {
        calls += 1;
        if (calls === 1) {
          return jsonResponse({ error: "authorization_pending" }, 400);
        }
        return jsonResponse({
          access_token: "access",
          refresh_token: "refresh",
          expires_in: 3600,
          org_id: "org-1",
        });
      }
      if (url.endsWith("/api/user")) {
        return jsonResponse({ id: "user-1", email: "dev@example.com" });
      }
      return jsonResponse({}, 404);
    });
    const sleep = vi.fn(async () => undefined);
    const session = await completeOpenCodeDeviceSignIn(
      {
        deviceCode: "dev",
        userCode: "ABCD",
        verificationUrl: "https://opencode.ai/console/device",
        expiresAt: Date.now() + 60_000,
        intervalMs: 1,
        server: "https://opencode.ai/console",
      },
      {
        fetcher: fetchMock as unknown as typeof fetch,
        sleep,
      },
    );
    expect(session.accessToken).toBe("access");
    expect(session.refreshToken).toBe("refresh");
    expect(session.orgId).toBe("org-1");
    expect(session.email).toBe("dev@example.com");
    expect(sleep).toHaveBeenCalledTimes(2);
  });

  test("stores the session with owner-only permissions", () => {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-opencode-login-"));
    try {
      saveOpenCodeLogin(
        {
          accessToken: "access",
          refreshToken: "refresh",
          expiresAt: 123,
          server: "https://opencode.ai/console",
        },
        dir,
      );
      const loaded = loadOpenCodeLogin(dir);
      expect(loaded?.accessToken).toBe("access");
      expect(
        fs.statSync(path.join(dir, "opencode-login.json")).mode & 0o777,
      ).toBe(0o600);
      clearOpenCodeLogin(dir);
      expect(loadOpenCodeLogin(dir)).toBeUndefined();
    } finally {
      fs.rmSync(dir, { recursive: true, force: true });
    }
  });
});
