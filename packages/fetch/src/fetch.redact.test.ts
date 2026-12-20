import { describe, expect, it } from "vitest";

import {
  maskSensitiveBody,
  maskSensitiveHeaders,
  maskSensitiveUrl,
} from "./fetch.js";

describe("fetch request logging redaction", () => {
  it("masks credential headers but keeps ordinary headers", () => {
    const masked = maskSensitiveHeaders({
      Authorization: "Bearer sk-secret-value",
      "x-api-key": "key-123",
      Cookie: "session=abc",
      "Content-Type": "application/json",
    });
    expect(masked).toEqual({
      Authorization: "[REDACTED]",
      "x-api-key": "[REDACTED]",
      Cookie: "[REDACTED]",
      "Content-Type": "application/json",
    });
  });

  it("masks credential query parameters in URLs", () => {
    const masked = maskSensitiveUrl(
      "https://example.test/v1?api_key=secret-1&model=test&token=secret-2",
    );
    expect(masked).not.toContain("secret-1");
    expect(masked).not.toContain("secret-2");
    expect(masked).toContain("model=test");
  });

  it("masks credential fields in request bodies", () => {
    const masked = maskSensitiveBody(
      JSON.stringify({ api_key: "secret-1", model: "x" }),
    );
    expect(masked).toContain('"api_key":"[REDACTED]"');
    expect(masked).toContain('"model":"x"');
    expect(maskSensitiveBody("token=secret-2&model=x")).not.toContain(
      "secret-2",
    );
  });
});
