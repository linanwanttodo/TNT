import fs from "fs";
import path from "path";

import { BatchedRotatingAppendWriter } from "./devDataWriter.js";

import {
  allDevEventNames,
  DataLogLevel,
  DevDataLogEvent,
  devDataVersionedSchemas,
} from "@tnt/config-yaml";
import { fetchwithRequestOptions } from "@tnt/fetch";
import * as URI from "uri-js";
import { fileURLToPath } from "url";
import { AnyZodObject } from "zod";
import type { ConfigHandler } from "../config/ConfigHandler.js";
import { TntConfig, IdeInfo, IdeSettings } from "../index.js";
import { getDevDataFilePath } from "../util/paths.js";
import { joinPathsToUri } from "../util/uri.js";

const DEFAULT_DEV_DATA_LEVEL: DataLogLevel = "all";
export const LOCAL_DEV_DATA_VERSION = "0.2.0";
export class DataLogger {
  private static instance: DataLogger | null = null;
  /**
   * The session host this logger reads the profile id and the remote-logging
   * destination from. Only the Core session host ever assigned it, and the
   * logger keeps working without it: both reads fall back to an empty value.
   */
  core?: { configHandler: ConfigHandler };
  ideSettingsPromise?: Promise<IdeSettings>;
  ideInfoPromise?: Promise<IdeInfo>;

  /**
   * Local event files go through a batched, rotating writer: the old
   * synchronous append per event blocked the event loop (autocomplete
   * fires many times a minute) and the directory grew without bound.
   */
  private localWriter = new BatchedRotatingAppendWriter();
  private warnedMissingNoCodeSchema = new Set<string>();

  private constructor() {
    // Shutdown flush, actually wired: a clean process exit (extension
    // host teardown, CLI gracefulExit -> process.exit) lands queued
    // lines synchronously instead of dropping the last batch.
    process.once("exit", () => {
      try {
        this.localWriter.flushSync();
      } catch {
        // Nothing useful can be done while exiting.
      }
    });
  }

  /** Flush queued local dev-data lines (tests, shutdown). */
  async flushLocalWrites(): Promise<void> {
    await this.localWriter.flush();
  }

  /**
   * Local dev data honors the same opt-out as anonymous telemetry, plus
   * an explicit `TNT_DEV_DATA=off` kill switch. There is deliberately
   * no time-based cache here: an earlier 5s cache meant flipping
   * `allowAnonymousTelemetry` off kept writing local logs for up to 5s
   * (plus whatever was already queued). `loadConfig()` itself returns
   * the profile's cached result, so checking per event is cheap and an
   * opt-out takes effect on the next event after the config reloads.
   * When no config is available yet, logging stays on (the historical
   * default) unless the env switch says otherwise.
   */
  private async isLocalLoggingAllowed(): Promise<boolean> {
    const envSwitch = (process.env.TNT_DEV_DATA ?? "").toLowerCase();
    if (["off", "0", "false", "no"].includes(envSwitch)) {
      return false;
    }
    if (!this.core) {
      return true;
    }
    try {
      const config = (await this.core.configHandler.loadConfig())?.config;
      return config?.allowAnonymousTelemetry !== false;
    } catch {
      return true;
    }
  }

  public static getInstance(): DataLogger {
    if (DataLogger.instance === null) {
      DataLogger.instance = new DataLogger();
    }
    return DataLogger.instance;
  }

  async addBaseValues(
    body: Record<string, any>,
    eventName: string,
    schema: string,
    zodSchema: AnyZodObject,
  ): Promise<Record<string, any>> {
    const newBody = { ...body };
    const ideSettings = await this.ideSettingsPromise;
    const ideInfo = await this.ideInfoPromise;

    if ("eventName" in zodSchema.shape) {
      newBody.eventName = eventName;
    }
    if (!newBody.timestamp && "timestamp" in zodSchema.shape) {
      newBody.timestamp = new Date().toISOString();
    }
    if ("schema" in zodSchema.shape) {
      newBody.schema = schema;
    }
    if ("userAgent" in zodSchema.shape) {
      newBody.userAgent = ideInfo
        ? `${ideInfo.name}/${ideInfo.version} (TNT/${ideInfo.extensionVersion})`
        : "Unknown/Unknown (TNT/Unknown)";
    }
    if ("selectedProfileId" in zodSchema.shape) {
      newBody.selectedProfileId =
        this.core?.configHandler.currentProfile?.profileDescription.id ?? "";
    }
    if ("userId" in zodSchema.shape) {
      newBody.userId = ideSettings?.userToken ?? "";
    }

    return newBody;
  }

