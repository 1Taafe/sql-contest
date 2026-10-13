// Package web holds the built frontend (frontend/dist is copied to ./dist at
// build time) so that the server ships as a single binary.
package web

import "embed"

//go:embed all:dist
var Dist embed.FS
