import { describe, expect, it } from "vitest";
import { normalizeNotificationLink } from "./notification-utils";

describe("normalizeNotificationLink", () => {
  it("allows in-app absolute paths", () => {
    expect(normalizeNotificationLink("/documents/12?tab=activite")).toBe(
      "/documents/12?tab=activite",
    );
    expect(normalizeNotificationLink("workflows/3")).toBe("/workflows/3");
  });

  it("rejects protocol-relative and absolute URLs", () => {
    expect(normalizeNotificationLink("//evil.example/phish")).toBeNull();
    expect(normalizeNotificationLink("https://evil.example")).toBeNull();
    expect(normalizeNotificationLink("/\\evil")).toBeNull();
  });

  it("rejects unknown prefixes", () => {
    expect(normalizeNotificationLink("/login")).toBeNull();
    expect(normalizeNotificationLink("/api/documents/1")).toBeNull();
  });
});
