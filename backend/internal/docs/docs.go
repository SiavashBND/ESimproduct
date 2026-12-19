// Package docs serves the OpenAPI document and a self-hosted Swagger UI (no CDN).
package docs

import (
	"embed"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/siavashbnd/esimproduct/backend/api"
)

//go:embed swagger/*
var assets embed.FS

const page = `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><title>API Docs</title>
<link rel="stylesheet" href="/api/v1/docs/assets/swagger-ui.css"></head>
<body><div id="swagger-ui"></div>
<script src="/api/v1/docs/assets/swagger-ui-bundle.js"></script>
<script src="/api/v1/docs/assets/init.js"></script></body></html>`

const initJS = `window.ui = SwaggerUIBundle({url: "/api/v1/openapi.yaml", dom_id: "#swagger-ui", persistAuthorization: true});`

// Routes registers /docs, /openapi.yaml and the Swagger UI assets.
func Routes(r chi.Router) {
	r.Get("/openapi.yaml", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
		_, _ = w.Write(api.OpenAPI)
	})
	r.Get("/docs", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(page))
	})
	r.Get("/docs/assets/init.js", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/javascript")
		_, _ = w.Write([]byte(initJS))
	})
	r.Get("/docs/assets/{file}", func(w http.ResponseWriter, req *http.Request) {
		name := chi.URLParam(req, "file")
		if name != "swagger-ui.css" && name != "swagger-ui-bundle.js" {
			http.NotFound(w, req)
			return
		}
		b, err := assets.ReadFile("swagger/" + name)
		if err != nil {
			http.NotFound(w, req)
			return
		}
		if name == "swagger-ui.css" {
			w.Header().Set("Content-Type", "text/css")
		} else {
			w.Header().Set("Content-Type", "application/javascript")
		}
		w.Header().Set("Cache-Control", "public, max-age=86400")
		_, _ = w.Write(b) // #nosec G705 -- b is the embedded, build-time OpenAPI document, not request data
	})
}
