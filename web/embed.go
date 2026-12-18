// Package web embeds the built dashboard so the server ships as a single binary.
package web

import "embed"

//go:embed all:dist
var dist embed.FS

// Dist returns the built dashboard files, rooted at "dist".
func Dist() embed.FS { return dist }
