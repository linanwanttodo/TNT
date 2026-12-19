import { describe, expect, it } from "vitest";

import type { ChatHistoryItem } from "../index.js";
import { setAttachmentStoreBackend } from "../attachments/materialize.js";
import {
  convertFromUnifiedHistory,
  convertFromUnifiedMessage,
} from "./messageConversion.js";

describe("convertFromUnifiedHistory", () => {
  it("should expand contextItems into user message content", () => {
    const historyItems: ChatHistoryItem[] = [
      {
        message: {
          role: "user",
          content: "Please review @test-file.txt",
        },
        contextItems: [
          {
            id: {
              providerTitle: "file",
              itemId: "550e8400-e29b-41d4-a716-446655440000",
            },
            content: "console.log('Hello, world!');",
            name: "test-file.txt",
            description: "File: test-file.txt",
            uri: {
              type: "file",
              value: "file:///Users/user/test-file.txt",
            },
          },
        ],
      },
    ];

    const result = convertFromUnifiedHistory(historyItems);

    expect(result).toHaveLength(1);
    expect(result[0]).toEqual({
      role: "user",
      content:
        "<context name=\"test-file.txt\">\nconsole.log('Hello, world!');\n</context>\n\nPlease review @test-file.txt",
    });
  });

  it("should handle user messages without contextItems", () => {
    const historyItems: ChatHistoryItem[] = [
      {
        message: {
          role: "user",
          content: "Hello",
        },
        contextItems: [],
      },
    ];

    const result = convertFromUnifiedHistory(historyItems);

    expect(result).toHaveLength(1);
    expect(result[0]).toEqual({
      role: "user",
      content: "Hello",
    });
  });

  it("should handle multiple contextItems", () => {
    const historyItems: ChatHistoryItem[] = [
      {
        message: {
          role: "user",
          content: "Compare @file1.js and @file2.js",
        },
        contextItems: [
          {
            id: {
              providerTitle: "file",
              itemId: "550e8400-e29b-41d4-a716-446655440000",
            },
            content: "const a = 1;",
            name: "file1.js",
            description: "File: file1.js",
            uri: {
              type: "file",
              value: "file:///Users/user/file1.js",
            },
          },
          {
            id: {
              providerTitle: "file",
              itemId: "550e8400-e29b-41d4-a716-446655440001",
            },
            content: "const b = 2;",
            name: "file2.js",
            description: "File: file2.js",
            uri: {
              type: "file",
              value: "file:///Users/user/file2.js",
            },
          },
        ],
      },
    ];

    const result = convertFromUnifiedHistory(historyItems);

    expect(result).toHaveLength(1);
    expect(result[0]).toEqual({
      role: "user",
      content:
        '<context name="file1.js">\nconst a = 1;\n</context>\n\n<context name="file2.js">\nconst b = 2;\n</context>\n\nCompare @file1.js and @file2.js',
    });
  });

  it("should not expand contextItems for non-user messages", () => {
    const historyItems: ChatHistoryItem[] = [
      {
        message: {
          role: "assistant",
          content: "Here's the analysis",
        },
        contextItems: [
          {
            id: {
              providerTitle: "file",
              itemId: "550e8400-e29b-41d4-a716-446655440000",
            },
            content: "some content",
            name: "file.txt",
            description: "File: file.txt",
            uri: {
              type: "file",
              value: "file:///Users/user/file.txt",
            },
          },
        ],
      },
    ];

    const result = convertFromUnifiedHistory(historyItems);

    expect(result).toHaveLength(1);
    expect(result[0]).toEqual({
      role: "assistant",
      content: "Here's the analysis",
    });
  });

  it("passes inlineImages through to attachment materialization", () => {
    setAttachmentStoreBackend({
      filePathIfExists: () => "/tmp/shot.png",
      readAsDataUrl: () => "data:image/png;base64,AAAA",
      putDataUrl: () => null,
    });
    try {
      const message = {
        role: "user" as const,
        content: [
          {
            type: "attachment" as const,
            attachment: {
              kind: "image" as const,
              path: "/tmp/shot.png",
              mime: "image/png",
              size: 10,
            },
          },
        ],
      };
      const byPath = convertFromUnifiedMessage(message);
      expect(JSON.stringify(byPath)).toContain("[Image: /tmp/shot.png]");
      const inlined = convertFromUnifiedMessage(message, {
        inlineImages: true,
      });
      expect(inlined.content).toEqual([
        {
          type: "image_url",
          image_url: { url: "data:image/png;base64,AAAA" },
        },
      ]);
    } finally {
      setAttachmentStoreBackend(null);
    }
  });
});
