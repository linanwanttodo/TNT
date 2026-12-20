import { describe, expect, it } from "vitest";

import {
  redactSecretsInText,
  summarizeWebviewMessageForLog,
  webviewErrorLogLine,
} from "./redactForLog";

describe("webview log redaction (I15)", () => {
  it("summarizes a secret-carrying message as type + id only", () => {
    const msg = {
      messageType: "settings/saveModelSecret",
      messageId: "req-1",
      data: { modelName: "m", value: "sk-SECRETVALUE1234567890" },
    };
    const summary = summarizeWebviewMessageForLog(msg);
    expect(summary).toBe("type=settings/saveModelSecret id=req-1");
    expect(summary).not.toContain("SECRETVALUE");
  });

  it("error log line never contains the message payload or secret", () => {
    const msg = {
      messageType: "settings/addModel",
      messageId: "req-2",
      data: { model: { name: "m", apiKey: "sk-SECRETVALUE1234567890" } },
    };
    const line = webviewErrorLogLine(
      msg,
      new Error("failed with apiKey=sk-SECRETVALUE1234567890"),
    );
    expect(line).toContain("type=settings/addModel id=req-2");
    expect(line).not.toContain("SECRETVALUE");
    expect(line).not.toContain("sk-");
  });

  it("scrubs bearer tokens and key=value secrets in free text", () => {
    expect(
      redactSecretsInText("Authorization: Bearer abc.def.ghi"),
    ).not.toContain("abc.def");
    expect(redactSecretsInText('{"apiKey": "plainsecretvalue"}')).not.toContain(
      "plainsecretvalue",
    );
    expect(
      redactSecretsInText("GET https://x.example/v1?key=plainsecretvalue&a=1"),
    ).not.toContain("plainsecretvalue");
    // Ordinary text survives.
    expect(redactSecretsInText("model not found: deepseek")).toBe(
      "model not found: deepseek",
    );
  });
});
