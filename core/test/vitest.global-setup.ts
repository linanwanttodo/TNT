import fs from "fs";
import os from "os";
import path from "path";

// Sets up the GLOBAL directory for testing - equivalent to ~/.tnt
// IMPORTANT: the TNT_GLOBAL_DIR environment variable is used in utils/paths for getting all local paths
// A throwaway temp directory keeps the suite from reading or writing the
// developer's real ~/.tnt, even if a worker never runs setupFiles.
export default async function () {
  const globalDir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-core-test-"));
  process.env.TNT_GLOBAL_DIR = globalDir;
  process.env.HOME = globalDir;
  process.env.USERPROFILE = globalDir;
  return () => {
    try {
      fs.rmSync(globalDir, { recursive: true, force: true });
    } catch {
      // Ignore cleanup errors on exit.
    }
  };
}
