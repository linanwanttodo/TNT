import { v4 as uuidv4 } from "uuid";

export class AutocompleteDebouncer {
  private debounceTimeout: NodeJS.Timeout | undefined = undefined;
  private currentRequestId: string | undefined = undefined;
  private pendingResolve: ((shouldDebounce: boolean) => void) | undefined =
    undefined;

  async delayAndShouldDebounce(debounceDelay: number): Promise<boolean> {
    // Generate a unique ID for this request
    const requestId = uuidv4();
    this.currentRequestId = requestId;

    // A newer request supersedes the pending one: resolve it immediately
    // as "should debounce" instead of leaving its promise hanging forever.
    if (this.debounceTimeout) {
      clearTimeout(this.debounceTimeout);
      this.debounceTimeout = undefined;
    }
    if (this.pendingResolve) {
      const resolveSuperseded = this.pendingResolve;
      this.pendingResolve = undefined;
      resolveSuperseded(true);
    }

    // Create a new promise that resolves after the debounce delay
    return new Promise<boolean>((resolve) => {
      this.pendingResolve = resolve;
      this.debounceTimeout = setTimeout(() => {
        this.debounceTimeout = undefined;
        if (this.pendingResolve === resolve) {
          this.pendingResolve = undefined;
        }
        // When the timeout completes, check if this is still the most recent request
        const shouldDebounce = this.currentRequestId !== requestId;

        // If this is the most recent request, it shouldn't be debounced
        if (!shouldDebounce) {
          this.currentRequestId = undefined;
        }

        resolve(shouldDebounce);
      }, debounceDelay);
    });
  }
}
