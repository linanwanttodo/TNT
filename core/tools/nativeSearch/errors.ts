export class InvalidSearchPatternError extends Error {
  constructor(pattern: string, cause: unknown) {
    super(
      `Invalid regular expression ${JSON.stringify(pattern)}: ${
        cause instanceof Error ? cause.message : String(cause)
      }`,
    );
    this.name = "InvalidSearchPatternError";
  }
}
