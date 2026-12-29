package web

import "embed"

//go:embed fonts css js pages img
var Assets embed.FS
