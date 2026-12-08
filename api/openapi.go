// Package api exposes the repo's published OpenAPI spec (openapi.yaml)
// as embedded bytes so the API can serve its own contract.
package api

import _ "embed"

//go:embed openapi.yaml
var Spec []byte
