import {
  createTestContext,
  cleanupTestContext,
  runCLI,
  createTestConfig,
} from "../test-utils/cli-helpers.js";
import {
  fixtureApiKeyLine,
  fixtureKey,
} from "../test-utils/fixtureCredentials.js";

describe("E2E: Headless Mode - Missing Prompt", () => {
  let context: any;

  beforeEach(async () => {
    context = await createTestContext();
  });

  afterEach(async () => {
    await cleanupTestContext(context);
  });

  it("should exit with helpful error message when no prompt is provided with -p flag", async () => {
    await createTestConfig(
      context,
      `name: Test Assistant
version: 1.0.0
schema: v1
models:
  - name: gpt-4
    model: gpt-4
    provider: openai
    contextLength: 128000
${fixtureApiKeyLine("    ", fixtureKey("default"))}
    roles:
      - chat`,
    );

    const result = await runCLI(context, {
      args: ["-p", "--config", context.configPath],
      env: { OPENAI_API_KEY: fixtureKey("env") },
      expectError: true,
      // inherited from runCLI: a CLI spawn measures 4.5-8.2s here, so a
      // tighter per-call budget only turns parallel load into a killed child.
      timeout: 20000, // Short timeout to avoid hanging
    });

    // Should exit with non-zero exit code
    expect(result.exitCode).toBe(1);

    // Should provide helpful error message
    const output = result.stderr + result.stdout;
    expect(output).toContain(
      "A prompt is required when using the -p/--print flag",
    );
    expect(output).toContain('tnt -p "please review my current git diff"');
    expect(output).toContain('echo "hello" | tnt -p');
    expect(output).toContain('tnt -p "analyze the code in src/"');
  });

  it("should work correctly when prompt is provided with -p flag", async () => {
    await createTestConfig(
      context,
      `name: Test Assistant
version: 1.0.0
schema: v1
models:
  - name: gpt-4
    model: gpt-4
    provider: openai
    contextLength: 128000
${fixtureApiKeyLine("    ", fixtureKey("default"))}
    roles:
      - chat`,
    );

    const result = await runCLI(context, {
      args: ["-p", "--config", context.configPath, "Hello assistant"],
      env: { OPENAI_API_KEY: fixtureKey("env") },
      expectError: true, // Will fail due to invalid API key, but should process the prompt
      // inherited from runCLI: a CLI spawn measures 4.5-8.2s here, so a
      // tighter per-call budget only turns parallel load into a killed child.
      timeout: 20000,
    });

    // Reaching the provider is what this case is about, so the failure has to be the
    // key one: before the fixture carried the model's required name, the run died at
    // config parsing and satisfied the old assertion for the wrong reason.
    expect(result.exitCode).not.toBe(0);

    const output = result.stderr + result.stdout;
    expect(output).toContain("Incorrect API key");
    expect(output).not.toContain(
      "A prompt is required when using the -p/--print flag",
    );
  });

  it("should work correctly when prompt is provided via stdin with -p flag", async () => {
    // NOTE: In our current implementation, stdin reading is disabled in test environments
    // for safety (to prevent hanging). This test verifies the expected behavior when
    // stdin input is provided but cannot be read during tests.
    await createTestConfig(
      context,
      `name: Test Assistant
version: 1.0.0
schema: v1
models:
  - name: gpt-4
    model: gpt-4
    provider: openai
    contextLength: 128000
${fixtureApiKeyLine("    ", fixtureKey("default"))}
    roles:
      - chat`,
    );

    const result = await runCLI(context, {
      args: ["-p", "--config", context.configPath],
      env: { OPENAI_API_KEY: fixtureKey("env") },
      input: "Hello from stdin",
      expectError: true, // Will show "prompt required" error because stdin is disabled in tests
      // inherited from runCLI: a CLI spawn measures 4.5-8.2s here, so a
      // tighter per-call budget only turns parallel load into a killed child.
      timeout: 20000,
    });

    // Should exit with error code due to missing prompt (stdin reading is disabled in tests)
    expect(result.exitCode).toBe(1);

    // Should show the "prompt required" error message since stdin reading is disabled in test env
    const output = result.stderr + result.stdout;
    expect(output).toContain(
      "A prompt is required when using the -p/--print flag",
    );
  });

  it("should prioritize command line prompt over stdin when both are provided", async () => {
    await createTestConfig(
      context,
      `name: Test Assistant
version: 1.0.0
schema: v1
models:
  - name: gpt-4
    model: gpt-4
    provider: openai
    contextLength: 128000
${fixtureApiKeyLine("    ", fixtureKey("default"))}
    roles:
      - chat`,
    );

    const result = await runCLI(context, {
      args: ["-p", "--config", context.configPath, "Command line prompt"],
      env: { OPENAI_API_KEY: fixtureKey("env") },
      input: "Stdin input that should be ignored",
      expectError: true, // Will fail due to invalid API key
      // inherited from runCLI: a CLI spawn measures 4.5-8.2s here, so a
      // tighter per-call budget only turns parallel load into a killed child.
      timeout: 20000,
    });

    // Should use command line prompt over stdin
    expect(result.exitCode).not.toBe(0);

    // Should NOT show the "prompt required" error message
    const output = result.stderr + result.stdout;
    expect(output).not.toContain(
      "A prompt is required when using the -p/--print flag",
    );
  });

  it("should not require prompt when using --agent flag with -p", async () => {
    await createTestConfig(
      context,
      `name: Test Assistant
version: 1.0.0
schema: v1
models:
  - name: gpt-4
    model: gpt-4
    provider: openai
    contextLength: 128000
${fixtureApiKeyLine("    ", fixtureKey("default"))}
    roles:
      - chat`,
    );

    const result = await runCLI(context, {
      args: ["-p", "--config", context.configPath, "--agent", "test/agent"],
      env: { OPENAI_API_KEY: fixtureKey("env") },
      expectError: true, // Will fail trying to load agent from hub, but should pass prompt validation
      // inherited from runCLI: a CLI spawn measures 4.5-8.2s here, so a
      // tighter per-call budget only turns parallel load into a killed child.
      timeout: 20000,
    });

    // Should NOT show the "prompt required" error message
    const output = result.stderr + result.stdout;
    expect(output).not.toContain(
      "A prompt is required when using the -p/--print flag",
    );
  });
});
