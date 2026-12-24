/* eslint-disable max-classes-per-file -- the two error types of one transport */
export type SshErrorCategory =
  "auth" | "host-key" | "network" | "already-exists" | "unknown";

export class SshDestinationError extends Error {
  constructor(message: string) {
    super(message);
    this.name = "SshDestinationError";
  }
}

export class SshMasterError extends Error {
  readonly category: SshErrorCategory;

  constructor(category: SshErrorCategory, message: string) {
    super(message);
    this.name = "SshMasterError";
    this.category = category;
  }
}
