import { describe, expect, it } from "vitest";

import {
  altKeyLabel,
  metaKeyLabel,
  metaKeyName,
  platformFromString,
} from "./platform";

describe("platformFromString", () => {
  it("classifies OS names", () => {
    expect(platformFromString("darwin")).toBe("mac");
    expect(platformFromString("linux")).toBe("linux");
    expect(platformFromString("win32")).toBe("windows");
    expect(platformFromString("freebsd")).toBe("unknown");
  });

  it("classifies browser platform strings", () => {
    expect(platformFromString("MacIntel")).toBe("mac");
    expect(platformFromString("Linux x86_64")).toBe("linux");
    expect(platformFromString("Win32")).toBe("windows");
    expect(platformFromString("")).toBe("unknown");
  });
});

describe("key labels", () => {
  it("uses symbols on mac and names elsewhere", () => {
    expect(metaKeyLabel("mac")).toBe("⌘");
    expect(metaKeyLabel("linux")).toBe("Ctrl");
    expect(metaKeyLabel("unknown")).toBe("Ctrl");
    expect(metaKeyName("mac")).toBe("Cmd");
    expect(metaKeyName("windows")).toBe("Ctrl");
    expect(altKeyLabel("mac")).toBe("⌥");
    expect(altKeyLabel("windows")).toBe("Alt");
  });
});
