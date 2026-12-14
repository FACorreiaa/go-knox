package public

import "embed"

// PWA holds the pwa directory: the offline page and the icons. The routes
// serve it under /pwa/.
//
//go:embed pwa
var PWA embed.FS
