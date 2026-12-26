// Package contracts embeds the same schemas used by the catalog and browser bindings.
package contracts

import _ "embed"

//go:embed schema.json
var Schema string
