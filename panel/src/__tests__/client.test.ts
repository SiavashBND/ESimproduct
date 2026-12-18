import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { api, getAccessToken, setAccessToken, setSessionLostHandler, unwrap } from "@/api/client";

const json = (status: number, body: unknown) => new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });

describe("api client", () => {
  const calls: { url: string; auth: string | null }[] = [];
  beforeEach(() => { calls.length = 0; setAccessToken("old"); });
  afterEach(() => vi.unstubAllGlobals());

  it("sends the bearer token and unwraps data", async () => {
    vi.stubGlobal("location", { href: "http://panel.test/", origin: "http://panel.test" });
    vi.stubGlobal("fetch", async (r: Request) => { calls.push({ url: r.url, auth: r.headers.get("Authorization") }); return json(200, { items: [], total: 0, limit: 1, offset: 0 }); });
    const d = await unwrap(api.GET("/users", { baseUrl: "http://panel.test/api/v1", params: { query: { limit: 1 } } }));
    expect(d.total).toBe(0);
    expect(calls[0].auth).toBe("Bearer old");
  });

  it("refreshes once on 401 and retries the request with the new token", async () => {
    vi.stubGlobal("fetch", async (input: Request | string) => {
      // the refresh call is a plain fetch("/api/v1/auth/refresh"); API calls are Request objects
      if (typeof input === "string") {
        calls.push({ url: input, auth: null });
        return json(200, { access_token: "new", user: { id: "u", permissions: [] } });
      }
      const r = input;
      calls.push({ url: r.url, auth: r.headers.get("Authorization") });
      return r.headers.get("Authorization") === "Bearer new" ? json(200, { items: [], total: 0 }) : json(401, { error: { code: "UNAUTHORIZED", message: "x", request_id: "r" } });
    });
    await unwrap(api.GET("/users", { baseUrl: "http://panel.test/api/v1" }));
    expect(getAccessToken()).toBe("new");
    expect(calls.map((c) => c.auth)).toEqual(["Bearer old", null, "Bearer new"]);
  });

  it("reports a lost session when refresh fails", async () => {
    const lost = vi.fn();
    setSessionLostHandler(lost);
    vi.stubGlobal("fetch", async (r: Request | string) => (typeof r === "string" ? json(401, {}) : json(401, { error: { code: "UNAUTHORIZED", message: "x", request_id: "r" } })));
    await expect(unwrap(api.GET("/users", { baseUrl: "http://panel.test/api/v1" }))).rejects.toMatchObject({ status: 401, code: "UNAUTHORIZED" });
    expect(lost).toHaveBeenCalled();
  });

  it("turns the error envelope into ApiError with details", async () => {
    vi.stubGlobal("fetch", async () => json(422, { error: { code: "VALIDATION_ERROR", message: "bad", request_id: "r", details: { name: "required" } } }));
    await expect(unwrap(api.POST("/operators", { baseUrl: "http://panel.test/api/v1", body: {} }))).rejects.toMatchObject({ status: 422, details: { name: "required" } });
  });
});
