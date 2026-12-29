package web

import "embed"

//go:embed fonts css js pages
var Assets embed.FS
