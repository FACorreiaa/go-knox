// The --ssr overlay replaces this file with the Inertia server-side
// rendering settings. The base UI has none.
package config

// UI holds the settings a UI overlay adds to Config. Env parses it as a
// nested struct, so its fields carry their own env tags.
type UI struct{}

// validate checks the UI settings. Load calls it before returning.
func (UI) validate() error { return nil }
