// Package web embeds the built Vue frontend assets.
package web

import "embed"

// DistFS contains the production build of the Vue MPA (index.html + admin.html + assets).
//
//go:embed all:dist
var DistFS embed.FS
