package services

// UI holds what the user interface adds to the services. This is the Templ
// UI's file: Templ renders through plain functions, so it adds nothing. A
// different UI replaces this file with its own UI type and newUI.
type UI struct{}

// newUI builds the UI services. New calls it last, so every other field is
// set. It may panic only on a programmer error, such as an embedded template
// that does not parse.
func newUI(s *Services) UI { return UI{} }
