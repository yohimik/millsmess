// Package wasm embeds the browser session runner.
package wasm

import _ "embed"

//go:embed dist/index.js
var Module []byte
