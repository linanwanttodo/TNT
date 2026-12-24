import path from "path";

import {
  AutonomousGoalHost,
  AutonomousGoalStore,
} from "core/autonomous/index.js";
import { SchedulerLock } from "core/scheduled/index.js";

import { globalDir } from "../config/globalDir.js";
import { logger } from "../utils/logger.js";

import { executeAutonomousGoal } from "./executor.js";

/** Directory holding goals.json and per-goal report logs. */
export function autonomousGoalsDir(): string {
  return path.join(globalDir(), "autonomous");
}

export function autonomousGoalStore(): AutonomousGoalStore {
  return new AutonomousGoalStore({ dir: autonomousGoalsDir() });
}

/**
 * Start the autonomous goal host in this process when it wins the single
 * leader lock. Returns null when another process (serve, daemon, editor host)
 * already leads, so concurrent hosts never double-run a goal.
 */
export function startAutonomousGoalHost(
  owner: string,
): AutonomousGoalHost | null {
  const dir = autonomousGoalsDir();
  const host = new AutonomousGoalHost({
    store: new AutonomousGoalStore({ dir }),
    lock: new SchedulerLock(dir),
    owner,
    runGoal: (context) => executeAutonomousGoal(context),
    onPowerPaused: (policy) => {
      if (policy.warning) {
        logger.warn(policy.warning);
      }
    },
  });
  return host.start() ? host : null;
}
