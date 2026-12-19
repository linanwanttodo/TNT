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
  private telemetryAllowedCache: { value: boolean; at: number } | null = null;

  private constructor() {}

  /** Flush queued local dev-data lines (tests, shutdown). */
  async flushLocalWrites(): Promise<void> {
    await this.localWriter.flush();
  }

  /**
   * Local dev data honors the same opt-out as anonymous telemetry, plus
   * an explicit `TNT_DEV_DATA=off` kill switch. The config read is
   * cached briefly so high-frequency events do not reload config each
   * time. When no config is available yet, logging stays on (the
   * historical default) unless the env switch says otherwise.
   */
  private async isLocalLoggingAllowed(): Promise<boolean> {
    const envSwitch = (process.env.TNT_DEV_DATA ?? "").toLowerCase();
    if (["off", "0", "false", "no"].includes(envSwitch)) {
      return false;
    }
    if (!this.core) {
      return true;
    }
    const now = Date.now();
    if (
      this.telemetryAllowedCache &&
      now - this.telemetryAllowedCache.at < 5000
    ) {
      return this.telemetryAllowedCache.value;
    }
    let allowed = true;
    try {
      const config = (await this.core.configHandler.loadConfig())?.config;
      allowed = config?.allowAnonymousTelemetry !== false;
    } catch {
      allowed = true;
    }
    this.telemetryAllowedCache = { value: allowed, at: now };
    return allowed;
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
        return;
      }
      const filepath: string = getDevDataFilePath(
        event.name,
        LOCAL_DEV_DATA_VERSION,
      );
      // Local files use the noCode schema: full prompt/completion/code
      // text stays out of the local log. Remote destinations
      // keep whatever level their own config asks for.
      const versionSchemas = devDataVersionedSchemas[LOCAL_DEV_DATA_VERSION];
      const localSchema =
        versionSchemas["noCode"]?.[event.name] ??
        versionSchemas["all"][event.name];

      if (!localSchema) {
        throw new Error(
          `Schema ${LOCAL_DEV_DATA_VERSION} doesn't exist at level "noCode" or "all"`,
        );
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
