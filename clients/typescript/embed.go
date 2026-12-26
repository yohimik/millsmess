// Package client embeds the compiled browser module for Go web servers.
package client

import _ "embed"

//go:embed dist/index.js
var Module []byte
