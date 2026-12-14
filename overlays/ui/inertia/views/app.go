// Package views holds the Inertia root template. The pages themselves are
// React components under resources/js/pages; views/mail keeps the mail
// templates.
package views

import _ "embed"

// AppHTML is the root template every full page load renders (services/ui.go
// parses it). It is a Go html/template: {{ vite "<entry>" }} writes the Vite
// asset tags, {{ .inertiaHead }} the head tags of server-side rendering, and
// {{ .inertia }} the page object and the element React mounts on.
//
//go:embed app.html
var AppHTML string

// HeadExtrasHTML is the template named head_extras, which app.html includes
// after the favicon link. The base app adds no tags; --pwa replaces the file.
//
//go:embed head_extras.html
var HeadExtrasHTML string
