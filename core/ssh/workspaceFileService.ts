import path from "path";

import type { WorkspaceFileService } from "../tools/workspaceFiles.js";

import { ensureRemotePathWithinRoot, type SshIde } from "./remoteIde.js";

/**
 * Maps the CLI's local-looking workspace paths onto the remote root, so the
 * existing Read/Write/Edit tools can keep resolving relative paths the usual
 * way while the bytes land on the remote host.
 */
export class SshWorkspaceFileService implements WorkspaceFileService {
  /** Errors here must not fall back to the local filesystem. */
  readonly authoritative = true;

  constructor(
    private readonly ide: SshIde,
    private readonly localRoot: string,
    private readonly remoteRoot: string,
  ) {}

  toRemotePath(absolutePath: string): string {
    const localRoot = path.resolve(this.localRoot);
    const normalized = path.resolve(absolutePath);
    const relative = path.relative(localRoot, normalized);
    if (
      relative === "" ||
      (!relative.startsWith("..") && !path.isAbsolute(relative))
    ) {
      const posixRelative = relative.split(path.sep).join("/");
      return ensureRemotePathWithinRoot(
        this.remoteRoot,
        posixRelative
          ? path.posix.join(this.remoteRoot, posixRelative)
          : this.remoteRoot,
      );
    }
    return ensureRemotePathWithinRoot(
      this.remoteRoot,
      normalized.split(path.sep).join("/"),
    );
  }

  async readTextFile(absolutePath: string): Promise<string> {
    return this.ide.readPath(this.toRemotePath(absolutePath));
  }

  async writeTextFile(absolutePath: string, content: string): Promise<void> {
    return this.ide.writePath(this.toRemotePath(absolutePath), content);
  }
}
