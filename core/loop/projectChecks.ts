import fs from "node:fs";
import path from "node:path";

import { ProjectCheck, projectChecksFromPackageJson } from "./verification.js";

function readTextIfFile(filePath: string): string | undefined {
  try {
    if (!fs.statSync(filePath).isFile()) return undefined;
    return fs.readFileSync(filePath, "utf8");
  } catch {
    return undefined;
  }
}

function exists(filePath: string): boolean {
  try {
    return fs.existsSync(filePath);
  } catch {
    return false;
  }
}

function isDirectory(filePath: string): boolean {
  try {
    return fs.statSync(filePath).isDirectory();
  } catch {
    return false;
  }
}

function cargoChecks(root: string): ProjectCheck[] {
  if (readTextIfFile(path.join(root, "Cargo.toml")) === undefined) return [];
  return [
    {
      id: "cargo:test",
      kind: "test",
      command: "cargo test",
      required: true,
    },
  ];
}

function gradleChecks(root: string): ProjectCheck[] {
  const manifest = [
    "build.gradle",
    "build.gradle.kts",
    "settings.gradle",
    "settings.gradle.kts",
  ].find((name) => readTextIfFile(path.join(root, name)) !== undefined);
  if (!manifest) return [];
  // The wrapper is the version the project pinned, so it is the command to
  // run; a project without one uses whatever Gradle is on the PATH. Unix
  // repos often carry only `gradlew`, so its name is accepted as a wrapper
  // on Windows too and invoked through the shell that finds it.
  const unixWrapper = exists(path.join(root, "gradlew"));
  const windowsWrapper = exists(path.join(root, "gradlew.bat"));
  const gradle =
    process.platform === "win32"
      ? windowsWrapper
        ? "gradlew.bat"
        : unixWrapper
          ? "gradlew"
          : "gradle"
      : unixWrapper
        ? "./gradlew"
        : windowsWrapper
          ? "./gradlew.bat"
          : "gradle";
  return [
    {
      id: "gradle:test",
      kind: "test",
      command: `${gradle} test`,
      required: true,
    },
    {
      id: "gradle:build",
      kind: "build",
      command: `${gradle} build`,
      required: false,
    },
  ];
}

function goChecks(root: string): ProjectCheck[] {
  if (readTextIfFile(path.join(root, "go.mod")) === undefined) return [];
  return [
    {
      id: "go:test",
      kind: "test",
      command: "go test ./...",
      required: true,
    },
    {
      id: "go:vet",
      kind: "lint",
      command: "go vet ./...",
      required: false,
    },
    {
      id: "go:build",
      kind: "build",
      command: "go build ./...",
      required: false,
    },
  ];
}

/**
 * The manifests that make a directory a Python project.
 */
const PYTHON_MANIFESTS = [
  "pyproject.toml",
  "setup.py",
  "setup.cfg",
  "tox.ini",
  "pytest.ini",
  "requirements.txt",
  "requirements-dev.txt",
  "Pipfile",
  "poetry.lock",
  "uv.lock",
];

/**
 * Whether the project shows that it runs its tests with pytest: the tool is
 * configured, or the layout follows the convention pytest is named after.
 */
function usesPytest(root: string, pyproject: string): boolean {
  if (/\[tool\.pytest/i.test(pyproject)) return true;
  if (
    exists(path.join(root, "pytest.ini")) ||
    exists(path.join(root, "tox.ini"))
  ) {
    return true;
  }
  if (isDirectory(path.join(root, "tests"))) return true;
  try {
    return fs
      .readdirSync(root)
      .some((entry) => /^test_.*\.py$/.test(entry) || /_test\.py$/.test(entry));
  } catch {
    return false;
  }
}

function pythonChecks(root: string): ProjectCheck[] {
  const manifest = PYTHON_MANIFESTS.find(
    (name) => readTextIfFile(path.join(root, name)) !== undefined,
  );
  if (!manifest) return [];
  const pyproject = readTextIfFile(path.join(root, "pyproject.toml")) ?? "";
  if (!usesPytest(root, pyproject)) return [];
  const checks: ProjectCheck[] = [
    {
      id: "pytest:test",
      kind: "test",
      command: "pytest",
      required: true,
    },
  ];
  if (/\[tool\.ruff/i.test(pyproject)) {
    checks.push({
      id: "ruff:lint",
      kind: "lint",
      command: "ruff check .",
      required: false,
    });
  }
  if (/\[tool\.mypy/i.test(pyproject)) {
    checks.push({
      id: "mypy:typecheck",
      kind: "typecheck",
      command: "mypy",
      required: false,
    });
  }
  return checks;
}

function justChecks(root: string): ProjectCheck[] {
  for (const name of ["justfile", "Justfile", ".justfile"]) {
    const contents = readTextIfFile(path.join(root, name));
    if (contents !== undefined && /^test[^:\n]*:/m.test(contents)) {
      return [
        { id: "just:test", kind: "test", command: "just test", required: true },
      ];
    }
  }
  return [];
}

function makeChecks(root: string): ProjectCheck[] {
  for (const name of ["Makefile", "makefile", "GNUmakefile"]) {
    const contents = readTextIfFile(path.join(root, name));
    if (contents !== undefined && /^test[ \t]*:/m.test(contents)) {
      return [
        { id: "make:test", kind: "test", command: "make test", required: true },
      ];
    }
  }
  return [];
}

function fallbackChecks(root: string): ProjectCheck[] {
  // A manifest that names its own test target is stronger evidence than a
  // convention, so the explicit declarations come before the Python guess.
  for (const checks of [
    cargoChecks(root),
    gradleChecks(root),
    goChecks(root),
    justChecks(root),
    makeChecks(root),
    pythonChecks(root),
  ]) {
    if (checks.length > 0) return checks;
  }
  return [];
}

/**
 * Read the check list a project declares: package.json scripts first, then
 * the Cargo, Gradle, Go, justfile, Makefile and Python sources. Missing,
 * broken or empty manifests mean the project declares no checks, not a failed
 * turn.
 */
export function loadProjectChecks(root: string): ProjectCheck[] {
  const packagePath = path.join(root, "package.json");
  if (readTextIfFile(packagePath) !== undefined) {
    try {
      const checks = projectChecksFromPackageJson(
        JSON.parse(fs.readFileSync(packagePath, "utf8")),
      );
      if (checks.length > 0) return checks;
    } catch {
      return [];
    }
  }
  return fallbackChecks(root);
}
