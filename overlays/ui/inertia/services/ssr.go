// The --ssr overlay replaces this file with the server-side rendering
// options. The base Inertia app renders on the client only.
package services

import "github.com/romsar/gonertia/v3"

// ssrOptions returns the gonertia options that turn on server-side
// rendering. buildUI appends them to its own.
func ssrOptions(*Services) []gonertia.Option { return nil }
