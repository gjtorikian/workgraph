// Package contract holds example payloads of the operator contract.
package contract

import _ "embed"

// Work is an example snapshot. The CLI shows it as sample data.
//
//go:embed examples/work.json
var Work []byte

// Events is an example execution history for the sample data.
//
//go:embed examples/events.json
var Events []byte
