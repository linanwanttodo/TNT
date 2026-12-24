import { describe, expect, it } from "vitest";

import {
  buildEnvironmentSection,
  defaultEnvironmentSection,
} from "./systemMessage.js";

const BASE = {
  cwd: "/repo",
  isGitRepo: true,
  gitStatus: "Working tree clean",
  platform: "linux",
  date: "2026-12-24",
};

describe("environment section", () => {
  it("renders the base facts with no optional lines invented", () => {
    const text = buildEnvironmentSection(BASE);
    expect(text).toContain("Working directory: /repo");
    expect(text).toContain("Is directory a git repo: true");
    expect(text).toContain("Platform: linux");
    expect(text).toContain("Today's date: 2026-12-24");
    expect(text).not.toContain("OS:");
    expect(text).not.toContain("Hostname:");
    expect(text).not.toContain("Model:");
    expect(text).not.toContain("Local time:");
    expect(text).not.toContain("Battery:");
    expect(text).toContain("Platform: linux\nToday's date: 2026-12-24\n</env>");
  });

  it("renders the model, host, clock and battery facts when known", () => {
    const text = buildEnvironmentSection({
      ...BASE,
      os: "Linux 6.8.0",
      hostname: "workstation",
      model: "deepseek-chat",
      provider: "openai",
      localTime: "17:40 (UTC+08:00)",
      battery: { percent: 82, state: "discharging" },
    });
    const env = text.slice(text.indexOf("<env>"), text.indexOf("</env>"));
    expect(env).toContain("OS: Linux 6.8.0");
    expect(env).toContain("Hostname: workstation");
    expect(env).toContain("Model: deepseek-chat (provider: openai)");
    expect(env).toContain("Local time: 17:40 (UTC+08:00)");
    expect(env).toContain("Battery: 82% (discharging)");
    expect(env.indexOf("Platform: linux")).toBeLessThan(
      env.indexOf("Today's date:"),
    );
  });

  it("omits the provider note when only the model is named", () => {
    const text = buildEnvironmentSection({
      ...BASE,
      model: "deepseek-chat",
    });
    expect(text).toContain("Model: deepseek-chat\n");
    expect(text).not.toContain("provider:");
  });

  it("omits the battery line on a machine without one", () => {
    const text = defaultEnvironmentSection("/repo", {
      model: "deepseek-chat",
      provider: "openai",
      machine: { hostname: "desktop", os: "Linux 6.8.0" },
    });
    expect(text).toContain("Hostname: desktop");
    expect(text).toContain("OS: Linux 6.8.0");
    expect(text).toContain("Model: deepseek-chat (provider: openai)");
    expect(text).not.toContain("Battery:");
  });

  it("never leaks machine facts outside the environment block", () => {
    const text = defaultEnvironmentSection("/repo", {
      model: "deepseek-chat",
      provider: "openai",
      machine: {
        hostname: "desktop",
        os: "Linux 6.8.0",
        battery: { percent: 50, state: "charging" },
      },
    });
    const env = text.slice(text.indexOf("<env>"), text.indexOf("</env>"));
    expect(env).toContain("Battery: 50% (charging)");
    expect(text.split("Hostname: desktop").length - 1).toBe(1);
  });
});
