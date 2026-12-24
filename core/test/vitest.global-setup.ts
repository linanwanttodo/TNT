import fs from "fs";
import os from "os";
import path from "path";

// Sets up the GLOBAL directory for testing - equivalent to ~/.tnt
// IMPORTANT: the TNT_GLOBAL_DIR environment variable is used in utils/paths for getting all local paths
// A throwaway temp directory keeps the suite from reading or writing the
// developer's real ~/.tnt, even if a worker never runs setupFiles.
export default async function () {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-core-test-"));
  // Keep the historical `.continue-test` suffix the test environment checks
  // for, but under the system temp directory instead of the repository.
  const globalDir = path.join(root, ".continue-test");
  fs.mkdirSync(globalDir, { recursive: true });
  process.env.TNT_GLOBAL_DIR = globalDir;
  process.env.HOME = globalDir;
  process.env.USERPROFILE = globalDir;
  return () => {
    try {
      fs.rmSync(root, { recursive: true, force: true });
    } catch {
      // Ignore cleanup errors on exit.
    }
  };
}
