import { describe, expect, it } from "vitest";

import { imageUrlRefusal } from "./generateImage.js";

describe("GenerateImage download guard", () => {
  const endpoint = "https://api.example.com/v1";

  it("allows https URLs on other public hosts", () => {
    expect(
      imageUrlRefusal("https://cdn.example.net/img.png", endpoint),
    ).toBeUndefined();
  });

  it("allows same-origin URLs whatever their scheme", () => {
    expect(
      imageUrlRefusal("https://api.example.com/files/img.png", endpoint),
    ).toBeUndefined();
    expect(
      imageUrlRefusal(
        "http://localhost:11434/img.png",
        "http://localhost:11434/v1",
      ),
    ).toBeUndefined();
  });

  it("refuses plain http from another origin", () => {
    expect(
      imageUrlRefusal("http://cdn.example.net/img.png", endpoint),
    ).toContain("https");
  });

  it("refuses loopback, private and metadata addresses", () => {
    for (const url of [
      "https://169.254.169.254/latest/meta-data/",
      "https://127.0.0.1/img.png",
      "https://10.0.0.5/img.png",
      "https://192.168.1.10/img.png",
      "https://[::1]/img.png",
      "https://metadata.google.internal/computeMetadata/v1/",
      "https://localhost/img.png",
    ]) {
      expect(imageUrlRefusal(url, endpoint), url).toBeDefined();
    }
  });

  it("refuses non-http schemes", () => {
    expect(imageUrlRefusal("file:///etc/passwd", endpoint)).toBeDefined();
  });
});
