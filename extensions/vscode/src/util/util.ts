import * as os from "node:os";

import * as vscode from "vscode";

import {
  altKeyLabel,
  metaKeyLabel,
  metaKeyName,
  platformFromString,
  type Platform,
} from "core/util/platform";

function charIsEscapedAtIndex(index: number, str: string): boolean {
  if (index === 0) {
    return false;
  }
  if (str[index - 1] !== "\\") {
    return false;
  }
  return !charIsEscapedAtIndex(index - 1, str);
}

export function convertSingleToDoubleQuoteJSON(json: string): string {
  const singleQuote = "'";
  const doubleQuote = '"';
  const isQuote = (char: string) =>
    char === doubleQuote || char === singleQuote;

  let newJson = "";
  let insideString = false;
  let enclosingQuoteType = doubleQuote;
  for (let i = 0; i < json.length; i++) {
    if (insideString) {
      if (json[i] === enclosingQuoteType && !charIsEscapedAtIndex(i, json)) {
        // Close string with a double quote
        insideString = false;
        newJson += doubleQuote;
      } else if (json[i] === singleQuote) {
        if (charIsEscapedAtIndex(i, json)) {
          // Unescape single quote
          newJson = newJson.slice(0, -1);
        }
        newJson += singleQuote;
      } else if (json[i] === doubleQuote) {
        if (!charIsEscapedAtIndex(i, json)) {
          // Escape double quote
          newJson += "\\";
        }
        newJson += doubleQuote;
      } else {
        newJson += json[i];
      }
    } else {
      if (isQuote(json[i])) {
        insideString = true;
        enclosingQuoteType = json[i];
        newJson += doubleQuote;
      } else {
        newJson += json[i];
      }
    }
  }

  return newJson;
}

export function debounced(delay: number, fn: (...args: any[]) => void) {
  let timerId: NodeJS.Timeout | null;
  return (...args: any[]) => {
    if (timerId) {
      clearTimeout(timerId);
    }
    timerId = setTimeout(() => {
      fn(...args);
      timerId = null;
    }, delay);
  };
}

type Architecture = "x64" | "arm64" | "unknown";

export function getPlatform(): Platform {
  return platformFromString(os.platform());
}

export function getArchitecture(): Architecture {
  const arch = os.arch();
  if (arch === "x64" || arch === "ia32") {
    return "x64";
  } else if (arch === "arm64" || arch === "arm") {
    return "arm64";
  } else {
    return "unknown";
  }
}

export function isUnsupportedPlatform(): {
  isUnsupported: boolean;
  reason?: string;
} {
  const platform = getPlatform();
  const arch = getArchitecture();

  if (platform === "windows" && arch === "arm64") {
    return {
      isUnsupported: true,
      reason:
        "Windows ARM64 is not currently supported due to missing native dependencies (sqlite3, onnxruntime). Please use the extension on Windows x64, macOS, or Linux instead.",
    };
  }

  // if (platform === "unknown" || arch === "unknown") {
  //   return {
  //     isUnsupported: true,
  //     reason: `Unsupported platform combination: ${os.platform()}-${os.arch()}. TNT extension supports Windows x64, macOS (Intel/Apple Silicon), and Linux (x64/ARM64).`,
  //   };
  // }

  return { isUnsupported: false };
}

export function getAltOrOption() {
  return altKeyLabel(getPlatform());
}

export function getMetaKeyLabel() {
  return metaKeyLabel(getPlatform());
}

export function getMetaKeyName() {
  return metaKeyName(getPlatform());
}

export function getExtensionVersion(): string {
  const extension = vscode.extensions.getExtension("linanwanttodo.tnt-agent");
  return extension?.packageJSON.version || "0.1.0";
}

export function getvsCodeUriScheme(): string {
  return vscode.env.uriScheme;
}

export function isExtensionPrerelease(): boolean {
  const extensionVersion = getExtensionVersion();
  const versionParts = extensionVersion.split(".");
  if (versionParts.length >= 2) {
    const minorVersion = parseInt(versionParts[1], 10);
    if (!isNaN(minorVersion)) {
      return minorVersion % 2 !== 0;
    }
  }
  return false;
}
