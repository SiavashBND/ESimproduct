import { describe, expect, it } from "vitest";
import { bytes, errorText, label, num } from "@/lib/fa";
import { hasPerm, NAV } from "@/lib/permissions";
import { formErrors } from "@/lib/form";
import { ApiError } from "@/api/client";

describe("permissions", () => {
  it("shows items without a permission to everyone", () => {
    expect(hasPerm([], "")).toBe(true);
    expect(hasPerm(undefined, "users:read")).toBe(false);
    expect(hasPerm(["users:read"], "users:read")).toBe(true);
  });
  it("hides every guarded menu item from a user without permissions", () => {
    expect(NAV.filter((n) => hasPerm([], n.perm)).map((n) => n.href)).toEqual(["/"]);
  });
  it("viewer-like permissions show read pages only", () => {
    const perms = ["devices:read", "lines:read", "email:read"];
    expect(NAV.filter((n) => hasPerm(perms, n.perm)).map((n) => n.href)).toEqual(["/", "/devices", "/lines", "/email"]);
  });
});

describe("labels", () => {
  it("maps known statuses to Persian and tone", () => {
    expect(label("deviceStatus", "online")).toEqual(["آنلاین", "green"]);
    expect(label("emailStatus", "missing")[1]).toBe("red");
  });
  it("falls back to the raw value", () => {
    expect(label("lineStatus", "weird")).toEqual(["weird", "slate"]);
    expect(label("lineStatus", null)).toEqual(["—", "slate"]);
  });
  it("formats numbers and sizes in Persian", () => {
    expect(num(12)).toBe("۱۲");
    expect(num(null)).toBe("—");
    expect(bytes(1024 * 1024)).toContain("مگابایت");
    expect(bytes(undefined)).toBe("—");
  });
  it("translates known error codes and keeps unknown messages", () => {
    expect(errorText("PORT_OCCUPIED")).toContain("پورت");
    expect(errorText("NOPE", "raw message")).toBe("raw message");
    expect(errorText(undefined)).toContain("خطا");
  });
});

describe("form errors", () => {
  it("returns field details of a validation error", () => {
    const e = new ApiError(422, "VALIDATION_ERROR", "bad", { email: "must be valid" });
    expect(formErrors(e).fields).toEqual({ email: "must be valid" });
  });
  it("handles network failures", () => {
    expect(formErrors(new TypeError("fetch failed")).message).toContain("ارتباط");
  });
});
