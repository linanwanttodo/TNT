import fs from "fs";
import path from "path";

import {
  cleanupTestContext,
  createTestContext,
  runCLI,
} from "../test-utils/cli-helpers.js";
import {
  cleanupMockLLMServer,
  setupMockLLMTest,
  type MockLLMServer,
} from "../test-utils/mock-llm-server.js";

/**
 * A transcript that cannot be written is a failed run. The answer is still
 * printed, but the exit status says the session was not saved and stderr names
 * the reason, so a CI job cannot mistake a lost transcript for a clean run.
 */
describe("E2E: headless run reports a session save failure", () => {
  let context: any;
  let mockServer: MockLLMServer | undefined;

  beforeEach(async () => {
    context = await createTestContext();
  });

  afterEach(async () => {
    if (mockServer) {
      await cleanupMockLLMServer(mockServer);
      mockServer = undefined;
    }
    await cleanupTestContext(context);
  });

  it("prints the answer, writes the reason to stderr and exits 1", async () => {
    mockServer = await setupMockLLMTest(context, {
      response: "The answer was produced.",
    });
    fs.writeFileSync(
      path.join(context.testDir, ".tnt", "settings.json"),
      JSON.stringify({ locale: "en" }),
    );
    const sessionsPath = path.join(context.testDir, ".tnt", "sessions");
    fs.rmSync(sessionsPath, { recursive: true, force: true });
    fs.writeFileSync(sessionsPath, "not a directory");

    const result = await runCLI(context, {
      args: ["--auto", "-p", "--config", context.configPath, "hello"],
      timeout: 60000,
      expectError: true,
    });

    expect(result.stdout).toContain("The answer was produced.");
    expect(result.stderr).toMatch(/Save failed: .+/);
    expect(result.exitCode).toBe(1);
  }, 70000);
});
