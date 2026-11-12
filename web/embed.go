// Package webassets embeds the static files (css, js, fonts, images).
package webassets

import "embed"

//go:embed static
var Static embed.FS
