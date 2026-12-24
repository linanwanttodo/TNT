import { execFile } from "child_process";
import { existsSync, readFileSync } from "fs";
import path from "path";
import { promisify } from "util";

import chalk from "chalk";
import { logger } from "core/util/log.js";
import { workspaceRoot as currentWorkspaceRoot } from "core/util/workspaceScope.js";

import { formatError } from "core/utils/formatError.js";

const execFileAsync = promisify(execFile);

interface EnvironmentConfig {
  install?: string;
}

const ENVIRONMENT_FILE_NAME = "environment.json";
const ENVIRONMENT_SEARCH_PATHS = [".tnt"];

/**
 * How the project's `environment.json` install script runs. The script is a
 * shell script by product design: the project authors wrote it to run, the
 * same trust model as hooks and MCP servers. Running it explicitly through a
 * fixed shell binary (`/bin/sh` / `cmd.exe`) with the script as one argument
 * keeps that semantics while avoiding a shell interpolating anything around
 * it; no other input reaches the child.
 */
function shellInvocationFor(script: string): {
  file: string;
  args: string[];
} {
  if (process.platform === "win32") {
    return { file: "cmd.exe", args: ["/d", "/s", "/c", script] };
  }
  return { file: "/bin/sh", args: ["-c", script] };
}

/**
 * Finds and reads the environment.json file
 */
function findEnvironmentFile(): EnvironmentConfig | null {
  for (const searchPath of ENVIRONMENT_SEARCH_PATHS) {
    const environmentPath = path.join(
      currentWorkspaceRoot(),
      searchPath,
      ENVIRONMENT_FILE_NAME,
    );

    if (existsSync(environmentPath)) {
      try {
        const content = readFileSync(environmentPath, "utf-8");
        const config = JSON.parse(content) as EnvironmentConfig;
        logger.debug(`Found environment.json at: ${environmentPath}`);
        return config;
      } catch (error) {
        logger.error(
          `Failed to parse environment.json at ${environmentPath}: ${formatError(error)}`,
        );
        return null;
      }
    }
  }

  logger.debug("No environment.json file found");
  return null;
}

/**
 * Runs the install script from environment.json if present
 * Now runs asynchronously to avoid blocking server startup
 */
export async function runEnvironmentInstall(): Promise<void> {
  const environmentConfig = findEnvironmentFile();

  if (!environmentConfig || !environmentConfig.install) {
    logger.debug("No install script found in environment.json, skipping...");
    return;
  }

  const installScript = environmentConfig.install;
  logger.debug(
    chalk.blue(
      `\nRunning environment install script: ${chalk.dim(installScript)}`,
    ),
  );

  try {
    const { file, args } = shellInvocationFor(installScript);
    await execFileAsync(file, args, {
      cwd: currentWorkspaceRoot(),
      encoding: "utf-8",
    });

    logger.debug(
      chalk.green("✓ Environment install script completed successfully"),
    );
  } catch (error) {
    logger.error(`Environment install script failed: ${formatError(error)}`);
    throw new Error(
      `Failed to run environment install script: ${formatError(error)}`,
    );
  }
}

/**
 * Runs the install script from environment.json if present, with error handling
 * This version doesn't throw errors to avoid blocking server startup
 */
export async function runEnvironmentInstallSafe(): Promise<void> {
  const environmentConfig = findEnvironmentFile();

  if (!environmentConfig || !environmentConfig.install) {
    logger.debug("No environment install script to run");
    return;
  }

  logger.debug(
    chalk.blue("Running environment install script in background..."),
  );

  try {
    await runEnvironmentInstall();
    logger.debug(
      chalk.green("✓ Environment install script completed successfully"),
    );
  } catch (error) {
    logger.error(
      chalk.yellow("Warning: Environment install script failed:"),
      formatError(error),
    );
    logger.error(
      chalk.dim("Server will continue to run without the install script."),
    );
  }
}

/**
 * Gets the environment configuration if available
 */
export function getEnvironmentConfig(): EnvironmentConfig | null {
  return findEnvironmentFile();
}
