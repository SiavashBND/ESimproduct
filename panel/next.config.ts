import type { NextConfig } from "next";

// The browser talks only to the panel origin; /api/v1 is proxied to the API. This keeps the
// HttpOnly SameSite=Strict refresh cookie first-party and avoids CORS entirely.
const API_URL = process.env.API_URL ?? "http://localhost:8080";

const config: NextConfig = {
  output: "standalone",
  poweredByHeader: false,
  async rewrites() {
    return [{ source: "/api/v1/:path*", destination: `${API_URL}/api/v1/:path*` }];
  },
};

export default config;
