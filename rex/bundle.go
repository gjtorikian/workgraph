// Package rex holds the Workgraph extension for Rex.
package rex

import _ "embed"

// Bundle is the Lua source of the extension. The command workg rex install
// writes it on the work host.
//
//go:embed workgraph.lua
var Bundle string
