// Package api embeds the OpenAPI specification.
package api

import _ "embed"

// OpenAPI is the OpenAPI 3.1 document served at /api/v1/openapi.yaml.
//
//go:embed openapi.yaml
var OpenAPI []byte
