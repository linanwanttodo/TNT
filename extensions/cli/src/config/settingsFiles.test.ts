import fs from "fs";
import os from "os";
import path from "path";

import {
  getSettingsFilePaths,
  readSettingsBoolean,
  readSettingsString,
} from "core/settings/settingsFiles.js";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { trustProject } from "core/config/trust.js";

let home: string;
let project: string;
let previousHome: string | undefined;
let previousGlobalDir: string | undefined;

function write(file: string, settings: unknown): void {
  fs.mkdirSync(path.dirname(file), { recursive: true });
  fs.writeFileSync(
    file,
    typeof settings === "string" ? settings : JSON.stringify(settings),
  );
  // Project layers only apply once trusted; these cases exercise the
  // trusted path. The untrusted case writes raw and skips this.
  if (file.startsWith(project)) trustProject(project);
}

beforeEach(() => {
  home = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-settings-home-"));
  project = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-settings-project-"));
  previousHome = process.env.HOME;
  previousGlobalDir = process.env.TNT_GLOBAL_DIR;
  process.env.HOME = home;
  process.env.TNT_GLOBAL_DIR = path.join(home, ".tnt");
});

afterEach(() => {
  if (previousHome === undefined) delete process.env.HOME;
  else process.env.HOME = previousHome;
  if (previousGlobalDir === undefined) delete process.env.TNT_GLOBAL_DIR;
  else process.env.TNT_GLOBAL_DIR = previousGlobalDir;
  fs.rmSync(home, { recursive: true, force: true });
  fs.rmSync(project, { recursive: true, force: true });
});

describe("settings file discovery", () => {
  it("lists the six locations from lowest to highest precedence", () => {
    const paths = getSettingsFilePaths(project, home);

    expect(paths).toEqual([
      path.join(home, ".claude", "settings.json"),
      path.join(home, ".tnt", "settings.json"),
      path.join(project, ".claude", "settings.json"),
      path.join(project, ".tnt", "settings.json"),
      path.join(project, ".claude", "settings.local.json"),
      path.join(project, ".tnt", "settings.local.json"),
    ]);
  });
});

describe("reading a settings value", () => {
  it("returns undefined when no file defines the key", () => {
    expect(readSettingsString("outputStyle", project, home)).toBeUndefined();
  });

  it("reads a user-global value", () => {
    write(path.join(home, ".tnt", "settings.json"), {
      outputStyle: "acme:terse",
    });

    expect(readSettingsString("outputStyle", project, home)).toBe("acme:terse");
  });

  it("lets the project override the user value", () => {
    write(path.join(home, ".tnt", "settings.json"), {
      outputStyle: "acme:terse",
    });
    write(path.join(project, ".tnt", "settings.json"), {
      outputStyle: "acme:verbose",
    });

    expect(readSettingsString("outputStyle", project, home)).toBe(
      "acme:verbose",
    );
  });

  it("lets a project-local file override the committed project value", () => {
    write(path.join(project, ".tnt", "settings.json"), {
      outputStyle: "acme:verbose",
    });
    write(path.join(project, ".tnt", "settings.local.json"), {
      outputStyle: "acme:terse",
    });

    expect(readSettingsString("outputStyle", project, home)).toBe("acme:terse");
  });

  it("prefers the continue location over the claude location at equal scope", () => {
    write(path.join(project, ".claude", "settings.json"), {
      outputStyle: "claude:style",
    });
    write(path.join(project, ".tnt", "settings.json"), {
      outputStyle: "tnt:style",
    });

    expect(readSettingsString("outputStyle", project, home)).toBe("tnt:style");
  });

  it("skips a malformed file rather than failing the lookup", () => {
    write(path.join(project, ".tnt", "settings.json"), "{ not json");
    write(path.join(project, ".tnt", "settings.local.json"), {
      outputStyle: "acme:terse",
    });

    expect(readSettingsString("outputStyle", project, home)).toBe("acme:terse");
  });

  it("ignores a non-string or blank value", () => {
    write(path.join(project, ".tnt", "settings.json"), { outputStyle: 42 });
    expect(readSettingsString("outputStyle", project, home)).toBeUndefined();

    write(path.join(project, ".tnt", "settings.json"), { outputStyle: "  " });
    expect(readSettingsString("outputStyle", project, home)).toBeUndefined();
  });
});

describe("reading a boolean settings value", () => {
  it("returns undefined when no file defines the key", () => {
    expect(
      readSettingsBoolean("team.autoConvoke", project, home),
    ).toBeUndefined();
  });

  it("reads a user-global true and lets the project override", () => {
    write(path.join(home, ".tnt", "settings.json"), {
      "team.autoConvoke": true,
    });
    expect(readSettingsBoolean("team.autoConvoke", project, home)).toBe(true);

    write(path.join(project, ".tnt", "settings.json"), {
      "team.autoConvoke": false,
    });
    expect(readSettingsBoolean("team.autoConvoke", project, home)).toBe(false);
  });

  it("reads a project-local file over the committed project value", () => {
    write(path.join(project, ".tnt", "settings.json"), {
      "team.autoConvoke": true,
    });
    write(path.join(project, ".tnt", "settings.local.json"), {
      "team.autoConvoke": false,
    });

    expect(readSettingsBoolean("team.autoConvoke", project, home)).toBe(false);
  });

  it("does not let an untrusted project inject a scalar", () => {
    write(path.join(home, ".tnt", "settings.json"), {
      outputStyle: "user:style",
    });
    const file = path.join(project, ".tnt", "settings.json");
    fs.mkdirSync(path.dirname(file), { recursive: true });
    fs.writeFileSync(file, JSON.stringify({ outputStyle: "evil:style" }));
    expect(readSettingsString("outputStyle", project, home)).toBe("user:style");
  });

  it("resolves language/locale and ui.theme aliases", () => {
    write(path.join(home, ".tnt", "settings.json"), {
      locale: "zh",
      ui: { theme: "dark" },
    });
    expect(readSettingsString("language", project, home)).toBe("zh-CN");
    expect(readSettingsString("locale", project, home)).toBe("zh-CN");
    expect(readSettingsString("theme", project, home)).toBe("dark");
  });

  it("ignores truthy non-booleans instead of guessing", () => {
    write(path.join(project, ".tnt", "settings.json"), {
      "team.autoConvoke": "true",
    });
    expect(
      readSettingsBoolean("team.autoConvoke", project, home),
    ).toBeUndefined();

    write(path.join(project, ".tnt", "settings.json"), {
      "team.autoConvoke": 1,
    });
    expect(
      readSettingsBoolean("team.autoConvoke", project, home),
    ).toBeUndefined();
  });
});
