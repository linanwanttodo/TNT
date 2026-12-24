import fs from "fs";
import os from "os";
import path from "path";

const SCRIPT = `#!/bin/sh
if [ -n "$FAKE_SSH_LOG" ]; then printf '%s\\n' "$*" >> "$FAKE_SSH_LOG"; fi
state="\${FAKE_SSH_STATE:-}"
case " $* " in
  *" -O check "*)
    if [ -n "$state" ] && [ -f "$state" ]; then exit 0; fi
    exit 1
    ;;
  *" -O exit "*)
    if [ -n "$state" ]; then rm -f "$state"; fi
    exit 0
    ;;
  *" -fN "*)
    if [ -n "$FAKE_SSH_ENSURE_FAIL" ]; then
      printf '%s\\n' "$FAKE_SSH_ENSURE_FAIL" >&2
      exit 255
    fi
    if [ -n "$state" ]; then : > "$state"; fi
    exit 0
    ;;
esac
last=""
for arg in "$@"; do last="$arg"; done
if [ -n "$FAKE_SSH_CHANNEL_LOG" ]; then printf '%s\\n' "$last" >> "$FAKE_SSH_CHANNEL_LOG"; fi
if [ -n "$FAKE_SSH_DROP_ON" ]; then
  case "$last" in
    *"$FAKE_SSH_DROP_ON"*)
      sh -c "$last" &
      child=$!
      sleep 0.3
      kill -9 "$child" 2>/dev/null
      exit 255
      ;;
  esac
fi
exec sh -c "$last"
`;

export interface FakeSshRuntime {
  dir: string;
  bin: string;
  state: string;
  log: string;
  channelLog: string;
  env: Record<string, string>;
  readLog(): string;
  readChannelLog(): string;
  cleanup(): void;
}

/**
 * A stand-in for `ssh` that records its argv, keeps the "master" alive through
 * a state file, and executes channel commands with the local `sh` so the
 * persistent shell protocol can be exercised without sshd.
 */
export function installFakeSsh(): FakeSshRuntime {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-fake-ssh-"));
  const bin = path.join(dir, "ssh");
  fs.writeFileSync(bin, SCRIPT, { mode: 0o755 });
  const state = path.join(dir, "master.state");
  const log = path.join(dir, "argv.log");
  const channelLog = path.join(dir, "channel.log");
  const env: Record<string, string> = {
    FAKE_SSH_STATE: state,
    FAKE_SSH_LOG: log,
    FAKE_SSH_CHANNEL_LOG: channelLog,
    XDG_RUNTIME_DIR: path.join(dir, "runtime"),
    TNT_HOME: path.join(dir, "home"),
  };
  const previous: Record<string, string | undefined> = {};
  for (const [key, value] of Object.entries(env)) {
    previous[key] = process.env[key];
    process.env[key] = value;
  }
  return {
    dir,
    bin,
    state,
    log,
    channelLog,
    env,
    readLog: () => (fs.existsSync(log) ? fs.readFileSync(log, "utf8") : ""),
    readChannelLog: () =>
      fs.existsSync(channelLog) ? fs.readFileSync(channelLog, "utf8") : "",
    cleanup: () => {
      for (const key of Object.keys(env)) {
        if (previous[key] === undefined) delete process.env[key];
        else process.env[key] = previous[key];
      }
      fs.rmSync(dir, { recursive: true, force: true });
    },
  };
}
