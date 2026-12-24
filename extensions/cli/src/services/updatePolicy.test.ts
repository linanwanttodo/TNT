import { describe, expect, it } from "vitest";

import { compareVersions } from "core/startup/version.js";

import {
  firstFatalStderrLine,
  installerCommand,
  shouldAutoUpdate,
  shouldCheckForUpdates,
} from "core/services/UpdateService.js";

describe("whether the CLI asks GitHub for updates", () => {
  it("never asks from a dev build", () => {
    expect(shouldCheckForUpdates("0.0.0-dev")).toBe(false);
    expect(shouldCheckForUpdates("0.1.0-dev")).toBe(false);
  });

  it("asks from a released version, and from an unresolvable one", () => {
    expect(shouldCheckForUpdates("0.1.0")).toBe(true);
    // `unknown` cannot be compared, so compareVersions answers "same"; asking is harmless
    // and keeps the pre-existing behaviour.
    expect(shouldCheckForUpdates("unknown")).toBe(true);
  });

  it("offers no update when the installed version is higher than the release", () => {
    // A local build ahead of the newest published release must not advertise it.
    const current = "0.0.7";
    const latest = "0.0.6";
    const isUpdateAvailable = compareVersions(current, latest) === "older";

    expect(isUpdateAvailable).toBe(false);
    expect(
      shouldAutoUpdate({
        autoUpdate: true,
        isUpdateAvailable,
        status: "idle",
        alreadyAutoUpdated: false,
      }),
    ).toBe(false);
  });
});

describe("whether the CLI replaces itself", () => {
  const base = {
    autoUpdate: true,
    isUpdateAvailable: true,
    status: "idle",
    alreadyAutoUpdated: false,
  };

  it("only when every gate allows it", () => {
    expect(shouldAutoUpdate(base)).toBe(true);
  });

  it("not when the user turned auto-update off", () => {
    expect(shouldAutoUpdate({ ...base, autoUpdate: false })).toBe(false);
  });

  it("not when there is nothing to install, or an update is already running", () => {
    expect(shouldAutoUpdate({ ...base, isUpdateAvailable: false })).toBe(false);
    expect(shouldAutoUpdate({ ...base, status: "updating" })).toBe(false);
  });

  it("not a second time in the same process", () => {
    expect(shouldAutoUpdate({ ...base, alreadyAutoUpdated: true })).toBe(false);
  });
});

describe("which installer output means the update failed", () => {
  it("ignores warnings, debugger banners and blank lines", () => {
    const stderr = [
      "",
      "Debugger attached.",
      "npm warn deprecated left-pad@1.0.0",
      "   ",
    ].join("\n");

    expect(firstFatalStderrLine(stderr)).toBeNull();
  });

  it("returns the first line that is a real failure", () => {
    const stderr = ["npm warn deprecated x", "npm error code EACCES"].join(
      "\n",
    );

    expect(firstFatalStderrLine(stderr)).toBe("npm error code EACCES");
  });
});

describe("which installer replaces the running copy", () => {
  it("runs the PowerShell installer from the release tag on Windows", () => {
    const command = installerCommand("1.2.3", "win32");

    expect(command).toContain("powershell.exe");
    expect(command).toContain(
      "https://github.com/linanwanttodo/TNT/releases/download/v1.2.3/install.ps1",
    );
    expect(command).toContain("$ErrorActionPreference='Stop'");
    expect(command).not.toContain("install.sh");
    expect(command).not.toContain("raw.githubusercontent.com");
  });

  it("runs the shell installer from the release tag on Unix", () => {
    for (const platform of ["linux", "darwin"] as NodeJS.Platform[]) {
      const command = installerCommand("1.2.3", platform);
      expect(command).toContain("bash -o pipefail -c");
      expect(command).toContain(
        "https://github.com/linanwanttodo/TNT/releases/download/v1.2.3/install.sh",
      );
      expect(command).toContain("curl -fsSL --retry 3 --connect-timeout 20");
      expect(command).not.toContain("raw.githubusercontent.com");
    }
  });

  it("refuses a version that could escape the URL or the shell", () => {
    const invalid = [
      "",
      "../main",
      "1.2/3",
      "1.2 3",
      "1.2'3",
      '1.2"3',
      "$(touch /tmp/x)",
      "1.2`id`",
      "-1.2.3",
      "1.2;id",
    ];

    for (const version of invalid) {
      expect(() => installerCommand(version, "linux")).toThrow(
        `Invalid release version for the installer: ${version}`,
      );
    }
  });

  it("pins the installer to the version the update check compared", () => {
    expect(installerCommand("1.2.3", "linux")).toContain(
      "TNT_VERSION='1.2.3' bash",
    );
    expect(installerCommand("1.2.3", "win32")).toContain(
      "$env:TNT_VERSION='1.2.3'",
    );
  });

  it("strips a tag's leading v so the URL never doubles it", () => {
    expect(installerCommand("v1.2.3", "linux")).toContain(
      "https://github.com/linanwanttodo/TNT/releases/download/v1.2.3/install.sh",
    );
  });
});
