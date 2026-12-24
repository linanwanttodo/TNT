import { messageQueue } from "../stream/messageQueue.js";

import { turnRunnerService } from "./TurnRunnerService.js";

/**
 * Queues a message on the CLI's surface and wakes its turn runner. Kept out
 * of the engine group so the service scope does not import the stream.
 */
export function enqueueAndDrain(message: string): Promise<boolean> | boolean {
  const queued = messageQueue.enqueueMessage(message);
  turnRunnerService.startDraining();
  return queued;
}