  async logLocalData(event: DevDataLogEvent) {
    try {
      if (!(await this.isLocalLoggingAllowed())) {
        // Opted out: also drop anything queued before the opt-out so it
        // is not written by a later flush or the exit hook.
        this.localWriter.discard();
        return;
      }
      const filepath: string = getDevDataFilePath(
        event.name,
        LOCAL_DEV_DATA_VERSION,
      );
      // Local files use the noCode schema: full prompt/completion/code
      // text stays out of the local log. If an event has no noCode
      // schema we skip the local write and say so — silently falling
      // back to the "all" schema (the previous behavior) put exactly
      // the code text this path exists to exclude into the local log.
      // Remote destinations keep whatever level their own config asks
      // for.
      const versionSchemas = devDataVersionedSchemas[LOCAL_DEV_DATA_VERSION];
      const localSchema = versionSchemas?.["noCode"]?.[event.name];

      if (!localSchema) {
        if (!this.warnedMissingNoCodeSchema.has(event.name)) {
          this.warnedMissingNoCodeSchema.add(event.name);
          console.warn(
            `Skipping local dev-data log for "${event.name}": no "noCode" schema at version ${LOCAL_DEV_DATA_VERSION} (not falling back to "all", which includes code text)`,
          );
        }
        return;
      }

      const eventDataWithBaseValues = await this.addBaseValues(
        event.data,
        event.name,
        LOCAL_DEV_DATA_VERSION,
        localSchema,
      );

      const parsed = localSchema?.safeParse(eventDataWithBaseValues);
      if (parsed?.success) {
        this.localWriter.append(filepath, JSON.stringify(parsed.data));
      }
    } catch (error) {
      console.error("Error logging local dev data:", error);
    }
  }

  async logDevData(event: DevDataLogEvent) {
    // Local logs (always on for all levels)
    await this.logLocalData(event);

    // Remote logs
    const config = (await this.core?.configHandler.loadConfig())?.config;
    if (config?.data?.length) {
      await Promise.allSettled(
        config.data.map((dataConfig) =>
          this.logToOneDestination(dataConfig, event),
        ),
      );
    }
  }

  async parseEventData(
    event: DevDataLogEvent,
    schema: string,
    level: "all" | "noCode",
  ) {
    const versionSchemas = devDataVersionedSchemas[schema];
    if (!versionSchemas) {
      throw new Error(
        `Attempting to log dev data to non-existent version ${schema}`,
      );
    }

    const levelSchemas = versionSchemas[level];
    if (!levelSchemas) {
      throw new Error(
        `Attempting to log dev data at level ${level} for version ${schema} which does not exist`,
      );
    }

    const zodSchema = levelSchemas[event.name];
    if (!zodSchema) {
      throw new Error(
        `Attempting to log dev data for event ${event.name} at level ${level} for version ${schema}: no schema found`,
      );
    }

    const eventDataWithBaseValues = await this.addBaseValues(
      event.data,
      event.name,
      schema,
      zodSchema,
    );

    const parsed = zodSchema.safeParse(eventDataWithBaseValues);
    if (!parsed.success) {
      throw new Error(
        `Failed to parse event data for event ${event.name} and schema ${schema}\n:${parsed.error.toString()}`,
      );
    }

    return parsed.data;
  }

  async logToOneDestination(
    dataConfig: NonNullable<TntConfig["data"]>[number],
    event: DevDataLogEvent,
  ) {
    try {
      if (!dataConfig) {
        return;
      }

      // First extract the data schema based on the version and level
      const { schema } = dataConfig;
      const level = dataConfig.level ?? DEFAULT_DEV_DATA_LEVEL;

      // Skip event if `events` is specified and does not include the event
      const events = dataConfig.events ?? allDevEventNames;
      if (!events.includes(event.name)) {
        return;
      }

      // Parse the event data, throwing if it fails
      const parsed = await this.parseEventData(event, schema, level);

      const uriComponents = URI.parse(dataConfig.destination);

      // Send to remote server
      if (uriComponents.scheme === "https" || uriComponents.scheme === "http") {
        const headers: Record<string, string> = {
          "Content-Type": "application/json",
        };

        if (dataConfig.apiKey) {
          headers["Authorization"] = `Bearer ${dataConfig.apiKey}`;
        }

        const profileId =
          this.core?.configHandler.currentProfile?.profileDescription.id ?? "";
        const response = await fetchwithRequestOptions(
          dataConfig.destination,
          {
            method: "POST",
            headers,
            body: JSON.stringify({
              name: event.name,
              data: parsed,
              schema,
              level,
              profileId,
            }),
          },
          dataConfig.requestOptions,
        );
        if (!response.ok) {
          throw new Error(
            `Post request failed. ${response.status}: ${response.statusText}`,
          );
        }
      } else if (uriComponents.scheme === "file") {
        // Write to jsonc file for local file URIs
        const dirUri = joinPathsToUri(dataConfig.destination, schema);
        const dirPath = fileURLToPath(dirUri);

        if (!fs.existsSync(dirPath)) {
          fs.mkdirSync(dirPath, { recursive: true });
        }
        const filepath = path.join(dirPath, `${event.name}.jsonl`);
        const jsonLine = JSON.stringify(event.data);
        fs.writeFileSync(filepath, `${jsonLine}\n`, { flag: "a" });
      } else {
        throw new Error(`Unsupported URI scheme ${uriComponents.scheme}`);
      }
    } catch (error) {
      console.error(
        `Error logging data to ${dataConfig.destination}: ${error instanceof Error ? error.message : error}`,
      );
    }
  }
}
