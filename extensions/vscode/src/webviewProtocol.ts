import { FromWebviewProtocol, ToWebviewProtocol } from "core/protocol";
import { Message } from "core/protocol/messenger";
import { v4 as uuidv4 } from "uuid";
import * as vscode from "vscode";

import { IMessenger } from "../../../core/protocol/messenger";

import type { TntSurface } from "./agentWindow/agentWindowState";
import { handleLLMError } from "./util/errorHandling";
import {
  summarizeWebviewMessageForLog,
  webviewErrorLogLine,
} from "./util/redactForLog";

/**
 * A webview message with its sending surface stamped by the host.
 * The stamp is set from which webview the listener was attached to,
 * never from message contents, so a hidden surface's async message
 * cannot be misattributed to whichever surface is currently active.
 */
export type SurfaceMessage<T = any> = Message<T> & {
  senderSurface?: TntSurface;
};

export class VsCodeWebviewProtocol implements IMessenger<
  FromWebviewProtocol,
  ToWebviewProtocol
> {
  listeners = new Map<
    keyof FromWebviewProtocol,
    ((message: Message) => any)[]
  >();

  send(
    messageType: string,
    data: any,
    messageId?: string,
    target?: vscode.Webview,
  ): string {
    const id = messageId ?? uuidv4();
    (target ?? this.webview)?.postMessage({
      messageType,
      data,
      messageId: id,
    });
    return id;
  }

  /** Push to every attached webview (sidebar + editor settings panel). */
  broadcast(messageType: string, data: any): void {
    for (const webview of this.webviews.values()) {
      void webview.postMessage({ messageType, data, messageId: uuidv4() });
    }
  }

  on<T extends keyof FromWebviewProtocol>(
    messageType: T,
    handler: (
      message: Message<FromWebviewProtocol[T][0]>,
    ) => Promise<FromWebviewProtocol[T][1]> | FromWebviewProtocol[T][1],
  ): void {
    if (!this.listeners.has(messageType)) {
      this.listeners.set(messageType, []);
    }
    this.listeners.get(messageType)?.push(handler);
  }

  _webview?: vscode.Webview;
  _webviewListener?: vscode.Disposable;
  private _surface: TntSurface = "sidebar";
  /** Attached webviews by role: "primary" (sidebar/agent window), "settings". */
  private readonly webviews = new Map<string, vscode.Webview>();
  private readonly webviewListeners = new Map<string, vscode.Disposable>();

  get webview(): vscode.Webview | undefined {
    return this._webview;
  }

  /** Surface whose webview the protocol is currently attached to. */
  get surface(): TntSurface {
    return this._surface;
  }

  set webview(webView: vscode.Webview) {
    this.attach(webView, "primary", this._surface);
  }

  /**
   * Attaches the protocol to a webview by role. The primary role also sets
   * the active surface (`surface`) and stamps every message from that
   * webview with the surface captured here, so handlers gate on the actual
   * sender instead of a process-global "active surface" guess.
   */
  attach(
    webView: vscode.Webview,
    role = "primary",
    surface?: TntSurface,
  ): void {
    if (role === "primary") {
      this._webview = webView;
      if (surface) this._surface = surface;
    }
    this.webviews.set(role, webView);
    this.webviewListeners.get(role)?.dispose();

    const senderSurface = surface ?? this._surface;
    const handleMessage = async (rawMsg: Message): Promise<void> => {
      const msg: SurfaceMessage = { ...rawMsg, senderSurface };
      if (!("messageType" in msg) || !("messageId" in msg)) {
        // Never embed the message itself: it may carry a plaintext
        // secret (external audit I15).
        throw new Error(
          `Invalid webview protocol msg: ${summarizeWebviewMessageForLog(msg)}`,
        );
      }

      const respond = (message: any) =>
        this.send(msg.messageType, message, msg.messageId, webView);

      const handlers =
        this.listeners.get(msg.messageType as keyof FromWebviewProtocol) || [];
      for (const handler of handlers) {
        try {
          const response = await handler(msg);
          // For generator types e.g. llm/streamChat
          if (
            response &&
            typeof response[Symbol.asyncIterator] === "function"
          ) {
            let next = await response.next();
            while (!next.done) {
              respond({
                done: false,
                content: next.value,
                status: "success",
              });
              next = await response.next();
            }
            respond({
              done: true,
              content: next.value,
              status: "success",
            });
          } else {
            respond({ done: true, content: response, status: "success" });
          }
        } catch (e: any) {
          if (await handleLLMError(e)) {
            // Respond without an error, so the UI doesn't show the error component
            respond({ done: true, status: "error" });
          }
          let message = e.message;
          respond({ done: true, error: message, status: "error" });

          // Log type + request id only, with the error text scrubbed:
          // the full message can carry a plaintext secret value
          // (settings/saveModelSecret and friends, external audit I15).
          console.error(webviewErrorLogLine(msg, e));

          if (
            msg.messageType === "llm/streamChat" ||
            msg.messageType === "chatDescriber/describe"
          ) {
            return;
          }

          if (e.cause) {
            if (e.cause.name === "ConnectTimeoutError") {
              message = `Connection timed out. If you expect it to take a long time to connect, you can increase the timeout in your config by setting "requestOptions": { "timeout": 10000 }. You can find the full config reference here: `;
            } else if (e.cause.code === "ECONNREFUSED") {
              message = `Connection was refused. This likely means that there is no server running at the specified URL. If you are running your own server you may need to set the "apiBase" parameter in config.json. For example, you can set up an OpenAI-compatible server like here: `;
            } else {
              message = `The request failed with "${e.cause.name}": ${e.cause.message}. If you're having trouble setting up TNT, please see the troubleshooting guide for help.`;
            }
          }
        }
      }
    };

    const listener = webView.onDidReceiveMessage(handleMessage);
    this.webviewListeners.set(role, listener);
    if (role === "primary") this._webviewListener = listener;
  }

  detach(role: string): void {
    this.webviewListeners.get(role)?.dispose();
    this.webviewListeners.delete(role);
    this.webviews.delete(role);
  }

  webviewFor(role: string): vscode.Webview | undefined {
    return this.webviews.get(role);
  }

  constructor() {}

  invoke<T extends keyof FromWebviewProtocol>(
    messageType: T,
    data: FromWebviewProtocol[T][0],
    messageId?: string,
  ): FromWebviewProtocol[T][1] {
    throw new Error("Method not implemented.");
  }

  onError(handler: (message: Message, error: Error) => void): void {
    throw new Error("Method not implemented.");
  }

  public request<T extends keyof ToWebviewProtocol>(
    messageType: T,
    data: ToWebviewProtocol[T][0],
    retry: boolean = true,
    role?: string,
  ): Promise<ToWebviewProtocol[T][1]> {
    const messageId = uuidv4();
    return new Promise(async (resolve) => {
      if (retry) {
        let i = 0;
        while (!this.webview) {
          if (i >= 10) {
            resolve(undefined);
            return;
          } else {
            await new Promise((res) => setTimeout(res, i >= 5 ? 1000 : 500));
            i++;
          }
        }
      }

      const target = role ? this.webviews.get(role) : this.webview;
      this.send(messageType, data, messageId, target);

      if (target) {
        const disposable = target.onDidReceiveMessage(
          (msg: Message<ToWebviewProtocol[T][1]>) => {
            if (msg.messageId === messageId) {
              resolve(msg.data);
              disposable?.dispose();
            }
          },
        );
      } else if (!retry) {
        resolve(undefined);
      }
    });
  }
}
