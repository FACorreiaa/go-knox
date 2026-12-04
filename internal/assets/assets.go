// Package assets embeds the packed template archives.
package assets

import _ "embed"

//go:generate go run ../pack/cmd -git -src ../../templates/templ -out templ.tar.gz
//go:generate go run ../pack/cmd -git -src ../../overlays -out overlays.tar.gz

// Templ is the packed reference app; Overlays holds packed overlay files.
var (
	//go:embed templ.tar.gz
	Templ []byte
	//go:embed overlays.tar.gz
	Overlays []byte
)
